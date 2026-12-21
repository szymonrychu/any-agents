package agenttools_test

import (
	"context"
	"slices"
	"testing"

	"github.com/szymonrychu/any-agents/internal/agenttools"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func newService(t *testing.T) *agenttools.Service {
	t.Helper()
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	return agenttools.New(agenttools.Options{Pool: storetest.New(t), Operations: reg.Operations})
}

func enabled(t *testing.T, s *agenttools.Service) []string {
	t.Helper()
	got, err := s.AgentToolsGet(context.Background(), contract.None{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range got.Tools {
		if tool.Enabled {
			names = append(names, tool.Name)
		}
	}
	return names
}

func TestDefaultsListEveryAgentOperationWithTheReadSetOn(t *testing.T) {
	s := newService(t)
	got, err := s.AgentToolsGet(context.Background(), contract.None{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tools) < 15 {
		t.Fatalf("every AllowAgent operation is listed, got %d", len(got.Tools))
	}
	want := []string{"agent_list", "project_list", "run_create", "run_fanout", "run_get", "run_list", "session_get", "session_items", "session_list", "session_search", "session_send", "session_tool_stats", "template_skills_add", "template_skills_list", "template_skills_remove", "tool_catalogue_list"}
	if names := enabled(t, s); !slices.Equal(names, want) {
		t.Fatalf("default set %v, want %v", names, want)
	}
}

func TestPutIsSeenByTheGateAtOnce(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	if ok, _ := s.AgentToolEnabled(ctx, "run_create"); !ok {
		t.Fatal("run_create is on by default")
	}
	if _, err := s.AgentToolsPut(ctx, contract.AgentToolsPutIn{Enabled: []string{"run_list", "run_list", "matrix_chat_list"}}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentToolEnabled(ctx, "run_create"); ok {
		t.Fatal("run_create was switched off, the cache still says on")
	}
	if names := enabled(t, s); !slices.Equal(names, []string{"matrix_chat_list", "run_list"}) {
		t.Fatalf("saved set %v", names)
	}
}

func TestPutRefusesAnOperationAgentsCannotCall(t *testing.T) {
	s := newService(t)
	for _, name := range []string{"run_cancel", "no_such_op"} {
		if _, err := s.AgentToolsPut(context.Background(), contract.AgentToolsPutIn{Enabled: []string{name}}); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
	if names := enabled(t, s); len(names) != len(agenttools.Default) {
		t.Fatalf("a refused put changed the set: %v", names)
	}
}

func TestARenamedOperationKeepsItsSwitch(t *testing.T) {
	type in struct{}
	reg := ops.NewRegistry(ops.Options{})
	ops.Add(reg, ops.Op{Name: "new_name", Formerly: []string{"old_name"}, Summary: "s", Method: "GET", Path: "/x", Kind: ops.KindRead, Role: ops.RoleViewer, AllowAgent: true, Tag: "t"},
		func(context.Context, in) (struct{}, error) { return struct{}{}, nil })
	if err := reg.Err(); err != nil {
		t.Fatal(err)
	}
	pool := storetest.New(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO agent_tool_settings (enabled) VALUES ('["old_name"]')`); err != nil {
		t.Fatal(err)
	}
	s := agenttools.New(agenttools.Options{Pool: pool, Operations: reg.Operations})
	if names := enabled(t, s); !slices.Equal(names, []string{"new_name"}) {
		t.Fatalf("enabled %v, want [new_name]", names)
	}
	if _, err := s.AgentToolsPut(context.Background(), contract.AgentToolsPutIn{Enabled: []string{"old_name"}}); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := pool.QueryRow(context.Background(), "SELECT enabled::text FROM agent_tool_settings").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != `["new_name"]` {
		t.Fatalf("stored %s", raw)
	}
}
