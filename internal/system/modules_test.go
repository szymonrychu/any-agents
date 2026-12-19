package system

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
)

func statusOf(t *testing.T, mods []contract.Module, id contract.ModuleID) contract.ModuleStatus {
	t.Helper()
	for _, m := range mods {
		if m.ID == id {
			return m.Status
		}
	}
	t.Fatalf("module %s missing", id)
	return ""
}

func TestModulesAreNativeOnlyWithAnUpstream(t *testing.T) {
	with := modules(config.Upstreams{Skills: "http://skills", RAG: "http://rag", SDD: "http://sdd"})
	without := modules(config.Upstreams{})
	for _, id := range []contract.ModuleID{contract.ModuleSkills, contract.ModuleRAG, contract.ModuleSpecs} {
		if got := statusOf(t, with, id); got != contract.ModuleNative {
			t.Fatalf("%s with an upstream: %s", id, got)
		}
		if got := statusOf(t, without, id); got != contract.ModulePlaceholder {
			t.Fatalf("%s without: %s", id, got)
		}
	}
}
