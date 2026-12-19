package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// AgentTool is an operation a kagent agent may call, and whether the settings allow it now.
type AgentTool struct {
	Name    string   `json:"name" jsonschema:"the operation and MCP tool name"`
	Kind    ops.Kind `json:"kind" jsonschema:"read, write or destructive"`
	Summary string   `json:"summary" jsonschema:"what the operation does"`
	Enabled bool     `json:"enabled" jsonschema:"true when agents may call it"`
}

// AgentToolList is every operation that agents may call at all.
type AgentToolList struct {
	Tools []AgentTool `json:"tools" jsonschema:"every operation that agents may call, in name order"`
}

// AgentToolsPutIn replaces the set of operations that agents may call.
type AgentToolsPutIn struct {
	Enabled []string `json:"enabled" jsonschema:"the names of the operations agents may call; each must be one that agents can call at all"`
	Why
}

// AgentToolSettings serves the settings of what kagent agents may call.
type AgentToolSettings interface {
	AgentToolsGet(ctx context.Context, in None) (AgentToolList, error)
	AgentToolsPut(ctx context.Context, in AgentToolsPutIn) (AgentToolList, error)
}
