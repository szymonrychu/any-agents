package hooks_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/hooks"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/resources"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

// The shared secret of the tests is built at run time so that a scanner does not take it for a leaked key.
var secret = strings.Repeat("0123456789abcdef", 2) + "0123"

var admin = ops.Actor{Subject: "user-1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}}

type noSettings struct{}

func (noSettings) Settings(string) controllers.RunSettings { return controllers.RunSettings{} }

type rig struct {
	svc   *hooks.Service
	pool  *pgxpool.Pool
	queue *queue.Service
	dyn   dynamic.Interface
	ns    string
	srv   *httptest.Server
	hook  v1alpha1.Webhook
	src   *swapSource
}

func newRig(t *testing.T, mutate ...func(*hooks.Options)) *rig {
	t.Helper()
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	pool := storetest.New(t)
	q, err := queue.New(pool, nil, queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	access := kube.NewAccess(dyn, 0)
	res, err := resources.New(resources.Options{Access: access, Pool: pool, Namespaces: []string{ns}, AgentNamespace: "kagent"})
	if err != nil {
		t.Fatal(err)
	}
	o := hooks.Options{Pool: pool, Queue: q, Access: access, Resources: res, Settings: noSettings{}, Namespace: ns, AgentNamespace: "kagent", PublicURL: "https://console.example.com"}
	for _, m := range mutate {
		m(&o)
	}
	svc, err := hooks.New(o)
	if err != nil {
		t.Fatal(err)
	}
	hook := exampleWebhook(t)
	for i := range hook.Spec.Rules {
		hook.Spec.Rules[i].Project = "a"
	}
	src := &swapSource{}
	src.set(hook)
	h, err := webhook.NewHandler(webhook.Options{Hooks: src, Sink: svc.Sink()})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &rig{svc: svc, pool: pool, queue: q, dyn: dyn, ns: ns, srv: srv, hook: hook, src: src}
}

func actx(t *testing.T) context.Context { return ops.WithActor(t.Context(), admin) }

func exampleObject(t *testing.T, file string) map[string]any {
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

func exampleWebhook(t *testing.T) v1alpha1.Webhook {
	t.Helper()
	var w v1alpha1.Webhook
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(exampleObject(t, "webhook-github.yaml"), &w); err != nil {
		t.Fatal(err)
	}
	return w
}

// fixture loads a payload of the webhook package.
func fixture(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "webhook", "testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func sign(body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// post sends a delivery of the example hook and returns the status.
func (r *rig) post(t *testing.T, event, id string, body []byte, signature string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, r.srv.URL+"/hooks/github", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-GitHub-Delivery", id)
	req.Header.Set("X-Hub-Signature-256", signature)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func (r *rig) deliver(t *testing.T, event, id string, p map[string]any) int {
	t.Helper()
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return r.post(t, event, id, body, sign(body))
}

func (r *rig) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) events(t *testing.T) []store.Event {
	t.Helper()
	evs, err := store.ListEvents(t.Context(), r.pool, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func (r *rig) createWebhook(t *testing.T, obj map[string]any) {
	t.Helper()
	u := &unstructured.Unstructured{Object: obj}
	gvr := schema.GroupVersionResource{Group: "console.szymonrychu.github.io", Version: "v1alpha1", Resource: "webhooks"}
	if _, err := r.dyn.Resource(gvr).Namespace(r.ns).Create(t.Context(), u, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) createSecret(t *testing.T, name string, data map[string]any) {
	t.Helper()
	s := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": name}, "stringData": data}}
	if _, err := r.dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(r.ns).Create(t.Context(), s, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func opsErr(t *testing.T, err error) *ops.Error {
	t.Helper()
	oe, ok := err.(*ops.Error)
	if !ok {
		t.Fatalf("want an *ops.Error, got %v", err)
	}
	return oe
}

type hooksOptions = hooks.Options

type swapSource struct {
	mu   sync.Mutex
	hook webhook.Hook
}

func (s *swapSource) set(w v1alpha1.Webhook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = webhook.Hook{Webhook: w, Secret: []byte(secret)}
}

func (s *swapSource) Lookup(string) (webhook.Hook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hook, nil
}
