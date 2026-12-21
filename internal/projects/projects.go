package projects

import (
	"context"
	"slices"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

type Options struct {
	Titles       map[string]string
	Agents       map[string]string
	Unpinned     []string
	Reads        map[string][]string
	Starts       map[string][]string
	Global       map[string]config.GlobalAgent
	Repositories map[string]config.ProjectRepositories
	Reserved     []string
	Store        *Store
}

type Service struct {
	o          Options
	inUse      func(ctx context.Context, project string) ([]string, error)
	agentInUse func(ctx context.Context, agent string) ([]string, error)
}

func (s *Service) SetAgentInUse(f func(ctx context.Context, agent string) ([]string, error)) {
	s.agentInUse = f
}

func (s *Service) SetInUse(f func(ctx context.Context, project string) ([]string, error)) {
	s.inUse = f
}

func New(o Options) *Service { return &Service{o: o} }

type entry struct {
	title    string
	repos    config.ProjectRepositories
	managed  string
	shadowed bool
	agents   []contract.AgentPin
}

func (s *Service) view(ctx context.Context) map[string]entry {
	out := make(map[string]entry, len(s.o.Titles))
	for id, title := range s.o.Titles {
		out[id] = entry{title: title, repos: s.o.Repositories[id], managed: "helm"}
	}
	if s.o.Store != nil {
		rows, _ := s.o.Store.Rows(ctx)
		for _, r := range rows {
			if e, declared := out[r.ID]; declared {
				e.shadowed = true
				out[r.ID] = e
				continue
			}
			out[r.ID] = entry{title: r.Title, repos: r.Repositories, managed: "console"}
		}
	}
	for agent, project := range s.placement(ctx) {
		if e, ok := out[project]; ok {
			e.agents = append(e.agents, contract.AgentPin{Name: agent})
			out[project] = e
		}
	}
	for agent, project := range s.o.Agents {
		if e, ok := out[project]; ok {
			e.agents = append(e.agents, contract.AgentPin{Name: agent, Pinned: true})
			out[project] = e
		}
	}
	for id, e := range out {
		sort.Slice(e.agents, func(i, j int) bool { return e.agents[i].Name < e.agents[j].Name })
		out[id] = e
	}
	return out
}

func (s *Service) Unpinned(agent string) bool { return slices.Contains(s.o.Unpinned, agent) }

func (s *Service) placement(ctx context.Context) map[string]string {
	var rows []Row
	ok := true
	if s.o.Store != nil {
		rows, ok = s.o.Store.Rows(ctx)
	}
	return s.place(rows, ok)
}

func (s *Service) place(rows []Row, ok bool) map[string]string {
	out := make(map[string]string, len(s.o.Unpinned))
	for _, agent := range s.o.Unpinned {
		if ok {
			out[agent] = config.DefaultProject
		} else {
			out[agent] = ""
		}
	}
	for _, r := range rows {
		_, declared := s.o.Titles[r.ID]
		for _, agent := range r.Agents {
			if !ok || !s.Unpinned(agent) {
				continue
			}
			if declared {
				out[agent] = ""
			} else {
				out[agent] = r.ID
			}
		}
	}
	return out
}

func (s *Service) AllRepositories() map[string]config.ProjectRepositories {
	out := map[string]config.ProjectRepositories{}
	for id, e := range s.view(context.Background()) {
		out[id] = e.repos
	}
	return out
}

func (s *Service) ProjectList(ctx context.Context, in contract.ProjectListIn) (ops.List[contract.ProjectInfo], error) {
	view := s.view(ctx)
	ids := make([]string, 0, len(view))
	for id := range view {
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
		e := view[id]
		out.Items = append(out.Items, contract.ProjectInfo{ID: id, Title: e.title, ManagedBy: e.managed, Shadowed: e.shadowed, Agents: nonNilPins(e.agents),
			Repositories: contract.ProjectRepositories{GitHub: e.repos.GitHub, GitLab: e.repos.GitLab}})
	}
	return out, nil
}

func nonNilPins(l []contract.AgentPin) []contract.AgentPin {
	if l == nil {
		return []contract.AgentPin{}
	}
	return l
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
	if s.Unpinned(agent) {
		return s.placement(context.Background())[agent]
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
	if !ok {
		return false
	}
	if _, known := s.view(context.Background())[project]; !known {
		return false
	}
	role, ok := g.Grants[project]
	if !ok {
		role = g.Grants["*"]
	}
	return role == "write"
}

func (s *Service) CanBindGlobal(agent string) bool {
	g, ok := s.o.Global[agent]
	if !ok {
		return false
	}
	role := g.Grants["*"]
	return role == "read" || role == "write"
}

func (s *Service) CrossRead(agent string) bool {
	return s.CanBindGlobal(agent) && s.o.Global[agent].CrossRead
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

func CheckRunProject(projectOf func(string) string, canWrite func(agent, project string) bool, canBindGlobal func(agent string) bool, agent, project string) error {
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
	if project == config.GlobalProject {
		if canBindGlobal == nil || !canBindGlobal(agent) {
			return ops.Forbidden("%s holds no grant on every project: it cannot be bound to global", agent)
		}
		return nil
	}
	if canWrite == nil || !canWrite(agent, project) {
		return ops.Forbidden("%s holds no write grant on the project %s", agent, project)
	}
	return nil
}
