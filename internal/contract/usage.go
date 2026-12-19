package contract

import "time"

// UsageRange is how far back usage_get looks.
type UsageRange string

// The ranges of usage_get.
const (
	Usage24h UsageRange = "24h"
	Usage7d  UsageRange = "7d"
	Usage30d UsageRange = "30d"
)

// UsageGetIn picks the range of usage_get.
type UsageGetIn struct {
	Range UsageRange `json:"range" jsonschema:"how far back: 24h (hourly buckets), 7d or 30d (daily buckets)"`
}

// UsageBucket is the work of one bucket of time.
type UsageBucket struct {
	Start         time.Time `json:"start" jsonschema:"start of the bucket, UTC"`
	Sessions      int       `json:"sessions" jsonschema:"sessions started"`
	RunsSucceeded int       `json:"runs_succeeded" jsonschema:"runs that succeeded"`
	RunsFailed    int       `json:"runs_failed" jsonschema:"runs that failed"`
	RunSeconds    int       `json:"run_seconds" jsonschema:"seconds the run attempts took"`
}

// AgentUsage is the buckets of one agent.
type AgentUsage struct {
	Agent   string        `json:"agent" jsonschema:"the agent as namespace/name"`
	Buckets []UsageBucket `json:"buckets" jsonschema:"one bucket per step, oldest first, empty ones included"`
}

// Usage is the work over a range, in total and per agent.
type Usage struct {
	Range       UsageRange    `json:"range" jsonschema:"the range asked for"`
	StepSeconds int           `json:"step_seconds" jsonschema:"length of one bucket"`
	Total       []UsageBucket `json:"total" jsonschema:"the buckets of all agents, oldest first"`
	Agents      []AgentUsage  `json:"agents" jsonschema:"the agents that did anything in the range, by name"`
}
