package resources

import (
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
		Version: o.GetResourceVersion(), Conditions: kube.Conditions(o), UsedBy: usedBy, ManagedBy: kube.ManagedBy(o),
	}, nil
}
