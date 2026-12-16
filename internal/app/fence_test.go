package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestTakingTheLeadAddsToTheEpochAndALoopOfAnOldTermCannotWrite(t *testing.T) {
	pool := storetest.New(t)
	url := pool.Config().ConnString()
	ctxs := make(chan context.Context, 4)
	l := app.NewLeader(app.LeaderOptions{URL: url, Retry: 50 * time.Millisecond, Check: 50 * time.Millisecond,
		Loops: func() []app.Loop {
			return []app.Loop{{Name: "probe", Run: func(ctx context.Context) error { ctxs <- ctx; <-ctx.Done(); return ctx.Err() }}}
		}})
	go func() { _ = l.Run(t.Context()) }()
	loopCtx := <-ctxs
	first, err := store.CurrentEpoch(t.Context(), pool)
	if err != nil || first < 1 {
		t.Fatalf("epoch = %d, %v", first, err)
	}
	if err := store.InTx(loopCtx, pool, func(pgx.Tx) error { return nil }); err != nil {
		t.Fatalf("the leader cannot write: %v", err)
	}
	// Someone else takes the epoch while this replica still holds a lock and a connection.
	if _, err := store.TakeEpoch(t.Context(), pool, "other"); err != nil {
		t.Fatal(err)
	}
	if err := store.InTx(loopCtx, pool, func(pgx.Tx) error { return nil }); !errors.Is(err, store.ErrFenced) {
		t.Fatalf("write after losing the epoch = %v", err)
	}
	waitFor(t, "the watchdog to see that the epoch moved and stop the loops", func() bool { return !l.IsLeader() })
	// It stands for the lead again, with a new epoch of its own.
	second := <-ctxs
	if e, _ := store.CurrentEpoch(t.Context(), pool); e <= first+1 {
		t.Fatalf("epoch after the new term = %d, first %d", e, first)
	}
	if err := store.InTx(second, pool, func(pgx.Tx) error { return nil }); err != nil {
		t.Fatalf("the new term cannot write: %v", err)
	}
}
