// Package reach keeps the one record of when kagent could be reached.
//
// An outage of kagent says nothing about the sessions behind it, so it must not recover, cancel,
// fail or end a run. Two things follow, and both live here. Every limit of a run counts reachable
// time only (Since). And a call about one session that failed is told from an outage by a control
// question that is about no session at all (Outage): when kagent answers it, the failure belongs to
// the session; when it does not, nobody may decide anything.
//
// The record is in the database, so it survives a restart and a change of leader. Only the leader
// writes it, on the loop Run and whenever a call fails. Time nobody observed, because no leader ran,
// counts as not reachable.
package reach

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	// probeTimeout bounds one control question.
	probeTimeout = 10 * time.Second
	// maxEvery keeps the observations well inside unseenAfter.
	maxEvery = 15 * time.Second
	// unseenAfter is how long after the last observation, by the clock of the database, the time
	// counts as observed by nobody.
	unseenAfter = "interval '1 minute'"
)

// Options configure New.
type Options struct {
	Pool  *pgxpool.Pool
	Clock *store.Clock
	// Probe is the control question: nil says that kagent answers about sessions in general.
	Probe func(ctx context.Context) error
	// Every is how often Run asks; at most, and by default, 15 s.
	Every time.Duration
	// Mark runs in the transaction of every observation, to show it on the runs: since is when the
	// outage began, nil while kagent answers. It can be nil.
	Mark func(ctx context.Context, tx pgx.Tx, since *time.Time, now time.Time) error
}

// Record is the process's hold on the record.
type Record struct {
	o    Options
	down atomic.Bool

	mu    sync.Mutex
	began time.Time // when the last control question that could be recorded was asked
}

// New returns the record. Pool, Clock and Probe are required.
func New(o Options) *Record {
	if o.Pool == nil || o.Clock == nil || o.Probe == nil {
		panic("reach: Pool, Clock and Probe are required")
	}
	if o.Every <= 0 || o.Every > maxEvery {
		o.Every = maxEvery
	}
	return &Record{o: o}
}

// Run observes until ctx ends.
func (r *Record) Run(ctx context.Context) error {
	for {
		r.Outage(ctx)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.o.Every):
		}
	}
}

// Down reports whether the last control question of this process was not answered.
func (r *Record) Down() bool { return r.down.Load() }

// Outage asks the control question, records the answer, and reports whether kagent is out of reach.
// Call it after a call about one session failed: true forbids every decision about the session. It is
// also true when nothing could be found out or recorded. Callers that fail together share a question,
// but only one that was asked after they failed.
func (r *Record) Outage(ctx context.Context) bool {
	failed := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.began.After(failed) {
		return r.down.Load()
	}
	began := time.Now()
	down, err := r.observe(ctx)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, store.ErrFenced) {
			slog.Error("reach: the observation of kagent could not be recorded", "err", err)
		}
		return true
	}
	if r.down.Swap(down) != down {
		slog.Warn("reach: kagent changed", "reachable", !down)
	}
	r.began = began
	return down
}

func (r *Record) observe(ctx context.Context) (down bool, err error) {
	// The time is read before the question, so that nothing after it counts as observed.
	now, err := r.o.Clock.Now(ctx, r.o.Pool)
	if err != nil {
		return true, err
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	down = r.o.Probe(pctx) != nil
	cancel()
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	return down, store.InTx(ctx, r.o.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO kagent_reach (ok_at, ok_db_at) VALUES ('-infinity', '-infinity') ON CONFLICT DO NOTHING"); err != nil {
			return err
		}
		var since *time.Time
		if down {
			if err := tx.QueryRow(ctx, "UPDATE kagent_reach SET down_since = coalesce(down_since, $1) RETURNING down_since", now).Scan(&since); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `INSERT INTO kagent_gaps (from_at, to_at) SELECT ok_at, $1 FROM kagent_reach
				WHERE ok_at < $1 AND (down_since IS NOT NULL OR ok_db_at < now() - `+unseenAfter+`)`, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE kagent_reach SET ok_at = $1, ok_db_at = now(), down_since = NULL", now); err != nil {
				return err
			}
		}
		if r.o.Mark == nil {
			return nil
		}
		return r.o.Mark(ctx, tx, since, now)
	})
}

// Since is how much of the time from one moment to another kagent was reachable. All of it counts
// as long as nobody ever observed kagent.
func Since(ctx context.Context, db store.DB, from, to time.Time) (time.Duration, error) {
	var secs float64
	err := db.QueryRow(ctx, `SELECT greatest(0, extract(epoch FROM $2::timestamptz - $1::timestamptz)
		- coalesce((SELECT sum(extract(epoch FROM least(to_at, $2) - greatest(from_at, $1))) FROM kagent_gaps WHERE to_at > $1 AND from_at < $2), 0)
		- coalesce((SELECT extract(epoch FROM $2 - greatest(ok_at, $1)) FROM kagent_reach
			WHERE ok_at < $2 AND (down_since IS NOT NULL OR ok_db_at < now() - `+unseenAfter+`)), 0))::float8`, from, to).Scan(&secs)
	return time.Duration(secs * float64(time.Second)), err
}

// DownSince is when the outage that lasts now began, nil when there is none.
func DownSince(ctx context.Context, db store.DB) (*time.Time, error) {
	var since *time.Time
	err := db.QueryRow(ctx, "SELECT down_since FROM kagent_reach").Scan(&since)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return since, err
}
