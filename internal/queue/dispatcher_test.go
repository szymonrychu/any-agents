package queue_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

const impl = "kagent/implementor"

var examplePolicy = queue.Policy{
	Quotas:      map[string]queue.Quota{impl: {Max: 5, Window: 24 * time.Hour}, "kagent/reviewer": {Max: 8, Window: 24 * time.Hour}},
	AgentLimits: map[string]int{impl: 1},
}

func TestStep_StartsByPriorityThenAgeAndStoresTheMessageIDOfTheAttempt(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	caps.set(impl, queue.AgentCapacity{Ready: true, Pool: "p", FreeSlots: 2, CanEverFit: true})
	oldLow := e.enqueue(t, queue.EnqueueInput{Title: "old low"}).Run
	newHigh := e.enqueue(t, queue.EnqueueInput{Title: "new high", Priority: 5}).Run
	third := e.enqueue(t, queue.EnqueueInput{Title: "second low"}).Run

	res := e.step(t, e.dispatcher(caps, starter))
	if res.Started != 2 || res.Blocked != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := e.get(t, newHigh.ID); got.State != queue.StateRunning || got.SessionID == "" || got.Attempt != 1 || got.StartedAt == nil {
		t.Fatalf("high = %+v", got)
	}
	if got := e.get(t, oldLow.ID); got.State != queue.StateRunning {
		t.Fatalf("old low = %+v", got)
	}
	blocked := e.get(t, third.ID)
	if blocked.State != queue.StateQueued || blocked.WaitReason == nil || blocked.WaitReason.Code != queue.WaitNoSlot || blocked.WaitReason.Message == "" {
		t.Fatalf("third = %+v", blocked)
	}
	atts, err := e.svc.Attempts(t.Context(), newHigh.ID)
	if err != nil || len(atts) != 1 || atts[0].MessageID != fmt.Sprintf("run/%d/1", newHigh.ID) || atts[0].Kind != queue.AttemptStart || atts[0].State != "started" || atts[0].TurnID == "" {
		t.Fatalf("attempts = %+v (%v)", atts, err)
	}
	if starter.callsFor(fmt.Sprintf("run/%d/1", newHigh.ID)) != 1 {
		t.Error("start was not called once with the message id of the attempt")
	}
}

// Each row applies the conditions from its own check onward; the stored reason must be its own.
func TestStep_StoresTheFirstFailedCheckInTheDocumentedOrder(t *testing.T) {
	order := queue.CheckOrder
	want := []queue.WaitCode{queue.WaitPaused, queue.WaitNotBefore, queue.WaitAgentNotReady, queue.WaitGroupBusy,
		queue.WaitAgentLimit, queue.WaitQuota, queue.WaitSessionTooLarge, queue.WaitNoSlot}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Fatalf("CheckOrder = %v, want %v", order, want)
	}
	for i, code := range order {
		t.Run(string(code), func(t *testing.T) {
			e := newEnv(t, examplePolicy)
			caps, starter := &fakeCapacity{}, newStarter()
			run := e.enqueue(t, queue.EnqueueInput{Agent: impl, GroupKey: "G", Hold: noHold}).Run
			// Conditions of the data: the others are the capacity answer below. Each case applies its own
			// condition and every later one in the order of the checks.
			data := map[queue.WaitCode]func(){
				queue.WaitPaused: func() {
					if err := e.svc.Pause(t.Context(), actor, impl, "maintenance"); err != nil {
						t.Fatal(err)
					}
				},
				queue.WaitNotBefore: func() {
					if _, err := e.pool.Exec(t.Context(), "UPDATE runs SET not_before = now() + interval '1 hour' WHERE id = $1", run.ID); err != nil {
						t.Fatal(err)
					}
				},
				queue.WaitGroupBusy:  func() { e.activeRun(t, impl, "G") },
				queue.WaitAgentLimit: func() { e.activeRun(t, impl, "other") },
				queue.WaitQuota: func() {
					for range 5 {
						q := e.enqueue(t, queue.EnqueueInput{Agent: impl, Hold: noHold}).Run
						e.force(t, q.ID, queue.StateSucceeded, "")
						if _, err := e.pool.Exec(t.Context(), `INSERT INTO quotas (run_id, agent, group_key, started_at) VALUES ($1, $2, 'G', now())`, q.ID, impl); err != nil {
							t.Fatal(err)
						}
					}
				},
			}
			for _, c := range order[i:] {
				if apply := data[c]; apply != nil {
					apply()
				}
			}
			caps.set(impl, queue.AgentCapacity{
				Ready:      i > 2,  // agent_not_ready holds for the cases up to it
				CanEverFit: i == 7, // session_too_large holds up to its case, no_slot is the last
				FreeSlots:  0,      // no_slot holds in every case, being the last check
				Pool:       "p",
			})
			res := e.step(t, e.dispatcher(caps, starter))
			got := e.get(t, run.ID)
			if res.Started != 0 || got.State != queue.StateQueued || got.WaitReason == nil || got.WaitReason.Code != code {
				t.Fatalf("result %+v, reason %+v, want first failure %s", res, got.WaitReason, code)
			}
			if got.WaitReason.Message == "" || got.WaitReason.Since.IsZero() {
				t.Errorf("reason lacks text or since: %+v", got.WaitReason)
			}
			if starter.totalCalls() != 0 {
				t.Error("a blocked run was sent")
			}
		})
	}
}

func TestStep_NotBeforeAndQuotaReasonsCarryUntil(t *testing.T) {
	e := newEnv(t, examplePolicy)
	caps, starter := &fakeCapacity{}, newStarter()
	later := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	nb := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/reviewer", NotBefore: &later}).Run
	e.step(t, e.dispatcher(caps, starter))
	got := e.get(t, nb.ID)
	if got.WaitReason == nil || got.WaitReason.Code != queue.WaitNotBefore || got.WaitReason.Until == nil || !got.WaitReason.Until.Equal(later) {
		t.Fatalf("not_before reason = %+v", got.WaitReason)
	}
}

func TestStep_StaleRunIsCancelledWithoutStart(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	caps.set("kagent/a", queue.AgentCapacity{Ready: true, Pool: "p", FreeSlots: 1, CanEverFit: true})
	past := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	run := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/a", NotAfter: &past}).Run
	e.step(t, e.dispatcher(caps, starter))
	got := e.get(t, run.ID)
	if got.State != queue.StateCancelled || got.Outcome == nil || !strings.HasPrefix(got.Outcome.Message, "stale:") {
		t.Fatalf("state %s, outcome %+v, want cancelled with a stale message", got.State, got.Outcome)
	}
	if starter.totalCalls() != 0 {
		t.Error("a stale run was sent")
	}
}

func TestStep_BlockedRunDoesNotBlockOtherAgentsOrPools(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	caps.set("kagent/a", queue.AgentCapacity{Ready: true, Pool: "full", FreeSlots: 0, CanEverFit: true})
	caps.set("kagent/b", queue.AgentCapacity{Ready: true, Pool: "free", FreeSlots: 1, CanEverFit: true})
	caps.set("kagent/c", queue.AgentCapacity{Ready: false})
	a := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/a", Priority: 9}).Run
	c := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/c", Priority: 8}).Run
	b := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/b"}).Run

	res := e.step(t, e.dispatcher(caps, starter))
	if res.Started != 1 || e.get(t, b.ID).State != queue.StateRunning {
		t.Fatalf("result %+v, b = %+v", res, e.get(t, b.ID))
	}
	if r := e.get(t, a.ID); r.State != queue.StateQueued || r.WaitReason.Code != queue.WaitNoSlot {
		t.Fatalf("a = %+v", r)
	}
	if r := e.get(t, c.ID); r.State != queue.StateQueued || r.WaitReason.Code != queue.WaitAgentNotReady {
		t.Fatalf("c = %+v", r)
	}
}

func TestStep_SlotsHandedOutButNotYetVisibleCountAsUsed(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	// Capacity keeps saying one slot is free, as it does until the session shows up on the substrate.
	caps.set(impl, queue.AgentCapacity{Ready: true, Pool: "p", FreeSlots: 1, CanEverFit: true})
	first := e.enqueue(t, queue.EnqueueInput{}).Run
	second := e.enqueue(t, queue.EnqueueInput{}).Run
	d := e.dispatcher(caps, starter)
	e.step(t, d)
	if e.get(t, first.ID).State != queue.StateRunning || e.get(t, second.ID).State != queue.StateQueued {
		t.Fatalf("first %s, second %s", e.get(t, first.ID).State, e.get(t, second.ID).State)
	}
	e.step(t, d)
	if r := e.get(t, second.ID); r.State != queue.StateQueued || r.WaitReason.Code != queue.WaitNoSlot {
		t.Fatalf("second after another step = %+v", r)
	}
	// Once the grace is over, Capacity is trusted again.
	e.clock.Advance(e.svc.Policy().SlotGrace + time.Second)
	e.step(t, d)
	if e.get(t, second.ID).State != queue.StateRunning {
		t.Fatalf("second = %+v", e.get(t, second.ID))
	}
}

func TestStep_FullPoolOfOneAgentDoesNotBlockAnother(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	caps.set("kagent/a", queue.AgentCapacity{Ready: true, Pool: "pool-a", FreeSlots: 1, CanEverFit: true})
	caps.set("kagent/b", queue.AgentCapacity{Ready: true, Pool: "pool-b", FreeSlots: 1, CanEverFit: true})
	a1 := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/a"}).Run
	a2 := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/a"}).Run
	b1 := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/b"}).Run
	e.step(t, e.dispatcher(caps, starter))
	if e.get(t, a1.ID).State != queue.StateRunning || e.get(t, b1.ID).State != queue.StateRunning {
		t.Fatal("a1 and b1 should run")
	}
	if r := e.get(t, a2.ID); r.State != queue.StateQueued || r.WaitReason.Code != queue.WaitNoSlot {
		t.Fatalf("a2 = %+v", r)
	}
}

func TestStep_CapacityErrorIsAWaitReasonNotAFailure(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps := &fakeCapacity{err: errBoom}
	r := e.enqueue(t, queue.EnqueueInput{}).Run
	e.step(t, e.dispatcher(caps, newStarter()))
	if got := e.get(t, r.ID); got.State != queue.StateQueued || got.WaitReason.Code != queue.WaitKagentUnavailable {
		t.Fatalf("run = %+v", got)
	}
}

func TestStep_ReasonKeepsItsSinceWhileTheCodeStays(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps := &fakeCapacity{}
	caps.set(impl, queue.AgentCapacity{Ready: true, Pool: "p", FreeSlots: 0, CanEverFit: true})
	r := e.enqueue(t, queue.EnqueueInput{}).Run
	d := e.dispatcher(caps, newStarter())
	e.step(t, d)
	since := e.get(t, r.ID).WaitReason.Since
	n := len(e.events(t))
	e.clock.Advance(time.Minute)
	e.step(t, d)
	if got := e.get(t, r.ID).WaitReason.Since; !got.Equal(since) {
		t.Fatalf("since moved from %s to %s", since, got)
	}
	if len(e.events(t)) != n {
		t.Error("an unchanged reason wrote an event")
	}
}

func TestPauseAndResume_AllAndPerAgent(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	a := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/a"}).Run
	b := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/b"}).Run
	d := e.dispatcher(caps, starter)
	if err := e.svc.Pause(t.Context(), actor, "kagent/a", "x"); err != nil {
		t.Fatal(err)
	}
	e.step(t, d)
	if e.get(t, a.ID).WaitReason.Code != queue.WaitPaused || e.get(t, b.ID).State != queue.StateRunning {
		t.Fatalf("a %+v, b %+v", e.get(t, a.ID), e.get(t, b.ID))
	}
	if err := e.svc.Resume(t.Context(), actor, "kagent/a"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Pause(t.Context(), actor, "", "everything"); err != nil {
		t.Fatal(err)
	}
	c := e.enqueue(t, queue.EnqueueInput{Agent: "kagent/c"}).Run
	e.step(t, d)
	if e.get(t, a.ID).State != queue.StateQueued || e.get(t, c.ID).WaitReason.Code != queue.WaitPaused {
		t.Fatalf("with everything paused: a %+v, c %+v", e.get(t, a.ID), e.get(t, c.ID))
	}
	if err := e.svc.Resume(t.Context(), actor, ""); err != nil {
		t.Fatal(err)
	}
	e.step(t, d)
	if e.get(t, a.ID).State != queue.StateRunning || e.get(t, c.ID).State != queue.StateRunning {
		t.Fatal("after resume both should run")
	}
}

func TestStep_ReleasesAHeldGroupAfterTheQuietPeriodAndStartsOneRun(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	d := e.dispatcher(caps, starter)
	first := e.enqueue(t, queue.EnqueueInput{Source: "webhook", GroupKey: "g", Event: &queue.EventRef{Kind: "review"}}).Run
	for range 4 {
		e.clock.Advance(5 * time.Second)
		e.enqueue(t, queue.EnqueueInput{Source: "webhook", GroupKey: "g", Event: &queue.EventRef{Kind: "comment"}})
	}
	if res := e.step(t, d); res.Released != 0 || res.Started != 0 {
		t.Fatalf("inside the window: %+v", res)
	}
	e.clock.Advance(61 * time.Second)
	res := e.step(t, d)
	if res.Released != 1 || res.Started != 1 {
		t.Fatalf("after the window: %+v", res)
	}
	got := e.get(t, first.ID)
	if got.State != queue.StateRunning || got.EventCount != 5 {
		t.Fatalf("run = %+v", got)
	}
	if evs, _ := e.svc.RunEvents(t.Context(), first.ID); len(evs) != 5 {
		t.Fatalf("run events = %d", len(evs))
	}
	if starter.accepted() != 1 {
		t.Fatalf("accepted %d messages, want one for the whole burst", starter.accepted())
	}
}

func TestFollowUp_WaitsForTheActiveRunThenContinuesItsSession(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	d := e.dispatcher(caps, starter)
	first := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Hold: noHold}).Run
	e.step(t, d)
	active := e.get(t, first.ID)
	if active.State != queue.StateRunning {
		t.Fatalf("first = %+v", active)
	}
	fu := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Hold: noHold, Prompt: "more"}).Run
	if fu.ID == first.ID || fu.ContinueSessionID != active.SessionID {
		t.Fatalf("follow-up = %+v", fu)
	}
	e.step(t, d)
	if r := e.get(t, fu.ID); r.State != queue.StateQueued || r.WaitReason.Code != queue.WaitGroupBusy {
		t.Fatalf("follow-up while active = %+v", r)
	}
	if _, err := e.svc.Transition(t.Context(), actor, first.ID, e.get(t, first.ID).Attempt, queue.StateSucceeded, nil); err != nil {
		t.Fatal(err)
	}
	e.step(t, d)
	r := e.get(t, fu.ID)
	if r.State != queue.StateRunning || r.SessionID != active.SessionID {
		t.Fatalf("follow-up = %+v, want it running in %s", r, active.SessionID)
	}
	msg := fmt.Sprintf("run/%d/1", fu.ID)
	if got := starter.runs[msg].ContinueSessionID; got != active.SessionID {
		t.Fatalf("Start saw continue session %q", got)
	}
	if atts, _ := e.svc.Attempts(t.Context(), fu.ID); len(atts) != 1 || atts[0].Kind != queue.AttemptContinue {
		t.Fatalf("attempts = %+v", atts)
	}
}

func TestFollowUp_TakesTheSessionOfAParentThatWasStillStartingWhenItWasMade(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	parent := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Hold: noHold}).Run
	e.force(t, parent.ID, queue.StateStarting, "")
	fu := e.enqueue(t, queue.EnqueueInput{GroupKey: "g", Hold: noHold}).Run
	if fu.ContinueSessionID != "" || fu.ParentRunID == nil {
		t.Fatalf("follow-up = %+v", fu)
	}
	e.force(t, parent.ID, queue.StateSucceeded, "sess-parent")
	e.step(t, e.dispatcher(&fakeCapacity{}, starter))
	if got := starter.runs[fmt.Sprintf("run/%d/1", fu.ID)].ContinueSessionID; got != "sess-parent" {
		t.Fatalf("Start saw continue session %q", got)
	}
}

func TestStep_FiftyConcurrentStepsFromTwoDispatchersStartEachRunOnce(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	caps, starter := &fakeCapacity{}, newStarter()
	const runs = 30
	var ids []int64
	for i := range runs {
		ids = append(ids, e.enqueue(t, queue.EnqueueInput{GroupKey: fmt.Sprintf("g%d", i), Hold: noHold, Priority: i % 3}).Run.ID)
	}
	d1 := queue.NewDispatcher(e.svc, caps, starter, queue.WithOwner("d1"))
	d2 := queue.NewDispatcher(e.svc, caps, starter, queue.WithOwner("d2"))
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := d1
			if i%2 == 1 {
				d = d2
			}
			if _, err := d.Step(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if starter.accepted() != runs || starter.totalCalls() != runs {
		t.Fatalf("accepted %d messages in %d calls, want %d of each", starter.accepted(), starter.totalCalls(), runs)
	}
	for _, id := range ids {
		if r := e.get(t, id); r.State != queue.StateRunning || r.Attempt != 1 {
			t.Fatalf("run %d = %s attempt %d", id, r.State, r.Attempt)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM quotas"); n != runs {
		t.Fatalf("quota rows = %d, want %d", n, runs)
	}
}

type crashed struct{ point string }

// stepAndCrash runs a step on a dispatcher that dies at point, as a killed process would.
func stepAndCrash(t *testing.T, e *env, caps queue.Capacity, starter queue.Starter, point string) bool {
	t.Helper()
	d := e.dispatcher(caps, starter, queue.WithOwner("dies-at-"+point), queue.WithCrashHook(func(p string) {
		if p == point {
			panic(crashed{p})
		}
	}))
	died := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(crashed); !ok {
					panic(r)
				}
				died = true
			}
		}()
		_, _ = d.Step(t.Context())
	}()
	return died
}

func TestStep_CrashAtEachPointOfTheStartThenRestartStartsExactlyOnce(t *testing.T) {
	for _, point := range []string{queue.CrashClaimed, queue.CrashSent, queue.CrashRecorded} {
		t.Run(point, func(t *testing.T) {
			e := newEnv(t, examplePolicy)
			caps, starter := &fakeCapacity{}, newStarter()
			run := e.enqueue(t, queue.EnqueueInput{GroupKey: "G", Hold: noHold}).Run
			if !stepAndCrash(t, e, caps, starter, point) {
				t.Fatalf("the dispatcher did not reach %s", point)
			}
			// Restart: a new service and dispatcher on the same database, after the lease ran out.
			e.restart(examplePolicy)
			e.clock.Advance(e.svc.Policy().Lease + time.Second)
			d := e.dispatcher(caps, starter)
			for range 3 {
				e.step(t, d)
			}
			got := e.get(t, run.ID)
			if got.State != queue.StateRunning || got.Attempt != 1 || got.SessionID == "" {
				t.Fatalf("run = %+v", got)
			}
			if starter.accepted() != 1 {
				t.Fatalf("kagent accepted %d messages, want exactly 1", starter.accepted())
			}
			msg := fmt.Sprintf("run/%d/1", run.ID)
			if n := starter.callsFor(msg); n < 1 || n > 2 {
				t.Fatalf("start called %d times with %s", n, msg)
			}
			if n := e.count(t, "SELECT count(*) FROM run_attempts WHERE run_id = $1", run.ID); n != 1 {
				t.Fatalf("attempt rows = %d, want 1", n)
			}
			if n := e.count(t, "SELECT count(*) FROM quotas WHERE run_id = $1", run.ID); n != 1 {
				t.Fatalf("quota rows = %d, want 1", n)
			}
		})
	}
}

func TestStep_ADispatcherThatWakesAfterItsLeaseWasTakenCannotRecordTheStart(t *testing.T) {
	e := newEnv(t, examplePolicy)
	caps, starter := &fakeCapacity{}, newStarter()
	run := e.enqueue(t, queue.EnqueueInput{GroupKey: "G", Hold: noHold}).Run
	atSent, resume := make(chan struct{}), make(chan struct{})
	zombie := e.dispatcher(caps, starter, queue.WithOwner("zombie"), queue.WithCrashHook(func(p string) {
		if p == queue.CrashSent {
			close(atSent)
			<-resume
		}
	}))
	done := make(chan queue.StepResult, 1)
	go func() {
		res, err := zombie.Step(context.Background())
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	<-atSent
	e.clock.Advance(e.svc.Policy().Lease + time.Second)
	e.step(t, e.dispatcher(caps, starter, queue.WithOwner("heir")))
	close(resume)
	if res := <-done; res.Started != 0 || res.LeaseLost != 1 {
		t.Fatalf("zombie result = %+v", res)
	}
	if starter.accepted() != 1 || e.count(t, "SELECT count(*) FROM quotas") != 1 || e.get(t, run.ID).State != queue.StateRunning {
		t.Fatalf("accepted %d, run %+v", starter.accepted(), e.get(t, run.ID))
	}
}

func TestStep_RefusedStartIsRetriedLaterWithTheSameMessageIDAndIsNotCounted(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code queue.WaitCode
	}{
		{"no room", queue.ErrNoRoom, queue.WaitNoSlot},
		{"not accepted", queue.ErrNotAccepted, queue.WaitRetryBackoff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, examplePolicy)
			caps, starter := &fakeCapacity{}, newStarter()
			starter.script = []error{fmt.Errorf("kagent: %w", tc.err)}
			run := e.enqueue(t, queue.EnqueueInput{GroupKey: "G", Hold: noHold}).Run
			d := e.dispatcher(caps, starter)
			e.step(t, d)
			got := e.get(t, run.ID)
			if got.State != queue.StateQueued || got.Attempt != 0 || got.WaitReason == nil || got.WaitReason.Code != tc.code || got.WaitReason.Until == nil {
				t.Fatalf("after the refusal = %+v", got)
			}
			if e.count(t, "SELECT count(*) FROM quotas") != 0 || e.count(t, "SELECT count(*) FROM run_attempts") != 0 {
				t.Fatal("a refused start left a quota row or an attempt")
			}
			e.step(t, d) // inside the retry wait: nothing happens
			if starter.totalCalls() != 1 {
				t.Fatalf("start called %d times inside the wait", starter.totalCalls())
			}
			e.clock.Advance(e.svc.Policy().RefusedRetry + e.svc.Policy().Recovery.Backoff + time.Second)
			e.step(t, d)
			got = e.get(t, run.ID)
			msg := fmt.Sprintf("run/%d/1", run.ID)
			if got.State != queue.StateRunning || starter.callsFor(msg) != 2 || starter.accepted() != 1 {
				t.Fatalf("run = %+v, calls %d", got, starter.callsFor(msg))
			}
			if e.count(t, "SELECT count(*) FROM quotas") != 1 {
				t.Fatal("the started run should be counted once")
			}
		})
	}
}

func TestStep_InvalidStartFailsTheRun(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{fmt.Errorf("no such agent: %w", queue.ErrStartInvalid)}
	run := e.enqueue(t, queue.EnqueueInput{GroupKey: "G", Hold: noHold}).Run
	e.step(t, e.dispatcher(&fakeCapacity{}, starter))
	got := e.get(t, run.ID)
	if got.State != queue.StateFailed || got.Outcome == nil || got.Outcome.Code != "start_invalid" || got.FinishedAt == nil {
		t.Fatalf("run = %+v", got)
	}
	if e.count(t, "SELECT count(*) FROM quotas") != 0 {
		t.Fatal("an invalid start was counted")
	}
}

func TestStep_UnclearAnswerGoesToVerifyingBySameIDNeverToANewAttempt(t *testing.T) {
	e := newEnv(t, examplePolicy)
	caps, starter := &fakeCapacity{}, newStarter()
	starter.script = []error{queue.ErrUnclear, errors.New("connection reset")}
	run := e.enqueue(t, queue.EnqueueInput{GroupKey: "G", Hold: noHold}).Run
	d := e.dispatcher(caps, starter)
	e.step(t, d)
	got := e.get(t, run.ID)
	atts, _ := e.svc.Attempts(t.Context(), run.ID)
	if got.State != queue.StateStarting || len(atts) != 1 || atts[0].State != "verifying" {
		t.Fatalf("run %+v, attempts %+v", got, atts)
	}
	e.step(t, d) // the lease is still held: nothing yet
	if starter.totalCalls() != 1 {
		t.Fatalf("sent again before the retry time: %d calls", starter.totalCalls())
	}
	for range 2 { // the second answer is unclear too (a plain error), then it works
		e.clock.Advance(e.svc.Policy().RefusedRetry + time.Second)
		e.step(t, d)
	}
	got = e.get(t, run.ID)
	msg := fmt.Sprintf("run/%d/1", run.ID)
	if got.State != queue.StateRunning || got.Attempt != 1 || starter.callsFor(msg) != 3 || starter.accepted() != 1 {
		t.Fatalf("run %+v, calls %d, accepted %d", got, starter.callsFor(msg), starter.accepted())
	}
	if e.count(t, "SELECT count(*) FROM run_attempts") != 1 || e.count(t, "SELECT count(*) FROM quotas") != 1 {
		t.Fatal("verifying made a second attempt or counted twice")
	}
}

func TestStep_AStartThatStaysUnclearFailsAfterTheVerifyWindow(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	starter.script = []error{queue.ErrUnclear, queue.ErrUnclear, queue.ErrUnclear, queue.ErrUnclear}
	run := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	d := e.dispatcher(&fakeCapacity{}, starter)
	e.step(t, d)
	e.clock.Advance(e.svc.Policy().VerifyFor + time.Minute)
	e.step(t, d)
	got := e.get(t, run.ID)
	if got.State != queue.StateFailed || got.Outcome.Cause != queue.CauseUnknown || got.Outcome.Code != "start_unclear" {
		t.Fatalf("run = %+v", got)
	}
}

// completeRun runs a run of group from enqueue to succeeded.
func completeRun(t *testing.T, e *env, d *queue.Dispatcher, group string) int64 {
	t.Helper()
	r := e.enqueue(t, queue.EnqueueInput{Agent: impl, GroupKey: group, Hold: noHold}).Run
	e.step(t, d)
	if got := e.get(t, r.ID); got.State != queue.StateRunning {
		t.Fatalf("run %d = %+v", r.ID, got)
	}
	if _, err := e.svc.Transition(t.Context(), actor, r.ID, e.get(t, r.ID).Attempt, queue.StateSucceeded, nil); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func TestQuota_SurvivesARestartAndShowsAsWaitReasonThenResets(t *testing.T) {
	policy := queue.Policy{Quotas: map[string]queue.Quota{impl: {Max: 5, Window: 24 * time.Hour}}}
	e := newEnv(t, policy)
	caps, starter := &fakeCapacity{}, newStarter()
	d := e.dispatcher(caps, starter)
	for range 5 {
		completeRun(t, e, d, "G")
		e.clock.Advance(time.Minute)
	}
	first := e.get(t, 1)
	e.restart(policy)
	d = e.dispatcher(caps, starter)
	sixth := e.enqueue(t, queue.EnqueueInput{Agent: impl, GroupKey: "G", Hold: noHold}).Run
	e.step(t, d)
	got := e.get(t, sixth.ID)
	if got.State != queue.StateQueued || got.WaitReason == nil || got.WaitReason.Code != queue.WaitQuota {
		t.Fatalf("sixth = %+v", got)
	}
	if want := first.StartedAt.Add(24 * time.Hour); got.WaitReason.Until == nil || got.WaitReason.Until.Sub(want).Abs() > time.Second {
		t.Fatalf("until = %v, want %v (24 h after the oldest counted run)", got.WaitReason.Until, want)
	}
	// Another group is not affected.
	other := e.enqueue(t, queue.EnqueueInput{Agent: impl, GroupKey: "H", Hold: noHold}).Run
	e.step(t, d)
	if e.get(t, other.ID).State != queue.StateRunning {
		t.Fatal("another group should start")
	}
	list, err := e.svc.Quotas(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatalf("quotas = %+v (%v)", list, err)
	}
	if n, err := e.svc.ResetQuota(t.Context(), actor, impl, "G"); err != nil || n != 5 {
		t.Fatalf("reset = %d (%v)", n, err)
	}
	e.step(t, d)
	if e.get(t, sixth.ID).State != queue.StateRunning {
		t.Fatalf("after the reset: %+v", e.get(t, sixth.ID))
	}
}

func TestQuota_RunCountsWhenItWindowPassesAndNeverForRedeliveryOrRecovery(t *testing.T) {
	policy := queue.Policy{Quotas: map[string]queue.Quota{impl: {Max: 1, Window: time.Hour}}}
	e := newEnv(t, policy)
	d := e.dispatcher(&fakeCapacity{}, newStarter())
	in := queue.EnqueueInput{Agent: impl, GroupKey: "G", Hold: noHold, IdempotencyKey: "delivery-1"}
	r := e.enqueue(t, in).Run
	e.enqueue(t, in) // redelivery: the same run
	e.step(t, d)
	if _, err := e.svc.Transition(t.Context(), actor, r.ID, e.get(t, r.ID).Attempt, queue.StateSucceeded, nil); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, "SELECT count(*) FROM quotas"); n != 1 {
		t.Fatalf("quota rows = %d, want 1 for one run and one redelivery", n)
	}
	next := e.enqueue(t, queue.EnqueueInput{Agent: impl, GroupKey: "G", Hold: noHold}).Run
	e.step(t, d)
	if e.get(t, next.ID).WaitReason.Code != queue.WaitQuota {
		t.Fatalf("next = %+v", e.get(t, next.ID))
	}
	e.clock.Advance(time.Hour + time.Second)
	e.step(t, d)
	if e.get(t, next.ID).State != queue.StateRunning {
		t.Fatal("the quota should free after its window")
	}
}

func TestStep_EveryTransitionWritesItsEventInTheSameTransaction(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	r := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	e.step(t, e.dispatcher(&fakeCapacity{}, newStarter()))
	var states []string
	for _, ev := range e.events(t) {
		if ev.Subject.ID == fmt.Sprint(r.ID) {
			var run queue.Run
			if err := jsonUnmarshal(ev.Data, &run); err != nil {
				t.Fatal(err)
			}
			states = append(states, ev.Type+":"+string(run.State))
		}
	}
	want := "[run.created:queued run.updated:starting run.updated:running]"
	if fmt.Sprint(states) != want {
		t.Fatalf("events = %v, want %s", states, want)
	}
}

func TestRun_LoopStartsRunsThatAreEnqueuedWhileItRuns(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	d := e.dispatcher(&fakeCapacity{}, starter, queue.WithPollInterval(50*time.Millisecond))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	r := e.enqueue(t, queue.EnqueueInput{Hold: noHold}).Run
	deadline := time.Now().Add(10 * time.Second)
	for e.get(t, r.ID).State != queue.StateRunning {
		if time.Now().After(deadline) {
			t.Fatal("the loop did not start the run")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
