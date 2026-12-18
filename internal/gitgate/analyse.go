package gitgate

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
)

const (
	// maxPath is the longest path that can be stored and shown.
	maxPath = 1024
	// maxDiffLines is the largest diff of one file that is shown as hunks.
	maxDiffLines = 5000
	// maxSubject bounds a commit subject and a title.
	maxSubject = 300
)

// analysis is what a push holds, for the person who decides.
type analysis struct {
	// refuse says why the push cannot be taken, empty when it can.
	refuse string

	base      string // commit, empty when the history has nothing in common with the forge
	target    string // default branch, without refs/heads/
	title     string
	commits   []contract.Commit
	files     []contract.ChangeFile
	warnings  []contract.ChangeWarning
	totals    []contract.WarningTotal
	hidden    contract.ChangeHidden
	force     bool
	lost      contract.ChangeLost
	lfs       []lfsObject // Git LFS objects of the gate that the change needs at the forge
	additions int
	deletions int

	// notIn replaces published when set: a pull request is compared with its base, not with every ref.
	notIn []string
}

func (a *analysis) excluding() []string {
	if a.notIn != nil {
		return a.notIn
	}
	return published
}

// entry is one file of a raw diff.
type entry struct {
	oldMode, newMode string
	oldSHA, newSHA   string
	status           byte
	oldPath, path    string // as git has them, any bytes
}

const (
	modeSymlink    = "120000"
	modeSubmodule  = "160000"
	modeExecutable = "100755"
)

// published are the arguments that leave out every commit the forge has.
var published = []string{"--not", "--exclude=refs/held/*", "--all"}

// analyse looks at the objects of a pushed head. upstream is the ref on the forge.
// ask says that the rule holds a force push for a person.
func (g *Gate) analyse(ctx context.Context, p push, u refUpdate, upstream string, ask bool) (*analysis, error) {
	dir := p.repo.held()
	a := &analysis{}
	if kind, err := g.output(ctx, dir, "cat-file", "-t", u.New); err != nil || kind != "commit" {
		a.refuse = "a branch must point to a commit"
		return a, nil
	}
	if upstream != zeroSHA {
		ok, err := g.yes(ctx, dir, "merge-base", "--is-ancestor", upstream, u.New)
		if err != nil {
			return nil, err
		}
		if !ok {
			if a.refuse = g.forceRefusal(ctx, p, u, ask); a.refuse != "" {
				return a, nil
			}
			a.force = true
		}
	}
	branch, err := g.defaultBranch(ctx, p.repo)
	if err != nil {
		return nil, err
	}
	a.target = strings.TrimPrefix(branch, "refs/heads/")
	if a.base, err = g.base(ctx, p.repo, upstream, branch, u.New, a.force); err != nil {
		return nil, err
	}

	messages, err := g.readCommits(ctx, dir, u.New, a)
	if err != nil || a.refuse != "" {
		return a, err
	}
	blobs, err := g.newBlobs(ctx, dir, u.New, a) // before any diff: it refuses what unfolds to too much
	if err != nil || a.refuse != "" {
		return a, err
	}
	entries, err := g.readFiles(ctx, dir, u.New, a)
	if err != nil || a.refuse != "" {
		return a, err
	}
	if err := g.scan(ctx, p, a, entries, blobs, messages); err != nil {
		return nil, err
	}
	if a.force {
		if err := g.lostCommits(ctx, p, u, upstream, a); err != nil {
			return nil, err
		}
	}
	a.title = "New branch " + strings.TrimPrefix(u.Ref, "refs/heads/")
	if n := len(a.commits); n > 0 {
		a.title = a.commits[n-1].Subject
	}
	return a, nil
}

// base is the commit the net diff starts at: the branch on the forge, or for a
// new branch where it left the default branch, or for a force push where it left
// the branch on the forge.
func (g *Gate) base(ctx context.Context, r *repo, upstream, branch, head string, force bool) (string, error) {
	from := upstream
	if upstream == zeroSHA {
		var err error
		if from, err = g.ref(ctx, r, branch); err != nil || from == zeroSHA {
			return "", err
		}
	} else if !force {
		return upstream, nil
	}
	out, err := g.output(ctx, r.held(), "merge-base", from, head)
	if e, ok := errors.AsType[*gitError](err); ok && e.code == 1 { // nothing in common
		return "", nil
	}
	return out, err
}

// tree is what git calls a side of a diff that may be empty.
func tree(commit string) string {
	if commit == "" {
		return emptyTree
	}
	return commit
}

// readCommits lists the commits the forge does not have, oldest first, and
// returns their whole messages.
func (g *Gate) readCommits(ctx context.Context, dir, head string, a *analysis) ([]string, error) {
	out, err := g.output(ctx, dir, append([]string{"log", "-z", "--topo-order", "--format=tformat:%H%x00%an%x00%cI%x00%s%x00%B",
		"--max-count=" + strconv.Itoa(g.limits.Commits+1), head}, a.excluding()...)...)
	if err != nil || out == "" {
		return nil, err
	}
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(f)%5 != 0 {
		return nil, fmt.Errorf("git log: %d fields", len(f))
	}
	n := len(f) / 5
	if n > g.limits.Commits {
		a.refuse = fmt.Sprintf("too many new commits, at most %d can be reviewed at once", g.limits.Commits)
		return nil, nil
	}
	messages := make([]string, n)
	a.commits = make([]contract.Commit, n)
	for i := range n {
		c, at := f[5*i:5*i+5], n-1-i
		when, err := time.Parse(time.RFC3339, c[2])
		if err != nil {
			a.refuse = "a commit has an impossible date"
			return nil, nil
		}
		a.commits[at] = contract.Commit{SHA: c[0], Author: shown(c[1]), At: when, Subject: subject(c[3])}
		messages[at] = c[1] + "\n" + c[4]
	}
	return messages, nil
}

// shown is text of a commit as it can be stored and shown.
func shown(s string) string { return cut(maskText(validText(strings.TrimSpace(s))), maxSubject) }

func subject(s string) string {
	if s = shown(s); s != "" {
		return s
	}
	return "(no message)"
}

// readFiles lists the files of the net diff.
func (g *Gate) readFiles(ctx context.Context, dir, head string, a *analysis) ([]entry, error) {
	entries, err := g.entries(ctx, dir, tree(a.base), head)
	if err != nil {
		return nil, err
	}
	if len(entries) > g.limits.Files {
		a.refuse = fmt.Sprintf("too many changed files, at most %d can be reviewed at once", g.limits.Files)
		return nil, nil
	}
	stats, err := g.output(ctx, dir, "diff-tree", "-r", "-z", "-M", "--numstat", tree(a.base), head)
	if err != nil {
		return nil, err
	}
	pointers, err := g.pointersOf(ctx, dir, entries)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(stats, "\x00")
	for _, e := range entries {
		if len(e.path) > maxPath || len(e.oldPath) > maxPath {
			a.refuse = fmt.Sprintf("a path is longer than %d bytes", maxPath)
			return nil, nil
		}
		// The order is that of the raw diff: "add del path", for a rename "add del" and both paths on their own.
		if len(fields) == 0 {
			return nil, fmt.Errorf("git diff-tree: fewer stats than files")
		}
		n := strings.SplitN(fields[0], "\t", 3)
		if len(n) != 3 {
			return nil, fmt.Errorf("git diff-tree: bad stats")
		}
		if n[2] == "" {
			fields = fields[min(3, len(fields)):]
		} else {
			fields = fields[1:]
		}
		file := fileOf(e)
		file.Binary = n[0] == "-"
		file.Additions, _ = strconv.Atoi(n[0])
		file.Deletions, _ = strconv.Atoi(n[1])
		file.TooLarge = !file.Binary && file.Additions+file.Deletions > maxDiffLines
		if before, after := pointers[e.oldSHA], pointers[e.newSHA]; before.Size > 0 || after.Size > 0 {
			file.LFS = &contract.ChangeLFS{OldSize: before.Size, NewSize: after.Size}
			file.Binary, file.TooLarge, file.Additions, file.Deletions = true, false, 0, 0
		}
		a.additions += file.Additions
		a.deletions += file.Deletions
		a.files = append(a.files, file)
	}
	return entries, nil
}

// fileOf is the entry without its stats.
func fileOf(e entry) contract.ChangeFile {
	f := contract.ChangeFile{Path: showPath(e.path), Status: contract.FileModified, Generated: generated(e.path)}
	switch e.status {
	case 'A':
		f.Status = contract.FileAdded
	case 'D':
		f.Status = contract.FileDeleted
	case 'R':
		f.Status, f.OldPath = contract.FileRenamed, showPath(e.oldPath)
	}
	return f
}

// entries is the raw diff between two trees, with renames.
func (g *Gate) entries(ctx context.Context, dir, from, to string) ([]entry, error) {
	out, err := g.output(ctx, dir, "diff-tree", "-r", "-z", "-M", "--raw", "--no-abbrev", from, to)
	if err != nil || out == "" {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var all []entry
	for len(fields) >= 2 {
		h := strings.Fields(strings.TrimPrefix(fields[0], ":"))
		if len(h) != 5 {
			return nil, fmt.Errorf("git diff-tree: bad entry")
		}
		e := entry{oldMode: h[0], newMode: h[1], oldSHA: h[2], newSHA: h[3], status: h[4][0], oldPath: fields[1], path: fields[1]}
		fields = fields[2:]
		if e.status == 'R' {
			if len(fields) == 0 {
				return nil, fmt.Errorf("git diff-tree: bad rename")
			}
			e.path, fields = fields[0], fields[1:]
		}
		all = append(all, e)
	}
	return all, nil
}

// showPath is a path as text. One that is not plain text is quoted as Go and C
// do it, so two paths never look the same; a secret in a path is masked.
func showPath(p string) string {
	shown := p
	if strings.HasPrefix(p, `"`) || strings.ContainsRune(p, '\ufffd') || strings.IndexFunc(p, hidden) >= 0 || validText(p) != p {
		shown = strconv.QuoteToASCII(p)
	}
	if masked := maskText(shown); masked != shown {
		return fmt.Sprintf("%s (%08x)", masked, hash(shown))
	}
	return shown
}

func hash(s string) uint32 {
	h := uint32(2166136261) // FNV-1a
	for _, b := range []byte(s) {
		h = (h ^ uint32(b)) * 16777619
	}
	return h
}

// generated is a hint that a tool writes the file, from well-known names. The
// agent chooses the name too, so nothing is left out or folded because of it.
func generated(p string) bool {
	base := path.Base(p)
	switch base {
	case "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "go.sum", "Cargo.lock", "poetry.lock",
		"uv.lock", "Pipfile.lock", "composer.lock", "Gemfile.lock", "flake.lock", ".terraform.lock.hcl", "packages.lock.json":
		return true
	}
	for _, suffix := range []string{".pb.go", "_pb2.py", "_pb2_grpc.py", ".min.js", ".min.css"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return strings.HasPrefix(base, "zz_generated.")
}
