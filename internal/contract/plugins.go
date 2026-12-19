package contract

import (
	"context"
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

type PluginScanIn struct {
	Repo string `json:"repo" jsonschema:"the https URL of a public GitHub repository, e.g. https://github.com/owner/name"`
	Ref  string `json:"ref" jsonschema:"branch, tag or commit to read"`
	Path string `json:"path,omitempty" jsonschema:"directory of the plugin inside the repository; empty for its root"`
}

type PluginScanned struct {
	Repo        string   `json:"repo" jsonschema:"the repository as a canonical https URL"`
	Ref         string   `json:"ref" jsonschema:"the ref that was read"`
	Commit      string   `json:"commit" jsonschema:"the full commit the ref resolved to"`
	Path        string   `json:"path" jsonschema:"directory of the plugin inside the repository; empty for its root"`
	Name        string   `json:"name" jsonschema:"name from .claude-plugin/plugin.json"`
	Description string   `json:"description" jsonschema:"description from .claude-plugin/plugin.json"`
	Skills      []string `json:"skills" jsonschema:"names of the skills under skills/*/SKILL.md, at most 50"`
}

type PluginAddIn struct {
	PluginScanIn
	Why
}

type Plugin struct {
	ID string `json:"id" jsonschema:"plugin id"`
	PluginScanned
	AddedBy string    `json:"added_by" jsonschema:"who added the plugin"`
	AddedAt time.Time `json:"added_at" jsonschema:"when the plugin was added"`
}

type PluginListIn struct {
	ops.Page
}

type PluginIDIn struct {
	ID string `json:"id" jsonschema:"plugin id"`
}

type PluginDeleteIn struct {
	ID string `json:"id" jsonschema:"plugin id"`
	Why
}

type PluginUsage struct {
	Templates []ObjectRef `json:"templates" jsonschema:"AgentTemplates whose spec.plugins pin this repository and commit"`
	Agents    []ObjectRef `json:"agents" jsonschema:"Agents whose inline template pins this repository and commit"`
}

type Plugins interface {
	PluginScan(ctx context.Context, in PluginScanIn) (PluginScanned, error)
	PluginAdd(ctx context.Context, in PluginAddIn) (Plugin, error)
	PluginList(ctx context.Context, in PluginListIn) (ops.List[Plugin], error)
	PluginGet(ctx context.Context, in PluginIDIn) (Plugin, error)
	PluginUsage(ctx context.Context, in PluginIDIn) (PluginUsage, error)
	PluginDelete(ctx context.Context, in PluginDeleteIn) (Ack, error)
}
