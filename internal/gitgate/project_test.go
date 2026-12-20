package gitgate_test

import (
	"errors"
	"testing"

	"github.com/szymonrychu/any-agents/internal/ops"

	"github.com/szymonrychu/any-agents/internal/gitgate"
)

func TestARepositoryOfOneProjectIsNotServedToAnAgentOfAnother(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) {
		o.ProjectOf = func(agent string) string {
			if agent == "kagent/stranger" {
				return "b"
			}
			return "default"
		}
	})
	e.clone("implementor", "s1")
	if out, err := e.agent("stranger", "s2").git("clone", "-q", e.gateURL(app), "."); err == nil {
		t.Fatalf("an agent of another project cloned it: %s", out)
	}
}

func TestAForgeHeadOfARepositoryOfAnotherProjectIsNotFound(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.ProjectOf = func(string) string { return "b" } })
	_, err := e.gate.ForgeHeadGet(t.Context(), gitgate.HeadIn{Agent: "kagent/stranger", Provider: "github", Repository: app, Branch: "x"})
	if oe, ok := errors.AsType[*ops.Error](err); !ok || oe.Code != ops.CodeNotFound {
		t.Fatalf("err = %v", err)
	}
}

func TestAGlobalAgentUsesTheRepositoriesOfTheProjectItsSessionIsBoundTo(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.ProjectOf = func(string) string { return "global" } })
	e.repos.list[0].Spec.Project = "b"
	for id, project := range map[string]string{"bound-b": "b", "bound-a": "a", "bound-global": "global"} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'kagent/dreamer', 'idle', $1, '{}', now(), now(), 'console', $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	e.agent("dreamer", "bound-b").ok("clone", "-q", e.gateURL(app), ".")
	for _, session := range []string{"bound-a", "bound-global", "unknown"} {
		if out, err := e.agent("dreamer", session).git("clone", "-q", e.gateURL(app), "."); err == nil {
			t.Fatalf("session %s cloned a repository of project b: %s", session, out)
		}
	}
}

func TestAForgeHeadOfAGlobalAgentFollowsTheSessionBinding(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.ProjectOf = func(string) string { return "global" } })
	e.repos.list[0].Spec.Project = "b"
	for id, project := range map[string]string{"bound-b": "b", "bound-a": "a"} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'kagent/dreamer', 'idle', $1, '{}', now(), now(), 'console', $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	for session, wantFound := range map[string]bool{"bound-b": true, "bound-a": false, "": false} {
		_, err := e.gate.ForgeHeadGet(t.Context(), gitgate.HeadIn{Agent: "kagent/dreamer", Session: session, Provider: "github", Repository: app, Branch: "x"})
		oe, isOps := errors.AsType[*ops.Error](err)
		if notFound := isOps && oe.Code == ops.CodeNotFound; notFound == wantFound {
			t.Errorf("session %q: err = %v", session, err)
		}
	}
}
