package resources_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/contract"
)

type listCounter struct {
	dynamic.Interface
	n *atomic.Int64
}

func (c listCounter) Resource(gvr schema.GroupVersionResource) dynamic.NamespaceableResourceInterface {
	return countedNS{c.Interface.Resource(gvr), c.n}
}

type countedNS struct {
	dynamic.NamespaceableResourceInterface
	n *atomic.Int64
}

func (c countedNS) Namespace(ns string) dynamic.ResourceInterface {
	return counted{c.NamespaceableResourceInterface.Namespace(ns), c.n}
}

func (c countedNS) List(ctx context.Context, o metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	c.n.Add(1)
	return c.NamespaceableResourceInterface.List(ctx, o)
}

type counted struct {
	dynamic.ResourceInterface
	n *atomic.Int64
}

func (c counted) List(ctx context.Context, o metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	c.n.Add(1)
	return c.ResourceInterface.List(ctx, o)
}

var policyGVR = schema.GroupVersionResource{Group: "console.szymonrychu.github.io", Version: "v1alpha1", Resource: "runpolicies"}

func policy(name string) map[string]any {
	return map[string]any{"apiVersion": "console.szymonrychu.github.io/v1alpha1", "kind": "RunPolicy", "metadata": map[string]any{"name": name}, "spec": map[string]any{}}
}

func TestParallelReadsShareOneUsedByScanAndAWriteDropsIt(t *testing.T) {
	var n atomic.Int64
	newCounted := func() *rig {
		r := newRigWith(t, func(d dynamic.Interface) dynamic.Interface { return listCounter{d, &n} })
		r.raw(t, policyGVR, true, policy("p"))
		return r
	}
	read := func(r *rig) {
		if _, err := r.svc.ResourceList(r.ctx, contract.ResourceListIn{Kind: "runpolicies", Namespace: r.ns}); err != nil {
			t.Error(err)
		}
	}
	probe := newCounted()
	read(probe)
	scan := n.Load() - 1 // minus the list of the kind itself
	if scan < 2 {
		t.Fatalf("a scan lists every served kind, counted %d", scan)
	}

	r := newCounted()
	n.Store(0)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); read(r) }()
	}
	wg.Wait()
	read(r)
	if got, want := n.Load(), scan+7; got != want {
		t.Fatalf("list calls after 7 reads: %d, want %d (one scan of %d plus 7 own lists)", got, want, scan)
	}
	if _, err := r.apply(t, "runpolicies", "q", policy("q"), ""); err != nil {
		t.Fatal(err)
	}
	read(r)
	if got, want := n.Load(), 2*scan+8; got != want {
		t.Fatalf("list calls after a write and a read: %d, want %d", got, want)
	}
}
