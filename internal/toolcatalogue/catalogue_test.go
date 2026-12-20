package toolcatalogue

import (
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

func gvr(plural string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "api.kagent.dev", Version: "v1alpha3", Resource: plural}
}

func TestCatalogueMergesRegistryDiscoveredAndBoundTools(t *testing.T) {
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	create := func(plural, kind, name string, spec map[string]any) *unstructured.Unstructured {
		o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": kind, "metadata": map[string]any{"name": name}, "spec": spec}}
		got, err := dyn.Resource(gvr(plural)).Namespace(ns).Create(t.Context(), o, metav1.CreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	sdd := create("remotemcpservers", "RemoteMCPServer", "sdd", map[string]any{"url": "http://sdd/mcp", "description": "sdd"})
	sdd.Object["status"] = map[string]any{"discoveredTools": []any{
		map[string]any{"name": "spec_get", "description": "reads a spec"},
		map[string]any{"name": "spec_list", "description": "lists specs"},
	}}
	if _, err := dyn.Resource(gvr("remotemcpservers")).Namespace(ns).UpdateStatus(t.Context(), sdd, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	create("remotemcpservers", "RemoteMCPServer", "gitlab", map[string]any{"url": "http://gitlab/mcp", "description": "gitlab"})
	bind := func(server string, tools ...any) map[string]any {
		return map[string]any{"mcp": map[string]any{"server": map[string]any{"kind": "RemoteMCPServer", "name": server}, "tools": tools}}
	}
	create("agenttemplates", "AgentTemplate", "t1", map[string]any{"tools": []any{bind("gitlab", "get_file_contents", "list_issues"), bind("sdd", "ignored_because_discovered")}})
	create("agents", "Agent", "a1", map[string]any{"harnessRef": map[string]any{"name": "h"}, "template": map[string]any{"inline": map[string]any{"tools": []any{bind("gitlab", "get_file_contents")}}}})

	svc := New(Options{Access: kube.NewAccess(dyn, 0), Namespace: ns, Operations: func() []*ops.Operation {
		return []*ops.Operation{{Op: ops.Op{Name: "run_get", Summary: "Get a run", Formerly: []string{"run_fetch"}}}}
	}})
	got, err := svc.ToolCatalogueList(t.Context(), contract.ToolCatalogueListIn{})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, c := range got.Items {
		lines = append(lines, fmt.Sprintf("%s/%s:%s:%v", c.Server, c.Name, c.Source, c.Formerly))
	}
	want := []string{
		"any-agents/run_get:registry:[run_fetch]",
		"gitlab/get_file_contents:bound:[]",
		"gitlab/list_issues:bound:[]",
		"sdd/spec_get:discovered:[]",
		"sdd/spec_list:discovered:[]",
	}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Fatalf("catalogue = %v\nwant %v", lines, want)
	}
	if got.Items[3].Description != "reads a spec" {
		t.Errorf("description = %q", got.Items[3].Description)
	}

	page, err := svc.ToolCatalogueList(t.Context(), contract.ToolCatalogueListIn{Page: ops.Page{Limit: 2}})
	if err != nil || len(page.Items) != 2 || page.NextCursor != "gitlab/get_file_contents" {
		t.Fatalf("page: %v, %q, %v", page.Items, page.NextCursor, err)
	}
	next, _ := svc.ToolCatalogueList(t.Context(), contract.ToolCatalogueListIn{Page: ops.Page{Limit: 2, Cursor: page.NextCursor}})
	if len(next.Items) != 2 || next.Items[0].Name != "list_issues" {
		t.Fatalf("second page: %v", next.Items)
	}

	only, err := svc.ToolCatalogueList(t.Context(), contract.ToolCatalogueListIn{Server: "sdd"})
	if err != nil || len(only.Items) != 2 {
		t.Fatalf("server filter: %v, %v", only.Items, err)
	}
}
