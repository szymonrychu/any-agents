package gitgate_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/gitgate/gittest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

const branch = "refs/heads/kagent/one"

// heldOne holds a push of one commit to branch and returns its change and commit.
func heldOne(e *env) (w *work, id, sha string) {
	w = e.clone("implementor", "s1")
	sha = w.commit("one", map[string]string{"one": "1\n"})
	return w, w.held("HEAD:" + branch)[0], sha
}

func TestApprove_NeedsTheReviewedHeadAndAPerson(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	_, id, sha := heldOne(e)
	defer e.run()()
	if err := e.decide(id, contract.DecisionApprove, "", ""); code(err) != ops.CodeInvalid {
		t.Errorf("without expected_head: %v", err)
	}
	if err := e.decide(id, contract.DecisionApprove, strings.Repeat("a", 40), ""); code(err) != ops.CodeConflict {
		t.Errorf("another head: %v", err)
	}
	agent := ops.WithActor(t.Context(), ops.Actor{Subject: "kagent/implementor", Kind: ops.ActorAgent, Roles: []ops.Role{ops.RoleAdmin}})
	in := contract.ApprovalDecideIn{ID: e.change(id).ApprovalID, Decision: contract.DecisionApprove, ExpectedHead: sha}
	if _, err := e.approvals.ApprovalDecide(agent, in); code(err) != ops.CodeForbidden {
		t.Errorf("an agent: %v", err)
	}
	err := store.InTx(t.Context(), e.pool, func(tx pgx.Tx) error {
		return e.gate.Decide(agent, tx, contract.Approval{ID: e.change(id).ApprovalID, ChangeID: id}, in)
	})
	if code(err) != ops.CodeForbidden {
		t.Errorf("an agent at the gate itself: %v", err)
	}
	time.Sleep(300 * time.Millisecond) // the loop had its chance
	e.untouched(before, sha)
	if got := e.change(id).State; got != contract.ChangePending {
		t.Errorf("the change is %s", got)
	}
}

func TestApprove_TwoAtTheSameTimePushOnce(t *testing.T) {
	e := newEnv(t, nil)
	_, id, sha := heldOne(e)
	defer e.run()()
	errs := make(chan error, 6)
	in := contract.ApprovalDecideIn{ID: e.change(id).ApprovalID, Decision: contract.DecisionApprove, ExpectedHead: sha}
	for range 6 {
		go func() { _, err := e.approvals.ApprovalDecide(person(t.Context()), in); errs <- err }()
	}
	won := 0
	for range 6 {
		if err := <-errs; err == nil {
			won++
		} else if code(err) != ops.CodeConflict {
			t.Errorf("loser: %v", err)
		}
	}
	e.wait(id, contract.ChangePushed)
	if sent := e.waitSent(1); won != 1 || e.forge.pushCount() != 1 || e.forge.ref(app, branch) != sha || !strings.Contains(sent[0].text, "approved and pushed") || sent[0].session != "s1" {
		t.Fatalf("%d won, %d pushes, forge at %q, messages %v", won, e.forge.pushCount(), e.forge.ref(app, branch), sent)
	}
}

// elsewhere puts a commit of somebody else on the forge, under another name.
func elsewhere(e *env) string {
	sha := e.upstream.commit("theirs", map[string]string{"theirs": "x\n"})
	e.upstream.ok("push", "-q", "origin", "main:refs/heads/elsewhere")
	return sha
}

func TestApprove_AMovedBranchMakesTheChangeStale(t *testing.T) {
	cases := map[string]func(e *env){
		"the branch appeared": func(e *env) {
			e.upstream.commit("theirs", map[string]string{"theirs": "x\n"})
			e.upstream.ok("push", "-q", "origin", "main:"+branch)
		},
		// Between the last look and the push: only the lease can notice.
		"it appeared before the push saw the refs": func(e *env) {
			theirs := elsewhere(e)
			e.forge.set(func() { e.forge.beforeRefs = func() { _, _ = e.forge.try(app, "update-ref", branch, theirs) } })
		},
		"it appeared while the push was on its way": func(e *env) {
			theirs := elsewhere(e)
			e.forge.set(func() { e.forge.before = func() { _, _ = e.forge.try(app, "update-ref", branch, theirs) } })
		},
	}
	for name, move := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			w, id, sha := heldOne(e)
			move(e)
			defer e.run()()
			e.approve(id)
			c := e.wait(id, contract.ChangeStale)
			theirs := e.forge.ref(app, branch)
			if theirs == "" || theirs == sha || c.UpstreamSHA != theirs {
				t.Fatalf("forge at %q, change %+v", theirs, c)
			}
			if m := e.waitSent(1)[0]; m.session != "s1" || !strings.Contains(m.text, "moved") || !strings.Contains(m.text, "push again") {
				t.Fatalf("message %+v", m)
			}
			// The agent does what it is told.
			e.forge.set(func() { e.forge.before, e.forge.beforeRefs = nil, nil })
			w.ok("pull", "-q", "--no-rebase", "--no-edit", "origin", branch)
			again := w.held("HEAD:" + branch)[0]
			e.approve(again)
			e.wait(again, contract.ChangePushed)
			if got := e.forge.ref(app, branch); got != w.ok("rev-parse", "HEAD") {
				t.Fatalf("after the merge the forge is at %s", got)
			}
		})
	}
}

// A push to the same branch while an approved one is on its way waits for its own approval.
func TestApprove_APushDuringAnApproval(t *testing.T) {
	e := newEnv(t, nil)
	w, id, sha := heldOne(e)
	reached, proceed := make(chan struct{}), make(chan struct{})
	e.gate.SetCrash(func(point string) error {
		if point == "before push" {
			close(reached)
			<-proceed
		}
		return nil
	})
	defer e.run()()
	old := e.change(id)
	e.approve(id)
	<-reached
	next := w.commit("two", map[string]string{"two": "2\n"})
	second := w.held("HEAD:" + branch)[0]
	close(proceed)
	e.wait(id, contract.ChangePushed)
	if got := e.forge.ref(app, branch); got != sha || e.forge.has(app, next) {
		t.Fatalf("the forge is at %s, want the approved %s; it has the next commit: %v", got, sha, e.forge.has(app, next))
	}
	if c := e.change(second); second == id || c.State != contract.ChangePending || c.ApprovalID == old.ApprovalID {
		t.Fatalf("the second push %+v", c)
	}
	// And the approval of a change that was replaced in time does not count.
	w.commit("three", map[string]string{"three": "3\n"})
	w.ok("fetch", "-q", "origin")
	third := w.held("HEAD:" + branch)[0]
	if err := e.decide(second, contract.DecisionApprove, next, ""); code(err) != ops.CodeConflict {
		t.Fatalf("approving the replaced change: %v", err)
	}
	if e.change(third).State != contract.ChangePending || e.forge.pushCount() != 1 {
		t.Fatalf("third %+v, %d pushes", e.change(third), e.forge.pushCount())
	}
}

func TestApprove_AKillEndsInTheRightState(t *testing.T) {
	for _, c := range []struct {
		name, point string
		meanwhile   func(e *env, sha string)
		want        contract.ChangeState
		pushes      int
	}{
		{name: "before the push", point: "before push", want: contract.ChangePushed, pushes: 1},
		{name: "between the push and its record", point: "after push", want: contract.ChangePushed, pushes: 1},
		{name: "and somebody built on it", point: "after push", want: contract.ChangePushed, pushes: 1, meanwhile: func(e *env, sha string) {
			e.upstream.ok("fetch", "-q", "origin", branch)
			e.upstream.ok("checkout", "-q", "-b", "more", "FETCH_HEAD")
			e.upstream.commit("on top", map[string]string{"top": "x\n"})
			e.upstream.ok("push", "-q", "origin", "more:"+branch)
		}},
		{name: "before the push, and the branch moved", point: "before push", want: contract.ChangeStale, pushes: 0, meanwhile: func(e *env, _ string) {
			e.upstream.ok("push", "-q", "origin", "main:"+branch)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, nil)
			_, id, sha := heldOne(e)
			killed := make(chan struct{})
			var once sync.Once
			e.gate.SetCrash(func(point string) error {
				if point != c.point {
					return nil
				}
				once.Do(func() { close(killed) })
				return gitgate.ErrKilled
			})
			stop := e.run()
			e.approve(id)
			<-killed
			stop()
			if got := e.change(id).State; got != contract.ChangePushing {
				t.Fatalf("after the kill the change is %s", got)
			}
			if c.meanwhile != nil {
				c.meanwhile(e, sha)
			}
			e.restart()
			defer e.run()()
			e.wait(id, c.want)
			if n := e.forge.pushCount(); n != c.pushes {
				t.Fatalf("%d pushes, want %d", n, c.pushes)
			}
			if c.want == contract.ChangePushed && !strings.Contains(e.forge.git(app, "rev-list", branch), sha) {
				t.Fatal("the commit is not on the branch")
			}
			time.Sleep(200 * time.Millisecond)
			if sent := e.waitSent(1); len(sent) != 1 {
				t.Fatalf("messages %v", sent)
			}
		})
	}
}

// When it is not known whether a push reached the forge, it is not pushed again by itself.
func TestApprove_AnUnknownPushIsAskedAgain(t *testing.T) {
	for _, c := range []struct {
		name, point string
		meanwhile   func(e *env)
		pushes      int
	}{
		{name: "the branch was merged and deleted", point: "after push", pushes: 1, meanwhile: func(e *env) { e.forge.git(app, "update-ref", "-d", branch) }},
		{name: "killed after the start was recorded", point: "started", pushes: 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, nil)
			_, id, _ := heldOne(e)
			killed := make(chan struct{})
			var once sync.Once
			e.gate.SetCrash(func(point string) error {
				if point != c.point {
					return nil
				}
				once.Do(func() { close(killed) })
				return gitgate.ErrKilled
			})
			stop := e.run()
			e.approve(id)
			<-killed
			stop()
			if c.meanwhile != nil {
				c.meanwhile(e)
			}
			e.restart()
			defer e.run()()
			got := e.wait(id, contract.ChangeFailed)
			if !strings.Contains(got.PushError, "unknown") || e.forge.pushCount() != c.pushes {
				t.Fatalf("change %+v, %d pushes", got, e.forge.pushCount())
			}
			time.Sleep(200 * time.Millisecond)
			if n := e.forge.pushCount(); n != c.pushes {
				t.Fatalf("%d pushes after a while", n)
			}
		})
	}
}

// A push that did not get to the forge is tried again; one that may have is not.
func TestApprove_FailedPushesAreTriedAgainOnlyWhenCertain(t *testing.T) {
	for _, c := range []struct {
		name  string
		fail  func(f *forge)
		clear func(f *forge)
		want  contract.ChangeState
	}{
		{name: "no answer to the first request", fail: func(f *forge) { f.failDiscovery = true }, clear: func(f *forge) { f.failDiscovery = false }, want: contract.ChangePushed},
		{name: "the commits were sent", fail: func(f *forge) { f.failPost = true }, clear: func(f *forge) { f.failPost = false }, want: contract.ChangeFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, nil)
			_, id, _ := heldOne(e)
			e.forge.set(func() { c.fail(e.forge) })
			defer e.run()()
			e.approve(id)
			deadline := time.Now().Add(2 * time.Minute)
			for e.change(id).PushError == "" {
				if time.Now().After(deadline) {
					t.Fatal("no error is shown")
				}
				time.Sleep(20 * time.Millisecond)
			}
			e.forge.set(func() { c.clear(e.forge) })
			e.clock.Advance(time.Hour)
			got := e.wait(id, c.want)
			if c.want == contract.ChangeFailed && !strings.Contains(got.PushError, "unknown") {
				t.Fatalf("change %+v", got)
			}
		})
	}
}

func TestReject_SendsTheCommentsToTheSession(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w, first, _ := heldOne(e)
	ctx := person(t.Context())
	comment := func(id, path string, line int, body string) contract.ReviewComment {
		c, err := e.gate.ChangeCommentAdd(ctx, contract.ChangeCommentAddIn{ID: id, Path: path, Side: contract.SideNew, Line: line, Body: body, HeadSHA: e.change(id).HeadSHA})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	comment(first, "one", 1, "why one?")
	sha := w.commit("two", map[string]string{"two": "2\n"})
	id := w.held("HEAD:" + branch)[0]
	comment(id, "two", 1, "use three")
	gone := comment(id, "two", 1, "never mind")
	if _, err := e.gate.ChangeCommentDelete(ctx, contract.ChangeCommentDeleteIn{ID: id, CommentID: gone.ID}); err != nil {
		t.Fatal(err)
	}
	e.sessions.mu.Lock()
	e.sessions.err = os.ErrDeadlineExceeded // busy for now
	e.sessions.mu.Unlock()
	defer e.run()()
	if err := e.decide(id, contract.DecisionReject, "", "Not like this."); err != nil {
		t.Fatal(err)
	}
	e.wait(id, contract.ChangeRejected)
	time.Sleep(200 * time.Millisecond)
	e.sessions.mu.Lock()
	e.sessions.err = nil
	e.sessions.mu.Unlock()
	e.clock.Advance(time.Minute)
	m := e.waitSent(1)[0]
	for _, want := range []string{"rejected", "Not like this.", "two:1: use three", "one:1, on your earlier push", "why one?"} {
		if !strings.Contains(m.text, want) {
			t.Errorf("the message lacks %q:\n%s", want, m.text)
		}
	}
	if strings.Contains(m.text, "never mind") || m.session != "s1" || m.key != "change/"+id+"/rejected" {
		t.Errorf("message %+v", m)
	}
	e.untouched(before, sha)
	// Work goes on with a new change that starts its own review.
	w.commit("three", map[string]string{"three": "3\n"})
	if c := e.change(w.held("HEAD:" + branch)[0]); c.Version != 1 || len(c.Comments) != 0 {
		t.Errorf("the change after a reject: version %d, comments %v", c.Version, c.Comments)
	}
}

func TestApprove_TheForgeRefuses(t *testing.T) {
	e := newEnv(t, nil)
	_, id, sha := heldOne(e)
	hook := filepath.Join(e.forge.root, app, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	gittest.WriteExecutable(t, hook, "#!/bin/sh\necho 'branch is protected' >&2\nexit 1\n")
	defer e.run()()
	e.approve(id)
	c := e.wait(id, contract.ChangeFailed)
	if !strings.Contains(c.PushError, "pre-receive hook declined") || !strings.Contains(c.PushError, "branch is protected") {
		t.Fatalf("push_error %q", c.PushError)
	}
	a, err := e.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: c.ApprovalID})
	if err != nil || a.State != contract.ApprovalPending || a.DecidedBy != nil {
		t.Fatalf("the approval is %+v, %v: a person has to look again", a, err)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	e.approve(id)
	if c := e.wait(id, contract.ChangePushed); c.PushError != "" || e.forge.ref(app, branch) != sha {
		t.Fatalf("after the fix %+v", c)
	}
}

func TestApprove_TheForgeIsDownForAWhile(t *testing.T) {
	e := newEnv(t, nil)
	_, id, sha := heldOne(e)
	e.forge.set(func() { e.forge.down = true })
	defer e.run()()
	e.approve(id)
	deadline := time.Now().Add(2 * time.Minute)
	for e.change(id).PushError == "" {
		if time.Now().After(deadline) {
			t.Fatal("no error is shown")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c := e.change(id); c.State != contract.ChangePushing {
		t.Fatalf("change %+v", c)
	}
	e.forge.set(func() { e.forge.down = false })
	e.clock.Advance(time.Hour)
	e.wait(id, contract.ChangePushed)
	if got := e.forge.ref(app, branch); got != sha {
		t.Fatalf("the forge is at %s", got)
	}
}

// What was allowed when the agent pushed may be forbidden when a person approves.
func TestApprove_LooksAtTheRulesAgain(t *testing.T) {
	refuse := v1alpha1.GateRefuse
	for name, change := range map[string]func(e *env){
		"the branch became the default": func(e *env) { e.forge.git(app, "symbolic-ref", "HEAD", branch) },
		"a rule refuses it now": func(e *env) {
			e.repos.edit(func(r *v1alpha1.Repository) {
				r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"refs/heads/kagent/*"}, RequesterAgents: []string{"kagent/implementor"}, Action: &refuse}}
			})
		},
		"the agent may not use it any more": func(e *env) {
			e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.Agents = []string{"other/implementor"} })
		},
		"the write credential went": func(e *env) {
			e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.WriteCredentialRef = nil })
		},
		"the object points elsewhere": func(e *env) {
			e.forge.create("example-owner/other")
			e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.URL = e.forge.url("example-owner/other") })
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			_, id, sha := heldOne(e)
			if name == "the branch became the default" { // a symbolic ref needs its branch to be advertised
				e.upstream.ok("push", "-q", "origin", "main:"+branch)
				_, id, sha = func() (*work, string, string) {
					w := e.clone("implementor", "s1")
					w.ok("checkout", "-q", "kagent/one")
					s := w.commit("again", map[string]string{"again": "1\n"})
					return w, w.held("HEAD:" + branch)[0], s
				}()
			}
			change(e)
			before := e.forge.refs(app)
			defer e.run()()
			e.approve(id)
			if c := e.wait(id, contract.ChangeFailed); c.PushError == "" {
				t.Errorf("no reason: %+v", c)
			}
			e.untouched(before, sha)
		})
	}
}

func TestExpire_AChangeThatNobodyDecides(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	_, id, sha := heldOne(e)
	e.clock.Advance(31 * 24 * time.Hour)
	if err := e.gate.Clean(); err != nil {
		t.Fatal(err)
	}
	c := e.change(id)
	a, err := e.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: c.ApprovalID})
	if err != nil || c.State != contract.ChangeStale || a.State != contract.ApprovalExpired {
		t.Fatalf("change %s, approval %s, %v", c.State, a.State, err)
	}
	if err := e.decide(id, contract.DecisionApprove, sha, ""); code(err) != ops.CodeConflict {
		t.Fatalf("approving an expired change: %v", err)
	}
	e.untouched(before, sha)
}

// The tokens are nowhere: not in an argument, a file, a log, the database, an
// error or what git tells the agent.
func TestTokens_AreNowhere(t *testing.T) {
	e := newEnv(t, nil)
	w, id, _ := heldOne(e)
	out, _ := w.git("push", "origin", "HEAD:"+branch)
	e.forge.git(app, "config", "http.receivepack", "false") // the forge answers 403 to the push
	defer e.run()()
	e.approve(id)
	deadline := time.Now().Add(2 * time.Minute)
	for e.change(id).PushError == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if e.change(id).PushError == "" {
		t.Fatal("the push did not fail")
	}
	e.forge.git(app, "config", "http.receivepack", "true")
	e.clock.Advance(time.Hour)
	e.wait(id, contract.ChangePushed)

	argv, err := os.ReadFile(e.argv)
	if err != nil || !strings.Contains(string(argv), "push --porcelain") {
		t.Fatalf("the arguments were not recorded: %v", err)
	}
	var dump string
	if err := e.pool.QueryRow(t.Context(), `SELECT (SELECT string_agg(c::text, '') FROM changes c) || (SELECT string_agg(v::text, '') FROM events v)
		|| (SELECT string_agg(a::text, '') FROM approvals a)`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{"arguments": string(argv), "log": e.logs.String(), "database": dump, "answer to the agent": out}
	_ = filepath.WalkDir(e.opts.Dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			seen["file "+p] = string(b)
		}
		return nil
	})
	for where, text := range seen {
		for _, token := range []string{e.forge.read, e.forge.write, "canary", "Y2FuYXJ5", "Authorization: Basic"} {
			if strings.Contains(text, token) {
				t.Errorf("%s holds %q", where, token)
			}
		}
	}
}

// A comment that is being stored while the change is rejected still reaches the agent.
func TestReject_WaitsForACommentThatIsBeingStored(t *testing.T) {
	e := newEnv(t, nil)
	_, id, sha := heldOne(e)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	// What ChangeCommentAdd does, stopped before its commit.
	for _, sql := range []string{"SELECT id FROM changes WHERE id = " + id + " FOR UPDATE", `INSERT INTO change_comments (change_id, path, side, line, body, head_sha, author, created_at)
		VALUES (` + id + `, 'one', 'new', 1, 'just in time', '` + sha + `', '{"subject": "u2"}', now())`} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- e.decide(id, contract.DecisionReject, "", "no") }()
	deadline := time.Now().Add(time.Minute)
	for e.count("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the decision does not wait for the comment")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	defer e.run()()
	if m := e.waitSent(1)[0]; !strings.Contains(m.text, "one:1: just in time") {
		t.Errorf("the message lacks the comment:\n%s", m.text)
	}
}

// A change is too old when it is, not when the clean-up finds it.
func TestExpire_BeforeTheCleanUp(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	_, id, sha := heldOne(e)
	e.clock.Advance(30*24*time.Hour + time.Minute)
	for _, d := range []contract.Decision{contract.DecisionApprove, contract.DecisionReject} {
		if err := e.decide(id, d, sha, ""); code(err) != ops.CodeConflict || !strings.Contains(err.Error(), "expired") {
			t.Errorf("%s of an old change: %v", d, err)
		}
	}
	e.untouched(before, sha)
}

// A push that takes long is in flight and not an error, however often the loop looks.
func TestRun_LeavesAPushThatIsInFlightAlone(t *testing.T) {
	e := newEnv(t, nil)
	w, slow, _ := heldOne(e)
	fast := w.held("HEAD:refs/heads/kagent/fast")[0]
	started, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	e.gate.SetCrash(func(point string) error {
		if point == "before push" && first.CompareAndSwap(false, true) {
			close(started)
			<-release
		}
		return nil
	})
	defer e.run()()
	end := sync.OnceFunc(func() { close(release) })
	defer end()
	e.approve(slow)
	<-started
	e.approve(fast)
	e.wait(fast, contract.ChangePushed) // so the loop went around, and goes on
	for range 20 {
		e.gate.Decided(contract.Approval{})
		time.Sleep(10 * time.Millisecond)
	}
	end()
	e.wait(slow, contract.ChangePushed)
	if strings.Contains(e.logs.String(), "level=ERROR") {
		t.Error("an error is logged for a push that is in flight")
	}
}
