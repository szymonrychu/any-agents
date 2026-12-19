package plugins

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

func bundle(url, sha string) []any {
	return []any{map[string]any{"skills": []any{"alpha"}, "source": map[string]any{"git": map[string]any{"url": url, "commit": sha}}}}
}

func TestPluginUsageListsTheObjectsThatPinTheCommitAndDeleteIsRefused(t *testing.T) {
	ctx := admin(t)
	ns := kubetest.Namespace(t)
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	create := func(resource, kind, name string, spec map[string]any) {
		t.Helper()
		u := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": kind,
			"metadata": map[string]any{"name": name, "namespace": ns}, "spec": spec}}
		gvr := schema.GroupVersionResource{Group: "api.kagent.dev", Version: "v1alpha3", Resource: resource}
		if _, err := dyn.Resource(gvr).Namespace(ns).Create(ctx, u, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	other := "fedcba9876543210fedcba9876543210fedcba98"
	create("agenttemplates", "AgentTemplate", "uses", map[string]any{"plugins": bundle("https://github.com/o/r", commit)})
	create("agenttemplates", "AgentTemplate", "older", map[string]any{"plugins": bundle("https://github.com/o/r", other)})
	create("agents", "Agent", "inline", map[string]any{"harnessRef": map[string]any{"name": "h"},
		"template": map[string]any{"inline": map[string]any{"plugins": bundle("https://github.com/O/r.git", commit)}}})

	svc := New(Options{Pool: storetest.New(t), Clock: &store.Clock{}, Access: kube.NewAccess(dyn, 0), Namespaces: []string{ns},
		Scanner: fixedScanner{Scanned{Repo: "https://github.com/o/r", Ref: "main", Commit: commit, Name: "lab-tools"}}})
	added, err := svc.PluginAdd(ctx, contract.PluginAddIn{PluginScanIn: contract.PluginScanIn{Repo: "https://github.com/o/r", Ref: "main"}})
	if err != nil {
		t.Fatal(err)
	}

	usage, err := svc.PluginUsage(ctx, contract.PluginIDIn{ID: added.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(usage.Templates) != 1 || usage.Templates[0] != (contract.ObjectRef{Kind: "agenttemplates", Namespace: ns, Name: "uses"}) ||
		len(usage.Agents) != 1 || usage.Agents[0] != (contract.ObjectRef{Kind: "agents", Namespace: ns, Name: "inline"}) {
		t.Fatalf("usage = %+v", usage)
	}

	_, err = svc.PluginDelete(ctx, contract.PluginDeleteIn{ID: added.ID})
	if err == nil || !strings.Contains(err.Error(), ns+"/uses") || !strings.Contains(err.Error(), ns+"/inline") {
		t.Fatalf("delete of a used plugin: %v", err)
	}
	if _, err := svc.PluginGet(ctx, contract.PluginIDIn{ID: added.ID}); err != nil {
		t.Fatalf("the refused plugin is gone: %v", err)
	}
}
