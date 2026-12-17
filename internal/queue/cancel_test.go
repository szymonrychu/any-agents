package queue_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

// startedRunIn makes a run that the dispatcher started, then puts it in state.
func startedRunIn(t *testing.T, e *env, d *queue.Dispatcher, state queue.State) queue.Run {
	t.Helper()
	r := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, d)
	got := e.get(t, r.ID)
	if got.State != queue.StateRunning {
		t.Fatalf("run = %+v", got)
	}
	if state != queue.StateRunning {
		if _, err := e.pool.Exec(t.Context(), "UPDATE runs SET state = $2 WHERE id = $1", r.ID, string(state)); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func TestCancel_ActiveRunsAreStoppedByTheDispatcherThenCancelled(t *testing.T) {
	for _, state := range []queue.State{queue.StateRunning, queue.StateWaitingApproval, queue.StateWaitingInput, queue.StateRecovering} {
		t.Run(string(state), func(t *testing.T) {
			e := newEnv(t, queue.Policy{})
			starter := newStarter()
			d := e.dispatcher(&fakeCapacity{}, starter)
			run := startedRunIn(t, e, d, state)
			got, err := e.svc.Cancel(t.Context(), actor, run.ID)
			if err != nil || got.State != state || got.CancelRequestedAt == nil {
				t.Fatalf("cancel = %+v (%v): the request must be stored and the run not ended", got, err)
			}
			if len(starter.stopped()) != 0 {
				t.Fatal("Cancel itself must not stop anything")
			}
			e.step(t, d)
			cancelled(t, e, run.ID)
			if s := starter.stopped(); len(s) != 1 || s[0] != run.SessionID {
				t.Fatalf("stopped = %v, want %s", s, run.SessionID)
			}
		})
	}
}

func TestCancel_HeldAndQueuedRunsAreCancelledAtOnce(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	held := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"}).Run
	queued := e.enqueue(t, queue.EnqueueInput{}).Run
	for _, id := range []int64{held.ID, queued.ID} {
		if got, err := e.svc.Cancel(t.Context(), actor, id); err != nil || got.State != queue.StateCancelled {
			t.Fatalf("cancel %d = %+v (%v)", id, got, err)
		}
	}
}

func TestCancel_WinsWhenTheTurnEndsByItselfBeforeTheStop(t *testing.T) {
	for _, to := range []queue.State{queue.StateSucceeded, queue.StateFailed} {
		t.Run(string(to), func(t *testing.T) {
			e := newEnv(t, queue.Policy{})
			d := e.dispatcher(&fakeCapacity{}, newStarter())
			run := startedRunIn(t, e, d, queue.StateRunning)
			if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
				t.Fatal(err)
			}
			var out *queue.Outcome
			if to == queue.StateFailed {
				out = &queue.Outcome{Code: "boom", Message: "m"}
			}
			got, err := e.svc.Transition(t.Context(), actor, run.ID, run.Attempt, to, out)
			if err != nil || got.State != queue.StateCancelled || got.Outcome.Code != "cancelled" ||
				!strings.Contains(got.Outcome.Message, "ended by itself") || !strings.Contains(got.Outcome.Message, string(to)) {
				t.Fatalf("run = %+v (%v)", got, err)
			}
		})
	}
}

func TestCancel_AStopThatFailsIsShownTriedWithGrowingPausesAndKeepsTheSlot(t *testing.T) {
	mask := func(s string) string { return strings.ReplaceAll(s, "ghp_SECRET", "[masked]") }
	e := newEnv(t, queue.Policy{})
	svc, err := queue.New(e.pool, e.clock, queue.Policy{}, mask)
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	starter := newStarter()
	d := e.dispatcher(&fakeCapacity{}, starter)
	run := startedRunIn(t, e, d, queue.StateRunning)
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	starter.stopErr = fmt.Errorf("controller said ghp_SECRET is bad")
	for i, pause := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute} {
		events := len(e.events(t))
		before, after := e.stepBracketed(t, d)
		got := e.get(t, run.ID)
		w := got.WaitReason
		if got.State != queue.StateRunning || w == nil || w.Until == nil {
			t.Fatalf("try %d: run = %+v", i+1, got)
		}
		pausedFor(t, fmt.Sprintf("try %d", i+1), *w.Until, pause, before, after)
		for _, want := range []string{fmt.Sprintf("%d stop", i+1), "[masked]", "slot", "may still be running"} {
			if !strings.Contains(w.Message, want) {
				t.Fatalf("try %d: message %q lacks %q", i+1, w.Message, want)
			}
		}
		if strings.Contains(w.Message, "ghp_SECRET") {
			t.Fatal("secret in the reason")
		}
		if len(e.events(t)) <= events {
			t.Fatalf("try %d: no event for the failed stop", i+1)
		}
		tries := starter.stopTries()
		e.step(t, d) // inside the pause nothing is tried
		if starter.stopTries() != tries {
			t.Fatalf("try %d: Stop called inside the pause", i+1)
		}
		e.clock.Advance(pause + time.Second)
	}
	starter.mu.Lock()
	starter.stopErr = nil
	starter.mu.Unlock()
	e.step(t, d)
	cancelled(t, e, run.ID)
}

func TestCancel_StopHasItsOwnTimeout(t *testing.T) {
	e := newEnv(t, queue.Policy{StopTimeout: 50 * time.Millisecond})
	starter := newStarter()
	starter.stopFn = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	d := e.dispatcher(&fakeCapacity{}, starter)
	run := startedRunIn(t, e, d, queue.StateRunning)
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	e.step(t, d)
	if got := e.get(t, run.ID); got.State != queue.StateRunning || got.WaitReason == nil || !strings.Contains(got.WaitReason.Message, "deadline") {
		t.Fatalf("run = %+v", got)
	}
}

// An unclear start that expires must not end while a session may exist without an owner.
func TestVerifyExpiry_FindsTheSessionAndStopsItBeforeFailing(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrUnclear} // the message was accepted, the answer was lost
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	e.clock.Advance(e.svc.Policy().VerifyFor + time.Minute)
	e.step(t, d)
	got := e.get(t, run.ID)
	if got.State != queue.StateFailed || got.Outcome.Code != "start_unclear" || got.Outcome.Cause != queue.CauseUnknown || !strings.Contains(got.Outcome.Message, "stopped") {
		t.Fatalf("run = %+v", got)
	}
	if s := starter.stopped(); len(s) != 1 || starter.accepted() != 1 {
		t.Fatalf("stopped %v, accepted %d", s, starter.accepted())
	}
}

func TestVerifyExpiry_WhenTheSessionCannotBeFoundTheRunFailsSayingASessionMayRun(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrUnclear, queue.ErrUnclear}
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	e.clock.Advance(e.svc.Policy().VerifyFor + time.Minute)
	e.step(t, d)
	got := e.get(t, run.ID)
	if got.State != queue.StateFailed || got.Outcome.Cause != queue.CauseUnknown || !strings.Contains(got.Outcome.Message, "may still be running") {
		t.Fatalf("run = %+v", got)
	}
}

func TestVerifyExpiry_WithACancelRequestedEndsCancelled(t *testing.T) {
	for _, found := range []bool{true, false} {
		t.Run(fmt.Sprint("found=", found), func(t *testing.T) {
			e := newEnv(t, queue.Policy{})
			starter := newStarter()
			starter.script = []error{queue.ErrUnclear}
			if !found {
				starter.script = append(starter.script, queue.ErrUnclear)
			}
			run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
			d := e.dispatcher(&fakeCapacity{}, starter)
			e.step(t, d)
			if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
				t.Fatal(err)
			}
			e.clock.Advance(e.svc.Policy().VerifyFor + time.Minute)
			e.step(t, d)
			got := cancelled(t, e, run.ID)
			if !found && !strings.Contains(got.Outcome.Message, "may still be running") {
				t.Fatalf("outcome = %+v", got.Outcome)
			}
			if found && len(starter.stopped()) != 1 {
				t.Fatalf("stopped = %v", starter.stopped())
			}
		})
	}
}

func TestVerifyExpiry_AFailingStopKeepsTheRunStartingUntilItWorks(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrUnclear}
	starter.stopErr = errBoom
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	e.clock.Advance(e.svc.Policy().VerifyFor + time.Minute)
	e.step(t, d)
	got := e.get(t, run.ID)
	if got.State != queue.StateStarting || got.WaitReason == nil || !strings.Contains(got.WaitReason.Message, "1 stop") {
		t.Fatalf("run = %+v", got)
	}
	starter.mu.Lock()
	starter.stopErr = nil
	starter.mu.Unlock()
	e.clock.Advance(time.Minute)
	e.step(t, d)
	if got := e.get(t, run.ID); got.State != queue.StateFailed || got.Outcome.Code != "start_unclear" {
		t.Fatalf("run = %+v", got)
	}
}

// A start that was never sent is cancelled without a send; one that may have been sent is resent,
// because the same id is the only way to find its session.
func TestResume_WithACancelAndAnUnsentAttemptSendsNothing(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	if !stepAndCrash(t, e, caps, starter, queue.CrashClaimed) {
		t.Fatal("no crash")
	}
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	e.restart(queue.Policy{})
	e.clock.Advance(e.svc.Policy().Lease + time.Second)
	e.step(t, e.dispatcher(caps, starter))
	cancelled(t, e, run.ID)
	if starter.totalCalls() != 0 || len(starter.stopped()) != 0 {
		t.Fatalf("calls %d, stops %v", starter.totalCalls(), starter.stopped())
	}
}

func TestResume_WithACancelAndASentAttemptResendsToFindTheSessionThenStopsIt(t *testing.T) {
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
	if starter.callsFor(fmt.Sprintf("run/%d/1", run.ID)) != 2 || len(starter.stopped()) != 1 {
		t.Fatalf("calls %d, stops %v", starter.callsFor(fmt.Sprintf("run/%d/1", run.ID)), starter.stopped())
	}
}

func TestRecovered_WithACancelRequestedCancelsInsteadOfRequeueing(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	d := e.dispatcher(&fakeCapacity{}, newStarter())
	run := startedRunIn(t, e, d, queue.StateRunning)
	if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t), Actor: queue.ActorCrashed}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := e.svc.Recovered(t.Context(), actor, run.ID); err != nil || got.State != queue.StateCancelled {
		t.Fatalf("recovered = %+v (%v)", got, err)
	}
}

func TestCancel_AStopThatIsNotConfirmedKeepsTheSlotUntilTheStopWorksOrAnAdminReleasesIt(t *testing.T) {
	for _, release := range []bool{false, true} {
		t.Run(fmt.Sprint("release=", release), func(t *testing.T) {
			e := newEnv(t, queue.Policy{AgentLimits: map[string]int{impl: 1}})
			starter := newStarter()
			d := e.dispatcher(&fakeCapacity{}, starter)
			run := e.enqueue(t, queue.EnqueueInput{Agent: impl, Hold: noHold}).Run
			e.step(t, d)
			if _, err := e.svc.Release(t.Context(), actor, run.ID); !errors.Is(err, queue.ErrConflict) {
				t.Fatalf("release of a run whose stop did not fail = %v", err)
			}
			if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
				t.Fatal(err)
			}
			next := e.enqueue(t, queue.EnqueueInput{Agent: impl, Hold: noHold}).Run
			starter.stopErr = errBoom
			e.step(t, d)
			if got := e.get(t, run.ID); got.WaitReason == nil || got.WaitReason.Code != queue.WaitKagentUnavailable {
				t.Fatalf("after the first failure = %+v", got)
			}
			for range 3 { // however long it lasts
				e.clock.Advance(queue.DefaultPolicy().StopGiveUp + time.Minute)
				e.step(t, d)
				got := e.get(t, run.ID)
				if got.State != queue.StateRunning || got.WaitReason == nil || got.WaitReason.Code != queue.WaitStopNotConfirmed ||
					!strings.Contains(got.WaitReason.Message, "may still be running") || got.WaitReason.Until == nil {
					t.Fatalf("run = %+v", got)
				}
				if n := e.get(t, next.ID); n.State != queue.StateQueued || n.WaitReason.Code != queue.WaitAgentLimit {
					t.Fatalf("the next run = %+v: the place must stay taken", n)
				}
			}
			if release {
				got, err := e.svc.Release(t.Context(), actor, run.ID)
				if err != nil || got.State != queue.StateCancelled || got.Outcome.Code != "released" || !strings.Contains(got.Outcome.Message, "may still be running") ||
					!strings.Contains(got.Outcome.Message, actor.Subject) {
					t.Fatalf("released = %+v, %v", got, err)
				}
			} else {
				starter.mu.Lock()
				starter.stopErr = nil
				starter.mu.Unlock()
				e.clock.Advance(queue.DefaultPolicy().StopBackoffMax)
				e.step(t, d)
				cancelled(t, e, run.ID)
			}
			e.step(t, d)
			if n := e.get(t, next.ID); n.State != queue.StateRunning {
				t.Fatalf("the next run = %+v", n)
			}
		})
	}
}
