package projects_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type agentEnv struct {
	svc    *projects.Service
	queue  *queue.Service
	pool   *pgxpool.Pool
	naming map[string][]string
}

func newAgentEnv(t *testing.T) *agentEnv {
	t.Helper()
	pool := storetest.New(t)
	e := &agentEnv{pool: pool, naming: map[string][]string{}}
	e.svc = projects.New(projects.Options{
		Titles:   map[string]string{"default": "Default", "mtg": "MTG"},
		Agents:   map[string]string{"kagent/a": "mtg"},
		Unpinned: []string{"kagent/u", "kagent/v", "kagent/w"},
		Starts:   map[string][]string{"kagent/v": {"kagent/w"}},
		Store:    projects.NewStore(pool, time.Now),
	})
	e.svc.SetInUse(func(context.Context, string) ([]string, error) { return nil, nil })
	e.svc.SetAgentInUse(func(_ context.Context, agent string) ([]string, error) { return e.naming[agent], nil })
	var err error
	if e.queue, err = queue.New(pool, &store.Clock{}, queue.Policy{}, queue.NoMask); err != nil {
		t.Fatal(err)
	}
	e.queue.SetProjectOf(func(string) string { return "default" })
	e.queue.SetDeclared(func(id string) bool { return id == "default" || id == "mtg" })
	e.queue.SetUnpinned(e.svc.Unpinned)
	if _, err := e.svc.ProjectCreate(t.Context(), contract.ProjectCreateIn{ID: "blog", Title: "Blog"}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *agentEnv) assign(t *testing.T, agents ...string) error {
	t.Helper()
	_, err := e.svc.ProjectUpdate(t.Context(), contract.ProjectUpdateIn{ID: "blog", Title: "Blog", Agents: agents})
	return err
}

func (e *agentEnv) enqueue(agent string) (queue.EnqueueResult, error) {
	return e.queue.Enqueue(context.Background(), store.Actor{Subject: "t", Kind: "person", Via: "api"}, queue.EnqueueInput{Agent: agent, Source: "manual", Prompt: "p"})
}

func TestOnlyUnpinnedAgentsWithNothingInFlightAreAssigned(t *testing.T) {
	e := newAgentEnv(t)
	if err := e.assign(t, "kagent/a"); err == nil {
		t.Fatal("a pinned agent was assigned")
	}
	if err := e.assign(t, "kagent/nobody"); err == nil {
		t.Fatal("an unknown agent was assigned")
	}

	if _, err := e.enqueue("kagent/u"); err != nil {
		t.Fatal(err)
	}
	if err := e.assign(t, "kagent/u"); code(err) != string(ops.CodePreconditionFailed) {
		t.Fatalf("assign with a queued run: %v", err)
	}
	if _, err := e.pool.Exec(t.Context(), "UPDATE runs SET state = 'succeeded'"); err != nil {
		t.Fatal(err)
	}

	e.naming["kagent/u"] = []string{"Schedule nightly"}
	if err := e.assign(t, "kagent/u"); code(err) != string(ops.CodePreconditionFailed) {
		t.Fatalf("assign with a schedule naming the agent: %v", err)
	}
	e.naming["kagent/u"] = nil

	if err := e.assign(t, "kagent/v"); code(err) != string(ops.CodePreconditionFailed) {
		t.Fatalf("assign splitting an agent_starts pair: %v", err)
	}
	if err := e.assign(t, "kagent/v", "kagent/w"); err != nil {
		t.Fatalf("assign of a whole pair: %v", err)
	}
	got := byID(t, e.svc)
	if len(got["blog"].Agents) != 2 || got["blog"].Agents[0] != (contract.AgentPin{Name: "kagent/v"}) || got["mtg"].Agents[0] != (contract.AgentPin{Name: "kagent/a", Pinned: true}) {
		t.Fatalf("agents = %+v / %+v", got["blog"].Agents, got["mtg"].Agents)
	}
	if e.svc.ProjectOf("kagent/v") != "blog" || e.svc.ProjectOf("kagent/u") != "default" {
		t.Fatalf("ProjectOf = %q, %q", e.svc.ProjectOf("kagent/v"), e.svc.ProjectOf("kagent/u"))
	}
}

func TestAdmissionStampsTheAssignedProjectEvenWithAStaleCache(t *testing.T) {
	e := newAgentEnv(t)
	if err := e.assign(t, "kagent/u"); err != nil {
		t.Fatal(err)
	}
	res, err := e.enqueue("kagent/u")
	if err != nil {
		t.Fatal(err)
	}
	if res.Run.ProjectID != "blog" {
		t.Fatalf("project_id = %q", res.Run.ProjectID)
	}
	if res, err = e.enqueue("kagent/v"); err != nil || res.Run.ProjectID != "default" {
		t.Fatalf("unassigned agent: %+v %v", res.Run, err)
	}
}

func TestARunOfAnAgentAssignedToAShadowedRowIsRefused(t *testing.T) {
	e := newAgentEnv(t)
	if _, err := e.pool.Exec(t.Context(), "INSERT INTO projects (id, title) VALUES ('mtg', 'shadow')"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), "INSERT INTO project_agents (agent, project_id) VALUES ('kagent/u', 'mtg')"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.enqueue("kagent/u"); !errors.Is(err, queue.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if got := e.svc.ProjectOf("kagent/u"); got != "" {
		t.Fatalf("ProjectOf = %q", got)
	}
}

func TestAProjectWithAssignedAgentsCannotBeDeleted(t *testing.T) {
	e := newAgentEnv(t)
	if err := e.assign(t, "kagent/u"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); code(err) != string(ops.CodePreconditionFailed) || !strings.Contains(err.Error(), "1 agent is assigned") {
		t.Fatalf("delete = %v", err)
	}
	if err := e.assign(t); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); err != nil {
		t.Fatal(err)
	}
}

func TestARunOfAnAgentThatLeftItsProjectIsNotRetriedIntoIt(t *testing.T) {
	e := newAgentEnv(t)
	if err := e.assign(t, "kagent/u"); err != nil {
		t.Fatal(err)
	}
	res, err := e.enqueue("kagent/u")
	if err != nil || res.Run.ProjectID != "blog" {
		t.Fatalf("%+v %v", res.Run, err)
	}
	if _, err := e.pool.Exec(t.Context(), "UPDATE runs SET state = 'failed'"); err != nil {
		t.Fatal(err)
	}
	if err := e.assign(t); err != nil {
		t.Fatal(err)
	}
	if _, err := e.queue.Retry(t.Context(), store.Actor{Subject: "t", Kind: "person", Via: "api"}, res.Run.ID); !errors.Is(err, queue.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestOnlyAFlaggedStarGrantedGlobalAgentReadsAcrossProjects(t *testing.T) {
	cfg := config.Config{Global: `{"agents": {"kagent/dreamer": {"grants": {"*": "write"}, "cross_read": true},
		"kagent/chat": {"grants": {"*": "read"}}, "kagent/gamma": {"grants": {"a": "write"}, "cross_read": true}}}`}
	global, err := cfg.GlobalMap()
	if err != nil {
		t.Fatal(err)
	}
	svc := projects.New(projects.Options{Global: global})
	for agent, want := range map[string]bool{"kagent/dreamer": true, "kagent/chat": false, "kagent/gamma": false, "kagent/nobody": false} {
		if got := svc.CrossRead(agent); got != want {
			t.Errorf("CrossRead(%s) = %v, want %v", agent, got, want)
		}
	}
}
