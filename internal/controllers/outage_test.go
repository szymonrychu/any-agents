package controllers_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

type silentSecrets struct {
	dynamic.Interface
	silent *atomic.Bool
}

func (s silentSecrets) Resource(gvr schema.GroupVersionResource) dynamic.NamespaceableResourceInterface {
	r := s.Interface.Resource(gvr)
	if gvr.Resource != "secrets" {
		return r
	}
	return silentResource{r, s.silent}
}

type silentResource struct {
	dynamic.NamespaceableResourceInterface
	silent *atomic.Bool
}

func (s silentResource) Namespace(ns string) dynamic.ResourceInterface {
	return silentNamespaced{s.NamespaceableResourceInterface.Namespace(ns), s.silent}
}

type silentNamespaced struct {
	dynamic.ResourceInterface
	silent *atomic.Bool
}

func (s silentNamespaced) Get(ctx context.Context, name string, o metav1.GetOptions, sub ...string) (*unstructured.Unstructured, error) {
	if s.silent.Load() {
		return nil, errors.New("connection refused")
	}
	return s.ResourceInterface.Get(ctx, name, o, sub...)
}

type anySink struct{}

func (anySink) Store(context.Context, webhook.Delivery) error { return nil }

func (anySink) Ignore(context.Context, webhook.Ignored) error { return nil }

func deliver(t *testing.T, c *controllers.Controllers, secret ...string) *http.Response {
	t.Helper()
	h, err := webhook.NewHandler(webhook.Options{Hooks: c, Sink: anySink{}})
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join("..", "webhook", "testdata", "github_issue_comment.json"))
	if err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("s", 40)
	if len(secret) > 0 {
		key = secret[0]
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(body)
	srv := httptest.NewServer(h)
	defer srv.Close()
	req, err := http.NewRequest("POST", srv.URL+"/hooks/github", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"Content-Type": "application/json", "X-GitHub-Event": "issue_comment", "X-GitHub-Delivery": "d1",
		"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))} {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp
}

func TestADeliveryIsNotRefusedWhileTheSecretCannotBeRead(t *testing.T) {
	var silent atomic.Bool
	silent.Store(true)
	var dyn dynamic.Interface
	r := startWith(t, nil, func(d dynamic.Interface) dynamic.Interface { dyn = silentSecrets{d, &silent}; return dyn })
	want := func(when string, code int) {
		t.Helper()
		got := deliver(t, r.c)
		if got.StatusCode != code || (code == http.StatusServiceUnavailable) != (got.Header.Get("Retry-After") != "") {
			t.Fatalf("%s: %d, Retry-After %q, want %d", when, got.StatusCode, got.Header.Get("Retry-After"), code)
		}
	}
	r.secret(t, "github-webhook", goodSecret())
	r.create(t, "webhooks", example(t, "webhook-github.yaml"))
	waitFor(t, func() bool { _, ok := r.c.Webhook("github"); return ok })
	want("no value is known", http.StatusServiceUnavailable)

	silent.Store(false)
	want("the Secret is read", http.StatusAccepted)
	silent.Store(true)
	time.Sleep(time.Second) // longer than a value counts as fresh
	want("the last good value", http.StatusAccepted)

	fresh, err := controllers.New(controllers.Options{Dyn: dyn, Namespace: r.ns, AgentNamespace: "kagent"})
	if err != nil {
		t.Fatal(err)
	}
	if got := deliver(t, fresh); got.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("before the cache is synced: %d", got.StatusCode)
	}

	if err := r.dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(r.ns).Delete(t.Context(), "github-webhook", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	silent.Store(false)
	waitFor(t, func() bool { return deliver(t, r.c).StatusCode == http.StatusUnauthorized })
	silent.Store(true)
	want("the cluster said that the Secret is gone, then nothing", http.StatusServiceUnavailable)
}

func TestARotatedSecretIsNotAnswered401WhileTheValueCannotBeRefreshed(t *testing.T) {
	var silent atomic.Bool
	r := startWith(t, nil, func(d dynamic.Interface) dynamic.Interface { return silentSecrets{d, &silent} })
	old, rotated := strings.Repeat("s", 40), strings.Repeat("n", 40)
	r.secret(t, "github-webhook", goodSecret())
	r.create(t, "webhooks", example(t, "webhook-github.yaml"))
	waitFor(t, func() bool { _, ok := r.c.Webhook("github"); return ok })
	if got := deliver(t, r.c, old); got.StatusCode != http.StatusAccepted {
		t.Fatalf("cached value: %d", got.StatusCode)
	}

	secrets := r.dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(r.ns)
	o, err := secrets.Get(t.Context(), "github-webhook", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	o.Object["stringData"] = map[string]any{"WEBHOOK_SECRET": rotated}
	if _, err := secrets.Update(t.Context(), o, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	silent.Store(true)
	time.Sleep(time.Second) // longer than a value counts as fresh
	if got := deliver(t, r.c, rotated); got.StatusCode != http.StatusServiceUnavailable || got.Header.Get("Retry-After") == "" {
		t.Fatalf("new secret, stale value: %d, Retry-After %q", got.StatusCode, got.Header.Get("Retry-After"))
	}
	if got := deliver(t, r.c, old); got.StatusCode != http.StatusAccepted {
		t.Fatalf("old secret, stale value: %d", got.StatusCode)
	}

	silent.Store(false)
	waitFor(t, func() bool { return deliver(t, r.c, rotated).StatusCode == http.StatusAccepted })
	if got := deliver(t, r.c, old); got.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old secret, fresh value: %d", got.StatusCode)
	}
}
