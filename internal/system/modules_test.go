package system

import (
	"testing"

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

func TestSkillsModuleIsNativeOnlyWithAnUpstream(t *testing.T) {
	if got := statusOf(t, modules(true), contract.ModuleSkills); got != contract.ModuleNative {
		t.Fatalf("with an upstream: %s", got)
	}
	if got := statusOf(t, modules(false), contract.ModuleSkills); got != contract.ModulePlaceholder {
		t.Fatalf("without: %s", got)
	}
}
