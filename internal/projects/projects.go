package projects

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Options say which projects exist (id to title) and the project of each agent (namespace/name).
type Options struct {
	Titles map[string]string
	Agents map[string]string
}

// Service implements contract.Projects and tells the other services the project of an agent.
type Service struct{ o Options }

func New(o Options) *Service { return &Service{o: o} }

// ProjectList implements contract.Projects.
func (s *Service) ProjectList(_ context.Context, in contract.ProjectListIn) (ops.List[contract.ProjectInfo], error) {
	ids := make([]string, 0, len(s.o.Titles))
	for id := range s.o.Titles {
		if id > in.Cursor {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	limit := in.Limit.Or(ops.DefaultLimit)
	out := ops.List[contract.ProjectInfo]{Items: []contract.ProjectInfo{}}
	for i, id := range ids {
		if i == limit {
			out.NextCursor = ids[i-1]
			break
		}
		out.Items = append(out.Items, contract.ProjectInfo{ID: id, Title: s.o.Titles[id]})
	}
	return out, nil
}

// ProjectOf is the project of the agent; empty for an agent the service does not know.
func (s *Service) ProjectOf(agent string) string { return s.o.Agents[agent] }

// Backfill sets project_id on the runs and sessions of each agent that have none, and returns how many rows it set.
func Backfill(ctx context.Context, pool *pgxpool.Pool, agents map[string]string) (int64, error) {
	var total int64
	for agent, project := range agents {
		for _, table := range []string{"runs", "sessions"} {
			tag, err := pool.Exec(ctx, "UPDATE "+table+" SET project_id = $1 WHERE project_id IS NULL AND agent = $2", project, agent)
			if err != nil {
				return total, err
			}
			total += tag.RowsAffected()
		}
	}
	return total, nil
}
