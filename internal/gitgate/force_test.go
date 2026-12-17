package gitgate_test

import (
	"os"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func (e *env) forcePush(action *v1alpha1.GateAction, push v1alpha1.ForcePushAction) {
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"refs/heads/*"}, Action: action, ForcePush: &push}}
	})
}

// rewritten is an agent whose commit replaces the one that a person put on the branch.
func (e *env) rewritten() *work {
	e.t.Helper()
	e.upstream.ok("checkout", "-q", "-b", "kagent/one")
	e.upstream.commit("theirs", map[string]string{"theirs": "1\n"})
	e.upstream.ok("push", "-q", "origin", "kagent/one")
	w := e.clone("implementor", "s1")
	w.ok("checkout", "-q", "kagent/one")
	w.ok("reset", "-q", "--hard", "origin/main")
	w.commit("rewritten", map[string]string{"x": "1\n"})
	return w
}

// diverged is an agent whose branch has its own commit on the forge, pushed through the
// gate, and one of a person on top; the agent then holds a rewrite of the branch.
func (e *env) diverged() (w *work, id, mine, theirs, rewrite string) {
	e.t.Helper()
	w = e.clone("implementor", "s1")
	mine = w.commit("mine", map[string]string{"mine": "1\n"})
	first := w.held("HEAD:" + branch)[0]
	e.approve(first)
	e.wait(first, contract.ChangePushed)
	e.upstream.ok("fetch", "-q", "origin")
	e.upstream.ok("checkout", "-q", "-B", "kagent/one", "origin/kagent/one")
	theirs = e.upstream.commit("theirs", map[string]string{"theirs": "1\n"})
	e.upstream.ok("push", "-q", "origin", "kagent/one")
	w.ok("fetch", "-q", "origin")
	w.ok("reset", "-q", "--hard", "origin/main")
	rewrite = w.commit("rewrite", map[string]string{"new": "1\n"})
	return w, w.held("--force", "HEAD:"+branch)[0], mine, theirs, rewrite
}

func TestForce_RefusedUnlessARuleAsks(t *testing.T) {
	e := newEnv(t, nil)
	w := e.rewritten()
	before := e.forge.refs(app)
	allow, refuse := v1alpha1.GateAllow, v1alpha1.ForcePushRefuse
	for name, set := range map[string]func(){
		"no rule": func() { e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.Gate = nil }) },
		"a rule that allows": func() {
			e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"*"}, Action: &allow}} })
		},
		"refuse": func() { e.forcePush(nil, refuse) },
	} {
		set()
		out, err := w.git("push", "--force", "origin", "HEAD:"+branch)
		if err == nil || !strings.Contains(out, "forcePush") || strings.Contains(out, "held") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
	e.untouched(before)
	if n := e.count("SELECT count(*) FROM changes"); n != 0 {
		t.Errorf("%d changes were stored", n)
	}
}

func TestForce_AskedHoldsNamesWhatIsLostAndApproveMovesTheBranch(t *testing.T) {
	e := newEnv(t, nil)
	e.forcePush(nil, v1alpha1.ForcePushAsk)
	defer e.run()()
	_, id, mine, theirs, rewrite := e.diverged()
	c := e.change(id)
	if !c.Force || c.State != contract.ChangePending || c.UpstreamSHA != theirs || c.HeadSHA != rewrite {
		t.Fatalf("the change: %+v", c)
	}
	if c.Lost.Count != 2 || c.Lost.Foreign != 1 || len(c.Lost.Commits) != 2 || c.Lost.Commits[0].SHA != theirs || !c.Lost.Commits[0].Foreign ||
		c.Lost.Commits[1].SHA != mine || c.Lost.Commits[1].Foreign || c.Lost.Commits[0].Subject != "theirs" {
		t.Errorf("lost: %+v", c.Lost)
	}
	if len(c.Warnings) == 0 || c.Warnings[0].Code != contract.WarnForcePush || !strings.Contains(c.Warnings[0].Message, "theirs") ||
		!strings.Contains(c.Warnings[0].Message, theirs[:7]) || strings.Contains(c.Warnings[0].Message, "mine") {
		t.Errorf("warnings: %+v", c.Warnings)
	}
	if len(c.Files) != 1 || c.Files[0].Path != "new" || len(c.Commits) != 1 || c.BaseSHA == "" {
		t.Errorf("net diff against the merge base: %+v", c)
	}
	r, err := e.gate.ChangePatchGet(person(t.Context()), contract.ChangePatchIn{ID: id, Range: true})
	if err != nil || !strings.Contains(r.Patch, "rewrite") || !strings.Contains(r.Patch, "theirs") || r.Truncated {
		t.Errorf("range diff: %v\n%+v", err, r)
	}
	if _, err := e.gate.ChangePatchGet(person(t.Context()), contract.ChangePatchIn{ID: id, Range: true, LimitBytes: 10}); err != nil {
		t.Errorf("a cut range diff: %v", err)
	}
	if err := e.decide(id, contract.DecisionApprove, rewrite, ""); code(err) != ops.CodeConflict || !strings.Contains(err.Error(), "2 commits") || !strings.Contains(err.Error(), "1 ") ||
		e.change(id).State != contract.ChangePending || e.forge.ref(app, branch) != theirs {
		t.Fatalf("approving without acknowledge_lost: %v", err)
	}
	e.approve(id)
	e.wait(id, contract.ChangePushed)
	if got := e.forge.ref(app, branch); got != rewrite {
		t.Fatalf("the forge has %s, want %s", got, rewrite)
	}
	argv, _ := os.ReadFile(e.argv)
	var pushes []string
	for _, l := range strings.Split(string(argv), "\n") {
		if strings.HasPrefix(l, "push ") {
			pushes = append(pushes, l)
		}
	}
	last := pushes[len(pushes)-1]
	if !strings.Contains(last, " --force-with-lease="+branch+":"+theirs+" ") || strings.Contains(last, " --force ") || strings.Contains(last, " +") {
		t.Errorf("the push is not a plain lease on the old head: %s", last)
	}
}

func TestForce_ABranchThatMovedBeforeTheApprovalIsStaleAndNothingIsLost(t *testing.T) {
	e := newEnv(t, nil)
	e.forcePush(nil, v1alpha1.ForcePushAsk)
	defer e.run()()
	_, id, _, theirs, rewrite := e.diverged()
	e.upstream.ok("checkout", "-q", "kagent/one")
	later := e.upstream.commit("later", map[string]string{"later": "1\n"})
	e.upstream.ok("push", "-q", "origin", "kagent/one")
	e.approve(id)
	c := e.wait(id, contract.ChangeStale)
	if got := e.forge.ref(app, branch); got != later || e.forge.has(app, rewrite) || !e.forge.has(app, theirs) {
		t.Fatalf("the forge has %s, want %s; has the rewrite: %v", got, later, e.forge.has(app, rewrite))
	}
	if c.UpstreamSHA != later {
		t.Errorf("the change: %+v", c)
	}
	if sent := e.waitSent(2); !strings.Contains(sent[len(sent)-1].text, "moved") {
		t.Errorf("messages: %v", sent)
	}
}

func TestForce_NeverTheDefaultBranchNorAProtectedOne(t *testing.T) {
	e := newEnv(t, nil)
	e.forcePush(nil, v1alpha1.ForcePushAsk)
	w := e.rewritten()
	before := e.forge.refs(app)
	out, err := w.git("push", "--force", "origin", "HEAD:refs/heads/main")
	if err == nil || !strings.Contains(out, "default branch") || strings.Contains(out, "held") {
		t.Errorf("default branch: %v\n%s", err, out)
	}
	e.forge.set(func() { e.forge.protected = map[string]bool{branch: true} })
	out, err = w.git("push", "--force", "origin", "HEAD:"+branch)
	if err == nil || !strings.Contains(out, "protected") || strings.Contains(out, "held") {
		t.Errorf("protected branch: %v\n%s", err, out)
	}
	e.untouched(before)
	if n := e.count("SELECT count(*) FROM changes"); n != 0 {
		t.Errorf("%d changes were stored", n)
	}
}

func TestForce_ARuleThatPassesPushesStillHoldsAForcedOne(t *testing.T) {
	e := newEnv(t, nil)
	allow := v1alpha1.GateAllow
	e.forcePush(&allow, v1alpha1.ForcePushAsk)
	defer e.run()()
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	if out, err := w.git("push", "origin", "HEAD:"+branch); err != nil {
		t.Fatalf("the allowed push: %v\n%s", err, out)
	}
	w.ok("reset", "-q", "--soft", "HEAD~1")
	rewrite := w.commit("rewritten", map[string]string{"two": "2\n"})
	pushes := e.forge.pushCount()
	id := w.held("--force", "HEAD:"+branch)[0]
	if c := e.change(id); c.State != contract.ChangePending || !c.Force || c.ApprovalID == "" || e.forge.pushCount() != pushes {
		t.Fatalf("the forced push is not held: %+v", c)
	}
	e.approve(id)
	e.wait(id, contract.ChangePushed)
	if got := e.forge.ref(app, branch); got != rewrite {
		t.Errorf("the forge has %s, want %s", got, rewrite)
	}
}

func TestForce_OnlyWhatTheGateForwardedCountsAsTheAgents(t *testing.T) {
	e := newEnv(t, nil)
	e.forcePush(nil, v1alpha1.ForcePushAsk)
	defer e.run()()
	w := e.clone("implementor", "s1")
	mine := w.commit("mine", map[string]string{"mine": "1\n"})
	first := w.held("HEAD:" + branch)[0]
	e.upstream.ok("fetch", "-q", w.dir, "HEAD")
	e.upstream.ok("push", "-q", "origin", "FETCH_HEAD:"+branch) // a person pushes the same commit
	e.approve(first)
	e.wait(first, contract.ChangePushed)
	if n := e.forge.pushCount(); n != 0 {
		t.Fatalf("the gate pushed: %d", n)
	}
	e.upstream.ok("fetch", "-q", "origin")
	e.upstream.ok("checkout", "-q", "-B", "kagent/one", "origin/kagent/one")
	e.upstream.commit("theirs", map[string]string{"theirs": "1\n"})
	e.upstream.ok("push", "-q", "origin", "kagent/one")
	w.ok("fetch", "-q", "origin")
	w.ok("reset", "-q", "--hard", "origin/main")
	w.commit("rewrite", map[string]string{"new": "1\n"})
	c := e.change(w.held("--force", "HEAD:"+branch)[0])
	if c.Lost.Count != 2 || c.Lost.Foreign != 2 || c.Lost.Commits[1].SHA != mine || !c.Lost.Commits[1].Foreign {
		t.Errorf("lost: %+v", c.Lost)
	}
}
