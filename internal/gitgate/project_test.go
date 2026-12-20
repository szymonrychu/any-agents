package gitgate_test

import (
	"testing"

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
