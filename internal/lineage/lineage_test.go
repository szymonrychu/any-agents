package lineage_test

import (
	"context"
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
	scope, err := lineage.Of(ctx, pool, map[string][]string{"agents/a": {"*"}}, projectOf, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(scope.IDs)
	if scope.All || !slices.Equal(scope.IDs, []string{"a1", "a2"}) {
		t.Fatalf("scope = %+v", scope)
	}
	scope, err = lineage.Of(ctx, pool, map[string][]string{"agents/a": {"agents/b"}}, projectOf, nil)
	if err != nil || scope.Has("b1") {
		t.Fatalf("scope = %+v, %v", scope, err)
	}
}

func TestAGlobalAgentIsHeldToTheProjectItsSessionIsBoundTo(t *testing.T) {
	pool := storetest.New(t)
	for _, s := range []struct{ id, project string }{{"bound", "a"}, {"global", "global"}} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'agents/g', 'idle', $1, '{}', now(), now(), 'console', $2)`, s.id, s.project); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
		VALUES ('unbound', 'unbound', 'agents/g', 'idle', 'unbound', '{}', now(), now(), 'console')`); err != nil {
		t.Fatal(err)
	}
	projectOf := func(string) string { return "global" }
	if _, err := pool.Exec(t.Context(), `INSERT INTO runs (agent, state, prompt, source, session_id, project_id, created_by, max_attempts, created_at, queued_at, updated_at) VALUES ('agents/g', 'running', 'x', 'manual', 'owned', 'b', 'x', 3, now(), now(), now())`); err != nil {
		t.Fatal(err)
	}
	for session, want := range map[string]string{"bound": "a", "global": "global", "unbound": "global", "owned": "b"} {
		ctx := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: "agents/g"})
		got, err := lineage.Project(ctx, pool, projectOf, "other")
		if err != nil || got != want {
			t.Errorf("session %s: project = %q, %v; want %q", session, got, err, want)
		}
	}
	ctx := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:missing", Name: "agents/g"})
	if got, err := lineage.Project(ctx, pool, projectOf, ""); err == nil {
		t.Fatalf("a session with no row and no run was given %q", got)
	}
}

func TestACrossReaderBoundToGlobalReadsEverySession(t *testing.T) {
	pool := storetest.New(t)
	for _, s := range []struct{ id, agent string }{{"g", "agents/g"}, {"h", "agents/h"}} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, $2, 'idle', $1, '{}', now(), now(), 'console', 'global')`, s.id, s.agent); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
		VALUES ('n', 'n', 'agents/g', 'idle', 'n', '{}', now(), now(), 'console')`); err != nil {
		t.Fatal(err)
	}
	projectOf := func(string) string { return "global" }
	crossRead := func(agent string) bool { return agent == "agents/g" }
	as := func(session, agent string) context.Context {
		return ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: agent})
	}

	g := as("g", "agents/g")
	scope, err := lineage.Of(g, pool, nil, projectOf, crossRead)
	if err != nil || !scope.All {
		t.Fatalf("g scope = %+v, %v", scope, err)
	}
	for requested, want := range map[string]string{"b": "b", "": ""} {
		if got, err := lineage.ReadProject(g, pool, projectOf, crossRead, requested); err != nil || got != want {
			t.Errorf("g reads %q as %q, %v", requested, got, err)
		}
	}
	if ok, err := lineage.CrossReads(g, pool, crossRead); err != nil || !ok {
		t.Errorf("g crossreads = %v, %v", ok, err)
	}

	n := as("n", "agents/g")
	if scope, err := lineage.Of(n, pool, nil, projectOf, crossRead); err != nil || scope.All {
		t.Errorf("n scope = %+v, %v", scope, err)
	}
	if got, err := lineage.ReadProject(n, pool, projectOf, crossRead, "b"); err != nil || got != "global" {
		t.Errorf("n reads as %q, %v", got, err)
	}

	if scope, err := lineage.Of(as("h", "agents/h"), pool, nil, projectOf, crossRead); err != nil || scope.All {
		t.Errorf("h scope = %+v, %v", scope, err)
	}
}
