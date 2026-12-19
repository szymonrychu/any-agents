package kube

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var crdGVR = schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}

// Served is a kind as the cluster serves it: its version, scope and schema come from the CRD.
type Served struct {
	Kind       Kind
	GVR        schema.GroupVersionResource
	Namespaced bool
	// Schema is the openAPIV3Schema of the served version.
	Schema map[string]any
}

// Access reads and writes the kinds of the allow list with the dynamic client, so that every
// field of an object, also one this code has never heard of, passes through. It has no method
// for a kind outside the list, and none that watches Secrets or lists them but by the discovery label.
type Access struct {
	dyn dynamic.Interface
	ttl time.Duration

	mu     sync.Mutex
	served map[string]cachedServed
}

type cachedServed struct {
	s  Served
	at time.Time
}

// NewAccess returns an Access. ttl is how long a CRD is remembered; zero means a minute.
func NewAccess(dyn dynamic.Interface, ttl time.Duration) *Access {
	if ttl <= 0 {
		ttl = time.Minute
	}
	return &Access{dyn: dyn, ttl: ttl, served: map[string]cachedServed{}}
}

// ErrNotServed means the cluster has no CRD for a kind of the list, for example because the
// operator that owns it is not installed.
var ErrNotServed = errors.New("the cluster does not serve this kind")

// Served reads the CRD of a kind, or the copy of it that is less than ttl old.
func (a *Access) Served(ctx context.Context, k Kind) (Served, error) {
	a.mu.Lock()
	c, ok := a.served[k.ID]
	a.mu.Unlock()
	if ok && time.Since(c.at) < a.ttl {
		return c.s, nil
	}
	crd, err := a.dyn.Resource(crdGVR).Get(ctx, k.CRDName(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return Served{}, fmt.Errorf("%w: %s", ErrNotServed, k.Kind)
	}
	if err != nil {
		return Served{}, err
	}
	s, err := servedFrom(k, crd)
	if err != nil {
		return Served{}, err
	}
	a.mu.Lock()
	a.served[k.ID] = cachedServed{s: s, at: time.Now()}
	a.mu.Unlock()
	return s, nil
}

func servedFrom(k Kind, crd *unstructured.Unstructured) (Served, error) {
	versions, _, _ := unstructured.NestedSlice(crd.Object, "spec", "versions")
	type candidate struct {
		name    string
		storage bool
		schema  map[string]any
	}
	var served []candidate
	for _, v := range versions {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if s, _ := m["served"].(bool); !s {
			continue
		}
		name, _ := m["name"].(string)
		storage, _ := m["storage"].(bool)
		sch, _, _ := unstructured.NestedMap(m, "schema", "openAPIV3Schema")
		served = append(served, candidate{name, storage, sch})
	}
	if len(served) == 0 {
		return Served{}, fmt.Errorf("%w: %s has no served version", ErrNotServed, k.Kind)
	}
	// The storage version is the one the cluster keeps; otherwise the newest by name.
	sort.SliceStable(served, func(i, j int) bool {
		if served[i].storage != served[j].storage {
			return served[i].storage
		}
		return served[i].name > served[j].name
	})
	scope, _, _ := unstructured.NestedString(crd.Object, "spec", "scope")
	best := served[0]
	return Served{
		Kind: k, Namespaced: scope == "Namespaced", Schema: best.schema,
		GVR: schema.GroupVersionResource{Group: k.Group, Version: best.name, Resource: k.Plural()},
	}, nil
}

func (a *Access) resource(s Served, namespace string) dynamic.ResourceInterface {
	if s.Namespaced {
		return a.dyn.Resource(s.GVR).Namespace(namespace)
	}
	return a.dyn.Resource(s.GVR)
}

// Get reads one object.
func (a *Access) Get(ctx context.Context, s Served, namespace, name string) (*unstructured.Unstructured, error) {
	return a.resource(s, namespace).Get(ctx, name, metav1.GetOptions{})
}

// List reads one page of the objects of a namespace. For a cluster-scoped kind the namespace is ignored.
func (a *Access) List(ctx context.Context, s Served, namespace string, limit int64, cont string) (*unstructured.UnstructuredList, error) {
	return a.resource(s, namespace).List(ctx, metav1.ListOptions{Limit: limit, Continue: cont})
}

// WriteOptions says how a write is made.
type WriteOptions struct {
	DryRun bool
	// FieldManager names who writes, as Kubernetes records it.
	FieldManager string
}

// strictFields makes the cluster refuse a field the kind does not have, in a dry run too.
const strictFields = "Strict"

func (w WriteOptions) create() metav1.CreateOptions {
	o := metav1.CreateOptions{FieldManager: w.FieldManager, FieldValidation: strictFields}
	if w.DryRun {
		o.DryRun = []string{metav1.DryRunAll}
	}
	return o
}

func (w WriteOptions) update() metav1.UpdateOptions {
	o := metav1.UpdateOptions{FieldManager: w.FieldManager, FieldValidation: strictFields}
	if w.DryRun {
		o.DryRun = []string{metav1.DryRunAll}
	}
	return o
}

// Create stores a new object.
func (a *Access) Create(ctx context.Context, s Served, o *unstructured.Unstructured, w WriteOptions) (*unstructured.Unstructured, error) {
	return a.resource(s, o.GetNamespace()).Create(ctx, o, w.create())
}

// Replace stores o over the object of the same name. Its metadata.resourceVersion must be the one
// the caller read: the cluster refuses a stale one with a conflict.
func (a *Access) Replace(ctx context.Context, s Served, o *unstructured.Unstructured, w WriteOptions) (*unstructured.Unstructured, error) {
	return a.resource(s, o.GetNamespace()).Update(ctx, o, w.update())
}

// Delete removes an object; with a resource version it fails when the object moved on.
func (a *Access) Delete(ctx context.Context, s Served, namespace, name, resourceVersion string) error {
	opts := metav1.DeleteOptions{}
	if resourceVersion != "" {
		opts.Preconditions = &metav1.Preconditions{ResourceVersion: &resourceVersion}
	}
	return a.resource(s, namespace).Delete(ctx, name, opts)
}

// SecretShape is what the console may know of a Secret: its name and the names of its keys.
type SecretShape struct {
	Namespace, Name, Version string
	Keys                     []string
}

var secretGVR = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}

// ErrSecretsNotListable means no Role of the process lets it list Secrets in the namespace.
var ErrSecretsNotListable = errors.New("the service may not list Secrets here; add the namespace to secretDiscovery.namespaces")

// ErrSecretListChanged means the Kubernetes list expired while it was read page by page.
var ErrSecretListChanged = errors.New("the Secret list changed, retry")

// secretListPage is how many Secrets one Kubernetes request asks for.
const secretListPage = 100

// ErrSecretNotReadable means no Role of the process names the Secret.
var ErrSecretNotReadable = errors.New("no Role names this Secret")

// SecretNotReadable is the text for a Secret that no Role names. The chart value to add it to
// depends on who refers to it: the server reads the Secrets of Webhooks, the gate those of Repositories.
func SecretNotReadable(name string, referrers ...string) string {
	var values []string
	for _, k := range referrers {
		v := "server.readableSecrets"
		if k == "repositories" {
			v = "gate.readableSecrets"
		}
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	if len(values) == 0 {
		values = []string{"server.readableSecrets"}
	}
	return "the service may not read Secret " + Safe(name) + "; add it to " + strings.Join(values, " or ")
}

// secretKeys is the sorted names of the keys of a Secret. A Secret read from the API holds data only.
func secretKeys(o *unstructured.Unstructured) []string {
	m, _, _ := unstructured.NestedMap(o.Object, "data")
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SecretShape reads a Secret with get and keeps only the names of its keys. The values are dropped
// at once and never leave this function.
func (a *Access) SecretShape(ctx context.Context, namespace, name string) (SecretShape, error) {
	o, err := a.dyn.Resource(secretGVR).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsForbidden(err) {
		return SecretShape{}, fmt.Errorf("%w: %s", ErrSecretNotReadable, Safe(name))
	}
	if err != nil {
		return SecretShape{}, err
	}
	return SecretShape{Namespace: namespace, Name: name, Version: o.GetResourceVersion(), Keys: secretKeys(o)}, nil
}

// ListSecretShapes lists the Secrets of a namespace that carry LabelExposed, with the names of
// their keys, sorted by name. It reads the Kubernetes pages itself, so no continue token leaves
// it, and drops every value and object as it goes.
func (a *Access) ListSecretShapes(ctx context.Context, namespace string) ([]SecretShape, error) {
	var out []SecretShape
	opts := metav1.ListOptions{LabelSelector: LabelExposed + "=" + LabelExposedValue, Limit: secretListPage}
	for {
		list, err := a.dyn.Resource(secretGVR).Namespace(namespace).List(ctx, opts)
		switch {
		case apierrors.IsForbidden(err):
			return nil, ErrSecretsNotListable
		case apierrors.IsResourceExpired(err), apierrors.IsGone(err):
			return nil, ErrSecretListChanged
		case err != nil:
			return nil, Translate(err)
		}
		for i := range list.Items {
			o := &list.Items[i]
			if o.GetLabels()[LabelExposed] != LabelExposedValue {
				continue
			}
			out = append(out, SecretShape{Namespace: namespace, Name: o.GetName(), Version: o.GetResourceVersion(), Keys: secretKeys(o)})
		}
		if opts.Continue = list.GetContinue(); opts.Continue == "" {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
