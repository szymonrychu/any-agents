package queue_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

func TestEnqueue_ManualRunWithoutGroupIsQueuedAtOnce(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	res := e.enqueue(t, queue.EnqueueInput{Title: "do it", Prompt: "p", Priority: 3})
	r := res.Run
	if !res.Created || r.State != queue.StateQueued || r.EventCount != 1 || r.Priority != 3 || r.CreatedBy != "tester" {
		t.Fatalf("run = %+v", r)
	}
	if r.MaxAttempts != 3 {
		t.Errorf("max attempts = %d, want the default 3", r.MaxAttempts)
	}
	evs := e.events(t)
	if len(evs) != 1 || evs[0].Type != "run.created" || evs[0].Subject.Kind != "run" {
		t.Fatalf("events = %+v", evs)
	}
}

func TestEnqueue_SameIdempotencyKeyReturnsTheSameRun(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	a := e.enqueue(t, queue.EnqueueInput{IdempotencyKey: "k1", Prompt: "p"})
	b := e.enqueue(t, queue.EnqueueInput{IdempotencyKey: "k1", Prompt: "p"})
	if !b.Duplicate || b.Run.ID != a.Run.ID {
		t.Fatalf("second = %+v, first run %d", b, a.Run.ID)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&n); err != nil || n != 1 {
		t.Fatalf("runs = %d (%v)", n, err)
	}
	if got := len(e.events(t)); got != 1 {
		t.Errorf("events = %d, a duplicate must not write one", got)
	}
}

func TestEnqueue_ReviewAndFourCommentsInOneWindowAreOneRunWithFiveEvents(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	group := "github/example-org/example-repo/12"
	first := e.enqueue(t, queue.EnqueueInput{Source: "webhook", GroupKey: group, Prompt: "review 1",
		Event: &queue.EventRef{Kind: "pull_request_review", Ref: "r1"}})
	if first.Run.State != queue.StateHeld || first.Run.WaitReason == nil || first.Run.WaitReason.Code != queue.WaitHeldGrouping {
		t.Fatalf("first run = %+v", first.Run)
	}
	for i := range 4 {
		e.clock.Advance(10 * time.Second)
		res := e.enqueue(t, queue.EnqueueInput{Source: "webhook", GroupKey: group, Prompt: "comment",
			Event: &queue.EventRef{Kind: "pull_request_review_comment", Ref: string(rune('a' + i))}})
		if !res.Joined || res.Run.ID != first.Run.ID {
			t.Fatalf("comment %d: %+v", i, res)
		}
	}
	got := e.get(t, first.Run.ID)
	if got.EventCount != 5 {
		t.Fatalf("event count = %d, want 5", got.EventCount)
	}
	events, err := e.svc.RunEvents(t.Context(), first.Run.ID)
	if err != nil || len(events) != 5 || events[0].Kind != "pull_request_review" || events[4].Ref != "d" {
		t.Fatalf("run events = %+v (%v)", events, err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&n); err != nil || n != 1 {
		t.Fatalf("runs = %d (%v), want 1", n, err)
	}
}

func TestEnqueue_AnotherAgentOrGroupGetsItsOwnRun(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	a := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Agent: "kagent/implementor"})
	b := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Agent: "kagent/reviewer"})
	c := e.enqueue(t, queue.EnqueueInput{GroupKey: "h", Agent: "kagent/implementor"})
	if a.Run.ID == b.Run.ID || a.Run.ID == c.Run.ID || b.Run.ID == c.Run.ID {
		t.Fatalf("runs %d %d %d should differ", a.Run.ID, b.Run.ID, c.Run.ID)
	}
}

func TestHold_QuietPeriodSlidesButNeverPastTheMaximum(t *testing.T) {
	e := newEnv(t, queue.Policy{Hold: queue.HoldPolicy{Quiet: 60 * time.Second, Max: 5 * time.Minute}})
	first := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"})
	start := first.Run.CreatedAt
	if d := first.Run.HoldUntil.Sub(start); d != 60*time.Second {
		t.Fatalf("first hold = %s, want 60s", d)
	}
	// An event every 50 s keeps sliding the window until the maximum of 5 min from the first.
	for range 5 {
		e.clock.Advance(50 * time.Second)
		e.enqueue(t, queue.EnqueueInput{GroupKey: "g"})
	}
	got := e.get(t, first.Run.ID)
	if want := start.Add(5 * time.Minute); !got.HoldUntil.Equal(want) {
		t.Fatalf("hold until %s, want the maximum %s", got.HoldUntil, want)
	}
	if got.WaitReason == nil || got.WaitReason.Until == nil || !got.WaitReason.Until.Equal(*got.HoldUntil) {
		t.Fatalf("wait reason = %+v, want until the hold end", got.WaitReason)
	}
}

func TestReleaseHeld_QuietPeriodEndsTheHold(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	first := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"})
	e.clock.Advance(59 * time.Second)
	if n, err := e.svc.ReleaseHeld(t.Context()); err != nil || n != 0 {
		t.Fatalf("released %d (%v) before the quiet period ended", n, err)
	}
	e.clock.Advance(2 * time.Second)
	if n, err := e.svc.ReleaseHeld(t.Context()); err != nil || n != 1 {
		t.Fatalf("released %d (%v), want 1", n, err)
	}
	if got := e.get(t, first.Run.ID); got.State != queue.StateQueued || got.WaitReason != nil {
		t.Fatalf("run = %+v", got)
	}
	// A late event after the release is a new run, not a join.
	res := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"})
	if res.Joined && res.Run.ID == first.Run.ID && res.Run.State == queue.StateHeld {
		t.Fatal("event joined a run that was released")
	}
}

func TestEnqueue_WhileGroupIsActiveMakesOneFollowUpThatContinuesTheSession(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	active := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"}).Run
	e.force(t, active.ID, queue.StateRunning, "sess-1")

	f1 := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Prompt: "one"})
	f2 := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Prompt: "two"})
	if !f1.Created || f1.Run.ID == active.ID {
		t.Fatalf("follow-up = %+v", f1)
	}
	if !f2.Joined || f2.Run.ID != f1.Run.ID || f2.Run.EventCount != 2 {
		t.Fatalf("second event = %+v, want it to join the follow-up", f2)
	}
	r := e.get(t, f1.Run.ID)
	if r.ContinueSessionID != "sess-1" || r.ParentRunID == nil || *r.ParentRunID != active.ID {
		t.Fatalf("follow-up = %+v, want continue_session_id sess-1 and parent %d", r, active.ID)
	}
	if r.Prompt != "one\n\ntwo" {
		t.Errorf("prompt = %q", r.Prompt)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&n); err != nil || n != 2 {
		t.Fatalf("runs = %d (%v), want the active one and one follow-up", n, err)
	}
}

func TestGetAndList(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	if _, err := e.svc.Get(t.Context(), 99); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	var ids []int64
	for _, a := range []string{"kagent/a", "kagent/b", "kagent/a", "kagent/b", "kagent/a"} {
		ids = append(ids, e.enqueue(t, queue.EnqueueInput{Agent: a, Source: "webhook"}).Run.ID)
	}
	e.force(t, ids[0], queue.StateSucceeded, "")

	page, err := e.svc.List(t.Context(), queue.ListFilter{Limit: 2})
	if err != nil || len(page.Runs) != 2 || page.Runs[0].ID != ids[4] || page.Next == "" {
		t.Fatalf("page 1 = %+v (%v)", page, err)
	}
	page2, err := e.svc.List(t.Context(), queue.ListFilter{Limit: 2, Cursor: page.Next})
	if err != nil || len(page2.Runs) != 2 || page2.Runs[0].ID != ids[2] {
		t.Fatalf("page 2 = %+v (%v)", page2, err)
	}
	page3, err := e.svc.List(t.Context(), queue.ListFilter{Limit: 2, Cursor: page2.Next})
	if err != nil || len(page3.Runs) != 1 || page3.Next != "" {
		t.Fatalf("page 3 = %+v (%v)", page3, err)
	}
	byAgent, err := e.svc.List(t.Context(), queue.ListFilter{Agent: "kagent/b"})
	if err != nil || len(byAgent.Runs) != 2 {
		t.Fatalf("by agent = %+v (%v)", byAgent, err)
	}
	byState, err := e.svc.List(t.Context(), queue.ListFilter{States: []queue.State{queue.StateSucceeded}})
	if err != nil || len(byState.Runs) != 1 || byState.Runs[0].ID != ids[0] {
		t.Fatalf("by state = %+v (%v)", byState, err)
	}
	msg := e.enqueue(t, queue.EnqueueInput{ContinueSessionID: "sess-9"}).Run
	byContinue, err := e.svc.List(t.Context(), queue.ListFilter{ContinueSessionID: "sess-9"})
	if err != nil || len(byContinue.Runs) != 1 || byContinue.Runs[0].ID != msg.ID {
		t.Fatalf("by continue session = %+v (%v)", byContinue, err)
	}
	if _, err := e.svc.List(t.Context(), queue.ListFilter{Cursor: "not a cursor"}); !errors.Is(err, queue.ErrInvalid) {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestCancel(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	held := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"}).Run
	got, err := e.svc.Cancel(t.Context(), actor, held.ID)
	if err != nil || got.State != queue.StateCancelled || got.FinishedAt == nil || got.Outcome == nil || got.Outcome.Code != "cancelled" {
		t.Fatalf("cancel held: %+v (%v)", got, err)
	}
	if _, err := e.svc.Cancel(t.Context(), actor, held.ID); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("cancel twice: %v", err)
	}
	starting := e.enqueue(t, queue.EnqueueInput{}).Run
	e.force(t, starting.ID, queue.StateStarting, "")
	// A starting run is not ended by Cancel: the request is stored for the dispatcher to settle.
	if got, err := e.svc.Cancel(t.Context(), actor, starting.ID); err != nil || got.State != queue.StateStarting || got.CancelRequestedAt == nil {
		t.Fatalf("cancel starting: %+v (%v)", got, err)
	}
	running := e.enqueue(t, queue.EnqueueInput{}).Run
	e.force(t, running.ID, queue.StateRunning, "s")
	// A run with a session is not ended here either: the dispatcher stops the session first.
	if got, err := e.svc.Cancel(t.Context(), actor, running.ID); err != nil || got.State != queue.StateRunning || got.CancelRequestedAt == nil {
		t.Fatalf("cancel running: %+v (%v)", got, err)
	}
	if _, err := e.svc.Cancel(t.Context(), actor, 999); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("cancel missing: %v", err)
	}
}

func TestRetry_MakesANewRunThatContinuesTheFailedSession(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	orig := e.enqueue(t, queue.EnqueueInput{Title: "t", Prompt: "p", Priority: 2, GroupKey: "g"}).Run
	if _, err := e.svc.Retry(t.Context(), actor, orig.ID); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("retry of a held run: %v", err)
	}
	e.force(t, orig.ID, queue.StateFailed, "sess-9")
	r, err := e.svc.Retry(t.Context(), actor, orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.ID == orig.ID || r.State != queue.StateQueued || r.ContinueSessionID != "sess-9" || r.ParentRunID == nil ||
		*r.ParentRunID != orig.ID || r.Prompt != "p" || r.Priority != 2 || r.GroupKey != "g" || r.Attempt != 0 {
		t.Fatalf("retry = %+v", r)
	}
}

func TestSetPriority_OnlyWhileWaiting(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	r := e.enqueue(t, queue.EnqueueInput{}).Run
	got, err := e.svc.SetPriority(t.Context(), actor, r.ID, 9)
	if err != nil || got.Priority != 9 {
		t.Fatalf("set priority: %+v (%v)", got, err)
	}
	e.force(t, r.ID, queue.StateRunning, "s")
	if _, err := e.svc.SetPriority(t.Context(), actor, r.ID, 1); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("set priority of a running run: %v", err)
	}
}

func TestPauseAndResume(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	if err := e.svc.Pause(t.Context(), actor, "kagent/a", "maintenance"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Pause(t.Context(), actor, "kagent/a", "again"); err != nil {
		t.Fatalf("pausing twice must be fine: %v", err)
	}
	if err := e.svc.Pause(t.Context(), actor, "", "all"); err != nil {
		t.Fatal(err)
	}
	pauses, err := e.svc.Pauses(t.Context())
	if err != nil || len(pauses) != 2 {
		t.Fatalf("pauses = %+v (%v)", pauses, err)
	}
	if err := e.svc.Resume(t.Context(), actor, "kagent/a"); err != nil {
		t.Fatal(err)
	}
	if pauses, _ = e.svc.Pauses(t.Context()); len(pauses) != 1 || pauses[0].Agent != "" {
		t.Fatalf("pauses after resume = %+v", pauses)
	}
	if err := e.svc.Resume(t.Context(), actor, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Resume(t.Context(), actor, ""); err != nil {
		t.Fatalf("resuming what is not paused must be fine: %v", err)
	}
}

func TestQuotas_ListAndReset(t *testing.T) {
	e := newEnv(t, queue.Policy{Quotas: map[string]queue.Quota{"kagent/implementor": {Max: 2, Window: 24 * time.Hour}}})
	for _, g := range []string{"g1", "g1", "g2"} {
		r := e.enqueue(t, queue.EnqueueInput{}).Run // not grouped: each call makes its own run
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO quotas (run_id, agent, group_key, started_at) VALUES ($1, 'kagent/implementor', $2, now())`, r.ID, g); err != nil {
			t.Fatal(err)
		}
	}
	list, err := e.svc.Quotas(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatalf("quotas = %+v (%v)", list, err)
	}
	byGroup := map[string]queue.QuotaUsage{}
	for _, q := range list {
		byGroup[q.GroupKey] = q
	}
	if q := byGroup["g1"]; q.Used != 2 || q.Limit != 2 || !q.Exhausted || q.ResetsAt == nil {
		t.Errorf("g1 = %+v", q)
	}
	if q := byGroup["g2"]; q.Used != 1 || q.Exhausted {
		t.Errorf("g2 = %+v", q)
	}
	n, err := e.svc.ResetQuota(t.Context(), actor, "kagent/implementor", "g1")
	if err != nil || n != 2 {
		t.Fatalf("reset = %d (%v)", n, err)
	}
	if list, _ = e.svc.Quotas(t.Context()); len(list) != 1 || list[0].GroupKey != "g2" {
		t.Fatalf("quotas after reset = %+v", list)
	}
}

func TestSnapshot_CountsAndWaitingRunsInOrderWithReasons(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	low := e.enqueue(t, queue.EnqueueInput{Title: "low", Priority: 0}).Run
	high := e.enqueue(t, queue.EnqueueInput{Title: "high", Priority: 5}).Run
	held := e.enqueue(t, queue.EnqueueInput{Title: "held", GroupKey: "g"}).Run
	run := e.enqueue(t, queue.EnqueueInput{Title: "run"}).Run
	e.force(t, run.ID, queue.StateRunning, "s")
	if _, err := e.pool.Exec(t.Context(), `UPDATE runs SET wait_reason = '{"code":"quota","message":"no","since":"2026-12-16T10:00:00Z"}' WHERE id = $1`, low.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Pause(t.Context(), actor, "kagent/x", ""); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(30 * time.Second)
	snap, err := e.svc.Snapshot(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Counts[queue.StateQueued] != 2 || snap.Counts[queue.StateHeld] != 1 || snap.Counts[queue.StateRunning] != 1 {
		t.Fatalf("counts = %v", snap.Counts)
	}
	if len(snap.Waiting) != 3 || snap.Waiting[0].RunID != high.ID || snap.Waiting[1].RunID != low.ID || snap.Waiting[2].RunID != held.ID {
		t.Fatalf("waiting = %+v", snap.Waiting)
	}
	if snap.Waiting[1].Reason == nil || snap.Waiting[1].Reason.Code != queue.WaitQuota || snap.Waiting[0].Position != 1 || snap.Waiting[2].Position != 3 {
		t.Fatalf("waiting detail = %+v", snap.Waiting)
	}
	if snap.Waiting[2].Reason == nil || snap.Waiting[2].Reason.Code != queue.WaitHeldGrouping {
		t.Fatalf("held reason = %+v", snap.Waiting[2].Reason)
	}
	if snap.OldestWaitSeconds < 30 || len(snap.Paused) != 1 || snap.Paused[0] != "kagent/x" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if _, err := json.Marshal(snap); err != nil {
		t.Fatal(err)
	}
}

func TestTransition_LegalMovesOnly(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	r := e.enqueue(t, queue.EnqueueInput{}).Run
	if _, err := e.svc.Transition(t.Context(), actor, r.ID, r.Attempt, queue.StateSucceeded, nil); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("queued to succeeded: %v", err)
	}
	e.force(t, r.ID, queue.StateRunning, "s")
	got, err := e.svc.Transition(t.Context(), actor, r.ID, r.Attempt, queue.StateWaitingInput, nil)
	if err != nil || got.State != queue.StateWaitingInput {
		t.Fatalf("running to waiting_input: %+v (%v)", got, err)
	}
	if _, err := e.svc.Transition(t.Context(), actor, r.ID, r.Attempt, queue.StateFailed, nil); !errors.Is(err, queue.ErrInvalid) {
		t.Fatalf("failed without an outcome: %v", err)
	}
	got, err = e.svc.Transition(t.Context(), actor, r.ID, r.Attempt, queue.StateFailed, &queue.Outcome{Code: "x", Message: "m"})
	if err != nil || got.State != queue.StateFailed || got.FinishedAt == nil || got.Outcome.Message != "m" {
		t.Fatalf("to failed: %+v (%v)", got, err)
	}
	if _, err := e.svc.Transition(t.Context(), actor, r.ID, r.Attempt, queue.StateRunning, nil); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("failed to running: %v", err)
	}
}
