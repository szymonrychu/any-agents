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
	Global map[string]config.GlobalAgent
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

func (s *Service) isGlobal(agent string) bool {
	_, ok := s.o.Global[agent]
	return ok
}

func (s *Service) ProjectOf(agent string) string {
	if s.isGlobal(agent) {
		return config.GlobalProject
	}
	if p, ok := s.o.Agents[agent]; ok {
		return p
	}
	return config.DefaultProject
}

func (s *Service) Binding(agent string) string {
	if g, ok := s.o.Global[agent]; ok {
		if g.Matrix != "" {
			return g.Matrix
		}
		return config.GlobalProject
	}
	return s.ProjectOf(agent)
}

func (s *Service) CanWrite(agent, project string) bool {
	g, ok := s.o.Global[agent]
	if _, declared := s.o.Titles[project]; !ok || !declared {
		return false
	}
	role, ok := g.Grants[project]
	if !ok {
		role = g.Grants["*"]
	}
	return role == "write"
}

func (s *Service) Backfill(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	agents, projects, globals := []string{}, []string{}, []string{}
	for agent, project := range s.o.Agents {
		agents, projects = append(agents, agent), append(projects, project)
	}
	for agent := range s.o.Global {
		globals = append(globals, agent)
	}
	var total int64
	for _, table := range []string{"runs", "sessions"} {
		tag, err := pool.Exec(ctx, "UPDATE "+table+` t SET project_id = COALESCE((SELECT m.project FROM unnest($1::text[], $2::text[]) AS m(agent, project) WHERE m.agent = t.agent), $3)
			WHERE t.project_id IS NULL AND NOT (t.agent = ANY($4::text[]))`, agents, projects, config.DefaultProject, globals)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

func CheckRunProject(projectOf func(string) string, canWrite func(agent, project string) bool, agent, project string) error {
	if projectOf == nil {
		return nil
	}
	own := projectOf(agent)
	if own != config.GlobalProject {
		if project != "" && project != own {
			return ops.Forbidden("%s belongs to the project %s: its runs cannot be bound to %s", agent, own, project)
		}
		return nil
	}
	if project == "" {
		return ops.Forbidden("%s is a global agent: project says which project its runs are bound to", agent)
	}
	if canWrite == nil || !canWrite(agent, project) {
		return ops.Forbidden("%s holds no write grant on the project %s", agent, project)
	}
	return nil
}
