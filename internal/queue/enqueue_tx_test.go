package queue_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

func TestEnqueueTxLivesAndDiesWithTheCallersTransaction(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	in := queue.EnqueueInput{Agent: "kagent/a", Source: "webhook", Prompt: "p", GroupKey: "g"}

	boom := errors.New("boom")
	err := store.InTx(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := e.svc.EnqueueTx(t.Context(), tx, actor, in); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&n); err != nil || n != 0 {
		t.Fatalf("runs after a rollback = %d (%v)", n, err)
	}
	if got := len(e.events(t)); got != 0 {
		t.Fatalf("events after a rollback = %d", got)
	}

	var res queue.EnqueueResult
	if err := store.InTx(t.Context(), e.pool, func(tx pgx.Tx) error {
		var err error
		res, err = e.svc.EnqueueTx(t.Context(), tx, actor, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !res.Created || e.get(t, res.Run.ID).State != queue.StateHeld {
		t.Fatalf("res = %+v", res)
	}
}
