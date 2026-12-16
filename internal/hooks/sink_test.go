package hooks_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/store"
)

func review(t *testing.T) map[string]any {
	return fixture(t, "github_pull_request_review")
}

func comment(t *testing.T, id int64) map[string]any {
	p := fixture(t, "github_pull_request_review_comment")
	p["comment"].(map[string]any)["id"] = id
	return p
}

func TestAReviewWithFourCommentsGivesOneRunWithFiveEvents(t *testing.T) {
	r := newRig(t)
	if status := r.deliver(t, "pull_request_review", "d-review", review(t)); status != 202 {
		t.Fatalf("review: %d", status)
	}
	for i := range 4 {
		if status := r.deliver(t, "pull_request_review_comment", "d-comment-"+string(rune('a'+i)), comment(t, int64(1700000100+i))); status != 202 {
			t.Fatalf("comment %d: %d", i, status)
		}
	}
	if n := r.count(t, "runs"); n != 1 {
		t.Fatalf("%d runs, want 1", n)
	}
	if n := r.count(t, "deliveries"); n != 5 {
		t.Fatalf("%d deliveries, want 5", n)
	}
	var state string
	var events int
	var agent, group, source, createdBy string
	if err := r.pool.QueryRow(t.Context(), "SELECT state, event_count, agent, group_key, source, created_by FROM runs").Scan(&state, &events, &agent, &group, &source, &createdBy); err != nil {
		t.Fatal(err)
	}
	if state != "held" || events != 5 || agent != "kagent/implementor" || source != "webhook" || createdBy != "webhook:github" || !strings.HasSuffix(group, "/implementor") {
		t.Fatalf("run: state=%s events=%d agent=%s group=%s source=%s by=%s", state, events, agent, group, source, createdBy)
	}
	var linked int
	if err := r.pool.QueryRow(t.Context(), "SELECT count(DISTINCT delivery_id) FROM run_events WHERE delivery_id IS NOT NULL").Scan(&linked); err != nil || linked != 5 {
		t.Fatalf("run events linked to a delivery: %d %v", linked, err)
	}
	// One delivery.received per delivery, written with the delivery, plus the run's own events.
	var received int
	for _, e := range r.events(t) {
		if e.Type == "delivery.received" {
			received++
			if e.Subject.Kind != "delivery" {
				t.Fatalf("event %+v", e)
			}
		}
	}
	if received != 5 {
		t.Fatalf("%d delivery.received events", received)
	}
}

func TestAForgedReplayedOrOversizedDeliveryStartsNothing(t *testing.T) {
	r := newRig(t)
	body, _ := json.Marshal(review(t))

	// Forged: wrong signature, no signature, a signature of another body.
	for name, sig := range map[string]string{"wrong": "sha256=" + strings.Repeat("0", 64), "none": "", "other body": sign([]byte("{}"))} {
		if status := r.post(t, "pull_request_review", "d-forged", body, sig); status != 401 {
			t.Errorf("%s: status %d, want 401", name, status)
		}
	}
	// Oversized: over the limit of the handler, signed correctly.
	big := bytes.Repeat([]byte("a"), 2<<20)
	if status := r.post(t, "pull_request_review", "d-big", big, sign(big)); status != 413 {
		t.Errorf("oversized: status %d, want 413", status)
	}
	if r.count(t, "runs") != 0 || r.count(t, "deliveries") != 0 {
		t.Fatalf("a refused delivery left runs=%d deliveries=%d", r.count(t, "runs"), r.count(t, "deliveries"))
	}

	// Replayed: the real delivery once, then the same body under a new id, then the same id with a changed body.
	if status := r.post(t, "pull_request_review", "d-1", body, sign(body)); status != 202 {
		t.Fatalf("first: %d", status)
	}
	if status := r.post(t, "pull_request_review", "d-2-new-id", body, sign(body)); status != 202 {
		t.Fatalf("same body, new id: %d", status)
	}
	changed := review(t)
	changed["review"].(map[string]any)["body"] = "changed after the fact"
	if status := r.deliver(t, "pull_request_review", "d-1", changed); status != 202 {
		t.Fatalf("same id, other body: %d", status)
	}
	if n := r.count(t, "deliveries"); n != 1 {
		t.Fatalf("%d deliveries after replays, want 1", n)
	}
	var events int
	if err := r.pool.QueryRow(t.Context(), "SELECT event_count FROM runs").Scan(&events); err != nil || r.count(t, "runs") != 1 || events != 1 {
		t.Fatalf("replays changed the run: events=%d err=%v", events, err)
	}
}

func TestTwoIdenticalDeliveriesAtOnceAreStoredOnce(t *testing.T) {
	r := newRig(t)
	body, _ := json.Marshal(review(t))
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if status := r.post(t, "pull_request_review", "race-"+string(rune('a'+i)), body, sign(body)); status != 202 {
				t.Errorf("status %d", status)
			}
		}()
	}
	wg.Wait()
	if n := r.count(t, "deliveries"); n != 1 {
		t.Fatalf("%d deliveries, want 1", n)
	}
	if n := r.count(t, "runs"); n != 1 {
		t.Fatalf("%d runs, want 1", n)
	}
}

func TestADeliveryAndItsRunsAreOneTransaction(t *testing.T) {
	r := newRig(t)
	body, _ := json.Marshal(review(t))
	if _, err := r.pool.Exec(t.Context(), "ALTER TABLE runs RENAME TO runs_away"); err != nil {
		t.Fatal(err)
	}
	if status := r.post(t, "pull_request_review", "d-1", body, sign(body)); status != 503 {
		t.Fatalf("status %d, want 503 so that the forge sends it again", status)
	}
	if n := r.count(t, "deliveries"); n != 0 {
		t.Fatalf("the delivery stayed without its run: %d", n)
	}
	if n := r.count(t, "delivery_keys"); n != 0 {
		t.Fatalf("the body key stayed: %d", n)
	}
	if _, err := r.pool.Exec(t.Context(), "ALTER TABLE runs_away RENAME TO runs"); err != nil {
		t.Fatal(err)
	}
	if status := r.post(t, "pull_request_review", "d-1", body, sign(body)); status != 202 {
		t.Fatalf("redelivery: %d", status)
	}
	if r.count(t, "deliveries") != 1 || r.count(t, "runs") != 1 {
		t.Fatalf("deliveries=%d runs=%d", r.count(t, "deliveries"), r.count(t, "runs"))
	}
}

func TestDeliveriesAreKeptForTheRetentionAndThenPurged(t *testing.T) {
	r := newRig(t, func(o *hooksOptions) { o.Retention = 48 * time.Hour })
	body, _ := json.Marshal(review(t))
	if status := r.post(t, "pull_request_review", "d-1", body, sign(body)); status != 202 {
		t.Fatalf("status %d", status)
	}
	var received, retain time.Time
	if err := r.pool.QueryRow(t.Context(), "SELECT received_at, retain_until FROM deliveries").Scan(&received, &retain); err != nil {
		t.Fatal(err)
	}
	if got := retain.Sub(received); got != 48*time.Hour {
		t.Fatalf("retained for %s", got)
	}
	if p, err := store.Purge(t.Context(), r.pool, retain.Add(-time.Minute), store.Retention{}); err != nil || p.Deliveries != 0 {
		t.Fatalf("purge before: %+v %v", p, err)
	}
	if p, err := store.Purge(t.Context(), r.pool, retain.Add(time.Minute), store.Retention{}); err != nil || p.Deliveries != 1 {
		t.Fatalf("purge after: %+v %v", p, err)
	}
	if r.count(t, "delivery_keys") != 0 {
		t.Fatal("the body key outlived its delivery")
	}
}
