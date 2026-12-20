package app

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
)

func TestProjectCreateRefusesAnIdOfTheReservedList(t *testing.T) {
	c, err := config.Load([]string{brand.EnvPrefix + "PROJECTS_RESERVED=mtg"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	o, err := projectOptions(c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = projects.New(o).ProjectCreate(t.Context(), contract.ProjectCreateIn{ID: "mtg", Title: "MTG"})
	if e, _ := ops.FromError(err); e == nil || e.Code == ops.CodeUnavailable {
		t.Fatalf("err = %v", err)
	}
}
