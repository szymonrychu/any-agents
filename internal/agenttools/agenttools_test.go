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
	want := []string{"agent_list", "run_create", "run_get", "run_list", "session_get", "session_items", "session_list", "session_search", "session_send", "template_skills_add", "template_skills_list", "tool_catalogue_list"}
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
	if names := enabled(t, s); len(names) != 12 {
		t.Fatalf("a refused put changed the set: %v", names)
	}
}
