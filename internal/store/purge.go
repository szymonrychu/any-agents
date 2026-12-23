package store

import (
	"context"
	"fmt"
	"time"
)

// Retention is how long rows are kept. A zero duration keeps that table for ever. Deliveries are
// not here: each row carries its own retain_until.
type Retention struct {
	Events          time.Duration
	Audit           time.Duration
	IdempotencyKeys time.Duration
	Visits          time.Duration
	Quotas          time.Duration
	Transcripts     time.Duration
	Runs            time.Duration
}

// Purged counts the rows each purge function removed.
type Purged struct {
	Deliveries, Events, Audit, IdempotencyKeys, Visits, Quotas, Transcripts, Runs, SessionInbox int64
}

// Purge runs the retention functions at time now.
func Purge(ctx context.Context, db DB, now time.Time, r Retention) (Purged, error) {
	var p Purged
	steps := []struct {
		fn  string
		age time.Duration
		out *int64
	}{
		{"purge_deliveries", 0, &p.Deliveries},
		{"purge_events", r.Events, &p.Events},
		{"purge_audit", r.Audit, &p.Audit},
		{"purge_idempotency_keys", r.IdempotencyKeys, &p.IdempotencyKeys},
		{"purge_visits", r.Visits, &p.Visits},
		{"purge_quotas", r.Quotas, &p.Quotas},
		{"purge_transcripts", r.Transcripts, &p.Transcripts},
		{"purge_runs", r.Runs, &p.Runs},
		// The inbox rows and poller heartbeats live as long as the idempotency keys: a keyed send is answered from its inbox row.
		{"purge_session_inbox", r.IdempotencyKeys, &p.SessionInbox},
	}
	for _, s := range steps {
		if s.fn != "purge_deliveries" && s.age == 0 {
			continue
		}
		if err := db.QueryRow(ctx, "SELECT "+s.fn+"($1)", now.Add(-s.age)).Scan(s.out); err != nil {
			return p, fmt.Errorf("%s: %w", s.fn, err)
		}
	}
	return p, nil
}
