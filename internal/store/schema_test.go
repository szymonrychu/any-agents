package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

var tables = []string{
	"runs", "run_attempts", "run_events", "deliveries", "quotas", "queue_pauses", "sessions", "session_items",
	"changes", "change_files", "change_comments", "change_views", "approvals", "events", "audit", "visits",
	"idempotency_keys", "schedule_fires", "delivery_keys", "kagent_reach", "kagent_gaps", "logins", "gate_messages", "session_inbox", "session_inbox_pollers",
}

func TestSchema_EveryTableNamesItsWriter(t *testing.T) {
	p := storetest.New(t)
	for _, name := range tables {
		var comment *string
		err := p.QueryRow(t.Context(), `SELECT obj_description(c.oid, 'pg_class') FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relname = $1`, name).Scan(&comment)
		if err != nil {
			t.Fatalf("table %s: %v", name, err)
		}
		if comment == nil || !strings.HasPrefix(*comment, "writer: ") {
			t.Errorf("table %s: comment %v does not start with 'writer: '", name, comment)
		}
	}
}

func TestSchema_UniqueKeys(t *testing.T) {
	p := storetest.New(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) error { _, err := p.Exec(ctx, sql, args...); return err }
	ins := `INSERT INTO deliveries (provider, delivery_id, outcome, retain_until) VALUES ('github', 'd1', 'accepted', now())`
	if err := exec(ins); err != nil {
		t.Fatal(err)
	}
	if err := exec(ins); err == nil {
		t.Error("the same provider and delivery id twice was accepted")
	}
	if err := exec(`INSERT INTO deliveries (provider, delivery_id, outcome, retain_until, payload) VALUES ('github', 'd2', 'ignored', now(), repeat('x', 5000))`); err == nil {
		t.Error("a payload over 4096 bytes was accepted")
	}
	sf := `INSERT INTO schedule_fires (schedule, fire_time, outcome) VALUES ('nightly', '2026-12-16T03:00:00Z', 'fired')`
	if err := exec(sf); err != nil {
		t.Fatal(err)
	}
	if err := exec(sf); err == nil {
		t.Error("the same schedule fire twice was accepted")
	}
	if err := exec(`INSERT INTO sessions (id, state, root_session_id, created_at, last_activity_at) VALUES ('s1', 'idle', 's1', now(), now())`); err != nil {
		t.Fatal(err)
	}
	item := `INSERT INTO session_items (session_id, item_id, seq, at, role, kind) VALUES ('s1', $1, $2, now(), 'agent', 'text')`
	if err := exec(item, "i1", 1); err != nil {
		t.Fatal(err)
	}
	if err := exec(item, "i1", 2); err == nil {
		t.Error("the same session and item id twice was accepted")
	}
	if err := exec(item, "i2", 1); err == nil {
		t.Error("the same session and seq twice was accepted")
	}
}

func TestMigrate_RunsTwiceWithoutError(t *testing.T) {
	url := storetest.EmptyURL(t)
	for range 2 {
		if err := store.Migrate(t.Context(), url); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPurge_RemovesOnlyWhatIsPastItsRetention(t *testing.T) {
	p := storetest.New(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for _, s := range []string{
		`INSERT INTO deliveries (provider, delivery_id, outcome, retain_until) VALUES ('github', 'old', 'ignored', '2026-12-01'), ('github', 'new', 'ignored', '2027-01-01')`,
		`INSERT INTO events (type, at) VALUES ('run.created', '2026-11-01'), ('run.created', '2026-12-15')`,
		`INSERT INTO audit (at, actor, action, result) VALUES ('2026-11-01', '{}', 'x', 'ok'), ('2026-12-15', '{}', 'x', 'ok')`,
		`INSERT INTO visits (at, subject, kind) VALUES ('2026-11-01', 'a', 'run'), ('2026-12-15', 'a', 'run')`,
		`INSERT INTO sessions (id, state, root_session_id, created_at, last_activity_at) VALUES ('s1', 'idle', 's1', now(), now())`,
		`INSERT INTO session_inbox (id, session_id, text, state, created_at) VALUES ('old', 's1', 'x', 'delivered', '2026-12-10'), ('new', 's1', 'x', 'pending', '2026-12-16 11:00')`,
		`INSERT INTO session_inbox_pollers (session_id, polled_at) VALUES ('s1', '2026-12-10')`,
	} {
		if _, err := p.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Purge(ctx, p, now, store.Retention{Events: 30 * 24 * time.Hour, Audit: 30 * 24 * time.Hour,
		IdempotencyKeys: 24 * time.Hour, Visits: 30 * 24 * time.Hour, Quotas: 48 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if got.Deliveries != 1 || got.Events != 1 || got.Audit != 1 || got.Visits != 1 || got.SessionInbox != 1 {
		t.Fatalf("purged %+v, want one row each", got)
	}
	var n int
	if err := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM deliveries) + (SELECT count(*) FROM events) + (SELECT count(*) FROM audit) + (SELECT count(*) FROM visits) + (SELECT count(*) FROM session_inbox) + (SELECT count(*) FROM session_inbox_pollers)`).Scan(&n); err != nil || n != 5 {
		t.Fatalf("rows left = %d (%v), want 5", n, err)
	}
}
