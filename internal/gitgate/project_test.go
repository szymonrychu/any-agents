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
