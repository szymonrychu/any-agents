package kube

import (
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/szymonrychu/any-agents/internal/contract"
)

// Conditions reads status.conditions of an object; it is never nil.
func Conditions(o *unstructured.Unstructured) []contract.Condition {
	list, _, _ := unstructured.NestedSlice(o.Object, "status", "conditions")
	out := []contract.Condition{}
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		c := contract.Condition{}
		c.Type, _ = m["type"].(string)
		c.Status, _ = m["status"].(string)
		c.Reason, _ = m["reason"].(string)
		c.Message, _ = m["message"].(string)
		if s, _ := m["lastTransitionTime"].(string); s != "" {
			c.LastTransitionTime, _ = time.Parse(time.RFC3339, s)
		}
		if c.Type != "" {
			out = append(out, c)
		}
	}
	return out
}
