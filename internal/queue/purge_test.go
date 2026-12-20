package queue_test

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

func TestPurge_RemovesOldTerminalRunsAndTheirRowsOnly(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	ctx := t.Context()
	now := e.dbNow(t)
	age := func(id int64, state queue.State, ago time.Duration) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, "UPDATE runs SET state = $2, finished_at = $3, updated_at = $3 WHERE id = $1", id, string(state), now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	oldDone := e.enqueue(t, queue.EnqueueInput{}).Run
	age(oldDone.ID, queue.StateFailed, 40*24*time.Hour)
	child := e.enqueue(t, queue.EnqueueInput{}).Run
	if _, err := e.pool.Exec(ctx, "UPDATE runs SET parent_run_id = $2 WHERE id = $1", child.ID, oldDone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "INSERT INTO run_attempts (run_id, number, kind, state, message_id, created_at) VALUES ($1, 1, 'start', 'ended', 'm', now())", oldDone.ID); err != nil {
		t.Fatal(err)
	}
	recent := e.enqueue(t, queue.EnqueueInput{}).Run
	age(recent.ID, queue.StateSucceeded, 24*time.Hour)
	stuck := e.enqueue(t, queue.EnqueueInput{}).Run
	e.force(t, stuck.ID, queue.StateWaitingInput, "s")
	if _, err := e.pool.Exec(ctx, "UPDATE runs SET created_at = $2, updated_at = $2 WHERE id = $1", stuck.ID, now.Add(-90*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	got, err := store.Purge(ctx, e.pool, now, store.Retention{Runs: 30 * 24 * time.Hour})
	if err != nil || got.Runs != 1 {
		t.Fatalf("purged %+v (%v)", got, err)
	}
	if n := e.count(t, "SELECT count(*) FROM runs WHERE id = ANY($1)", []int64{child.ID, recent.ID, stuck.ID}); n != 3 {
		t.Fatalf("runs kept = %d, want 3", n)
	}
	if n := e.count(t, "SELECT count(*) FROM runs WHERE id = $1", oldDone.ID) + e.count(t, "SELECT count(*) FROM run_attempts WHERE run_id = $1", oldDone.ID); n != 0 {
		t.Fatalf("the old run or its attempts remain: %d", n)
	}
}
