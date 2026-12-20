package projects

import (
	"context"
	"fmt"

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
