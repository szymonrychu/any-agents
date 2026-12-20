package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

type ProjectRepositories struct {
	GitHub []string `json:"github" jsonschema:"GitHub repositories, owner/repo, or owner/* for a declared project"`
	GitLab []string `json:"gitlab" jsonschema:"GitLab repositories, group/path"`
}

type ProjectInfo struct {
	ID           string              `json:"id" jsonschema:"project id"`
	Title        string              `json:"title" jsonschema:"display title"`
	Repositories ProjectRepositories `json:"repositories" jsonschema:"the repositories of the project"`
	ManagedBy    string              `json:"managed_by" jsonschema:"helm for a project declared in code (read-only), console for one created in the web UI"`
	Shadowed     bool                `json:"shadowed,omitempty" jsonschema:"a console project of this id is stored but inert, because the id is declared in code"`
}

type ProjectListIn struct {
	ops.Page
}

type Projects interface {
	ProjectList(ctx context.Context, in ProjectListIn) (ops.List[ProjectInfo], error)
}
