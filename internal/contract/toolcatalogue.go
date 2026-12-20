package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

type ToolCatalogueListIn struct {
	ops.Page
	Server string `json:"server,omitempty" jsonschema:"only this tool server; empty for all"`
}

type CatalogueTool struct {
	Server      string   `json:"server" jsonschema:"tool server name; any-agents for this service's own operations"`
	Name        string   `json:"name" jsonschema:"tool name"`
	Description string   `json:"description" jsonschema:"what the tool does, empty for a bound tool"`
	Formerly    []string `json:"formerly" jsonschema:"names the tool had before a rename"`
	Source      string   `json:"source" jsonschema:"registry for an operation of this service, discovered for a tool the MCP server reported, bound for a name a template binds from a server that reported none"`
}

// ToolCatalogueOps serves the catalogue of the tools the system exposes.
type ToolCatalogueOps interface {
	ToolCatalogueList(ctx context.Context, in ToolCatalogueListIn) (ops.List[CatalogueTool], error)
}
