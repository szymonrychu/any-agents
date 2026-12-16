package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/store"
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
// lock held on a connection of its own, and a fencing epoch that every term adds one to.
//
// The leader needs a direct connection to Postgres: a pooler in transaction mode hands the
// statements of one connection to different backends, and a session lock does not survive that. It
// is checked at start, and a pooler is refused.
//
// A replica that loses the lead stops its loops within Check, and checks on every tick that this
// very backend still holds the lock and that the epoch is still its own. What stays possible is a
// short overlap: a loop can still be running up to one Check (and one call to kagent that is already
// in flight) after the lock was lost. The database refuses what matters: every transaction of a loop
// reads the epoch (store.InTx with the epoch in its context) and fails with store.ErrFenced when
// another term has begun; a call to kagent with a side effect checks the epoch just before it
// (store.CheckEpoch), and the effects are safe to repeat because messages carry fixed ids.
type Leader struct {
	o      LeaderOptions
	leader atomic.Bool
	epoch  atomic.Int64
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

// Epoch is the epoch of the current term, 0 when this replica does not lead.
func (l *Leader) Epoch() int64 { return l.epoch.Load() }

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
		if err := directCheck(ctx, connValuer{conn}); err != nil {
			l.o.Log.Error("leader: not standing for the lead", "err", err)
		} else {
			var got bool
			if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock("+lockSQL+")", leaderKey).Scan(&got); err == nil && got {
				l.term(ctx, conn)
			}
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
	epoch, err := store.TakeEpoch(ctx, conn, l.id)
	if err != nil {
		l.o.Log.Warn("leader: the epoch could not be taken", "err", err)
		return
	}
	tctx, cancel := context.WithCancel(store.WithEpoch(ctx, epoch))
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
	l.epoch.Store(epoch)
	l.leader.Store(true)
	l.o.Log.Info("leader: elected", "epoch", epoch)
	tick := time.NewTicker(l.o.Check)
	defer tick.Stop()
watch:
	for {
		select {
		case <-ctx.Done():
			break watch
		case <-tick.C:
			pctx, stop := context.WithTimeout(ctx, 5*l.o.Check)
			var holds bool
			err := conn.QueryRow(pctx, holdsSQL, leaderKey, epoch).Scan(&holds)
			stop()
			if ctx.Err() != nil {
				break watch
			}
			if err != nil {
				l.o.Log.Warn("leader: the connection holding the lock is lost, stopping the loops", "err", err)
				break watch
			}
			if !holds {
				l.o.Log.Warn("leader: this backend no longer holds the lock or the epoch moved on, stopping the loops")
				break watch
			}
		}
	}
	cancel()
	wg.Wait()
	l.leader.Store(false)
	l.epoch.Store(0)
}

// holdsSQL is true while this backend holds the lock and the epoch is the one of this term.
var holdsSQL = `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND granted AND pid = pg_backend_pid()
	AND ((classid::bigint << 32) | objid::bigint) = ` + lockSQL + `) AND (SELECT epoch FROM leader_epoch) = $2`

// valuer reads one text value of the database through one session.
type valuer interface {
	value(ctx context.Context, sql string) (string, error)
}

type connValuer struct{ c *pgx.Conn }

func (v connValuer) value(ctx context.Context, sql string) (string, error) {
	var s string
	err := v.c.QueryRow(ctx, sql).Scan(&s)
	return s, err
}

// CheckDirect opens a connection to url and refuses it when it is not a direct one.
func CheckDirect(ctx context.Context, url string) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	return directCheck(ctx, connValuer{conn})
}

// directCheck proves that consecutive statements run on one backend and keep a session setting. A
// pooler in transaction mode gives the next statement to any backend, and a session lock would not
// stay with the leader.
func directCheck(ctx context.Context, v valuer) error {
	refuse := errors.New("the leader needs a direct connection to Postgres: this one looks like a pooler in transaction mode " +
		"(the backend or a session setting changed between statements); point the database URL at Postgres itself")
	pid1, err := v.value(ctx, "SELECT pg_backend_pid()::text")
	if err != nil {
		return err
	}
	if _, err := v.value(ctx, "SELECT set_config('"+probeSetting+"', '1', false)"); err != nil {
		return err
	}
	pid2, err := v.value(ctx, "SELECT pg_backend_pid()::text")
	if err != nil {
		return err
	}
	probe, err := v.value(ctx, "SELECT coalesce(current_setting('"+probeSetting+"', true), '')")
	if err != nil {
		return err
	}
	pid3, err := v.value(ctx, "SELECT pg_backend_pid()::text")
	if err != nil {
		return err
	}
	if pid1 != pid2 || pid2 != pid3 || probe != "1" {
		return refuse
	}
	return nil
}

var probeSetting = strings.ReplaceAll(brand.Name, "-", "_") + ".probe"

// LeaderHeld reports whether any replica holds the leader lock, as the database shows it.
func LeaderHeld(ctx context.Context, pool *pgxpool.Pool) bool {
	var held bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND granted
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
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
