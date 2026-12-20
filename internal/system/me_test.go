package system

import (
	"context"
	"testing"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestMeOfAnAgentCarriesItsSessionProject(t *testing.T) {
	pool := storetest.New(t)
	s := &Service{o: Options{Pool: pool, Operations: func() []*ops.Operation { return nil },
		SessionProject: func(_ context.Context, id string) (string, error) { return map[string]string{"s1": "trading"}[id], nil }}}
	ctx := ops.WithActor(context.Background(), ops.Actor{Subject: "session:s1", Name: "kagent/trader", Kind: ops.ActorAgent, Via: ops.ViaMCP})
	me, err := s.MeGet(ctx, contract.None{})
	if err != nil {
		t.Fatal(err)
	}
	if me.Actor.Name != "kagent/trader" || me.Actor.Kind != ops.ActorAgent || me.ProjectID != "trading" {
		t.Fatalf("me %+v", me)
	}
}
