package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestATermAddsOneToTheEpochAndAFencedLoopCannotCommitAfterIt(t *testing.T) {
	pool := storetest.New(t)
	first, err := store.TakeEpoch(t.Context(), pool, "a")
	if err != nil {
		t.Fatal(err)
	}
	old := store.WithEpoch(t.Context(), first)
	write := func() error {
		return store.InTx(old, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(old, "INSERT INTO loop_beats (name, owner, at) VALUES ('x', 'o', now()) ON CONFLICT (name) DO UPDATE SET at = now()")
			return err
		})
	}
	if err := write(); err != nil {
		t.Fatalf("the leader cannot write: %v", err)
	}
	if err := store.CheckEpoch(old, pool); err != nil {
		t.Fatal(err)
	}
	second, err := store.TakeEpoch(t.Context(), pool, "b")
	if err != nil || second != first+1 {
		t.Fatalf("second epoch = %d, %v", second, err)
	}
	if err := write(); !errors.Is(err, store.ErrFenced) {
		t.Fatalf("write of the old leader = %v, want ErrFenced", err)
	}
	if err := store.CheckEpoch(old, pool); !errors.Is(err, store.ErrFenced) {
		t.Fatalf("CheckEpoch of the old leader = %v", err)
	}
	if err := store.CheckEpoch(t.Context(), pool); err != nil {
		t.Fatalf("a context without an epoch (an API request) is not fenced: %v", err)
	}
}

func TestATransactionOfTheOldLeaderThatIsOpenHoldsUpTheNewTermUntilItEnds(t *testing.T) {
	pool := storetest.New(t)
	first, _ := store.TakeEpoch(t.Context(), pool, "a")
	old := store.WithEpoch(t.Context(), first)
	inside, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- store.InTx(old, pool, func(pgx.Tx) error { close(inside); <-release; return nil })
	}()
	<-inside
	took := make(chan int64, 1)
	go func() { e, _ := store.TakeEpoch(t.Context(), pool, "b"); took <- e }()
	select {
	case <-took:
		t.Fatal("the new term began while a transaction of the old leader was open")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if e := <-took; e != first+1 {
		t.Fatalf("epoch = %d", e)
	}
}

func TestTakeEpoch_WaitsALimitedTimeForAnOpenTransactionAndTriesAgain(t *testing.T) {
	pool := storetest.New(t)
	first, err := store.TakeEpoch(t.Context(), pool, "a")
	if err != nil {
		t.Fatal(err)
	}
	old := store.WithEpoch(t.Context(), first)
	hold := func() (release func()) {
		inside, let, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			done <- store.InTx(old, pool, func(pgx.Tx) error { close(inside); <-let; return nil })
		}()
		<-inside
		return func() {
			close(let)
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	}

	// A transaction that never ends must not hang the candidate: it gets an error and can stand again.
	release := hold()
	start := time.Now()
	if _, err := store.TakeEpoch(t.Context(), pool, "b"); !errors.Is(err, store.ErrEpochHeld) {
		t.Fatalf("TakeEpoch behind a transaction that never ends = %v, want ErrEpochHeld", err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Fatalf("it took %s to give up", took)
	}
	if e, _ := store.CurrentEpoch(t.Context(), pool); e != first {
		t.Fatalf("a failed take moved the epoch from %d to %d", first, e)
	}
	release()

	// One that ends after the first lock timeout is waited out by a later try.
	release = hold()
	time.AfterFunc(1500*time.Millisecond, release)
	if e, err := store.TakeEpoch(t.Context(), pool, "b"); err != nil || e != first+1 {
		t.Fatalf("epoch = %d, %v", e, err)
	}
	// The limit ends with the take: it does not stay on the connection.
	var limit string
	if err := pool.QueryRow(t.Context(), "SHOW lock_timeout").Scan(&limit); err != nil || limit != "0" {
		t.Fatalf("lock_timeout after the take = %q, %v", limit, err)
	}
}
