package v1alpha1_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const controllerGen = "sigs.k8s.io/controller-tools/cmd/controller-gen@v0.22.0"

// The generated deepcopy code and CRDs must be what the Go types produce.
// The test runs controller-gen into a temporary directory and compares. It is
// skipped only where the generator cannot run at all and CI is not set; in CI
// it fails instead.
func TestGeneratedFilesMatchTheTypes(t *testing.T) {
	goTool, err := exec.LookPath("go")
	unavailable := func(why string) {
		t.Helper()
		if os.Getenv("CI") != "" {
			t.Fatalf("controller-gen must run in CI: %s", why)
		}
		t.Skipf("controller-gen is not available (%s); run mise run generate:crds and mise run test in an environment that has it", why)
	}
	if err != nil {
		unavailable("no go tool on PATH")
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(goTool, append([]string{"run", controllerGen}, args...)...)
		cmd.Dir = filepath.Join("..", "..")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("controller-gen %v: %v\n%s", args, err, out)
		}
	}
	probe := exec.Command(goTool, "run", controllerGen, "--version")
	probe.Dir = filepath.Join("..", "..")
	if out, err := probe.CombinedOutput(); err != nil {
		unavailable(string(out))
	}
	deepcopy, crds := t.TempDir(), t.TempDir()
	run("object", "paths=./api/v1alpha1/...", "output:object:dir="+deepcopy)
	run("crd", "paths=./api/v1alpha1/...", "output:crd:artifacts:config="+crds)

	same := func(generated, committed string) {
		t.Helper()
		want, err := os.ReadFile(generated)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(committed)
		if err != nil {
			t.Fatalf("%s is missing: run mise run generate:crds", committed)
		}
		if string(got) != string(want) {
			t.Errorf("%s is stale: run mise run generate:crds and commit", committed)
		}
	}
	same(filepath.Join(deepcopy, "zz_generated.deepcopy.go"), "zz_generated.deepcopy.go")
	files, err := filepath.Glob(filepath.Join(crds, "*.yaml"))
	if err != nil || len(files) != 4 {
		t.Fatalf("generated CRDs: %v %v", files, err)
	}
	for _, f := range files {
		same(f, filepath.Join("..", "..", "charts", "any-agents", "files", "crds", filepath.Base(f)))
	}
	committed, _ := filepath.Glob(filepath.Join("..", "..", "charts", "any-agents", "files", "crds", "*.yaml"))
	if len(committed) != len(files) {
		t.Errorf("charts/any-agents/crds holds %d files, the types make %d: remove the stale ones", len(committed), len(files))
	}
}
