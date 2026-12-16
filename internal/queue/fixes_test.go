package queue_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

// Finding 1: a redelivery of an event that joined a run must not join twice.
func TestEnqueue_RedeliveryOfAJoinedEventAnswersDuplicate(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	d := e.dispatcher(&fakeCapacity{}, newStarter())
	redeliver := func(t *testing.T, group, key string, wantRun int64, wantEvents int) {
		t.Helper()
		in := queue.EnqueueInput{GroupKey: group, IdempotencyKey: key, Event: &queue.EventRef{Kind: "comment", Ref: key}}
		first := e.enqueue(t, in)
		if !first.Joined || first.Run.ID != wantRun {
			t.Fatalf("first delivery of %s = %+v", key, first)
		}
		again := e.enqueue(t, in)
		if !again.Duplicate || again.Run.ID != wantRun {
			t.Fatalf("redelivery of %s = %+v", key, again)
		}
		if got := e.get(t, wantRun).EventCount; got != wantEvents {
			t.Fatalf("event count = %d, want %d", got, wantEvents)
		}
	}
	held := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", IdempotencyKey: "d0"}).Run
	redeliver(t, "g", "d1", held.ID, 2) // held
	e.clock.Advance(2 * time.Minute)
	if n, _ := e.svc.ReleaseHeld(t.Context()); n != 1 {
		t.Fatal("not released")
	}
	redeliver(t, "g", "d2", held.ID, 3) // queued

	e.step(t, d) // started: later events make a follow-up
	e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Hold: noHold, IdempotencyKey: "f0"})
	fu := e.get(t, held.ID+1)
	redeliver(t, "g", "f1", fu.ID, 2) // follow-up of a running run
}

func TestEnqueue_ConcurrentDoubleDeliveryJoinsOnce(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	run := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"}).Run
	var wg sync.WaitGroup
	var mu sync.Mutex
	dups := 0
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := e.svc.Enqueue(context.Background(), actor, queue.EnqueueInput{Agent: impl, Source: "webhook", GroupKey: "g", IdempotencyKey: "same"})
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if res.Duplicate {
				dups++
			}
			if res.Run.ID != run.ID {
				t.Errorf("run %d, want %d", res.Run.ID, run.ID)
			}
		}()
	}
	wg.Wait()
	if dups != 9 || e.get(t, run.ID).EventCount != 2 {
		t.Fatalf("duplicates %d, events %d; want 9 and 2", dups, e.get(t, run.ID).EventCount)
	}
}

// Finding 2: cancel of a starting run.
func cancelled(t *testing.T, e *env, id int64) queue.Run {
	t.Helper()
	r := e.get(t, id)
	if r.State != queue.StateCancelled || r.Outcome == nil || r.Outcome.Code != "cancelled" || r.FinishedAt == nil {
		t.Fatalf("run = %+v", r)
	}
	return r
}

func TestCancel_DuringAStartInFlightStopsTheSessionThenCancels(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	inStart, release := make(chan struct{}), make(chan struct{})
	starter.hook = func() { close(inStart); <-release }
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := e.dispatcher(&fakeCapacity{}, starter).Step(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	<-inStart
	got, err := e.svc.Cancel(t.Context(), actor, run.ID)
	if err != nil || got.State != queue.StateStarting || got.CancelRequestedAt == nil {
		t.Fatalf("cancel = %+v (%v), want success with the request visible", got, err)
	}
	close(release)
	<-done
	cancelled(t, e, run.ID)
	if s := starter.stopped(); len(s) != 1 || s[0] != "session-1" {
		t.Fatalf("stopped = %v, want the session that the late answer named", s)
	}
}

func TestCancel_BeforeTheMessageIsSentSendsNothing(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter, queue.WithCrashHook(func(p string) {
		if p == queue.CrashClaimed {
			if _, err := e.svc.Cancel(context.Background(), actor, run.ID); err != nil {
				t.Error(err)
			}
		}
	}))
	e.step(t, d)
	cancelled(t, e, run.ID)
	if starter.totalCalls() != 0 || len(starter.stopped()) != 0 {
		t.Fatalf("calls %d, stops %v", starter.totalCalls(), starter.stopped())
	}
}

func TestCancel_WhileVerifyingFindsTheStartAndStopsIt(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrUnclear}
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	if e.get(t, run.ID).State != queue.StateStarting {
		t.Fatal("the run must stay starting until the start is settled")
	}
	e.clock.Advance(e.svc.Policy().RefusedRetry + time.Second)
	e.step(t, d)
	cancelled(t, e, run.ID)
	if starter.accepted() != 1 || len(starter.stopped()) != 1 {
		t.Fatalf("accepted %d, stopped %v", starter.accepted(), starter.stopped())
	}
}

func TestCancel_AfterADispatcherCrashStopsTheSessionOfTheResentStart(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	if !stepAndCrash(t, e, caps, starter, queue.CrashSent) {
		t.Fatal("no crash")
	}
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	e.restart(queue.Policy{})
	e.clock.Advance(e.svc.Policy().Lease + time.Second)
	e.step(t, e.dispatcher(caps, starter))
	cancelled(t, e, run.ID)
	if starter.accepted() != 1 || len(starter.stopped()) != 1 {
		t.Fatalf("accepted %d, stopped %v", starter.accepted(), starter.stopped())
	}
}

func TestCancel_AStopThatFailsKeepsTheRunOwnedUntilItWorks(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	starter.hook = func() { _, _ = e.svc.Cancel(context.Background(), actor, run.ID) }
	starter.stopErr = errBoom
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	if got := e.get(t, run.ID); got.State.Terminal() || got.CancelRequestedAt == nil {
		t.Fatalf("run = %+v: it must stay owned while the session may still run", got)
	}
	starter.mu.Lock()
	starter.stopErr = nil
	starter.mu.Unlock()
	e.clock.Advance(time.Minute) // the failed stop is tried again after its pause
	e.step(t, d)
	cancelled(t, e, run.ID)
	if s := starter.stopped(); len(s) != 1 {
		t.Fatalf("stopped = %v", s)
	}
}

// Finding 3: no capacity never drops a run.
func TestStep_NotAcceptedBacksOffUpToACapAndNeverFailsTheRun(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	for range 8 {
		starter.script = append(starter.script, fmt.Errorf("pool busy: %w", queue.ErrNotAccepted))
	}
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	for i, w := range want {
		e.step(t, d)
		got := e.get(t, run.ID)
		if got.State != queue.StateQueued || got.WaitReason == nil || got.WaitReason.Code != queue.WaitRetryBackoff || got.WaitReason.Until == nil {
			t.Fatalf("refusal %d: %+v", i+1, got)
		}
		if d := got.WaitReason.Until.Sub(e.dbNow(t)).Round(time.Second); d != w {
			t.Fatalf("refusal %d: wait %s, want %s", i+1, d, w)
		}
		msg := got.WaitReason.Message
		if !strings.Contains(msg, fmt.Sprintf("%d refusal", i+1)) || !strings.Contains(msg, "pool busy") {
			t.Fatalf("refusal %d: message %q lacks the count or the last refusal", i+1, msg)
		}
		e.step(t, d) // inside the wait the reason keeps its text
		if again := e.get(t, run.ID).WaitReason.Message; again != msg {
			t.Fatalf("message changed inside the wait: %q", again)
		}
		e.clock.Advance(w + time.Second)
	}
	e.step(t, d)
	if got := e.get(t, run.ID); got.State != queue.StateRunning || got.Attempt != 1 {
		t.Fatalf("run = %+v", got)
	}
}

func TestStep_InvalidFailsAtOnceAndIsNotRetried(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrStartInvalid}
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	for range 3 {
		e.step(t, d)
		e.clock.Advance(time.Hour)
	}
	if got := e.get(t, run.ID); got.State != queue.StateFailed || starter.totalCalls() != 1 {
		t.Fatalf("run %+v, calls %d", got, starter.totalCalls())
	}
}

// Finding 4: what a follow-up continues.
func TestFollowUp_AfterTheParentFailedContinuesItsSessionIfItHasOneElseStartsNew(t *testing.T) {
	for _, tc := range []struct {
		name    string
		parent  queue.State
		session string
		want    string
	}{
		{"failed with a session", queue.StateFailed, "sess-p", "sess-p"},
		{"failed without a session", queue.StateFailed, "", ""},
		{"cancelled", queue.StateCancelled, "sess-p", ""},
		{"succeeded", queue.StateSucceeded, "sess-p", "sess-p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, queue.Policy{})
			starter := newStarter()
			parent := e.activeRun(t, impl, "g")
			if tc.session == "" { // the parent never got a session when the follow-up was made
				e.force(t, parent, queue.StateStarting, "")
			} else {
				e.force(t, parent, queue.StateRunning, tc.session)
			}
			fu := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Hold: noHold}).Run
			if fu.ParentRunID == nil || *fu.ParentRunID != parent {
				t.Fatalf("follow-up = %+v", fu)
			}
			e.force(t, parent, tc.parent, tc.session)
			e.step(t, e.dispatcher(&fakeCapacity{}, starter))
			seen := starter.runs[fmt.Sprintf("run/%d/1", fu.ID)]
			if seen.ContinueSessionID != tc.want {
				t.Fatalf("Start saw continue session %q, want %q", seen.ContinueSessionID, tc.want)
			}
			atts, _ := e.svc.Attempts(t.Context(), fu.ID)
			wantKind := queue.AttemptStart
			if tc.want != "" {
				wantKind = queue.AttemptContinue
			}
			if len(atts) != 1 || atts[0].Kind != wantKind {
				t.Fatalf("attempts = %+v", atts)
			}
		})
	}
}

// Finding 5.
func TestNew_RefusesALeaseThatIsNotLongerThanTheStartTimeout(t *testing.T) {
	_, err := queue.New(nil, nil, queue.Policy{Lease: time.Minute, StartTimeout: 90 * time.Second}, queue.NoMask)
	if err == nil || !strings.Contains(err.Error(), "lease") {
		t.Fatalf("err = %v", err)
	}
	if _, err := queue.New(nil, nil, queue.Policy{Lease: 90 * time.Second, StartTimeout: 90 * time.Second}, queue.NoMask); err == nil {
		t.Fatal("an equal lease must be refused")
	}
	if _, err := queue.New(nil, nil, queue.Policy{}, nil); err == nil {
		t.Fatal("a missing mask must be refused")
	}
	if _, err := queue.New(nil, nil, queue.Policy{Recovery: queue.RecoveryPolicy{MaxAttempts: -1}}, queue.NoMask); err == nil {
		t.Fatal("negative attempts must be refused")
	}
}

// Finding 6: every error text is masked, then cut, before it is stored.
func TestErrorTextsAreMaskedAndCutBeforeTheyAreStored(t *testing.T) {
	mask := func(s string) string { return strings.ReplaceAll(s, "ghp_SECRET", "[masked]") }
	e := newEnv(t, queue.Policy{})
	svc, err := queue.New(e.pool, e.clock, queue.Policy{}, mask)
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	long := strings.Repeat("x", 5000)
	secret := fmt.Errorf("token ghp_SECRET %s", long)

	// capacity error: wait reason and event
	caps := &fakeCapacity{err: secret}
	r1 := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, e.dispatcher(caps, newStarter()))
	msg := e.get(t, r1.ID).WaitReason.Message
	if strings.Contains(msg, "ghp_SECRET") || !strings.Contains(msg, "[masked]") || len(msg) > 1000 {
		t.Fatalf("wait reason = %q", msg)
	}
	// unclear start: attempt detail
	st := newStarter()
	st.script = []error{secret}
	r2 := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, e.dispatcher(&fakeCapacity{}, st))
	atts, _ := e.svc.Attempts(t.Context(), r2.ID)
	if len(atts) != 1 || strings.Contains(atts[0].Detail, "ghp_SECRET") || len(atts[0].Detail) > 1000 {
		t.Fatalf("detail = %+v", atts)
	}
	// invalid start: outcome
	st = newStarter()
	st.script = []error{fmt.Errorf("%w: ghp_SECRET %s", queue.ErrStartInvalid, long)}
	r3 := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, e.dispatcher(&fakeCapacity{}, st))
	if o := e.get(t, r3.ID).Outcome; o == nil || strings.Contains(o.Message, "ghp_SECRET") || len(o.Message) > 1000 {
		t.Fatalf("outcome = %+v", o)
	}
	// refusal text
	st = newStarter()
	st.script = []error{fmt.Errorf("%w ghp_SECRET %s", queue.ErrNotAccepted, long)}
	r4 := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, e.dispatcher(&fakeCapacity{}, st))
	if m := e.get(t, r4.ID).WaitReason.Message; strings.Contains(m, "ghp_SECRET") || len(m) > 1000 {
		t.Fatalf("refusal = %q", m)
	}
	// crash text of a recovery
	r5 := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, e.dispatcher(&fakeCapacity{}, newStarter()))
	if _, err := e.svc.Recover(t.Context(), actor, r5.ID, queue.RecoverInput{Actor: queue.ActorCrashed, CrashMessage: "ghp_SECRET " + long, LastTool: "curl ghp_SECRET"}); err != nil {
		t.Fatal(err)
	}
	if rec := e.get(t, r5.ID); strings.Contains(rec.ContinueMessage, "ghp_SECRET") || len(rec.ContinueMessage) > 3000 {
		t.Fatalf("continue message = %q", rec.ContinueMessage)
	}
	for _, ev := range e.events(t) {
		if strings.Contains(string(ev.Data), "ghp_SECRET") {
			t.Fatalf("event %s carries the secret", ev.Type)
		}
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM run_attempts WHERE detail LIKE '%ghp_SECRET%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("secret in attempts: %d (%v)", n, err)
	}
}

// Finding 7.
func TestJoin_PromptAndEventCountAreBounded(t *testing.T) {
	text := func(i int) string { return fmt.Sprint(i) + strings.Repeat("a", 39) }
	t.Run("bytes", func(t *testing.T) {
		e := newEnv(t, queue.Policy{MaxPromptBytes: 100, MaxEventsPerRun: 50})
		var run queue.Run
		for i := range 5 {
			run = e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Prompt: text(i), Event: &queue.EventRef{Kind: "c", Ref: fmt.Sprint(i)}}).Run
		}
		got := e.get(t, run.ID)
		want := text(0) + "\n\n" + text(1) + "\n\n[3 more events were left out of this prompt]"
		if got.Prompt != want || got.EventCount != 5 {
			t.Fatalf("prompt %q, events %d", got.Prompt, got.EventCount)
		}
		if evs, _ := e.svc.RunEvents(t.Context(), run.ID); len(evs) != 5 {
			t.Fatalf("run events = %d, all must be recorded", len(evs))
		}
	})
	t.Run("events", func(t *testing.T) {
		e := newEnv(t, queue.Policy{MaxPromptBytes: 10000, MaxEventsPerRun: 3})
		var run queue.Run
		for i := range 5 {
			run = e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Prompt: fmt.Sprint("p", i), Event: &queue.EventRef{Kind: "c"}}).Run
		}
		if got := e.get(t, run.ID); got.Prompt != "p0\n\np1\n\np2\n\n[2 more events were left out of this prompt]" || got.EventCount != 5 {
			t.Fatalf("prompt %q, events %d", got.Prompt, got.EventCount)
		}
	})
	t.Run("first prompt", func(t *testing.T) {
		e := newEnv(t, queue.Policy{MaxPromptBytes: 100})
		r := e.enqueue(t, queue.EnqueueInput{Prompt: strings.Repeat("b", 500)}).Run
		if len(r.Prompt) > 100 {
			t.Fatalf("prompt is %d bytes", len(r.Prompt))
		}
	})
}

// Finding 8.
func TestStep_OneFailingRowDoesNotStopThePass(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	bad := e.enqueue(t, queue.EnqueueInput{Hold: noHold, Priority: 9}).Run
	good := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	if _, err := e.pool.Exec(t.Context(), `UPDATE runs SET wait_reason = '"not an object"' WHERE id = $1`, bad.ID); err != nil {
		t.Fatal(err)
	}
	res, err := e.dispatcher(&fakeCapacity{}, starter).Step(t.Context())
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("run %d", bad.ID)) {
		t.Fatalf("err = %v, want the failing row named", err)
	}
	if res.Started != 1 || e.get(t, good.ID).State != queue.StateRunning {
		t.Fatalf("result %+v: the good run must start", res)
	}
}
