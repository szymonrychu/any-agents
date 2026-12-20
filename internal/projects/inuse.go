package projects

import (
	"context"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

func ClusterInUse(dyn dynamic.Interface, namespace string) func(ctx context.Context, project string) ([]string, error) {
	kinds := []struct {
		plural, kind string
		projects     func(o unstructured.Unstructured) []string
	}{
		{"repositories", "Repository", func(o unstructured.Unstructured) []string { return specProjects(o, "project") }},
		{"schedules", "Schedule", func(o unstructured.Unstructured) []string { return specProjects(o, "project") }},
		{"webhooks", "Webhook", ruleProjects},
	}
	return func(ctx context.Context, project string) ([]string, error) {
		var names []string
		for _, k := range kinds {
			list, err := dyn.Resource(v1alpha1.GroupVersion.WithResource(k.plural)).Namespace(namespace).List(ctx, metav1.ListOptions{})
			if err != nil {
				return nil, err
			}
			for _, o := range list.Items {
				for _, p := range k.projects(o) {
					if p == project {
						names = append(names, fmt.Sprintf("%s %s", k.kind, o.GetName()))
						break
					}
				}
			}
		}
		return names, nil
	}
}

func specProjects(o unstructured.Unstructured, field string) []string {
	p, _, _ := unstructured.NestedString(o.Object, "spec", field)
	return []string{p}
}

func ruleProjects(o unstructured.Unstructured) []string {
	rules, _, _ := unstructured.NestedSlice(o.Object, "spec", "rules")
	var out []string
	for _, r := range rules {
		if m, ok := r.(map[string]any); ok {
			p, _ := m["project"].(string)
			out = append(out, p)
		}
	}
	return out
}

func ClusterAgentInUse(dyn dynamic.Interface, namespace string) func(ctx context.Context, agent string) ([]string, error) {
	kinds := []struct{ plural, kind string }{{"repositories", "Repository"}, {"schedules", "Schedule"}, {"webhooks", "Webhook"}}
	return func(ctx context.Context, agent string) ([]string, error) {
		short := agent[strings.LastIndex(agent, "/")+1:]
		names := func(o unstructured.Unstructured, kind string) bool {
			var named []string
			switch kind {
			case "Repository":
				named, _, _ = unstructured.NestedStringSlice(o.Object, "spec", "agents")
				gate, _, _ := unstructured.NestedSlice(o.Object, "spec", "gate")
				for _, g := range gate {
					if m, ok := g.(map[string]any); ok {
						list, _ := m["requesterAgents"].([]any)
						for _, a := range list {
							s, _ := a.(string)
							named = append(named, s)
						}
					}
				}
			case "Schedule":
				a, _, _ := unstructured.NestedString(o.Object, "spec", "agent")
				named = []string{a}
			default:
				rules, _, _ := unstructured.NestedSlice(o.Object, "spec", "rules")
				for _, r := range rules {
					if m, ok := r.(map[string]any); ok {
						a, _ := m["agent"].(string)
						named = append(named, a)
					}
				}
			}
			return slices.Contains(named, agent) || slices.Contains(named, short)
		}
		var out []string
		for _, k := range kinds {
			list, err := dyn.Resource(v1alpha1.GroupVersion.WithResource(k.plural)).Namespace(namespace).List(ctx, metav1.ListOptions{})
			if err != nil {
				return nil, err
			}
			for _, o := range list.Items {
				if names(o, k.kind) {
					out = append(out, fmt.Sprintf("%s %s", k.kind, o.GetName()))
				}
			}
		}
		return out, nil
	}
}
