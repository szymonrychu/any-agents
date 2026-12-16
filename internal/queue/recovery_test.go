package queue_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

func TestDefaultPolicy(t *testing.T) {
	p := queue.DefaultPolicy()
	if p.Hold.Quiet != 60*time.Second || p.Hold.Max != 5*time.Minute || p.Recovery.SilentAfter != 20*time.Minute || p.Recovery.MaxAttempts != 3 {
		t.Fatalf("defaults = %+v", p)
	}
	if len(p.Quotas) != 0 {
		t.Fatal("quotas are not constants of the code")
	}
	custom := queue.Policy{Hold: queue.HoldPolicy{Quiet: time.Second}}
	svc, err := queue.New(nil, nil, custom, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.Policy(); got.Hold.Quiet != time.Second || got.Hold.Max != 5*time.Minute {
		t.Fatalf("a set field must survive and the others default: %+v", got.Hold)
	}
}

var now0 = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func obs(actor queue.ActorState, silent time.Duration, crash string, attempts int) queue.Observation {
	return queue.Observation{Now: now0, LastActivity: now0.Add(-silent), Actor: actor, CrashMessage: crash, Attempts: attempts,
		Policy: queue.RecoveryPolicy{SilentAfter: 20 * time.Minute, MaxAttempts: 3, Backoff: 30 * time.Second}}
}

func TestDecide(t *testing.T) {
	tests := []struct {
		name   string
		in     queue.Observation
		action queue.Action
		cause  queue.Cause
		retry  time.Duration
	}{
		{"alive and recently active", obs(queue.ActorAlive, 5*time.Minute, "", 1), queue.ActionNone, "", 0},
		{"alive just under the limit", obs(queue.ActorAlive, 20*time.Minute-time.Second, "", 1), queue.ActionNone, "", 0},
		{"alive and silent", obs(queue.ActorAlive, 20*time.Minute, "", 1), queue.ActionCancelAndContinue, queue.CauseSilent, 30 * time.Second},
		{"crashed at once, even when active a second ago", obs(queue.ActorCrashed, time.Second, "exit status 1", 1), queue.ActionRevertAndContinue, queue.CauseCrashed, 30 * time.Second},
		{"crash text proves the memory limit", obs(queue.ActorCrashed, time.Second, "container worker: OOMKilled", 2), queue.ActionRevertAndContinue, queue.CauseMemoryLimit, time.Minute},
		{"exit 137 alone does not prove it", obs(queue.ActorCrashed, time.Second, "exit code 137", 1), queue.ActionRevertAndContinue, queue.CauseCrashed, 30 * time.Second},
		{"worker gone", obs(queue.ActorGone, time.Minute, "", 1), queue.ActionRevertAndContinue, queue.CauseWorkerLost, 30 * time.Second},
		{"actor state unknown and silent", obs(queue.ActorUnknown, 25*time.Minute, "", 1), queue.ActionCancelAndContinue, queue.CauseUnknown, 30 * time.Second},
		{"actor state unknown, not silent", obs(queue.ActorUnknown, time.Minute, "", 1), queue.ActionNone, "", 0},
		{"third attempt used: give up with the cause", obs(queue.ActorCrashed, time.Second, "oom-kill event", 3), queue.ActionGiveUp, queue.CauseMemoryLimit, 0},
		{"silent on the last attempt", obs(queue.ActorAlive, time.Hour, "", 3), queue.ActionGiveUp, queue.CauseSilent, 0},
		{"alive and active needs no attempts left", obs(queue.ActorAlive, time.Minute, "", 3), queue.ActionNone, "", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := queue.Decide(tc.in)
			if got.Action != tc.action || got.Cause != tc.cause || got.RetryAfter != tc.retry {
				t.Fatalf("Decide = %+v, want %s %q after %s", got, tc.action, tc.cause, tc.retry)
			}
			if got.Action != queue.ActionNone && got.Reason == "" {
				t.Error("a decision to act needs its reason in words")
			}
		})
	}
}

func TestDecide_MemoryLimitOnlyWhenTheCrashTextProvesIt(t *testing.T) {
	for _, text := range []string{"OOMKilled", "Reason: OOMKilled, exit code 137", "Out of memory: Killed process 42", "memory cgroup out of memory"} {
		if c := queue.Decide(obs(queue.ActorCrashed, 0, text, 1)).Cause; c != queue.CauseMemoryLimit {
			t.Errorf("%q: cause %q", text, c)
		}
	}
	for _, text := range []string{"", "exit status 137", "killed", "memory", "Error", "panic: runtime error"} {
		if c := queue.Decide(obs(queue.ActorCrashed, 0, text, 1)).Cause; c != queue.CauseCrashed {
			t.Errorf("%q: cause %q, want crashed", text, c)
		}
	}
	if c := queue.Decide(obs(queue.ActorAlive, time.Hour, "OOMKilled", 1)).Cause; c != queue.CauseSilent {
		t.Errorf("crash text of an alive actor must not set a cause: %q", c)
	}
}

func TestContinueMessage_SaysWhatHappenedCauseLastToolFilesAndNoRepeats(t *testing.T) {
	msg := queue.ContinueMessage(queue.ContinueInfo{Cause: queue.CauseMemoryLimit, Attempt: 2, CrashMessage: "OOMKilled", LastTool: "bash: git push origin kagent/fix"})
	for _, want := range []string{
		"interrupted",                      // what happened
		"memory limit",                     // the likely cause, in words
		"OOMKilled",                        // the evidence
		"bash: git push origin kagent/fix", // the last tool call
		"check the state of the files",
		"Do not repeat",
		"push", "comment",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	none := queue.ContinueMessage(queue.ContinueInfo{Cause: queue.CauseSilent})
	if !strings.Contains(none, "no tool call") || !strings.Contains(none, "silent") {
		t.Errorf("message without a tool call:\n%s", none)
	}
	if strings.ContainsAny(msg, "\u2014\u2019\u201c\u201d\u2192") {
		t.Error("message has decorative characters")
	}
}

func startRun(t *testing.T, e *env, d *queue.Dispatcher) queue.Run {
	t.Helper()
	r := e.enqueue(t, queue.EnqueueInput{Agent: impl, GroupKey: "G", Hold: noHold}).Run
	e.step(t, d)
	got := e.get(t, r.ID)
	if got.State != queue.StateRunning {
		t.Fatalf("run = %+v", got)
	}
	return got
}

func TestRecover_CrashRevertsThenContinuesInTheSameSessionWithoutCountingAgain(t *testing.T) {
	policy := queue.Policy{Quotas: map[string]queue.Quota{impl: {Max: 1, Window: time.Hour}}}
	e := newEnv(t, policy)
	caps, starter := &fakeCapacity{}, newStarter()
	d := e.dispatcher(caps, starter)
	run := startRun(t, e, d)

	dec, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t), Actor: queue.ActorCrashed,
		CrashMessage: "container worker: OOMKilled", LastTool: "bash: go test ./..."})
	if err != nil || dec.Action != queue.ActionRevertAndContinue || dec.Cause != queue.CauseMemoryLimit {
		t.Fatalf("decision = %+v (%v)", dec, err)
	}
	got := e.get(t, run.ID)
	if got.State != queue.StateRecovering || got.Recovery == nil || got.Recovery.Action != queue.ActionRevertAndContinue || got.ContinueSessionID != run.SessionID {
		t.Fatalf("run = %+v", got)
	}
	atts, _ := e.svc.Attempts(t.Context(), run.ID)
	if len(atts) != 1 || atts[0].State != "ended" || atts[0].Cause != queue.CauseMemoryLimit || atts[0].EndReason != "revert_and_continue" {
		t.Fatalf("attempts = %+v", atts)
	}
	if !strings.Contains(got.ContinueMessage, "bash: go test ./...") || !strings.Contains(got.ContinueMessage, "memory limit") {
		t.Fatalf("continue message = %q", got.ContinueMessage)
	}

	// The watcher has reverted the session; the run goes back into the queue after the backoff.
	back, err := e.svc.Recovered(t.Context(), actor, run.ID)
	if err != nil || back.State != queue.StateQueued {
		t.Fatalf("recovered = %+v (%v)", back, err)
	}
	e.step(t, d)
	if r := e.get(t, run.ID); r.State != queue.StateQueued || r.WaitReason.Code != queue.WaitRetryBackoff || r.WaitReason.Until == nil {
		t.Fatalf("before the backoff = %+v", r)
	}
	e.clock.Advance(time.Minute)
	e.step(t, d)
	got = e.get(t, run.ID)
	if got.State != queue.StateRunning || got.Attempt != 2 {
		t.Fatalf("after the backoff = %+v", got)
	}
	msg := fmt.Sprintf("run/%d/2", run.ID)
	seen := starter.runs[msg]
	if seen.ContinueSessionID != run.SessionID || !strings.Contains(seen.ContinueMessage, "check the state of the files") {
		t.Fatalf("Start saw %+v", seen)
	}
	if atts, _ = e.svc.Attempts(t.Context(), run.ID); len(atts) != 2 || atts[1].Kind != queue.AttemptRecover || atts[1].MessageID != msg {
		t.Fatalf("attempts = %+v", atts)
	}
	if n := e.count(t, "SELECT count(*) FROM quotas"); n != 1 {
		t.Fatalf("quota rows = %d: a recovery must not count the run again", n)
	}
}

func TestRecover_SilentAliveRunIsCancelledThenContinuedAndRecentActivityChangesNothing(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	d := e.dispatcher(&fakeCapacity{}, newStarter())
	run := startRun(t, e, d)
	before := len(e.events(t))
	dec, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t).Add(-time.Minute), Actor: queue.ActorAlive})
	if err != nil || dec.Action != queue.ActionNone {
		t.Fatalf("recent activity: %+v (%v)", dec, err)
	}
	if e.get(t, run.ID).State != queue.StateRunning || len(e.events(t)) != before {
		t.Fatal("a none decision must change nothing")
	}
	dec, err = e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t).Add(-21 * time.Minute), Actor: queue.ActorAlive})
	if err != nil || dec.Action != queue.ActionCancelAndContinue || dec.Cause != queue.CauseSilent {
		t.Fatalf("silent: %+v (%v)", dec, err)
	}
	if e.get(t, run.ID).State != queue.StateRecovering {
		t.Fatal("the run should be recovering")
	}
}

func TestRecover_AfterTheLastAttemptTheRunFailsWithTheCauseAndNeedsAPerson(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	d := e.dispatcher(&fakeCapacity{}, newStarter())
	run := startRun(t, e, d)
	for attempt := 1; attempt < 3; attempt++ {
		if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t), Actor: queue.ActorCrashed, CrashMessage: "exit status 2"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Recovered(t.Context(), actor, run.ID); err != nil {
			t.Fatal(err)
		}
		e.clock.Advance(10 * time.Minute)
		e.step(t, d)
		if got := e.get(t, run.ID); got.State != queue.StateRunning || got.Attempt != attempt+1 {
			t.Fatalf("attempt %d: %+v", attempt+1, got)
		}
	}
	dec, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t), Actor: queue.ActorCrashed, CrashMessage: "exit status 2"})
	if err != nil || dec.Action != queue.ActionGiveUp || dec.Cause != queue.CauseCrashed {
		t.Fatalf("decision = %+v (%v)", dec, err)
	}
	got := e.get(t, run.ID)
	if got.State != queue.StateFailed || got.Outcome == nil || got.Outcome.Code != "gave_up" || got.Outcome.Cause != queue.CauseCrashed || got.FinishedAt == nil {
		t.Fatalf("run = %+v", got)
	}
	if atts, _ := e.svc.Attempts(t.Context(), run.ID); len(atts) != 3 || atts[2].State != "ended" {
		t.Fatalf("attempts = %+v", atts)
	}
}

func TestRecover_OnlyARunningRunCanBeRecovered(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	r := e.enqueue(t, queue.EnqueueInput{}).Run
	if _, err := e.svc.Recover(t.Context(), actor, r.ID, queue.RecoverInput{Actor: queue.ActorCrashed}); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("queued run: %v", err)
	}
	if _, err := e.svc.Recovered(t.Context(), actor, r.ID); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("Recovered on a queued run: %v", err)
	}
	if _, err := e.svc.Recover(t.Context(), actor, 999, queue.RecoverInput{}); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("missing run: %v", err)
	}
}

func TestRecover_ARunThatWaitsForAPersonIsRecoveredOnlyWhenItsSessionIsLostOrKagentFailsAboutItAlone(t *testing.T) {
	for _, state := range []queue.State{queue.StateWaitingInput, queue.StateWaitingApproval} {
		for _, tc := range []struct {
			name    string
			in      queue.RecoverInput
			recover bool
		}{
			{"silent but alive", queue.RecoverInput{Actor: queue.ActorAlive}, false},
			{"actor unknown", queue.RecoverInput{Actor: queue.ActorUnknown}, false},
			{"session gone", queue.RecoverInput{Actor: queue.ActorGone}, true},
			{"crashed", queue.RecoverInput{Actor: queue.ActorCrashed, CrashMessage: "exit status 1"}, true},
			{"kagent answers about others but not about it", queue.RecoverInput{Actor: queue.ActorUnknown, SessionFailing: true}, true},
		} {
			t.Run(string(state)+"/"+tc.name, func(t *testing.T) {
				e := newEnv(t, queue.Policy{})
				run := startRun(t, e, e.dispatcher(&fakeCapacity{}, newStarter()))
				e.force(t, run.ID, state, run.SessionID)
				_, err := e.svc.Recover(t.Context(), actor, run.ID, tc.in)
				got := e.get(t, run.ID)
				if tc.recover {
					if err != nil || got.State != queue.StateRecovering {
						t.Fatalf("run = %+v, err %v", got, err)
					}
					return
				}
				if !errors.Is(err, queue.ErrConflict) || got.State != state {
					t.Fatalf("run = %+v, err %v", got, err)
				}
			})
		}
	}
}

func TestRecoverFailed_TriesGetLongerPausesThenTheRunWaitsForAConfirmedStopAndEndsFailed(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	starter := newStarter()
	d := e.dispatcher(&fakeCapacity{}, starter)
	run := startRun(t, e, d)
	if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t), Actor: queue.ActorCrashed, CrashMessage: "OOMKilled"}); err != nil {
		t.Fatal(err)
	}
	last := time.Duration(0)
	for try := 1; try < 5; try++ {
		gaveUp, err := e.svc.RecoverFailed(t.Context(), actor, run.ID, errors.New("kagent unavailable"))
		got := e.get(t, run.ID)
		if err != nil || gaveUp || got.State != queue.StateRecovering || got.Recovery.Tries != try || got.Recovery.NextTry == nil {
			t.Fatalf("try %d: run %+v, gaveUp %v, err %v", try, got, gaveUp, err)
		}
		pause := got.Recovery.NextTry.Sub(e.dbNow(t))
		if pause <= last {
			t.Fatalf("try %d: pause %s did not grow from %s", try, pause, last)
		}
		last = pause
	}
	gaveUp, err := e.svc.RecoverFailed(t.Context(), actor, run.ID, errors.New("kagent unavailable"))
	got := e.get(t, run.ID)
	if err != nil || !gaveUp || got.State != queue.StateRecovering || got.CancelRequestedAt == nil || got.Outcome != nil ||
		got.WaitReason == nil || got.WaitReason.Code != queue.WaitStopNotConfirmed || !strings.Contains(got.WaitReason.Message, "kagent unavailable") ||
		!strings.Contains(got.WaitReason.Message, "reverted") || got.LastStopError == "" {
		t.Fatalf("run = %+v", got)
	}
	starter.stopErr = errBoom
	e.step(t, d)
	if got := e.get(t, run.ID); got.State != queue.StateRecovering || got.Outcome != nil {
		t.Fatalf("a stop that failed must keep the run and its slot: %+v", got)
	}
	starter.stopErr = nil
	e.clock.Advance(time.Hour)
	e.step(t, d)
	got = e.get(t, run.ID)
	if got.State != queue.StateFailed || got.Outcome.Code != "recovery_failed" || got.Outcome.Cause != queue.CauseMemoryLimit ||
		!strings.Contains(got.Outcome.Message, "kagent unavailable") || !strings.Contains(got.Outcome.Message, "reverted") {
		t.Fatalf("after the stop was confirmed: %+v", got)
	}
}

func TestRecoverFailed_OnlyReachableTimeEndsItAndThenEvenWithFewTries(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	run := startRun(t, e, e.dispatcher(&fakeCapacity{}, newStarter()))
	if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t), Actor: queue.ActorGone}); err != nil {
		t.Fatal(err)
	}
	k := e.kagent(t)
	k.outage(t, 72*time.Hour)
	gaveUp, err := e.svc.RecoverFailed(t.Context(), actor, run.ID, errors.New("kagent says no"))
	if got := e.get(t, run.ID); err != nil || gaveUp || got.State != queue.StateRecovering || got.CancelRequestedAt != nil {
		t.Fatalf("after three days without kagent: run = %+v, err %v", got, err)
	}
	e.clock.Advance(queue.DefaultPolicy().Recovery.SideFor + time.Second)
	gaveUp, err = e.svc.RecoverFailed(t.Context(), actor, run.ID, errors.New("kagent says no"))
	if got := e.get(t, run.ID); err != nil || !gaveUp || got.CancelRequestedAt == nil || got.WaitReason == nil || got.WaitReason.Code != queue.WaitStopNotConfirmed {
		t.Fatalf("run = %+v, err %v", got, err)
	}
}

func TestRecoverFailed_NeverEndsARunWhoseCancelIsNotConfirmed(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	run := startRun(t, e, e.dispatcher(&fakeCapacity{}, newStarter()))
	if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t).Add(-time.Hour), Actor: queue.ActorAlive}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	for range queue.DefaultPolicy().Recovery.SideTries + 2 {
		e.clock.Advance(time.Hour)
		if gaveUp, err := e.svc.RecoverFailed(t.Context(), actor, run.ID, errBoom); err != nil || gaveUp {
			t.Fatalf("gave up %v, %v: the dispatcher owns the stop of a cancelled run", gaveUp, err)
		}
	}
}

func TestRecover_SilenceCountsReachableTimeOnly(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	run := startRun(t, e, e.dispatcher(&fakeCapacity{}, newStarter()))
	k := e.kagent(t)
	last := e.dbNow(t)
	look := func() queue.Decision {
		t.Helper()
		dec, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: last, Actor: queue.ActorAlive})
		if err != nil {
			t.Fatal(err)
		}
		return dec
	}
	e.clock.Advance(10 * time.Minute)
	k.see(t, false) // the leader looked all the time
	k.outage(t, 72*time.Hour)
	if dec := look(); dec.Action != queue.ActionNone {
		t.Fatalf("after the outage = %+v", dec)
	}
	e.clock.Advance(9 * time.Minute)
	if dec := look(); dec.Action != queue.ActionNone {
		t.Fatalf("after 19 reachable minutes = %+v", dec)
	}
	e.clock.Advance(2 * time.Minute)
	if dec := look(); dec.Action != queue.ActionCancelAndContinue || dec.Cause != queue.CauseSilent || !strings.Contains(dec.Reason, "21m") {
		t.Fatalf("after 21 reachable minutes = %+v", dec)
	}
}

func TestRecover_ACancelledRunIsNotRecoveredForItsSilence(t *testing.T) {
	e := newEnv(t, queue.Policy{Recovery: queue.RecoveryPolicy{MaxAttempts: 1}})
	run := startRun(t, e, e.dispatcher(&fakeCapacity{}, newStarter()))
	if _, err := e.svc.Cancel(t.Context(), actor, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t).Add(-time.Hour), Actor: queue.ActorAlive}); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("recover = %v", err)
	}
	if got := e.get(t, run.ID); got.State != queue.StateRunning {
		t.Fatalf("run = %+v: giving up would free the slot of an agent that may still work", got)
	}
}

func TestReopen_GivesARecoveringRunItsTurnBack(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	run := startRun(t, e, e.dispatcher(&fakeCapacity{}, newStarter()))
	if _, err := e.svc.Reopen(t.Context(), actor, run.ID); !errors.Is(err, queue.ErrConflict) {
		t.Fatalf("reopen of a running run = %v", err)
	}
	if _, err := e.svc.Recover(t.Context(), actor, run.ID, queue.RecoverInput{LastActivity: e.dbNow(t).Add(-time.Hour), Actor: queue.ActorAlive}); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Reopen(t.Context(), actor, run.ID)
	if err != nil || got.State != queue.StateRunning || got.Recovery != nil || got.ContinueMessage != "" || got.Attempt != 1 {
		t.Fatalf("run = %+v, %v", got, err)
	}
	atts, _ := e.svc.Attempts(t.Context(), run.ID)
	if len(atts) != 1 || atts[0].State != "started" || atts[0].EndedAt != nil || atts[0].Cause != "" {
		t.Fatalf("attempts = %+v", atts)
	}
}
