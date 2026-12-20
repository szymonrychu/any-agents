package queue_test

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/queue"
)

func TestClear_CancelsWaitingRunsAndRequestsTheStopOfActiveOnes(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	held := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"}).Run
	queued := e.enqueue(t, queue.EnqueueInput{}).Run
	other := e.enqueue(t, queue.EnqueueInput{ContinueSessionID: "other"}).Run
	mine := e.enqueue(t, queue.EnqueueInput{ContinueSessionID: "s1"}).Run
	running := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.force(t, running.ID, queue.StateWaitingInput, "s2")
	done := e.enqueue(t, queue.EnqueueInput{}).Run
	e.force(t, done.ID, queue.StateSucceeded, "")

	got, err := e.svc.Clear(t.Context(), actor, queue.ClearFilter{SessionID: "s1"})
	if err != nil || got.Cancelled != 1 || got.CancelRequested != 0 {
		t.Fatalf("session clear = %+v (%v)", got, err)
	}
	cancelled(t, e, mine.ID)
	if r := e.get(t, queued.ID); r.State != queue.StateQueued {
		t.Fatalf("queued of another session = %+v", r)
	}

	got, err = e.svc.Clear(t.Context(), actor, queue.ClearFilter{States: []queue.State{queue.StateHeld}})
	if err != nil || got.Cancelled != 1 || got.CancelRequested != 0 {
		t.Fatalf("held clear = %+v (%v)", got, err)
	}
	cancelled(t, e, held.ID)

	got, err = e.svc.Clear(t.Context(), actor, queue.ClearFilter{})
	if err != nil || got.Cancelled != 2 || got.CancelRequested != 1 {
		t.Fatalf("clear = %+v (%v)", got, err)
	}
	cancelled(t, e, queued.ID)
	cancelled(t, e, other.ID)
	if r := e.get(t, running.ID); r.State != queue.StateWaitingInput || r.CancelRequestedAt == nil {
		t.Fatalf("active run = %+v", r)
	}
	if r := e.get(t, done.ID); r.State != queue.StateSucceeded {
		t.Fatalf("terminal run = %+v", r)
	}
	if _, err := e.svc.Clear(t.Context(), actor, queue.ClearFilter{States: []queue.State{queue.StateFailed}}); err == nil {
		t.Fatal("a terminal state was accepted")
	}
}
