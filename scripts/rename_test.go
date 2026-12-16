package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// copyTree copies the tracked and not-ignored untracked files of the repository
// (what git archive of the working tree would hold) into dst.
func copyTree(t *testing.T, root, dst string) {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	for _, rel := range strings.Split(string(out), "\x00") {
		if rel == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			continue // tracked but deleted in the working tree
		}
		to := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(filepath.Join(root, rel))
		if err := os.WriteFile(to, b, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenameThenBuild(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	copyTree(t, root, dst)

	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dst
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}
	run("sh", "scripts/rename.sh", "example.com/acme/fleet-desk", "fleet-desk", "fleet-desk.example.org")
	run("go", "build", "./...")

	brand, err := os.ReadFile(filepath.Join(dst, "internal/brand/brand.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"fleet-desk"`, `"fleet-desk.example.org"`, `"FLEET_DESK_"`} {
		if !strings.Contains(string(brand), want) {
			t.Errorf("brand.go lacks %s:\n%s", want, brand)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "cmd/fleet-desk/main.go")); err != nil {
		t.Errorf("cmd directory not renamed: %v", err)
	}
	// nothing of the old identity is left in any file
	grep := exec.Command("grep", "-rIl", "--exclude-dir=.git", "--exclude=go.sum", "any-agents\\|ANY_AGENTS_", ".")
	grep.Dir = dst
	if out, _ := grep.Output(); len(out) != 0 {
		t.Errorf("old name left in:\n%s", out)
	}
}

// In a git worktree .git is a file holding a path; the script must leave it, and
// every ignored path, alone.
func TestRenameLeavesGitAndIgnoredPathsAlone(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	// the folder names hold the old name, so a rewrite of .git would show
	base := filepath.Join(t.TempDir(), "any-agents-checkout")
	src := filepath.Join(base, "main")
	wt := filepath.Join(base, "any-agents-worktree")
	copyTree(t, root, src)
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	gi, err := os.OpenFile(filepath.Join(src, ".gitignore"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = gi.WriteString("\nnode_modules/\n")
	_ = gi.Close()
	git(src, "init", "-q", "-b", "main")
	git(src, "add", ".")
	git(src, "commit", "-q", "-m", "x")
	git(src, "worktree", "add", "-q", wt)
	ignored := filepath.Join(wt, "node_modules", "pkg", "index.js")
	if err := os.MkdirAll(filepath.Dir(ignored), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignored, []byte("any-agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitFile, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("sh", "scripts/rename.sh", "example.com/acme/fleet-desk", "fleet-desk", "fleet-desk.example.org")
	cmd.Dir = wt
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rename: %v\n%s", err, out)
	}

	after, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil || string(after) != string(gitFile) {
		t.Fatalf(".git changed: %q -> %q (%v)", gitFile, after, err)
	}
	git(wt, "status", "--porcelain")
	if got := strings.TrimSpace(git(wt, "rev-parse", "--show-toplevel")); !strings.HasSuffix(got, "any-agents-worktree") {
		t.Errorf("toplevel = %s", got)
	}
	if b, _ := os.ReadFile(ignored); string(b) != "any-agents\n" {
		t.Errorf("an ignored file was rewritten: %q", b)
	}
	brand, _ := os.ReadFile(filepath.Join(wt, "internal/brand/brand.go"))
	if !strings.Contains(string(brand), `"fleet-desk"`) {
		t.Errorf("tracked files were not renamed")
	}
}
