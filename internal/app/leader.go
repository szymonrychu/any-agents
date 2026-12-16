package app

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/brand"
)

// Loop is a background job of the leader: it runs until its context ends. A loop that returns an
// error is started again after the retry pause, as long as the term lasts.
type Loop struct {
	Name string
	Run  func(ctx context.Context) error
}

// LeaderOptions configure a Leader.
type LeaderOptions struct {
	// URL is the database. The lock is held on a connection of its own, not one of the pool.
	URL string
	// Retry is the pause between attempts to become leader, and before a loop is restarted.
	Retry time.Duration
	// Check is how often the leader proves that its connection, and so its lock, is alive.
	Check time.Duration
	// Loops returns the loops of one term; it is called when a term begins.
	Loops func() []Loop
	Log   *slog.Logger
}

// Leader makes sure that one replica at a time runs the loops. Leadership is a Postgres advisory
// lock held on a connection of its own: when the connection is lost the lock is gone, so the
// leader stops its loops at once and becomes a candidate again.
type Leader struct {
	o      LeaderOptions
	leader atomic.Bool
	id     string
}

// NewLeader returns a Leader; Retry and Check default to 2 s and 1 s.
func NewLeader(o LeaderOptions) *Leader {
	if o.Retry <= 0 {
		o.Retry = 2 * time.Second
	}
	if o.Check <= 0 {
		o.Check = time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Leader{o: o, id: "leader/" + uuid.NewString()}
}

// IsLeader reports whether this replica holds the lock and runs the loops.
func (l *Leader) IsLeader() bool { return l.leader.Load() }

const lockSQL = "hashtextextended($1, 0)"

var leaderKey = brand.Name + ":leader"

// Run contests the lock and, while it holds it, runs the loops. It returns when ctx ends, after the
// loops have stopped and the lock is released.
func (l *Leader) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		conn, err := pgx.Connect(ctx, l.o.URL)
		if err != nil {
			if ctx.Err() == nil {
				l.o.Log.Warn("leader: no database connection", "err", err)
			}
			sleep(ctx, l.o.Retry)
			continue
		}
		var got bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock("+lockSQL+")", leaderKey).Scan(&got); err == nil && got {
			l.term(ctx, conn)
		}
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = conn.Close(closeCtx)
		cancel()
		sleep(ctx, l.o.Retry)
	}
	return ctx.Err()
}

// term runs the loops until the connection fails or ctx ends.
func (l *Leader) term(ctx context.Context, conn *pgx.Conn) {
	tctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for _, loop := range l.o.Loops() {
		wg.Go(func() {
			for tctx.Err() == nil {
				if err := loop.Run(tctx); err != nil && tctx.Err() == nil {
					l.o.Log.Error("loop failed", "loop", loop.Name, "err", err)
				}
				sleep(tctx, l.o.Retry)
			}
		})
	}
	l.leader.Store(true)
	l.o.Log.Info("leader: elected")
	tick := time.NewTicker(l.o.Check)
	defer tick.Stop()
watch:
	for {
		select {
		case <-ctx.Done():
			break watch
		case <-tick.C:
			pctx, stop := context.WithTimeout(ctx, 5*l.o.Check)
			_, err := conn.Exec(pctx, "SELECT 1")
			stop()
			if err != nil && ctx.Err() == nil {
				l.o.Log.Warn("leader: the connection holding the lock is lost, stopping the loops", "err", err)
				break watch
			}
		}
	}
	cancel()
	wg.Wait()
	l.leader.Store(false)
}

// LeaderHeld reports whether any replica holds the leader lock, as the database shows it.
func LeaderHeld(ctx context.Context, pool *pgxpool.Pool) bool {
	var held bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND granted
		AND ((classid::bigint << 32) | objid::bigint) = `+lockSQL+`)`, leaderKey).Scan(&held)
	return err == nil && held
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
