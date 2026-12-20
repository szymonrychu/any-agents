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

type ProjectCreateIn struct {
	ID           string              `json:"id" jsonschema:"project id: lowercase letters, digits and hyphens, 2 to 40 characters, starting with a letter; not global, all, declared or reserved"`
	Title        string              `json:"title" jsonschema:"display title"`
	Repositories ProjectRepositories `json:"repositories,omitzero" jsonschema:"exact repositories: owner/repo on GitHub, group/path on GitLab; none may be listed by a declared project or another console project"`
	Why
}

type ProjectUpdateIn struct {
	ID           string              `json:"id" jsonschema:"project id"`
	Title        string              `json:"title" jsonschema:"display title"`
	Repositories ProjectRepositories `json:"repositories,omitzero" jsonschema:"the whole list of exact repositories"`
	Why
}

type ProjectDeleteIn struct {
	ID string `json:"id" jsonschema:"project id"`
	Why
}

type Projects interface {
	ProjectList(ctx context.Context, in ProjectListIn) (ops.List[ProjectInfo], error)
	ProjectCreate(ctx context.Context, in ProjectCreateIn) (ProjectInfo, error)
	ProjectUpdate(ctx context.Context, in ProjectUpdateIn) (ProjectInfo, error)
	ProjectDelete(ctx context.Context, in ProjectDeleteIn) (Ack, error)
}
