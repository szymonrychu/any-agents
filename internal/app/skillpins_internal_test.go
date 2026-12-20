package app

import (
	"slices"
	"testing"

	"github.com/szymonrychu/any-agents/internal/config"
)

func TestAnAgentOutsideTheConfigIsStillOfItsProject(t *testing.T) {
	users := skillPinUsers(map[string]config.AgentEntry{"kagent/dev": {Template: "kagent/tpl"}}, func(agent string) string {
		if agent == "kagent/dev" {
			return "alpha"
		}
		return "default"
	})
	if got := users("agents", "kagent/loose"); !slices.Equal(got, []string{"default"}) {
		t.Errorf("an agent that the config does not list = %v", got)
	}
	if got := users("agenttemplates", "kagent/tpl"); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("a template = %v", got)
	}
}
