package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// ProjectInfo is one project.
type ProjectInfo struct {
	ID    string `json:"id" jsonschema:"project id"`
	Title string `json:"title" jsonschema:"display title"`
}

// ProjectListIn lists projects.
type ProjectListIn struct {
	ops.Page
}

// Projects serves the projects.
type Projects interface {
	ProjectList(ctx context.Context, in ProjectListIn) (ops.List[ProjectInfo], error)
}
