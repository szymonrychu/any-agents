package resources_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/resources"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

type rig struct {
	svc  *resources.Service
	dyn  dynamic.Interface
	ns   string
	pool *pgxpool.Pool
	ctx  context.Context
}

var admin = ops.Actor{Subject: "user-1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}}

func newRig(t *testing.T) *rig {
	return newRigWith(t, func(d dynamic.Interface) dynamic.Interface { return d })
}

func newRigWith(t *testing.T, wrap func(dynamic.Interface) dynamic.Interface) *rig {
	t.Helper()
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	pool := storetest.New(t)
	svc, err := resources.New(resources.Options{Access: kube.NewAccess(wrap(dyn), 0), Pool: pool, Namespaces: []string{ns}, AgentNamespace: ns})
	if err != nil {
		t.Fatal(err)
	}
	return &rig{svc: svc, dyn: dyn, ns: ns, pool: pool, ctx: ops.WithActor(t.Context(), admin)}
}

func (r *rig) apply(t *testing.T, kind, name string, obj map[string]any, version string) (contract.Resource, error) {
	t.Helper()
	return r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: kind, Namespace: r.nsFor(kind), Name: name, Object: obj, ResourceVersion: version})
}

func (r *rig) nsFor(kind string) string {
	if k, ok := kube.KindByID(kind); ok && !k.Namespaced {
		return "_"
	}
	return r.ns
}

func (r *rig) get(t *testing.T, kind, name string) contract.Resource {
	t.Helper()
	got, err := r.svc.ResourceGet(r.ctx, contract.ResourceIn{Kind: kind, Namespace: r.nsFor(kind), Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// raw creates an object behind the service's back, the way kubectl or helm would.
func (r *rig) raw(t *testing.T, gvr schema.GroupVersionResource, namespaced bool, obj map[string]any) {
	t.Helper()
	u := &unstructured.Unstructured{Object: obj}
	var ri dynamic.ResourceInterface = r.dyn.Resource(gvr)
	if namespaced {
		u.SetNamespace(r.ns)
		ri = r.dyn.Resource(gvr).Namespace(r.ns)
	}
	if _, err := ri.Create(t.Context(), u, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func opsErr(t *testing.T, err error) *ops.Error {
	t.Helper()
	var oe *ops.Error
	if !errors.As(err, &oe) {
		t.Fatalf("want an *ops.Error, got %v", err)
	}
	return oe
}

func (r *rig) events(t *testing.T) []store.Event {
	t.Helper()
	evs, err := store.ListEvents(t.Context(), r.pool, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func mustYAML(t *testing.T, v any) string {
	t.Helper()
	b, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var (
	harnessGVR = schema.GroupVersionResource{Group: "api.kagent.dev", Version: "v1alpha3", Resource: "harnesses"}
	secretGVR  = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
)

// example reads an example object of api/v1alpha1.
func example(t *testing.T, file string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "v1alpha1", "examples", file))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
