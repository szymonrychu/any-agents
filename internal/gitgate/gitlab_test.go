package gitgate_test

import (
	"os"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
)

const nested = "group/subgroup/project"

func TestGitLab_NestedGroupFromCloneToApprovalAndRefusal(t *testing.T) {
	e := newEnv(t, nil)
	up := e.forge.create(nested)
	e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.Forge, r.Spec.URL = v1alpha1.ProviderGitLab, e.forge.url(nested) })
	w := e.agent("implementor", "s1")
	w.ok("clone", "-q", e.gateURL(nested), ".")
	if got, want := w.ok("rev-parse", "origin/main"), e.forge.ref(nested, "main"); got != want {
		t.Fatalf("cloned %s, the forge has %s", got, want)
	}
	up.ok("push", "-q", "origin", "main:refs/merge-requests/7/head")
	w.ok("fetch", "-q", "origin", "refs/merge-requests/7/head")

	before := e.forge.refs(nested)
	sha := w.commit("one", map[string]string{"one": "1\n"})
	if out, err := w.git("push", "-o", "merge_request.create", "origin", "HEAD:"+branch); err == nil || !strings.Contains(out, "does not support push options") {
		t.Fatalf("a push with a merge request option was not refused: %v\n%s", err, out)
	}
	id := w.held("HEAD:" + branch)[0]
	if n := e.forge.pushCount(); n != 0 || e.forge.refs(nested) != before || e.forge.has(nested, sha) {
		t.Fatalf("the forge got something before the approval: %d pushes", n)
	}
	defer e.run()()
	e.approve(id)
	e.wait(id, contract.ChangePushed)
	if got := e.forge.ref(nested, branch); got != sha {
		t.Fatalf("the branch is %q, want %s", got, sha)
	}
	if raw, _ := os.ReadFile(e.argv); strings.Contains(string(raw), "merge_request") || strings.Contains(string(raw), "push-option") {
		t.Fatalf("a push option reached git in the gate:\n%s", raw)
	}

	other := w.commit("two", map[string]string{"two": "2\n"})
	id = w.held("HEAD:refs/heads/kagent/two")[0]
	if err := e.decide(id, contract.DecisionReject, "", "no"); err != nil {
		t.Fatal(err)
	}
	e.wait(id, contract.ChangeRejected)
	if e.forge.ref(nested, "refs/heads/kagent/two") != "" || e.forge.has(nested, other) {
		t.Fatal("a refused change reached the forge")
	}
}
