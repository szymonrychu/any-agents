// Package queue is the durable run queue: runs that wait, are grouped, limited and started by the
// dispatcher, and recovered when they go silent or crash. The state is in Postgres, so a restart
// loses nothing.
package queue

import (
	"encoding/json"
	"errors"
	"time"
)

// State is where a run is in its life.
type State string

// The states of a run.
const (
	StateHeld            State = "held"
	StateQueued          State = "queued"
	StateStarting        State = "starting"
	StateRunning         State = "running"
	StateWaitingApproval State = "waiting_approval"
	StateWaitingInput    State = "waiting_input"
	StateRecovering      State = "recovering"
	StateSucceeded       State = "succeeded"
	StateFailed          State = "failed"
	StateCancelled       State = "cancelled"
)

// Terminal reports whether no more work happens in the state.
func (s State) Terminal() bool {
	return s == StateSucceeded || s == StateFailed || s == StateCancelled
}

// Active reports whether the run holds a session: it is being started, works, waits for a
// person, or is being recovered.
func (s State) Active() bool {
	switch s {
	case StateStarting, StateRunning, StateWaitingApproval, StateWaitingInput, StateRecovering:
		return true
	}
	return false
}

// WaitCode is why a waiting run has not started.
type WaitCode string

// The wait codes. The dispatcher checks them in the order of CheckOrder.
const (
	WaitHeldGrouping      WaitCode = "held_grouping"
	WaitNotBefore         WaitCode = "not_before"
	WaitPaused            WaitCode = "paused"
	WaitAgentNotReady     WaitCode = "agent_not_ready"
	WaitNoSlot            WaitCode = "no_slot"
	WaitSessionTooLarge   WaitCode = "session_too_large"
	WaitAgentLimit        WaitCode = "agent_limit"
	WaitQuota             WaitCode = "quota"
	WaitGroupBusy         WaitCode = "group_busy"
	WaitKagentUnavailable WaitCode = "kagent_unavailable"
	WaitRetryBackoff      WaitCode = "retry_backoff"
	// WaitStopNotConfirmed: a cancelled run keeps its slot, because stopping its session has failed for
	// too long and the agent may still work. It needs a person.
	WaitStopNotConfirmed WaitCode = "stop_not_confirmed"
)

// CheckOrder is the order in which the dispatcher checks a run; the first failure is stored.
var CheckOrder = []WaitCode{WaitPaused, WaitNotBefore, WaitAgentNotReady, WaitGroupBusy, WaitAgentLimit,
	WaitQuota, WaitSessionTooLarge, WaitNoSlot}

// WaitReason says why a run waits, in words for a person. Since is when this reason began; Until,
// when it is known, is when it ends.
type WaitReason struct {
	Code    WaitCode        `json:"code"`
	Message string          `json:"message"`
	Since   time.Time       `json:"since"`
	Until   *time.Time      `json:"until,omitempty"`
	Details json.RawMessage `json:"details,omitempty"`
}

// Cause is why an attempt ended badly.
type Cause string

// The causes.
const (
	CauseMemoryLimit Cause = "memory_limit"
	CauseCrashed     Cause = "crashed"
	CauseSilent      Cause = "silent"
	CauseWorkerLost  Cause = "worker_lost"
	CauseTimeout     Cause = "timeout"
	CauseUnknown     Cause = "unknown"
	CauseStopped     Cause = "stopped"
)

// Outcome is how a finished run ended.
type Outcome struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Cause   Cause  `json:"cause,omitempty"`
}

// Recovery is what the console decided about a run that went wrong, kept while it recovers.
type Recovery struct {
	Action  Action     `json:"action"`
	Cause   Cause      `json:"cause"`
	At      time.Time  `json:"at"`
	RetryAt *time.Time `json:"retry_at,omitempty"`
	// Tries counts the failed tries of the revert or cancel; LastError is the masked error of the
	// last one and NextTry when the watcher may try again.
	Tries     int        `json:"tries,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	NextTry   *time.Time `json:"next_try,omitempty"`
	// Failed is set when the tries are used up: the run waits for a confirmed stop and then ends with it.
	Failed *Outcome `json:"failed,omitempty"`
}

// Run is one piece of agent work.
type Run struct {
	ID                int64       `json:"id" db:"id"`
	Title             string      `json:"title" db:"title"`
	Agent             string      `json:"agent" db:"agent"`
	Source            string      `json:"source" db:"source"`
	SourceRef         string      `json:"source_ref" db:"source_ref"`
	State             State       `json:"state" db:"state"`
	Priority          int         `json:"priority" db:"priority"`
	GroupKey          string      `json:"group_key" db:"group_key"`
	Prompt            string      `json:"prompt" db:"prompt"`
	Project           string      `json:"project,omitempty" db:"project"`
	ProjectID         string      `json:"project_id,omitempty" db:"project_id"`
	WaitReason        *WaitReason `json:"wait_reason,omitempty" db:"wait_reason"`
	SessionID         string      `json:"session_id,omitempty" db:"session_id"`
	ParentRunID       *int64      `json:"parent_run_id,omitempty" db:"parent_run_id"`
	ParentSessionID   string      `json:"parent_session_id,omitempty" db:"parent_session_id"`
	ContinueSessionID string      `json:"continue_session_id,omitempty" db:"continue_session_id"`
	ContinueMessage   string      `json:"continue_message,omitempty" db:"continue_message"`
	Attempt           int         `json:"attempt" db:"attempt"`
	MaxAttempts       int         `json:"max_attempts" db:"max_attempts"`
	CreatedBy         string      `json:"created_by" db:"created_by"`
	CreatedAt         time.Time   `json:"created_at" db:"created_at"`
	QueuedAt          time.Time   `json:"queued_at" db:"queued_at"`
	StartedAt         *time.Time  `json:"started_at,omitempty" db:"started_at"`
	FinishedAt        *time.Time  `json:"finished_at,omitempty" db:"finished_at"`
	Outcome           *Outcome    `json:"outcome,omitempty" db:"outcome"`
	EventCount        int         `json:"event_count" db:"event_count"`
	HoldUntil         *time.Time  `json:"hold_until,omitempty" db:"hold_until"`
	HoldMaxUntil      *time.Time  `json:"-" db:"hold_max_until"`
	NotBefore         *time.Time  `json:"not_before,omitempty" db:"not_before"`
	NotAfter          *time.Time  `json:"-" db:"not_after"`
	RetryUntil        *time.Time  `json:"-" db:"retry_until"`
	RetryCode         string      `json:"-" db:"retry_code"`
	Pool              string      `json:"-" db:"pool"`
	SlotUntil         *time.Time  `json:"-" db:"slot_until"`
	LeaseOwner        string      `json:"-" db:"lease_owner"`
	LeaseUntil        *time.Time  `json:"-" db:"lease_until"`
	Recovery          *Recovery   `json:"recovery,omitempty" db:"recovery"`
	CancelRequestedAt *time.Time  `json:"cancel_requested_at,omitempty" db:"cancel_requested_at"`
	Refusals          int         `json:"refusals,omitempty" db:"refusals"`
	LastRefusal       string      `json:"last_refusal,omitempty" db:"last_refusal"`
	StopFailures      int         `json:"-" db:"stop_failures"`
	StopRetryUntil    *time.Time  `json:"-" db:"stop_retry_until"`
	LastStopError     string      `json:"-" db:"last_stop_error"`
	StopFailingSince  *time.Time  `json:"-" db:"stop_failing_since"`
	UpdatedAt         time.Time   `json:"-" db:"updated_at"`
}

const runCols = `id, title, agent, source, source_ref, state, priority, group_key, prompt, wait_reason, session_id,
	parent_run_id, parent_session_id, continue_session_id, continue_message, attempt, max_attempts, created_by,
	created_at, queued_at, started_at, finished_at, outcome, event_count, hold_until, hold_max_until, not_before, not_after,
	retry_until, retry_code, pool, slot_until, lease_owner, lease_until, recovery, cancel_requested_at, refusals, last_refusal, stop_failures, stop_retry_until, last_stop_error, stop_failing_since, project, COALESCE(project_id, '') AS project_id, updated_at`

// RunEvent is one thing that joined a run: the first event, and every later one of its group.
type RunEvent struct {
	ID         int64     `json:"id" db:"id"`
	RunID      int64     `json:"run_id" db:"run_id"`
	Kind       string    `json:"kind" db:"kind"`
	Ref        string    `json:"ref" db:"ref"`
	Summary    string    `json:"summary" db:"summary"`
	DeliveryID *int64    `json:"delivery_id,omitempty" db:"delivery_id"`
	At         time.Time `json:"at" db:"at"`
}

// AttemptKind is what an attempt does with the session.
type AttemptKind string

// The attempt kinds.
const (
	AttemptStart    AttemptKind = "start"
	AttemptContinue AttemptKind = "continue"
	AttemptRecover  AttemptKind = "recover"
)

// Attempt is one try to run a run. Its MessageID is fixed when the row is made.
type Attempt struct {
	Number    int         `json:"number" db:"number"`
	Kind      AttemptKind `json:"kind" db:"kind"`
	MessageID string      `json:"message_id" db:"message_id"`
	State     string      `json:"state" db:"state"`
	SessionID string      `json:"session_id" db:"session_id"`
	TurnID    string      `json:"turn_id" db:"turn_id"`
	StartedAt *time.Time  `json:"started_at,omitempty" db:"started_at"`
	EndedAt   *time.Time  `json:"ended_at,omitempty" db:"ended_at"`
	EndReason string      `json:"end_reason" db:"end_reason"`
	Cause     Cause       `json:"cause,omitempty" db:"cause"`
	Detail    string      `json:"detail" db:"detail"`
}

const attemptCols = `number, kind, message_id, state, session_id, turn_id, started_at, ended_at, end_reason, cause, detail`

// Errors of the queue. Callers match them with errors.Is.
var (
	ErrNotFound = errors.New("run not found")
	// ErrConflict means the run is not in a state that allows the call.
	ErrConflict = errors.New("run is in the wrong state for this call")
	// ErrInvalid means the call is malformed.
	ErrInvalid = errors.New("invalid request")
	// ErrLeaseLost means another dispatcher owns the run now.
	ErrLeaseLost = errors.New("lease lost")
)

// Action is what the recovery decides to do with a run.
type Action string

// The actions of the recovery decision.
const (
	ActionNone              Action = "none"
	ActionRevertAndContinue Action = "revert_and_continue"
	ActionCancelAndContinue Action = "cancel_and_continue"
	ActionGiveUp            Action = "give_up"
)
