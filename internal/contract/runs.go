package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// RunSource says what created a run.
type RunSource string

// The run sources.
const (
	SourceManual   RunSource = "manual"
	SourceWebhook  RunSource = "webhook"
	SourceSchedule RunSource = "schedule"
	SourceSession  RunSource = "session"
	SourceMatrix   RunSource = "matrix"
)

// RunState is where a run is in its life.
type RunState string

// The run states.
const (
	RunHeld            RunState = "held"
	RunQueued          RunState = "queued"
	RunStarting        RunState = "starting"
	RunRunning         RunState = "running"
	RunWaitingApproval RunState = "waiting_approval"
	RunWaitingInput    RunState = "waiting_input"
	RunRecovering      RunState = "recovering"
	RunSucceeded       RunState = "succeeded"
	RunFailed          RunState = "failed"
	RunCancelled       RunState = "cancelled"
)

// AttemptKind is how an attempt began.
type AttemptKind string

// The attempt kinds.
const (
	AttemptStart    AttemptKind = "start"
	AttemptContinue AttemptKind = "continue"
	AttemptRecover  AttemptKind = "recover"
)

// Outcome is how a run ended.
type Outcome struct {
	Code    string `json:"code" jsonschema:"machine-readable outcome"`
	Message string `json:"message" jsonschema:"the outcome for a person"`
	Cause   Cause  `json:"cause,omitempty" jsonschema:"why it ended badly, when it did"`
}

// Run is one piece of agent work.
type Run struct {
	ID                string      `json:"id" jsonschema:"run id"`
	Title             string      `json:"title" jsonschema:"short title"`
	Agent             AgentRef    `json:"agent" jsonschema:"the agent that does the work"`
	Source            RunSource   `json:"source" jsonschema:"what created the run"`
	SourceRef         string      `json:"source_ref" jsonschema:"the webhook, schedule or person that created it"`
	State             RunState    `json:"state" jsonschema:"where the run is in its life"`
	Priority          int         `json:"priority" jsonschema:"higher runs first among queued runs"`
	GroupKey          string      `json:"group_key" jsonschema:"runs with the same key never run at the same time"`
	Project           string      `json:"project" jsonschema:"free text that groups the session tree; defaults to the repository or the source"`
	ProjectID         string      `json:"project_id,omitempty" jsonschema:"the project of the agent that does the work"`
	Prompt            string      `json:"prompt" jsonschema:"what the agent is asked to do"`
	WaitReason        *WaitReason `json:"wait_reason,omitempty" jsonschema:"why it is not running, while it waits"`
	SessionID         string      `json:"session_id,omitempty" jsonschema:"the kagent session, once it started"`
	ParentRunID       string      `json:"parent_run_id,omitempty" jsonschema:"the run that asked for this one"`
	ParentSessionID   string      `json:"parent_session_id,omitempty" jsonschema:"the session that asked for this run"`
	ContinueSessionID string      `json:"continue_session_id,omitempty" jsonschema:"the session this run continues: a message queued for it"`
	Room              string      `json:"room,omitempty" jsonschema:"the any-messages room the session shares with the session that started it, in run_create only"`
	ApprovalID        string      `json:"approval_id,omitempty" jsonschema:"what a person has to decide while the run waits for one; in run_get and run_list only"`
	Attempt           int         `json:"attempt" jsonschema:"number of the current attempt"`
	MaxAttempts       int         `json:"max_attempts" jsonschema:"attempts allowed"`
	CreatedBy         Actor       `json:"created_by" jsonschema:"who created the run"`
	CreatedAt         time.Time   `json:"created_at" jsonschema:"creation time"`
	QueuedAt          time.Time   `json:"queued_at" jsonschema:"when it entered the queue"`
	StartedAt         *time.Time  `json:"started_at,omitempty" jsonschema:"when it started"`
	FinishedAt        *time.Time  `json:"finished_at,omitempty" jsonschema:"when it ended"`
	CancelRequestedAt *time.Time  `json:"cancel_requested_at,omitempty" jsonschema:"when someone asked to cancel; the run is still settling"`
	Outcome           *Outcome    `json:"outcome,omitempty" jsonschema:"how it ended"`
	EventCount        int         `json:"event_count" jsonschema:"number of events in the session so far"`
}

// Attempt is one try of a run.
type Attempt struct {
	Number    int         `json:"number" jsonschema:"1-based attempt number"`
	Kind      AttemptKind `json:"kind" jsonschema:"start, continue or recover"`
	SessionID string      `json:"session_id" jsonschema:"the session of the attempt"`
	TurnID    string      `json:"turn_id" jsonschema:"the turn of the attempt"`
	StartedAt time.Time   `json:"started_at" jsonschema:"start time"`
	EndedAt   *time.Time  `json:"ended_at,omitempty" jsonschema:"end time"`
	EndReason string      `json:"end_reason,omitempty" jsonschema:"machine-readable end reason"`
	Cause     Cause       `json:"cause,omitempty" jsonschema:"why it ended badly, when it did"`
	Detail    string      `json:"detail,omitempty" jsonschema:"free-text detail"`
}

// Quota is one rate or count limit.
type Quota struct {
	Key       string    `json:"key" jsonschema:"quota key"`
	Agent     *AgentRef `json:"agent,omitempty" jsonschema:"the agent it applies to; empty for a global quota"`
	Window    string    `json:"window" jsonschema:"window length as a duration, e.g. 24h"`
	Group     string    `json:"group,omitempty" jsonschema:"the group of runs it counts, for example a repository or an issue; the quota of one agent exists once per group"`
	Limit     int       `json:"limit" jsonschema:"runs allowed per window; 0 with unlimited true means no limit is set"`
	Unlimited bool      `json:"unlimited,omitempty" jsonschema:"no limit is set for the agent: runs are only counted"`
	Used      int       `json:"used" jsonschema:"runs used in the current window"`
	ResetsAt  time.Time `json:"resets_at" jsonschema:"when the current window ends"`
	Exhausted bool      `json:"exhausted" jsonschema:"used has reached limit"`
}

// RunDetail is a run with what belongs to it.
type RunDetail struct {
	Run        Run        `json:"run" jsonschema:"the run"`
	Attempts   []Attempt  `json:"attempts" jsonschema:"its attempts, oldest first"`
	Deliveries []Delivery `json:"deliveries" jsonschema:"the webhook deliveries that were joined into this run"`
	Quota      []Quota    `json:"quota" jsonschema:"the quotas that apply to it, with their usage"`
}

// RunListIn filters runs.
type RunListIn struct {
	ops.Page
	State             RunState  `json:"state,omitempty" jsonschema:"only runs in this state"`
	Agent             string    `json:"agent,omitempty" jsonschema:"only runs of this agent, as namespace/name"`
	Source            RunSource `json:"source,omitempty" jsonschema:"only runs from this source"`
	SourceRef         string    `json:"source_ref,omitempty" jsonschema:"only runs from this webhook, schedule or person"`
	GroupKey          string    `json:"group_key,omitempty" jsonschema:"only runs with this group key"`
	SessionID         string    `json:"session_id,omitempty" jsonschema:"only the run of this session"`
	ContinueSessionID string    `json:"continue_session_id,omitempty" jsonschema:"only the runs that continue this session: the messages queued for it"`
	Since             time.Time `json:"since,omitempty" jsonschema:"only runs created at or after this time"`
	ProjectID         string    `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// RunIDIn addresses one run.
type RunIDIn struct {
	ID string `json:"id" jsonschema:"run id"`
}

// RunCancelIn cancels a run.
type RunCancelIn struct {
	ID string `json:"id" jsonschema:"run id"`
	Why
}

// RunCreateIn creates a run.
type RunCreateIn struct {
	Agent           AgentRef  `json:"agent" jsonschema:"the agent that does the work"`
	Prompt          string    `json:"prompt" jsonschema:"what the agent is asked to do"`
	Title           string    `json:"title,omitempty" jsonschema:"short title; defaults to the start of the prompt"`
	Project         string    `json:"project,omitempty" jsonschema:"free text that groups the session tree"`
	ProjectID       string    `json:"project_id,omitempty" jsonschema:"the project the run is bound to; required for a global agent, which needs a write grant on it"`
	Priority        int       `json:"priority,omitempty" jsonschema:"higher runs first; default 0"`
	ParentSessionID string    `json:"parent_session_id,omitempty" jsonschema:"the session that asks for this run"`
	IdempotencyKey  string    `json:"idempotency_key,omitempty" jsonschema:"client generated; kept 24 h, the same key and input gives the same run"`
	NotBefore       time.Time `json:"not_before,omitempty" jsonschema:"do not start before this time"`
	Why
}

// RunFanoutIn starts the caller's own agent in one project.
type RunFanoutIn struct {
	ProjectID string    `json:"project_id" jsonschema:"the project to start the run in: not global, and one the caller holds a write grant on"`
	Since     time.Time `json:"since" jsonschema:"the start of the history the run looks at, as an RFC 3339 time"`
	Why
}

// RunMoveIn changes the priority of a queued run.
type RunMoveIn struct {
	ID       string `json:"id" jsonschema:"run id"`
	Priority int    `json:"priority" jsonschema:"the new priority; higher runs first"`
	Why
}

// QueueItem is one waiting run.
type QueueItem struct {
	Position          int         `json:"position" jsonschema:"1-based place in the order the runs will start"`
	RunID             string      `json:"run_id" jsonschema:"the run"`
	Title             string      `json:"title" jsonschema:"its title"`
	Agent             AgentRef    `json:"agent" jsonschema:"its agent"`
	Priority          int         `json:"priority" jsonschema:"its priority"`
	QueuedAt          time.Time   `json:"queued_at" jsonschema:"when it entered the queue"`
	WaitReason        *WaitReason `json:"wait_reason,omitempty" jsonschema:"why it waits, when something other than the order holds it"`
	ContinueSessionID string      `json:"continue_session_id,omitempty" jsonschema:"the session this run continues: a message queued for it"`
}

// PoolSlots is the slot use of one worker pool.
type PoolSlots struct {
	Namespace  string `json:"namespace" jsonschema:"namespace of the pool"`
	Name       string `json:"name" jsonschema:"name of the pool"`
	SlotsTotal int    `json:"slots_total" jsonschema:"sessions the pool can host"`
	SlotsUsed  int    `json:"slots_used" jsonschema:"sessions it hosts"`
	Note       string `json:"note,omitempty" jsonschema:"set when more runs hold a place than the pool reports: the pool shrank, or its size is not known"`
}

// QueueState is the queue as a whole.
type QueueState struct {
	Paused       bool           `json:"paused" jsonschema:"the whole queue is paused"`
	PausedAgents []AgentRef     `json:"paused_agents" jsonschema:"agents whose runs are held back"`
	PauseReason  string         `json:"pause_reason,omitempty" jsonschema:"why the queue was paused"`
	Counts       map[string]int `json:"counts" jsonschema:"number of runs per run state"`
	Waiting      []QueueItem    `json:"waiting" jsonschema:"the runs that wait, in the order they will start"`
	Slots        []PoolSlots    `json:"slots" jsonschema:"slot use per worker pool"`
}

// QueuePauseIn pauses the queue or one agent.
type QueuePauseIn struct {
	Agent  *AgentRef `json:"agent,omitempty" jsonschema:"pause only this agent; empty pauses everything"`
	Reason string    `json:"reason" jsonschema:"why, free text kept in the audit trail"`
}

// QueueResumeIn resumes the queue or one agent.
type QueueResumeIn struct {
	Agent *AgentRef `json:"agent,omitempty" jsonschema:"resume only this agent; empty resumes everything"`
	Why
}

// QueueClearIn cancels runs that have not finished.
type QueueClearIn struct {
	States    []RunState `json:"states,omitempty" jsonschema:"only runs in these states, any state that has not finished; empty means all of them"`
	SessionID string     `json:"session_id,omitempty" jsonschema:"only the runs of this session"`
	Why
}

// QueueClearOut counts what a clear did.
type QueueClearOut struct {
	Cancelled       int `json:"cancelled" jsonschema:"held and queued runs cancelled at once"`
	CancelRequested int `json:"cancel_requested" jsonschema:"active runs that got a cancel request"`
}

// QuotaResetIn resets one quota.
type QuotaResetIn struct {
	Key string `json:"key" jsonschema:"quota key"`
	Why
}

type QueueGetIn struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// QuotaListIn lists quotas.
type QuotaListIn struct {
	ops.Page
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}
