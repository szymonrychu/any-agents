package plugins

import (
	"context"
	"slices"
	"testing"

	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type fixedScanner struct{ out Scanned }

func (f fixedScanner) Scan(context.Context, string, string, string) (Scanned, error) {
	return f.out, nil
}

func admin(t *testing.T) context.Context {
	return ops.WithActor(t.Context(), ops.Actor{Subject: "u1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}})
}

func TestPluginAddListDeleteRoundTrip(t *testing.T) {
	ctx := admin(t)
	svc := New(Options{Pool: storetest.New(t), Clock: &store.Clock{}, Access: kube.NewAccess(dynamic.NewForConfigOrDie(kubetest.Config(t)), 0), Namespaces: []string{kubetest.Namespace(t)}, Scanner: fixedScanner{Scanned{
		Repo: "https://github.com/o/r", Ref: "main", Commit: commit, Path: "sub", Name: "lab-tools", Description: "Tools", Skills: []string{"alpha", "beta"}}}})

	added, err := svc.PluginAdd(ctx, contract.PluginAddIn{PluginScanIn: contract.PluginScanIn{Repo: "https://github.com/o/r", Ref: "main", Path: "sub"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PluginAdd(ctx, contract.PluginAddIn{PluginScanIn: contract.PluginScanIn{Repo: "https://github.com/o/r", Ref: "main", Path: "sub"}}); err == nil {
		t.Fatal("the same repository, commit and path twice was accepted")
	}
	list, err := svc.PluginList(ctx, contract.PluginListIn{})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	got, err := svc.PluginGet(ctx, contract.PluginIDIn{ID: added.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo != "https://github.com/o/r" || got.Ref != "main" || got.Commit != commit || got.Path != "sub" || got.Name != "lab-tools" ||
		!slices.Equal(got.Skills, []string{"alpha", "beta"}) || got.AddedBy != "Ada" || got.AddedAt.IsZero() {
		t.Fatalf("plugin = %+v", got)
	}
	if _, err := svc.PluginDelete(ctx, contract.PluginDeleteIn{ID: added.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PluginGet(ctx, contract.PluginIDIn{ID: added.ID}); err == nil {
		t.Fatal("a deleted plugin was found")
	}
}
