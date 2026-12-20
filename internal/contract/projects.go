package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

type ProjectInfo struct {
	ID    string `json:"id" jsonschema:"project id"`
	Title string `json:"title" jsonschema:"display title"`
}

type ProjectListIn struct {
	ops.Page
}

type Projects interface {
	ProjectList(ctx context.Context, in ProjectListIn) (ops.List[ProjectInfo], error)
}
