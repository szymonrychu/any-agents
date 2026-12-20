package queue_test

import (
	"errors"
	"testing"
	"time"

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

func TestEnqueueIntoAConsoleProjectWaitsForADeleteAndIsRefused(t *testing.T) {
	e := newEnv(t, queue.Policy{})
	e.svc.SetDeclared(func(id string) bool { return id == "default" })
	if _, err := e.pool.Exec(t.Context(), "INSERT INTO projects (id, title) VALUES ('blog', 'Blog'), ('kept', 'Kept')"); err != nil {
		t.Fatal(err)
	}
	if res := e.enqueue(t, queue.EnqueueInput{Prompt: "p", ProjectID: "kept"}); !res.Created {
		t.Fatalf("res = %+v", res)
	}
	if res := e.enqueue(t, queue.EnqueueInput{Prompt: "p", ProjectID: "default"}); !res.Created {
		t.Fatalf("res = %+v", res)
	}

	deleting, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = deleting.Rollback(t.Context()) }()
	if _, err := deleting.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = 'blog' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	if _, err := deleting.Exec(t.Context(), "DELETE FROM projects WHERE id = 'blog'"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.svc.Enqueue(t.Context(), actor, queue.EnqueueInput{Agent: "kagent/a", Source: "manual", Prompt: "p", ProjectID: "blog"})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the enqueue did not wait for the delete: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := deleting.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, queue.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), "SELECT count(*) FROM runs WHERE project_id = 'blog'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("runs in the deleted project = %d (%v)", n, err)
	}
}
