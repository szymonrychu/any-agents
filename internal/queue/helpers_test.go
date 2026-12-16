package queue_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

var actor = store.Actor{Subject: "tester", Kind: "person", Via: "api"}

type env struct {
	pool  *pgxpool.Pool
	clock *store.Clock
	svc   *queue.Service
}

func newEnv(t *testing.T, p queue.Policy) *env {
	t.Helper()
	pool := storetest.New(t)
	clock := &store.Clock{}
	svc, err := queue.New(pool, clock, p, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: pool, clock: clock, svc: svc}
}

func (e *env) enqueue(t *testing.T, in queue.EnqueueInput) queue.EnqueueResult {
	t.Helper()
	if in.Agent == "" {
		in.Agent = "kagent/implementor"
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	res, err := e.svc.Enqueue(t.Context(), actor, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (e *env) get(t *testing.T, id int64) queue.Run {
	t.Helper()
	r, err := e.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// force writes a state without the dispatcher, to set a test up.
func (e *env) force(t *testing.T, id int64, state queue.State, session string) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `UPDATE runs SET state = $2, session_id = $3 WHERE id = $1`, id, string(state), session); err != nil {
		t.Fatal(err)
	}
}

func (e *env) events(t *testing.T) []store.Event {
	t.Helper()
	evs, err := store.ListEvents(t.Context(), e.pool, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}
