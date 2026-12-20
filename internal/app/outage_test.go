package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/reach"
)

// Every state a run can be in without being final, what ends it, and what an outage of kagent does
// to it: it never ends one. Every limit counts only the time in which kagent was reachable.
//
//	queued, held          start when a slot is free, or a person cancels (queue: TestCancel_HeldAndQueued...);
//	                      an outage: they wait with kagent_unavailable
//	starting / verifying  kagent's answer to the same message id, or VerifyFor of unclear answers
//	                      (queue: TestVerifyExpiry_*); an outage: TestAnOutage.../starting
//	running               the end of the turn, or a session that is gone, crashed or silent, then
//	                      recovery; an outage: TestAnOutage.../running
//	waiting_input,        the answer of a person, or a session that is gone or crashed; an outage:
//	waiting_approval      TestAnOutage.../waiting_*, and the question can still be answered
//	recovering            the revert or cancel works, or SideTries and SideFor are used up (queue:
//	                      TestRecoverFailed_*); an outage: no try, TestAnOutage.../recovering
//	cancel requested      kagent says that the turn is over or the session gone, or an admin releases
//	                      the run (TestAStopThatIsNotConfirmed...); an outage: TestAnOutage.../stopping
//
// An error about one session while kagent answers about others is no outage:
// TestASessionThatFailsAloneStillEnds.

func (r *replica) run(id string) map[string]any {
	_, got := r.call("GET", "/runs/"+id, nil)
	run, _ := got["run"].(map[string]any)
	return run
}

// observed waits until the leader has looked at kagent with the clock as it is now.
func (r *replica) observed(t *testing.T) {
	t.Helper()
	now, err := r.Clock.Now(t.Context(), r.Pool)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "kagent to be seen", func() bool {
		var ok bool
		err := r.Pool.QueryRow(t.Context(), "SELECT ok_at >= $1 AND down_since IS NULL FROM kagent_reach", now).Scan(&ok)
		return err == nil && ok
	})
}

// pass lets reachable time go by.
func (r *replica) pass(t *testing.T, d time.Duration) {
	t.Helper()
	r.observed(t)
	r.Clock.Advance(d)
	r.observed(t)
}

func (r *replica) seenDown(t *testing.T) {
	t.Helper()
	eventually(t, "the outage to be noticed", func() bool {
		since, err := reach.DownSince(t.Context(), r.Pool)
		return err == nil && since != nil
	})
}

// away lets kagent be down for d and checks all the time that the run keeps its state and says why.
func (r *replica) away(t *testing.T, id string, d time.Duration) {
	t.Helper()
	before := r.run(id)
	const steps = 6
	for range steps {
		r.Clock.Advance(d / steps)
		time.Sleep(250 * time.Millisecond) // some rounds of the dispatcher, the watcher and the record
		run := r.run(id)
		if str(run, "state") != str(before, "state") || run["attempt"] != before["attempt"] || run["outcome"] != nil {
			t.Fatalf("the outage changed the run from %v to %v", before, run)
		}
	}
	if run := r.run(id); str(run, "wait_reason", "code") != "kagent_unavailable" {
		t.Fatalf("wait reason = %v", run["wait_reason"])
	}
}

func (r *replica) attention(t *testing.T, kind string) map[string]any {
	t.Helper()
	for _, a := range list(r.must(t, "GET", "/attention", nil), "items") {
		if m := a.(map[string]any); str(m, "kind") == kind {
			return m
		}
	}
	return nil
}

func (r *replica) kagentHealth(t *testing.T) string {
	t.Helper()
	for _, h := range list(r.must(t, "GET", "/dashboard", nil), "health") {
		if m := h.(map[string]any); str(m, "component") == "kagent" {
			return str(m, "status")
		}
	}
	return ""
}

// waitingTurn reads the turn that asks, as a person's answer needs it.
func (r *replica) waitingTurn(t *testing.T, session string) kagent.Turn {
	t.Helper()
	page, err := r.Kagent.ListTurns(t.Context(), session, kagent.ListTurnsOptions{})
	if err != nil || len(page.Turns) != 1 || page.Turns[0].Ask == nil {
		t.Fatalf("turns = %+v, %v", page.Turns, err)
	}
	return page.Turns[0]
}

// until waits for done, or for the end of the test, so that a test that fails does not hang.
func until(ctx context.Context, done <-chan struct{}) {
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func TestAnOutageOfKagentChangesNoRunAndAfterwardsItGoesOn(t *testing.T) {
	type world2 struct {
		*world
		r    *replica
		id   string
		ctx  context.Context
		done chan struct{} // lets the turn that works finish
		down chan struct{} // closed once the turn script has taken kagent down
	}
	finish := func(w *world2) { close(w.done) }
	for _, tc := range []struct {
		name   string
		script func(*world2, fakekagent.Turn)
		// reach brings the run into the state; the outage begins right after it.
		reach func(*testing.T, *world2)
		// during happens while kagent is away, after is what a person or the agent does then.
		during, after func(*testing.T, *world2)
		state, end    string
		attempt       float64
		turns         int
	}{
		{name: "running", state: "running", end: "succeeded", attempt: 1, turns: 1,
			script: func(w *world2, tn fakekagent.Turn) { tn.Say("working"); until(w.ctx, w.done); tn.Finish() },
			after:  func(_ *testing.T, w *world2) { finish(w) }},
		{name: "running, and the turn ends meanwhile", state: "running", end: "succeeded", attempt: 1, turns: 1,
			script: func(w *world2, tn fakekagent.Turn) { until(w.ctx, w.done); tn.Finish() },
			during: func(_ *testing.T, w *world2) { finish(w) }},
		{name: "running, and the session crashes meanwhile", state: "running", end: "succeeded", attempt: 2, turns: 2,
			script: func(_ *world2, tn fakekagent.Turn) {
				if strings.Contains(tn.Text, "interrupted") {
					tn.Finish()
					return
				}
				tn.Hang()
			},
			during: func(t *testing.T, w *world2) { w.fake.CrashActor(str(w.r.run(w.id), "session_id"), "exit status 1") },
			after:  func(t *testing.T, w *world2) { w.r.pass(t, time.Minute); w.r.pass(t, time.Minute) }},
		{name: "waiting_input", state: "waiting_input", end: "succeeded", attempt: 1, turns: 1,
			script: func(_ *world2, tn fakekagent.Turn) {
				if got, err := tn.Ask(fakekagent.Question{Text: "which?", Choices: []string{"a", "b"}}); err == nil && got[0][0] == "b" {
					tn.Finish()
				}
			},
			after: func(t *testing.T, w *world2) {
				session := str(w.r.run(w.id), "session_id")
				if _, err := w.r.Kagent.AnswerQuestion(t.Context(), session, w.r.waitingTurn(t, session), "answer-1", [][]string{{"b"}}); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "waiting_approval", state: "waiting_approval", end: "succeeded", attempt: 1, turns: 1,
			script: func(_ *world2, tn fakekagent.Turn) {
				if got, err := tn.AskApproval("bash"); err == nil && got[0].Approved {
					tn.Finish()
				}
			},
			after: func(t *testing.T, w *world2) {
				session := str(w.r.run(w.id), "session_id")
				turn := w.r.waitingTurn(t, session)
				if _, err := w.r.Kagent.AnswerToolApproval(t.Context(), session, turn, "answer-1",
					[]kagent.ApprovalDecision{{ID: turn.Ask.Approvals[0].ID, Approved: true}}); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "starting", state: "starting", end: "succeeded", attempt: 1, turns: 1,
			script: func(w *world2, tn fakekagent.Turn) {
				w.fake.SetDown(true)
				close(w.down)
				until(w.ctx, w.done)
				tn.Finish()
			},
			after: func(t *testing.T, w *world2) { finish(w); w.r.pass(t, time.Minute) }},
		{name: "recovering", state: "recovering", end: "succeeded", attempt: 2, turns: 2,
			script: func(_ *world2, tn fakekagent.Turn) {
				if strings.Contains(tn.Text, "interrupted") {
					tn.Finish()
					return
				}
				tn.Hang()
			},
			reach: func(t *testing.T, w *world2) {
				w.fake.IgnoreCancels(true)
				w.r.waitRun(t, w.id, "running")
				w.r.pass(t, 21*time.Minute)
			},
			after: func(t *testing.T, w *world2) {
				w.fake.IgnoreCancels(false)
				for range 4 { // the pause of the try, then the backoff of the attempt
					w.r.pass(t, time.Minute)
				}
			}},
		{name: "recovering, and the turn ends meanwhile", state: "recovering", end: "succeeded", attempt: 1, turns: 1,
			script: func(w *world2, tn fakekagent.Turn) { until(w.ctx, w.done); tn.Finish() },
			reach: func(t *testing.T, w *world2) {
				w.fake.IgnoreCancels(true)
				w.r.waitRun(t, w.id, "running")
				w.r.pass(t, 21*time.Minute)
			},
			during: func(_ *testing.T, w *world2) { finish(w) },
			after:  func(t *testing.T, w *world2) { w.r.pass(t, time.Minute) }},
		{name: "stopping", state: "running", end: "cancelled", attempt: 1, turns: 1,
			script: func(_ *world2, tn fakekagent.Turn) { tn.Hang() },
			reach: func(t *testing.T, w *world2) {
				w.fake.IgnoreCancels(true)
				w.r.waitRun(t, w.id, "running")
				w.r.must(t, "POST", "/runs/"+w.id+"/cancel", map[string]any{})
				eventually(t, "the stop to fail", func() bool { return w.r.run(w.id)["wait_reason"] != nil })
			},
			after: func(t *testing.T, w *world2) { w.fake.IgnoreCancels(false); w.r.pass(t, 5*time.Minute) }},
		{name: "cancelled by a person meanwhile", state: "running", end: "cancelled", attempt: 1, turns: 1,
			script: func(_ *world2, tn fakekagent.Turn) { tn.Hang() },
			during: func(t *testing.T, w *world2) { w.r.must(t, "POST", "/runs/"+w.id+"/cancel", map[string]any{}) },
			after:  func(t *testing.T, w *world2) { w.r.pass(t, time.Minute) }},
	} {
		for _, d := range []time.Duration{25 * time.Minute, 72 * time.Hour} {
			t.Run(fmt.Sprintf("%s/%s", tc.name, d), func(t *testing.T) {
				t.Parallel()
				w := &world2{world: newWorld(t, 4), ctx: t.Context(), done: make(chan struct{}), down: make(chan struct{})}
				w.fake.OnTurn(func(tn fakekagent.Turn) { tc.script(w, tn) })
				w.r = w.start(t, nil)
				if tc.state == "starting" {
					w.fake.DropNextResponse("SendMessage")
				}
				w.id = createRun(t, w.r, "work")
				if tc.reach != nil {
					tc.reach(t, w)
				}
				w.r.waitRun(t, w.id, tc.state)
				if tc.state == "starting" {
					until(t.Context(), w.down)
				}
				w.fake.SetDown(true)
				w.r.seenDown(t)
				if got := str(w.r.run(w.id), "state"); got != tc.state {
					t.Fatalf("the run is %s when the outage is noticed, not %s", got, tc.state)
				}
				if tc.during != nil {
					tc.during(t, w)
				}
				w.r.away(t, w.id, d)
				if got := str(w.r.run(w.id), "state"); got != tc.state {
					t.Fatalf("the run is %s at the end of the outage, not %s", got, tc.state)
				}
				if a := w.r.attention(t, "kagent_unavailable"); a == nil || w.r.kagentHealth(t) != "down" {
					t.Fatalf("attention = %v, health = %s", a, w.r.kagentHealth(t))
				}
				if items := list(w.r.must(t, "GET", "/attention?project_id=other", nil), "items"); len(items) != 1 || str(items[0].(map[string]any), "kind") != "kagent_unavailable" {
					t.Fatalf("attention of another project = %v", items)
				}

				w.fake.SetDown(false)
				w.r.observed(t)
				if tc.after != nil {
					tc.after(t, w)
				}
				run := w.r.waitRun(t, w.id, tc.end)
				if run["attempt"].(float64) != tc.attempt || run["wait_reason"] != nil {
					t.Fatalf("run = %v", run)
				}
				sessions := w.fake.Sessions()
				if len(sessions) != 1 || len(w.fake.Turns(sessions[0].ID)) != tc.turns {
					t.Fatalf("%d sessions, %d turns: something ran twice", len(sessions), len(w.fake.Turns(sessions[0].ID)))
				}
				if a := w.r.attention(t, "kagent_unavailable"); a != nil || w.r.kagentHealth(t) != "ok" {
					t.Fatalf("after the outage: attention = %v, health = %s", a, w.r.kagentHealth(t))
				}
			})
		}
	}
}

func TestTheSilenceOfASessionIsFoundAfterTheSameReachableTimeDespiteAnOutage(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "interrupted") {
			tn.Finish()
			return
		}
		tn.Say("and then nothing more")
		tn.Hang()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "wait forever")
	session := str(r.waitRun(t, id, "running"), "session_id")
	eventually(t, "the activity", func() bool {
		_, s := r.call("GET", "/sessions/"+session, nil)
		return s["now"] != nil || s["current_activity"] != nil || s["activity"] != nil || str(s, "state") == "working"
	})
	r.pass(t, 10*time.Minute)
	w.fake.SetDown(true)
	r.seenDown(t)
	r.away(t, id, 72*time.Hour)
	w.fake.SetDown(false)
	r.pass(t, 9*time.Minute)
	time.Sleep(500 * time.Millisecond)
	if run := r.run(id); str(run, "state") != "running" || run["attempt"].(float64) != 1 {
		t.Fatalf("after 19 reachable minutes of silence: %v", run)
	}
	r.pass(t, 90*time.Second) // 20.5 minutes: the new stream after the outage is no sign of life
	eventually(t, "the silence to be found", func() bool { return r.run(id)["attempt"].(float64) == 2 || str(r.run(id), "state") != "running" })
	r.pass(t, 2*time.Minute)
	if run := r.waitRun(t, id, "succeeded"); run["attempt"].(float64) != 2 {
		t.Fatalf("run = %v", run)
	}
}

func TestARestartInTheMiddleOfAnOutageChangesNoRun(t *testing.T) {
	w := newWorld(t, 4)
	done := make(chan struct{})
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "ask") {
			_, _ = tn.Ask(fakekagent.Question{Text: "which?", Choices: []string{"a"}})
			tn.Finish()
			return
		}
		until(t.Context(), done)
		tn.Finish()
	})
	first := w.start(t, nil)
	works, asks := createRun(t, first, "work"), createRun(t, first, "ask")
	first.waitRun(t, works, "running")
	first.waitRun(t, asks, "waiting_input")
	w.fake.SetDown(true)
	first.seenDown(t)
	first.away(t, works, 2*time.Hour)
	first.srv.Close()
	first.Close()

	second := w.start(t, nil)
	second.Clock.Advance(2 * time.Hour) // the clock of a test belongs to a replica
	eventually(t, "the second replica to lead", func() bool { return second.Leader.IsLeader() })
	second.away(t, works, 24*time.Hour)
	second.away(t, asks, time.Hour)
	w.fake.SetDown(false)
	second.observed(t)
	close(done)
	second.waitRun(t, works, "succeeded")
	session := str(second.waitRun(t, asks, "waiting_input"), "session_id")
	if _, err := second.Kagent.AnswerQuestion(t.Context(), session, second.waitingTurn(t, session), "answer-1", [][]string{{"a"}}); err != nil {
		t.Fatal(err)
	}
	if run := second.waitRun(t, asks, "succeeded"); run["attempt"].(float64) != 1 || len(w.fake.Sessions()) != 2 {
		t.Fatalf("run = %v, %d sessions", run, len(w.fake.Sessions()))
	}
}

// kagent can be half away: its streams stay open and its version answers, but no question about any
// session does. That is an outage too.
func TestAKagentThatAnswersAboutNoSessionIsAnOutageEvenWhenItsStreamsLive(t *testing.T) {
	for _, state := range []string{"running", "waiting_input"} {
		t.Run(state, func(t *testing.T) {
			w := newWorld(t, 4)
			w.fake.OnTurn(func(tn fakekagent.Turn) {
				if state == "running" {
					tn.Hang()
					return
				}
				_, _ = tn.Ask(fakekagent.Question{Text: "which?", Choices: []string{"a", "b"}})
			})
			r := w.start(t, nil)
			id := createRun(t, r, "stay")
			r.waitRun(t, id, state)
			for _, m := range []string{"GetSession", "GetTask", "ListTasks", "ListSubstrateActors"} {
				for range 2000 {
					w.fake.DropNextResponse(m)
				}
			}
			r.seenDown(t)
			r.away(t, id, 40*time.Minute)
		})
	}
}

func TestASessionThatFailsAloneStillEnds(t *testing.T) {
	for _, state := range []string{"running", "waiting_input"} {
		t.Run(state, func(t *testing.T) {
			w := newWorld(t, 4)
			w.fake.OnTurn(func(tn fakekagent.Turn) {
				if state == "running" || strings.Contains(tn.Text, "healthy") {
					tn.Hang()
					return
				}
				_, _ = tn.Ask(fakekagent.Question{Text: "which?", Choices: []string{"a", "b"}})
			})
			r := w.start(t, nil)
			id := createRun(t, r, "broken")
			session := str(r.waitRun(t, id, state), "session_id")
			w.fake.FailSession(session)
			r.pass(t, 10*time.Minute)
			time.Sleep(500 * time.Millisecond)
			if run := r.run(id); str(run, "state") != state || run["wait_reason"] != nil {
				t.Fatalf("after ten minutes: %v", run)
			}
			eventually(t, "the run to wait for a confirmed stop because its recovery could not be done", func() bool {
				r.Clock.Advance(5 * time.Minute)
				time.Sleep(100 * time.Millisecond)
				run := r.run(id)
				return str(run, "state") == "recovering" && str(run, "wait_reason", "code") == "stop_not_confirmed" && run["outcome"] == nil
			})
			if since, err := reach.DownSince(t.Context(), r.Pool); since != nil || err != nil {
				t.Fatalf("one broken session counts as an outage since %v (%v)", since, err)
			}
		})
	}
}

func TestAStopThatIsNotConfirmedKeepsTheSlotAndNeedsAPersonUntilAnAdminReleasesTheRun(t *testing.T) {
	w := newWorld(t, 1)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		if strings.Contains(tn.Text, "next") {
			tn.Finish()
			return
		}
		tn.Hang()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "does not stop")
	session := str(r.waitRun(t, id, "running"), "session_id")
	w.fake.IgnoreCancels(true)
	if code, _ := r.call("POST", "/runs/"+id+"/release", map[string]any{}); code != 409 {
		t.Fatalf("release of a healthy run = %d", code)
	}
	r.must(t, "POST", "/runs/"+id+"/cancel", map[string]any{})
	eventually(t, "the first stop to fail", func() bool { return r.run(id)["wait_reason"] != nil })
	for range 3 {
		r.pass(t, 61*time.Minute)
	}
	eventually(t, "the run to ask for a person", func() bool { return str(r.run(id), "wait_reason", "code") == "stop_not_confirmed" })
	if run := r.run(id); str(run, "state") != "running" || run["attempt"].(float64) != 1 {
		t.Fatalf("run = %v", run)
	}
	a := r.attention(t, "stop_not_confirmed")
	if str(a, "run_id") != id || str(a, "session_id") != session || str(a, "since") == "" {
		t.Fatalf("attention = %v", a)
	}
	if got := r.tool(t, "run_release", map[string]any{"id": id}); str(got, "state") != "cancelled" || str(got, "outcome", "code") != "released" {
		t.Fatalf("released = %v", got)
	}
	if a := r.attention(t, "stop_not_confirmed"); a != nil {
		t.Fatalf("attention after the release = %v", a)
	}
	rec := list(r.must(t, "GET", "/audit?operation=run_release", nil), "items")
	if len(rec) != 2 || str(rec[0].(map[string]any), "outcome") != "ok" {
		t.Fatalf("audit = %v", rec)
	}
}
