package resources

import (
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
)

// view builds the Resource of an object. managedFields, which the server keeps for itself, is
// left out the way kubectl leaves it out; every other field stays.
func view(k kube.Kind, o *unstructured.Unstructured, usedBy []contract.ObjectRef) (contract.Resource, error) {
	cp := o.DeepCopy()
	unstructured.RemoveNestedField(cp.Object, "metadata", "managedFields")
	out, err := yaml.Marshal(cp.Object)
	if err != nil {
		return contract.Resource{}, err
	}
	if usedBy == nil {
		usedBy = []contract.ObjectRef{}
	}
	return contract.Resource{
		Kind: k.ID, Namespace: o.GetNamespace(), Name: o.GetName(), Object: cp.Object, YAML: string(out),
		Version: o.GetResourceVersion(), Conditions: conditions(o), UsedBy: usedBy, ManagedBy: kube.ManagedBy(o),
	}, nil
}

func conditions(o *unstructured.Unstructured) []contract.Condition {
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
