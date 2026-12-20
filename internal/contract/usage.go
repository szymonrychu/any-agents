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
	Range     UsageRange `json:"range" jsonschema:"how far back: 24h (hourly buckets), 7d or 30d (daily buckets)"`
	ProjectID string     `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// UsageBucket is the work of one bucket of time.
type UsageBucket struct {
	Start         time.Time `json:"start" jsonschema:"start of the bucket, UTC"`
	Sessions      int       `json:"sessions" jsonschema:"sessions started"`
	RunsSucceeded int       `json:"runs_succeeded" jsonschema:"runs that succeeded"`
	RunsFailed    int       `json:"runs_failed" jsonschema:"runs that failed"`
	RunSeconds    int       `json:"run_seconds" jsonschema:"seconds the run attempts took"`
	InputTokens   int64     `json:"input_tokens" jsonschema:"input tokens the agents reported, cached ones included"`
	OutputTokens  int64     `json:"output_tokens" jsonschema:"output tokens the agents reported, reasoning ones included"`
	CachedTokens  int64     `json:"cached_input_tokens" jsonschema:"input tokens that were read from the cache"`
	Cost          float64   `json:"cost" jsonschema:"estimated cost of the priced models from the configured price table; an estimate, not a bill"`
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

	AgentsWithoutUsage []string `json:"agents_without_usage" jsonschema:"agents that did something in the range and reported no tokens, by name"`
	UnpricedModels     []string `json:"unpriced_models" jsonschema:"models whose tokens are counted but have no price, so no cost, by name"`
}
