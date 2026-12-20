package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// ModuleID names a module of the console.
type ModuleID string

// The modules.
const (
	ModuleRAG      ModuleID = "rag"
	ModulePlugins  ModuleID = "plugins"
	ModuleSkills   ModuleID = "skills"
	ModuleSpecs    ModuleID = "specs"
	ModuleMessages ModuleID = "messages"
)

// ModuleStatus says how far a module is built.
type ModuleStatus string

// The module statuses.
const (
	ModulePlaceholder ModuleStatus = "placeholder"
	ModuleExternal    ModuleStatus = "external"
	ModuleNative      ModuleStatus = "native"
)

// KagentInfo is the state of the kagent the console talks to.
type KagentInfo struct {
	Version   string `json:"version" jsonschema:"kagent version, empty when unreachable"`
	Reachable bool   `json:"reachable" jsonschema:"kagent answers"`
}

// Module is a part of the console that may live elsewhere.
type Module struct {
	ID     ModuleID     `json:"id" jsonschema:"rag, skills, specs or messages"`
	Title  string       `json:"title" jsonschema:"name shown to a person"`
	Status ModuleStatus `json:"status" jsonschema:"placeholder, external or native"`
	URL    string       `json:"url,omitempty" jsonschema:"where an external module lives"`
}

// SystemInfo describes the service.
type SystemInfo struct {
	Name     string          `json:"name" jsonschema:"service name"`
	Version  string          `json:"version" jsonschema:"service version"`
	Kagent   KagentInfo      `json:"kagent" jsonschema:"the kagent it talks to"`
	Features map[string]bool `json:"features" jsonschema:"features that are switched on"`
	Modules  []Module        `json:"modules" jsonschema:"the modules and where each lives"`
}

// SessionInfo is the login session of the caller.
type SessionInfo struct {
	ExpiresAt *time.Time `json:"expires_at,omitempty" jsonschema:"when the login ends, if it does"`
	Renewable bool       `json:"renewable" jsonschema:"the login can be renewed"`
}

// Me is the caller.
type Me struct {
	Actor       Actor       `json:"actor" jsonschema:"who the caller is"`
	Roles       []ops.Role  `json:"roles" jsonschema:"viewer, operator, admin; none for an agent"`
	Operations  []string    `json:"operations" jsonschema:"names of the operations the caller may call"`
	Session     SessionInfo `json:"session" jsonschema:"the caller's login"`
	LastVisitAt *time.Time  `json:"last_visit_at,omitempty" jsonschema:"the last visit marked by this person"`
	ProjectID   string      `json:"project_id,omitempty" jsonschema:"the project the caller's session is bound to; only for an agent"`
}

// VisitMarkIn marks a visit.
type VisitMarkIn struct {
	At time.Time `json:"at" jsonschema:"the visit time"`
}

// Visit is the last visit of the caller.
type Visit struct {
	LastVisitAt time.Time `json:"last_visit_at" jsonschema:"the last visit as kept on the server"`
}

// AttentionKind says why something waits for a person.
type AttentionKind string

// The attention kinds.
const (
	AttentionApprovePush    AttentionKind = "approve_push"
	AttentionApproveTool    AttentionKind = "approve_tool"
	AttentionAnswerQuestion AttentionKind = "answer_question"
	AttentionApproveForge   AttentionKind = "approve_forge"
	AttentionFailedRun      AttentionKind = "failed_run"
	AttentionFailedTrigger  AttentionKind = "failed_trigger"
	AttentionConnectorLogin AttentionKind = "connector_login"
	// AttentionStopNotConfirmed is a cancelled run whose session could not be stopped.
	AttentionStopNotConfirmed AttentionKind = "stop_not_confirmed"
	// AttentionKagentUnavailable is an outage of kagent, once, however many runs it holds up.
	AttentionKagentUnavailable AttentionKind = "kagent_unavailable"
	AttentionAlertsBlocked     AttentionKind = "alerts_blocked"
)

// Attention is something that waits for a person.
type Attention struct {
	ID         string        `json:"id" jsonschema:"attention id"`
	Kind       AttentionKind `json:"kind" jsonschema:"what is needed"`
	Title      string        `json:"title" jsonschema:"what is asked; for a failed run the title of the run"`
	Reason     string        `json:"reason,omitempty" jsonschema:"why it needs a person: the outcome of a failed run. Show it next to the title, never the title twice"`
	Agent      *AgentRef     `json:"agent,omitempty" jsonschema:"the agent concerned"`
	SessionID  string        `json:"session_id,omitempty" jsonschema:"the session concerned"`
	RunID      string        `json:"run_id,omitempty" jsonschema:"the run concerned"`
	ApprovalID string        `json:"approval_id,omitempty" jsonschema:"the approval to decide"`
	ChangeID   string        `json:"change_id,omitempty" jsonschema:"the change to review"`
	Resource   *ObjectRef    `json:"resource,omitempty" jsonschema:"the object concerned"`
	Since      time.Time     `json:"since" jsonschema:"since when it waits"`
	ExpiresAt  *time.Time    `json:"expires_at,omitempty" jsonschema:"when it stops waiting"`
}

// AttentionListIn lists what waits for the caller.
type AttentionListIn struct {
	ops.Page
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

type DashboardGetIn struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// HealthStatus is the state of a component.
type HealthStatus string

// The health statuses.
const (
	HealthOK       HealthStatus = "ok"
	HealthDegraded HealthStatus = "degraded"
	HealthDown     HealthStatus = "down"
	HealthUnknown  HealthStatus = "unknown"
)

// Health is the state of one component.
type Health struct {
	Component string       `json:"component" jsonschema:"component name"`
	Status    HealthStatus `json:"status" jsonschema:"ok, degraded, down or unknown"`
	Message   string       `json:"message,omitempty" jsonschema:"what is wrong"`
	CheckedAt time.Time    `json:"checked_at" jsonschema:"when it was checked"`
}

// QueueSummary is the queue in numbers.
type QueueSummary struct {
	Waiting           int  `json:"waiting" jsonschema:"runs that wait for a slot"`
	Held              int  `json:"held" jsonschema:"runs that are held back"`
	Running           int  `json:"running" jsonschema:"runs that run"`
	OldestWaitSeconds int  `json:"oldest_wait_seconds" jsonschema:"age of the oldest waiting run"`
	Paused            bool `json:"paused" jsonschema:"the queue is paused"`
}

// PoolUse is the load of one worker pool.
type PoolUse struct {
	Namespace          string `json:"namespace" jsonschema:"namespace of the pool"`
	Name               string `json:"name" jsonschema:"name of the pool"`
	Workers            int    `json:"workers" jsonschema:"worker pods"`
	SlotsTotal         int    `json:"slots_total" jsonschema:"sessions it can host"`
	SlotsUsed          int    `json:"slots_used" jsonschema:"sessions it hosts"`
	SessionMemoryBytes int64  `json:"session_memory_bytes" jsonschema:"memory one session may use"`
	Fits               bool   `json:"fits" jsonschema:"the slots fit in the memory of the workers"`
	Note               string `json:"note,omitempty" jsonschema:"why it does not fit"`
}

// Last24h counts what happened in the last day.
type Last24h struct {
	RunsSucceeded      int `json:"runs_succeeded" jsonschema:"runs that succeeded"`
	RunsFailed         int `json:"runs_failed" jsonschema:"runs that failed"`
	Recovered          int `json:"recovered" jsonschema:"sessions that were recovered"`
	DeliveriesAccepted int `json:"deliveries_accepted" jsonschema:"webhook deliveries accepted"`
	DeliveriesIgnored  int `json:"deliveries_ignored" jsonschema:"webhook deliveries ignored"`
	QuotaHits          int `json:"quota_hits" jsonschema:"runs held back by a quota"`
}

// Dashboard is the overview.
type Dashboard struct {
	Queue            QueueSummary   `json:"queue" jsonschema:"the queue in numbers"`
	Sessions         map[string]int `json:"sessions" jsonschema:"number of sessions per session state"`
	ApprovalsPending int            `json:"approvals_pending" jsonschema:"approvals that wait"`
	Pools            []PoolUse      `json:"pools" jsonschema:"worker pool load"`
	Health           []Health       `json:"health" jsonschema:"component health"`
	Last24h          Last24h        `json:"last_24h" jsonschema:"what happened in the last day"`
	QuotasExhausted  []Quota        `json:"quotas_exhausted" jsonschema:"quotas that are used up"`
}

// AuditListIn filters the audit trail.
type AuditListIn struct {
	ops.Page
	Actor     string    `json:"actor,omitempty" jsonschema:"only calls of this actor subject"`
	Operation string    `json:"operation,omitempty" jsonschema:"only calls of this operation"`
	Target    string    `json:"target,omitempty" jsonschema:"only calls on this target path"`
	Since     time.Time `json:"since,omitempty" jsonschema:"only calls at or after this time"`
	ProjectID string    `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// AuditRecord is one audited call.
type AuditRecord struct {
	ID        string         `json:"id" jsonschema:"record id"`
	At        time.Time      `json:"at" jsonschema:"when it was called"`
	Actor     Actor          `json:"actor" jsonschema:"who called"`
	Operation string         `json:"operation" jsonschema:"operation name"`
	Kind      ops.Kind       `json:"kind" jsonschema:"write or destructive"`
	Target    string         `json:"target" jsonschema:"the object path, e.g. /runs/r1"`
	Outcome   ops.Outcome    `json:"outcome" jsonschema:"ok, error or refused"`
	Code      ops.Code       `json:"code,omitempty" jsonschema:"the error code of an error or refusal"`
	Input     map[string]any `json:"input,omitempty" jsonschema:"the input with secret-looking fields removed"`
}

// EventListIn reads the event log.
type EventListIn struct {
	After     string    `json:"after,omitempty" jsonschema:"return events after this cursor (the next_cursor of the previous call)"`
	Topics    []string  `json:"topics,omitempty" jsonschema:"only events of these types, e.g. run.updated"`
	Wait      string    `json:"wait,omitempty" jsonschema:"long poll: wait up to this duration (at most 30s) for a new event"`
	Limit     ops.Limit `json:"limit,omitempty" jsonschema:"page size, 1 to 200 (default 50)"`
	ProjectID string    `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}
