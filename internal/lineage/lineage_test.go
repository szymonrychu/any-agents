package lineage_test

import (
	"slices"
	"testing"

	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestOfKeepsAnAgentToItsProjectEvenUnderTheWildcard(t *testing.T) {
	pool := storetest.New(t)
	for _, s := range []struct{ id, agent, project string }{{"a1", "agents/a", "a"}, {"a2", "agents/c", "a"}, {"b1", "agents/b", "b"}} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, $2, 'idle', $1, '{}', now(), now(), 'console', $3)`, s.id, s.agent, s.project); err != nil {
			t.Fatal(err)
		}
	}
	projectOf := func(agent string) string {
		if agent == "agents/b" {
			return "b"
		}
		return "a"
	}
	ctx := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})
	scope, err := lineage.Of(ctx, pool, map[string][]string{"agents/a": {"*"}}, projectOf)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(scope.IDs)
	if scope.All || !slices.Equal(scope.IDs, []string{"a1", "a2"}) {
		t.Fatalf("scope = %+v", scope)
	}
	scope, err = lineage.Of(ctx, pool, map[string][]string{"agents/a": {"agents/b"}}, projectOf)
	if err != nil || scope.Has("b1") {
		t.Fatalf("scope = %+v, %v", scope, err)
	}
}
