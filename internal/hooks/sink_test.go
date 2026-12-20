package hooks_test

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/hooks"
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
	var agent, group, source, createdBy, project string
	if err := r.pool.QueryRow(t.Context(), "SELECT state, event_count, agent, group_key, source, created_by, project_id FROM runs").Scan(&state, &events, &agent, &group, &source, &createdBy, &project); err != nil {
		t.Fatal(err)
	}
	if project != "a" {
		t.Fatalf("run project_id = %q, want the project of the rule", project)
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
	var accepted int
	if err := r.pool.QueryRow(t.Context(), "SELECT count(*) FROM deliveries WHERE outcome = 'accepted'").Scan(&accepted); err != nil || accepted != 1 {
		t.Fatalf("%d accepted deliveries after replays, want 1: %v", accepted, err)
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
	var accepted int
	if err := r.pool.QueryRow(t.Context(), "SELECT count(*) FROM deliveries WHERE outcome = 'accepted'").Scan(&accepted); err != nil || accepted != 1 {
		t.Fatalf("%d accepted deliveries, want 1: %v", accepted, err)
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

func fromAStranger(t *testing.T) []byte {
	p := review(t)
	p["sender"].(map[string]any)["login"] = "stranger"
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

type ignoredRow struct{ Outcome, Reason, Event, Payload string }

func (r *rig) ignoredRows(t *testing.T) []ignoredRow {
	t.Helper()
	rows, err := r.pool.Query(t.Context(), "SELECT outcome, reason, event, payload FROM deliveries WHERE outcome = 'ignored' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []ignoredRow
	for rows.Next() {
		var x ignoredRow
		if err := rows.Scan(&x.Outcome, &x.Reason, &x.Event, &x.Payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

func TestAnIgnoredDeliveryHasARowWithItsReason(t *testing.T) {
	r := newRig(t)
	body := fromAStranger(t)
	if status := r.post(t, "pull_request_review", "i-1", body, sign(body)); status != 204 {
		t.Fatalf("status %d", status)
	}
	rows := r.ignoredRows(t)
	if len(rows) != 1 || !strings.Contains(rows[0].Reason, "sender") || rows[0].Event != "pull_request_review" || !strings.Contains(rows[0].Payload, "example-owner/app-a") {
		t.Fatalf("rows: %+v", rows)
	}
	if status := r.post(t, "pull_request_review", "i-1", body, sign(body)); status != 204 || len(r.ignoredRows(t)) != 1 {
		t.Fatalf("the same id and reason again must change nothing: %d %d", status, len(r.ignoredRows(t)))
	}
	if r.count(t, "runs") != 0 || r.count(t, "delivery_keys") != 0 {
		t.Fatal("an ignored delivery made a run or a body key")
	}
	list, err := r.svc.DeliveryList(actx(t), contract.DeliveryListIn{Outcome: contract.DeliveryIgnored})
	if err != nil || len(list.Items) != 1 || list.Items[0].Reason == "" {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestTheSameBodyUnderANewIDHasARowThatNamesTheFirst(t *testing.T) {
	r := newRig(t)
	body, _ := json.Marshal(review(t))
	if status := r.post(t, "pull_request_review", "first", body, sign(body)); status != 202 {
		t.Fatalf("status %d", status)
	}
	var first int64
	if err := r.pool.QueryRow(t.Context(), "SELECT id FROM deliveries WHERE outcome = 'accepted'").Scan(&first); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if status := r.post(t, "pull_request_review", "second", body, sign(body)); status != 202 {
			t.Fatalf("status %d", status)
		}
	}
	rows := r.ignoredRows(t)
	if len(rows) != 1 || !strings.Contains(rows[0].Reason, strconv.FormatInt(first, 10)) {
		t.Fatalf("rows: %+v, first is %d", rows, first)
	}
	if r.post(t, "pull_request_review", "first", body, sign(body)); r.count(t, "deliveries") != 2 || r.count(t, "runs") != 1 {
		t.Fatalf("the same id again changed something: %d deliveries, %d runs", r.count(t, "deliveries"), r.count(t, "runs"))
	}
}

func TestAnIgnoredDeliverySentAgainAfterTheRuleChangedMakesARun(t *testing.T) {
	r := newRig(t)
	body := fromAStranger(t)
	if status := r.post(t, "pull_request_review", "i-1", body, sign(body)); status != 204 {
		t.Fatalf("status %d", status)
	}
	changed := r.hook.DeepCopy()
	changed.Spec.Senders.Logins = append(changed.Spec.Senders.Logins, "stranger")
	r.src.set(*changed)
	if status := r.post(t, "pull_request_review", "i-1", body, sign(body)); status != 202 {
		t.Fatalf("status %d, want 202", status)
	}
	if r.count(t, "runs") != 1 || len(r.ignoredRows(t)) != 1 || r.count(t, "deliveries") != 2 {
		t.Fatalf("runs=%d ignored=%d deliveries=%d", r.count(t, "runs"), len(r.ignoredRows(t)), r.count(t, "deliveries"))
	}
}

func TestAnIgnoredDeliveryThatCannotBeWrittenAnswers503(t *testing.T) {
	r := newRig(t)
	if _, err := r.pool.Exec(t.Context(), "ALTER TABLE deliveries RENAME TO deliveries_away"); err != nil {
		t.Fatal(err)
	}
	body := fromAStranger(t)
	if status := r.post(t, "pull_request_review", "i-1", body, sign(body)); status != 503 {
		t.Fatalf("status %d, want 503", status)
	}
}

func TestADeliveryForAProjectTheAgentMayNotStartInStartsNothing(t *testing.T) {
	r := newRig(t, func(o *hooks.Options) { o.ProjectOf = func(string) string { return "b" } })
	if status := r.deliver(t, "pull_request_review", "d-review", review(t)); status != 202 {
		t.Fatalf("review: %d", status)
	}
	if n := r.count(t, "runs"); n != 0 {
		t.Fatalf("%d runs, want 0", n)
	}
	var outcome string
	if err := r.pool.QueryRow(t.Context(), "SELECT outcome FROM deliveries").Scan(&outcome); err != nil || outcome != "ignored" {
		t.Fatalf("delivery outcome = %q, %v", outcome, err)
	}
}
