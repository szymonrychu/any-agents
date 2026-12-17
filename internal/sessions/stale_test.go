package sessions

import (
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

func runIn(t *testing.T, w *Watcher, state string, cancel bool) queue.Run {
	t.Helper()
	q, err := queue.New(w.s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	w.s.o.Queue = q
	cancelAt := "NULL"
	if cancel {
		cancelAt = "now()"
	}
	var id int64
	if err := w.s.o.Pool.QueryRow(t.Context(), `INSERT INTO runs (agent, source, state, session_id, attempt, max_attempts, created_at, queued_at, updated_at, cancel_requested_at)
		VALUES ('agents/chat', 'manual', $1, 's1', 1, 3, now(), now(), now(), `+cancelAt+`) RETURNING id`, state).Scan(&id); err != nil {
		t.Fatal(err)
	}
	run, err := q.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestATurnOfARunThatRecoversChangesNothing(t *testing.T) {
	for _, state := range []kagent.State{kagent.StateFailed, kagent.StateCompleted} {
		w := newWatcher(t)
		run := runIn(t, w, "recovering", false)
		stale := run
		stale.State = queue.StateRunning
		turn := kagent.Turn{ID: "t1", SessionID: "s1", State: state, Task: &a2a.Task{ID: "t1"}}
		done, err := w.settled(t.Context(), stale, &follower{}, turn, newTurnState())
		if err != nil || !done {
			t.Fatalf("%s: done=%v err=%v", state, done, err)
		}
		if got, err := w.s.o.Queue.Get(t.Context(), run.ID); err != nil || got.State != queue.StateRecovering {
			t.Fatalf("%s: run = %+v, %v", state, got, err)
		}
	}
}

func TestACancelThatTheDispatcherFinishedFirstStillStopsTheSession(t *testing.T) {
	w := newWatcher(t)
	if _, err := w.s.o.Pool.Exec(t.Context(), `INSERT INTO session_items (session_id, item_id, seq, turn_id, at, role, kind, tool) VALUES
		('s1', 'c', 1, 't1', now(), 'agent', 'tool_call', '{"call_id":"c1","name":"bash","is_error":false}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.o.Pool.Exec(t.Context(), "UPDATE sessions SET next_seq = 2 WHERE id = 's1'"); err != nil {
		t.Fatal(err)
	}
	run := runIn(t, w, "cancelled", true)
	w.follow(t.Context(), run.ID)
	var cause string
	var ends int
	if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT cause FROM sessions WHERE id = 's1'").Scan(&cause); err != nil || cause != "stopped" {
		t.Fatalf("cause = %q, %v", cause, err)
	}
	if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_items WHERE kind = 'tool_result' AND tool->>'call_id' = 'c1'").Scan(&ends); err != nil || ends != 1 {
		t.Fatalf("ends = %d, %v", ends, err)
	}
}
