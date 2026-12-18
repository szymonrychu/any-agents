package queue

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/store"
)

// ActorState is what the watcher found out about the worker that runs the session.
type ActorState string

// The actor states.
const (
	ActorAlive   ActorState = "alive"
	ActorCrashed ActorState = "crashed"
	ActorGone    ActorState = "gone" // the worker is not there any more
	ActorUnknown ActorState = "unknown"
)

// Observation is the input of Decide.
type Observation struct {
	Now time.Time
	// LastActivity is the time of the last event of the session; the zero time counts as silent.
	LastActivity time.Time
	// Unreachable is how much of the time since LastActivity the agent platform could not be
	// reached: it is nobody's silence.
	Unreachable  time.Duration
	Actor        ActorState
	CrashMessage string
	// Attempts is the number of attempts made so far, the running one included.
	Attempts int
	Policy   RecoveryPolicy
}

// Decision is the output of Decide.
type Decision struct {
	Action Action
	// Cause is set when Action is not none.
	Cause Cause
	// RetryAfter is how long to wait before the next attempt, for the two continue actions.
	RetryAfter time.Duration
	// Reason is the decision in words for a person.
	Reason string
}

// Decide is the recovery state machine as a pure function. A crashed or lost worker is reverted at
// once; a worker that is alive, or of which nothing is known, is cancelled when it has been silent
// for the policy's SilentAfter. When no attempt is left, the run is given up with the cause.
func Decide(in Observation) Decision {
	silence := in.Now.Sub(in.LastActivity) - in.Unreachable
	silent := in.LastActivity.IsZero() || silence >= in.Policy.SilentAfter
	var action Action
	var cause Cause
	var reason string
	switch in.Actor {
	case ActorCrashed:
		action, cause, reason = ActionRevertAndContinue, CrashCause(in.CrashMessage), "the session crashed"
		if in.CrashMessage != "" {
			reason += ": " + in.CrashMessage
		}
	case ActorGone:
		action, cause, reason = ActionRevertAndContinue, CauseWorkerLost, "the worker of the session is gone"
	default:
		if !silent {
			return Decision{Action: ActionNone}
		}
		action, cause = ActionCancelAndContinue, CauseSilent
		if in.Actor != ActorAlive {
			cause = CauseUnknown
		}
		reason = fmt.Sprintf("no event for %s (limit %s)", silence.Round(time.Second), in.Policy.SilentAfter)
		if in.LastActivity.IsZero() {
			reason = "no event was ever seen from the session"
		}
	}
	if in.Attempts >= in.Policy.MaxAttempts {
		return Decision{Action: ActionGiveUp, Cause: cause, Reason: fmt.Sprintf("%s; %d of %d attempts used", reason, in.Attempts, in.Policy.MaxAttempts)}
	}
	return Decision{Action: action, Cause: cause, RetryAfter: in.Policy.Backoff * time.Duration(in.Attempts), Reason: reason}
}

// CrashCause is memory_limit only when the text proves a memory kill.
func CrashCause(text string) Cause {
	lower := strings.ToLower(text)
	for _, proof := range []string{"oomkilled", "out of memory", "oom-kill"} {
		if strings.Contains(lower, proof) {
			return CauseMemoryLimit
		}
	}
	return CauseCrashed
}

// ContinueInfo is what the continue message tells the agent.
type ContinueInfo struct {
	Cause        Cause
	Attempt      int // the number of the attempt that was interrupted
	CrashMessage string
	LastTool     string
}

var causeText = map[Cause]string{
	CauseMemoryLimit: "the session hit its memory limit",
	CauseCrashed:     "the session crashed",
	CauseSilent:      "the session went silent and was cancelled",
	CauseWorkerLost:  "the worker that ran the session was lost",
	CauseTimeout:     "the session ran out of time",
	CauseUnknown:     "the session stopped for a reason that is not known",
}

// ContinueMessage is the text that continues an interrupted session: what happened, the likely
// cause, the last tool call seen, to check the files first, and not to repeat what is done.
func ContinueMessage(in ContinueInfo) string {
	cause, ok := causeText[in.Cause]
	if !ok {
		cause = causeText[CauseUnknown]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Your previous attempt (attempt %d) was interrupted before it finished. Likely cause: %s.", max(in.Attempt, 1), cause)
	if in.CrashMessage != "" {
		fmt.Fprintf(&b, " Evidence: %s.", cut(in.CrashMessage, 500))
	}
	if in.LastTool != "" {
		fmt.Fprintf(&b, "\n\nThe last tool call seen was: %s", cut(in.LastTool, 500))
	} else {
		b.WriteString("\n\nThere was no tool call to see before the interruption.")
	}
	b.WriteString("\n\nBefore you go on, check the state of the files in your workspace (git status, git log, git diff) and what already exists " +
		"on the forge, because the last step may or may not have finished. Do not repeat outward actions that are already " +
		"finished, such as a push, a pull request, a comment or a review: look first and do only what is missing. Then continue with the task.")
	return b.String()
}

func cut(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "..."
}

// RecoverInput is what the watcher saw of a running run.
type RecoverInput struct {
	LastActivity time.Time
	Actor        ActorState
	CrashMessage string
	// LastTool is the last tool call seen, as text for the continue message.
	LastTool string
	// SessionFailing says that for longer than the policy allows the agent platform has answered about
	// other sessions, but with errors about this one. It lets a run that waits for a person be
	// recovered: nobody can answer the question of a session that cannot be read. A platform that
	// does not answer at all is an outage, and an outage never comes here.
	SessionFailing bool
}

// Recover decides what to do with a running run and stores it. For a continue action the run
// becomes recovering, its attempt ends with the cause, and the continue message is stored; the
// watcher then reverts or cancels the session and calls Recovered. When the attempts are used up
// the run fails with the cause and shows under "needs you". With nothing to do it writes nothing.
func (s *Service) Recover(ctx context.Context, actor store.Actor, id int64, in RecoverInput, also ...Also) (Decision, error) {
	var dec Decision
	in.CrashMessage, in.LastTool = s.safe(in.CrashMessage), s.safe(in.LastTool)
	_, err := s.change(ctx, actor, id, also, func(tx pgx.Tx, r Run, now time.Time) error {
		waiting := r.State == StateWaitingInput || r.State == StateWaitingApproval
		// A run that waits for a person is silent by nature: only a lost session, or one that cannot
		// be read, can recover it. One that is being cancelled is the dispatcher's to stop: giving it
		// up for its silence would free the slot of an agent that may still work.
		lost := in.Actor == ActorGone || in.Actor == ActorCrashed
		if (r.State != StateRunning && (!waiting || !lost && !in.SessionFailing)) || (r.CancelRequestedAt != nil && !lost) {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, r.State)
		}
		var unreachable time.Duration
		if !in.LastActivity.IsZero() {
			reachable, err := reach.Since(ctx, tx, in.LastActivity, now)
			if err != nil {
				return err
			}
			unreachable = now.Sub(in.LastActivity) - reachable
		}
		dec = Decide(Observation{Now: now, LastActivity: in.LastActivity, Unreachable: unreachable, Actor: in.Actor, CrashMessage: in.CrashMessage,
			Attempts: r.Attempt, Policy: s.Policy().Recovery})
		if dec.Action == ActionNone {
			return errNoChange
		}
		if _, err := tx.Exec(ctx, "UPDATE run_attempts SET cause = $3, detail = $4 WHERE run_id = $1 AND number = $2",
			id, r.Attempt, string(dec.Cause), cut(strings.TrimSpace(in.CrashMessage+" "+dec.Reason), 2000)); err != nil {
			return err
		}
		if dec.Action == ActionGiveUp {
			return finish(ctx, tx, id, StateFailed, Outcome{Code: "gave_up", Message: dec.Reason, Cause: dec.Cause}, now)
		}
		if _, err := tx.Exec(ctx, "UPDATE run_attempts SET state = 'ended', ended_at = $3, end_reason = $4 WHERE run_id = $1 AND number = $2",
			id, r.Attempt, now, string(dec.Action)); err != nil {
			return err
		}
		retry := now.Add(dec.RetryAfter)
		rec := Recovery{Action: dec.Action, Cause: dec.Cause, At: now, RetryAt: &retry}
		msg := ContinueMessage(ContinueInfo{Cause: dec.Cause, Attempt: r.Attempt, CrashMessage: in.CrashMessage, LastTool: in.LastTool})
		_, err := tx.Exec(ctx, `UPDATE runs SET state = 'recovering', recovery = $2, continue_message = $3, continue_session_id = session_id,
			updated_at = $4 WHERE id = $1`, id, jsonArg(&rec), msg, now)
		return err
	})
	if err == errNoChange {
		return dec, nil
	}
	return dec, err
}

// Recovered puts a recovering run back in the queue, for the watcher to call after it has reverted
// or cancelled the session. The dispatcher continues the same session once the backoff is over.
func (s *Service) Recovered(ctx context.Context, actor store.Actor, id int64, also ...Also) (Run, error) {
	run, err := s.change(ctx, actor, id, also, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.State != StateRecovering || r.Recovery == nil {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, r.State)
		}
		if r.CancelRequestedAt != nil {
			return finishStopped(ctx, tx, r, Outcome{Code: "cancelled", Message: "cancelled on request while it was recovering"}, now)
		}
		_, err := tx.Exec(ctx, `UPDATE runs SET state = 'queued', retry_until = $2, retry_code = 'retry_backoff', wait_reason = NULL,
			lease_owner = '', lease_until = NULL, slot_until = NULL, updated_at = $3 WHERE id = $1`, id, r.Recovery.RetryAt, now)
		return err
	})
	if err == nil {
		s.Notify(ctx)
	}
	return run, err
}

// Reopen gives a recovering run the turn of its attempt back, for the watcher to call when it finds,
// before it reverts or cancels anything, that the turn has ended or asks a person after all.
func (s *Service) Reopen(ctx context.Context, actor store.Actor, id int64) (Run, error) {
	return s.change(ctx, actor, id, nil, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.State != StateRecovering {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, r.State)
		}
		if _, err := tx.Exec(ctx, `UPDATE run_attempts SET state = 'started', ended_at = NULL, end_reason = '', cause = '', detail = ''
			WHERE run_id = $1 AND number = $2`, id, r.Attempt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE runs SET state = 'running', recovery = NULL, continue_message = '', updated_at = $2 WHERE id = $1", id, now)
		return err
	})
}

// RecoverFailed records that the revert or cancel of a recovering run failed, with an answer of the
// agent platform: a try that could not reach it is no try and does not come here. The tries get
// longer pauses, and when the policy's tries or its reachable time are used up the run fails with the
// cause of the recovery and the last error. gaveUp is true then. The run does not end at once: nothing
// confirmed that the session stopped, so it goes to the state of an unconfirmed stop, keeps its slot,
// and the dispatcher ends it failed (recovery_failed) when a stop is confirmed. A run that is being
// cancelled is never given up here, because its session may still work: the dispatcher ends it.
func (s *Service) RecoverFailed(ctx context.Context, actor store.Actor, id int64, cause error, also ...Also) (gaveUp bool, err error) {
	text := cut(s.safe(cause.Error()), 500)
	_, err = s.change(ctx, actor, id, also, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.State != StateRecovering || r.Recovery == nil {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, r.State)
		}
		rec := *r.Recovery
		p := s.Policy().Recovery
		rec.Tries++
		rec.LastError = text
		spent, err := reach.Since(ctx, tx, rec.At, now)
		if err != nil {
			return err
		}
		if r.CancelRequestedAt == nil && (rec.Tries >= p.SideTries || spent >= p.SideFor) {
			gaveUp = true
			msg := fmt.Sprintf("the session could not be %s after %d tries over %s (cause: %s); last error: %s",
				sideWord(rec.Action), rec.Tries, spent.Round(time.Second), rec.Cause, text)
			rec.Failed = &Outcome{Code: "recovery_failed", Message: msg, Cause: rec.Cause}
			reason := &WaitReason{Code: WaitStopNotConfirmed, Since: now, Message: "Stop not confirmed: " + msg +
				". The session may still be running, so the run keeps its slot until the agent platform says that the session is gone or its turn is over, or until an admin releases the run"}
			_, err = tx.Exec(ctx, `UPDATE runs SET recovery = $2, cancel_requested_at = $3, last_stop_error = $4, stop_failing_since = $3, stop_failures = 0,
				stop_retry_until = NULL, wait_reason = $5, updated_at = $3 WHERE id = $1`, id, jsonArg(&rec), now, text, jsonArg(reason))
			return err
		}
		pause := p.SideBackoff
		for i := 1; i < rec.Tries && pause < p.SideBackoffMax; i++ {
			pause *= 2
		}
		next := now.Add(min(pause, p.SideBackoffMax))
		rec.NextTry = &next
		_, err = tx.Exec(ctx, "UPDATE runs SET recovery = $2, updated_at = $3 WHERE id = $1", id, jsonArg(&rec), now)
		return err
	})
	return gaveUp, err
}

func sideWord(a Action) string {
	if a == ActionRevertAndContinue {
		return "reverted"
	}
	return "cancelled"
}

// finishStopped ends a run whose session is confirmed stopped: cancelled, as the cancel is the reason,
// or failed with the outcome that the recovery gave up with.
func finishStopped(ctx context.Context, tx pgx.Tx, r Run, cancelled Outcome, now time.Time) error {
	if r.Recovery != nil && r.Recovery.Failed != nil {
		return finish(ctx, tx, r.ID, StateFailed, *r.Recovery.Failed, now)
	}
	return finish(ctx, tx, r.ID, StateCancelled, cancelled, now)
}
