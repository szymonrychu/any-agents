package webhook_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/szymonrychu/any-agents/internal/webhook"
)

// memorySink stores deliveries once, by the rule of the Sink contract: a
// delivery is a duplicate when its id or its body digest was seen for the hook.
type memorySink struct {
	mu      sync.Mutex
	tracker webhook.Tracker
	stored  []webhook.Delivery
}

func (m *memorySink) Ignore(context.Context, webhook.Ignored) error { return nil }

func (m *memorySink) Store(_ context.Context, d webhook.Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tracker.Seen(d) {
		return nil
	}
	m.stored = append(m.stored, d)
	return nil
}

func deliveryWith(t *testing.T, r *rig, body payload, id string) {
	t.Helper()
	if status := r.github(t, "pull_request", body, id); status != 202 {
		t.Fatalf("status %d", status)
	}
}

func TestReplayWithANewDeliveryIdIsADuplicate(t *testing.T) {
	sink := &memorySink{}
	r := start(t, func(o *webhook.Options, _ *httptest.Server) { o.Sink = sink })
	deliveryWith(t, r, fixture(t, "github_pull_request"), "first")
	deliveryWith(t, r, fixture(t, "github_pull_request"), "replayed-with-a-new-id")
	if len(sink.stored) != 1 {
		t.Fatalf("stored %d deliveries, want 1", len(sink.stored))
	}
}

func TestADifferentBodyWithTheSameIdIsADuplicate(t *testing.T) {
	sink := &memorySink{}
	r := start(t, func(o *webhook.Options, _ *httptest.Server) { o.Sink = sink })
	deliveryWith(t, r, fixture(t, "github_pull_request"), "same")
	deliveryWith(t, r, fixture(t, "github_pull_request").set(t, "pull_request.title", "another title"), "same")
	if len(sink.stored) != 1 {
		t.Fatalf("stored %d deliveries, want 1", len(sink.stored))
	}
}

func TestADifferentBodyAndIdIsNew(t *testing.T) {
	sink := &memorySink{}
	r := start(t, func(o *webhook.Options, _ *httptest.Server) { o.Sink = sink })
	deliveryWith(t, r, fixture(t, "github_pull_request"), "one")
	deliveryWith(t, r, fixture(t, "github_pull_request").set(t, "pull_request.title", "another title"), "two")
	if len(sink.stored) != 2 {
		t.Fatalf("stored %d deliveries, want 2", len(sink.stored))
	}
}

func TestTheKeysAreReadyToStoreAndBelongToTheHook(t *testing.T) {
	r := start(t)
	deliveryWith(t, r, fixture(t, "github_pull_request"), "k-1")
	d := r.sink.deliveries()[0]
	if d.IDKey != "github/id/k-1" || !strings.HasPrefix(d.BodyKey, "github/body/") || len(d.BodyKey) != len("github/body/")+64 {
		t.Fatalf("keys %q %q", d.IDKey, d.BodyKey)
	}
	if len(d.BodyDigest) != 64 {
		t.Fatalf("digest %q", d.BodyDigest)
	}
	var tracker webhook.Tracker
	other := d
	other.Hook, other.IDKey, other.BodyKey = "second", "second/id/k-1", webhook.BodyKey("second", d.BodyDigest)
	if tracker.Seen(d) || tracker.Seen(other) {
		t.Fatal("the same id and body on another hook are not duplicates")
	}
	if !tracker.Seen(d) {
		t.Fatal("a repeat on the same hook is a duplicate")
	}
}
