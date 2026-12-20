package projects

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

type Options struct {
	Titles map[string]string
	Agents map[string]string
}

type Service struct{ o Options }

func New(o Options) *Service { return &Service{o: o} }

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

func (s *Service) ProjectOf(agent string) string {
	if p, ok := s.o.Agents[agent]; ok {
		return p
	}
	return config.DefaultProject
}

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
	for _, table := range []string{"runs", "sessions"} {
		tag, err := pool.Exec(ctx, "UPDATE "+table+" SET project_id = $1 WHERE project_id IS NULL", config.DefaultProject)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
	}
	return total, nil
}
