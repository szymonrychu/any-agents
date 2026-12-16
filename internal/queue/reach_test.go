package queue_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/reach"
)

// kagentReach is the record of when kagent answers, as the leader keeps it.
type kagentReach struct {
	e    *env
	down bool
	rec  *reach.Record
}

func (e *env) kagent(t *testing.T) *kagentReach {
	t.Helper()
	k := &kagentReach{e: e}
	k.rec = reach.New(reach.Options{Pool: e.pool, Clock: e.clock, Mark: e.svc.KagentReach, Probe: func(context.Context) error {
		if k.down {
			return errors.New("connection refused")
		}
		return nil
	}})
	k.see(t, false)
	return k
}

func (k *kagentReach) see(t *testing.T, down bool) {
	t.Helper()
	k.down = down
	if k.rec.Outage(t.Context()) != down {
		t.Fatalf("outage = %v", !down)
	}
}

// outage lets kagent be away for d.
func (k *kagentReach) outage(t *testing.T, d time.Duration) {
	t.Helper()
	k.see(t, true)
	k.e.clock.Advance(d)
	k.see(t, true)
	k.see(t, false)
}

var errUnreachable = fmt.Errorf("%w: connection refused", queue.ErrUnreachable)

func TestKagentReach_ShowsTheOutageOnEveryActiveRunAndTakesItBack(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	d := e.dispatcher(&fakeCapacity{}, newStarter())
	k := e.kagent(t)
	var ids []int64
	states := []queue.State{queue.StateRunning, queue.StateWaitingInput, queue.StateWaitingApproval, queue.StateStarting, queue.StateRecovering}
	for _, s := range states {
		ids = append(ids, startedRunIn(t, e, d, s).ID)
	}
	held := e.enqueue(t, queue.EnqueueInput{GroupKey: "g"}).Run
	k.see(t, true)
	events := len(e.events(t))
	k.see(t, true)
	if len(e.events(t)) != events {
		t.Fatal("an outage that lasts writes an event per look")
	}
	for i, id := range ids {
		got := e.get(t, id)
		if got.State != states[i] || got.WaitReason == nil || got.WaitReason.Code != queue.WaitKagentUnavailable {
			t.Fatalf("%s: run = %+v", states[i], got)
		}
	}
	if got := e.get(t, held.ID); got.WaitReason.Code != queue.WaitHeldGrouping {
		t.Fatalf("held run = %+v", got.WaitReason)
	}
	k.see(t, false)
	for i, id := range ids {
		if got := e.get(t, id); got.State != states[i] || got.WaitReason != nil {
			t.Fatalf("%s after the outage = %+v", states[i], got)
		}
	}
	if len(e.events(t)) != events+len(ids) {
		t.Fatalf("%d events, want one per run", len(e.events(t))-events)
	}
}

func TestStart_AnOutageNeverEndsAStartThatIsBeingVerified(t *testing.T) {
	for _, away := range []time.Duration{25 * time.Minute, 72 * time.Hour} {
		t.Run(away.String(), func(t *testing.T) {
			e := newEnv(t, queue.Policy{})
			k := e.kagent(t)
			starter := newStarter()
			starter.script = []error{errUnreachable, errUnreachable, errUnreachable}
			run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
			d := e.dispatcher(&fakeCapacity{}, starter)
			e.step(t, d)
			k.see(t, true)
			for range 2 {
				e.clock.Advance(away / 2)
				e.step(t, d)
				if got := e.get(t, run.ID); got.State != queue.StateStarting {
					t.Fatalf("run = %+v", got)
				}
			}
			k.see(t, false)
			e.clock.Advance(time.Minute)
			e.step(t, d)
			if got := e.get(t, run.ID); got.State != queue.StateRunning || got.Attempt != 1 {
				t.Fatalf("run = %+v", got)
			}
			if starter.accepted() != 1 || len(starter.stopped()) != 0 {
				t.Fatalf("accepted %d, stopped %v", starter.accepted(), starter.stopped())
			}
		})
	}
}

func TestStart_AnUnreachablePlatformOnTheLastSendIsNoAnswer(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrUnclear, errUnreachable}
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	e.clock.Advance(e.svc.Policy().VerifyFor + time.Minute) // kagent was there, and unclear, all the time
	e.step(t, d)
	if got := e.get(t, run.ID); got.State != queue.StateStarting {
		t.Fatalf("run = %+v", got)
	}
}

func TestCancel_AStopDuringAnOutageIsNoTryAndItsTimeDoesNotCount(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	k := e.kagent(t)
	starter := newStarter()
	d := e.dispatcher(&fakeCapacity{}, starter)
	run := startedRunIn(t, e, d, queue.StateRunning)
	k.see(t, true)
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	starter.stopErr = errUnreachable
	for range 3 {
		e.step(t, d)
		got := e.get(t, run.ID)
		if got.State != queue.StateRunning || got.StopFailures != 0 || got.WaitReason.Code != queue.WaitKagentUnavailable ||
			!strings.Contains(got.WaitReason.Message, "may still be running") {
			t.Fatalf("run = %+v, reason %+v", got, got.WaitReason)
		}
		e.clock.Advance(24 * time.Hour)
	}
	k.see(t, false)
	if got := e.get(t, run.ID); got.WaitReason == nil {
		t.Fatal("the reason of the open stop is gone before the stop worked")
	}
	starter.mu.Lock()
	starter.stopErr = errBoom // kagent answers again, with an error about this session
	starter.mu.Unlock()
	e.step(t, d)
	if got := e.get(t, run.ID); got.WaitReason.Code != queue.WaitKagentUnavailable || got.StopFailures != 1 {
		t.Fatalf("run = %+v: the limit must count from the reachable time only", got)
	}
	starter.mu.Lock()
	starter.stopErr = nil
	starter.mu.Unlock()
	e.clock.Advance(time.Minute)
	e.step(t, d)
	cancelled(t, e, run.ID)
}

func TestCancel_AnAdminCanReleaseARunDuringAnOutage(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	d := e.dispatcher(&fakeCapacity{}, starter)
	run := startedRunIn(t, e, d, queue.StateWaitingInput)
	starter.stopErr = errUnreachable
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	e.step(t, d)
	if got, err := e.svc.Release(t.Context(), actor, run.ID); err != nil || got.State != queue.StateCancelled {
		t.Fatalf("released = %+v, %v", got, err)
	}
	if _, err := e.svc.Release(t.Context(), actor, run.ID); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("second release = %v", err)
	}
}
