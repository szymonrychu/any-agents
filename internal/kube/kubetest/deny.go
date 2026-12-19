package kubetest

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

// DenySecrets wraps dyn so that every get and list of a Secret answers Forbidden, as the API server does for
// a Secret the service has no Role for. Everything else passes through.
func DenySecrets(dyn dynamic.Interface) dynamic.Interface { return denySecrets{dyn} }

type denySecrets struct{ dynamic.Interface }

func (d denySecrets) Resource(gvr schema.GroupVersionResource) dynamic.NamespaceableResourceInterface {
	r := d.Interface.Resource(gvr)
	if gvr.Resource != "secrets" {
		return r
	}
	return deniedResource{r, gvr}
}

type deniedResource struct {
	dynamic.NamespaceableResourceInterface
	gvr schema.GroupVersionResource
}

func (d deniedResource) Namespace(ns string) dynamic.ResourceInterface {
	return deniedNamespaced{d.NamespaceableResourceInterface.Namespace(ns), d.gvr}
}

type deniedNamespaced struct {
	dynamic.ResourceInterface
	gvr schema.GroupVersionResource
}

func (d deniedNamespaced) Get(_ context.Context, name string, _ metav1.GetOptions, _ ...string) (*unstructured.Unstructured, error) {
	return nil, apierrors.NewForbidden(d.gvr.GroupResource(), name, errDenied)
}

func (d deniedNamespaced) List(_ context.Context, _ metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	return nil, apierrors.NewForbidden(d.gvr.GroupResource(), "", errDenied)
}

var errDenied = errorString("no Role names this Secret")

type errorString string

func (e errorString) Error() string { return string(e) }
