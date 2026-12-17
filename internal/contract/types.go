package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Actor is who did something.
type Actor = ops.Actor

// None is the input of an operation that takes nothing.
type None struct{}

// Ack is the output of an operation that has nothing to return.
type Ack struct {
	OK bool `json:"ok" jsonschema:"true when the call was done"`
}

// Why is embedded in the input of writes where a person should say why.
type Why struct {
	Reason string `json:"reason,omitempty" jsonschema:"why, free text kept in the audit trail"`
}

// AgentRef names a kagent Agent.
type AgentRef struct {
	Namespace string `json:"namespace" jsonschema:"Kubernetes namespace of the Agent"`
	Name      string `json:"name" jsonschema:"name of the Agent"`
}

// ObjectRef names any Kubernetes object.
type ObjectRef struct {
	Kind      string `json:"kind" jsonschema:"resource kind id, e.g. agents"`
	Namespace string `json:"namespace,omitempty" jsonschema:"namespace; empty for a cluster-scoped object"`
	Name      string `json:"name" jsonschema:"object name"`
}

// SecretRef names a Secret and a key in it; the value is never returned.
type SecretRef struct {
	Name string `json:"name" jsonschema:"name of the Secret"`
	Key  string `json:"key" jsonschema:"key inside the Secret"`
}

// Subject is what an event is about.
type Subject struct {
	Kind string `json:"kind" jsonschema:"run, session, approval, change, delivery, webhook, schedule, resource, queue or health"`
	ID   string `json:"id" jsonschema:"id of the subject"`
}

// WaitCode says why a run waits.
type WaitCode string

// The wait reasons.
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
	WaitStopNotConfirmed  WaitCode = "stop_not_confirmed"
)

// WaitReason is why a run is not running yet.
type WaitReason struct {
	Code    WaitCode       `json:"code" jsonschema:"machine-readable reason"`
	Message string         `json:"message" jsonschema:"the reason for a person"`
	Since   time.Time      `json:"since" jsonschema:"when the run started waiting for this"`
	Until   *time.Time     `json:"until,omitempty" jsonschema:"when the wait is expected to end, if known"`
	Details map[string]any `json:"details,omitempty" jsonschema:"reason-specific data"`
}

// Cause says why an attempt or run ended badly.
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

// ManagedBySource says who owns a Kubernetes object.
type ManagedBySource string

// The owners.
const (
	ManagedGit     ManagedBySource = "git"
	ManagedHelm    ManagedBySource = "helm"
	ManagedConsole ManagedBySource = "console"
	ManagedUnknown ManagedBySource = "unknown"
)

// ManagedBy says where an object comes from and whether it can be written here.
type ManagedBy struct {
	Source     ManagedBySource `json:"source" jsonschema:"git, helm, console or unknown"`
	Repository string          `json:"repository,omitempty" jsonschema:"the repository that holds it, for git"`
	Path       string          `json:"path,omitempty" jsonschema:"the path in the repository"`
	WebURL     string          `json:"web_url,omitempty" jsonschema:"link to the file in the git host"`
	Writable   bool            `json:"writable" jsonschema:"false when a write here is refused with managed_by_code"`
	Reason     string          `json:"reason,omitempty" jsonschema:"why it is not writable"`
}

// Condition is a Kubernetes status condition.
type Condition struct {
	Type               string    `json:"type" jsonschema:"condition type"`
	Status             string    `json:"status" jsonschema:"True, False or Unknown"`
	Reason             string    `json:"reason,omitempty" jsonschema:"machine-readable reason"`
	Message            string    `json:"message,omitempty" jsonschema:"human-readable message"`
	LastTransitionTime time.Time `json:"last_transition_time" jsonschema:"when the status last changed"`
}
