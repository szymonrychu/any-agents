package sessions

import (
	"fmt"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/szymonrychu/any-agents/internal/contract"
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

func TestARunDoesNotEndWhenTheStateOfItsSessionCannotBeWritten(t *testing.T) {
	w := newWatcher(t)
	run := runIn(t, w, "running", false)
	for _, q := range []string{
		`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$`,
		"CREATE TRIGGER refuse BEFORE UPDATE ON sessions FOR EACH ROW EXECUTE FUNCTION refuse()",
	} {
		if _, err := w.s.o.Pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	turn := kagent.Turn{ID: "t1", SessionID: "s1", State: kagent.StateRejected, Message: "boom", Task: &a2a.Task{ID: "t1"}}
	if _, err := w.settled(t.Context(), run, &follower{}, turn, newTurnState()); err == nil {
		t.Fatal("the write of the session was refused and settled says nothing")
	}
	if got, err := w.s.o.Queue.Get(t.Context(), run.ID); err != nil || got.State != queue.StateRunning {
		t.Fatalf("run = %+v, %v", got, err)
	}
}

func TestASessionLeftWorkingByAnEndedRunIsPutRightWhenTheWatchStarts(t *testing.T) {
	for _, c := range []struct{ run, state, cause string }{
		{"succeeded", "idle", ""}, {"cancelled", "idle", "stopped"}, {"failed", "failed", "memory_limit"},
	} {
		w := newWatcher(t)
		run := runIn(t, w, c.run, false)
		if _, err := w.s.o.Pool.Exec(t.Context(), `UPDATE runs SET outcome = '{"code":"turn_failed","cause":"memory_limit"}' WHERE id = $1`, run.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.o.Pool.Exec(t.Context(), attemptOf(run.ID)); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'working', run_id = $1 WHERE id = 's1'", run.ID); err != nil {
			t.Fatal(err)
		}
		if err := w.putRight(t.Context()); err != nil {
			t.Fatal(err)
		}
		var state, cause string
		if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT state, cause FROM sessions WHERE id = 's1'").Scan(&state, &cause); err != nil || state != c.state || cause != c.cause {
			t.Fatalf("%s: session = %s/%s, %v", c.run, state, cause, err)
		}
	}
}

func attemptOf(run int64) string {
	return fmt.Sprintf("INSERT INTO run_attempts (run_id, number, kind, message_id, state, created_at) VALUES (%d, 1, 'start', 'run/%d/1', 'started', now())", run, run)
}

func TestAQueuedMessageThatWasCancelledDoesNotStopTheSessionOfARunningRun(t *testing.T) {
	w := newWatcher(t)
	running := runIn(t, w, "running", false)
	for _, q := range []string{
		attemptOf(running.ID),
		"INSERT INTO runs (agent, source, state, session_id, attempt, max_attempts, created_at, queued_at, updated_at, cancel_requested_at) VALUES ('agents/chat', 'manual', 'cancelled', 's1', 0, 3, now(), now(), now(), now())",
		"UPDATE sessions SET state = 'working' WHERE id = 's1'",
	} {
		if _, err := w.s.o.Pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.putRight(t.Context()); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT state FROM sessions WHERE id = 's1'").Scan(&state); err != nil || state != "working" {
		t.Fatalf("session = %s, %v", state, err)
	}
}

func TestInterruptCancelsOnlyTheQueuedRunsOfItsSession(t *testing.T) {
	w := newWatcher(t)
	running := runIn(t, w, "running", false)
	for _, q := range []string{
		`INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
			VALUES ('s2', 'n2', 'agents/chat', 'idle', 's2', '{}', now(), now(), 'console')`,
		"INSERT INTO runs (agent, source, state, session_id, attempt, max_attempts, created_at, queued_at, updated_at) VALUES ('agents/chat', 'manual', 'queued', 's1', 0, 3, now(), now(), now())",
		"INSERT INTO runs (agent, source, state, session_id, attempt, max_attempts, created_at, queued_at, updated_at) VALUES ('agents/chat', 'manual', 'held', 's1', 0, 3, now(), now(), now())",
		"INSERT INTO runs (agent, source, state, session_id, attempt, max_attempts, created_at, queued_at, updated_at) VALUES ('agents/chat', 'manual', 'queued', 's2', 0, 3, now(), now(), now())",
	} {
		if _, err := w.s.o.Pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.s.SessionInterrupt(t.Context(), contract.SessionInterruptIn{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	count := func(session, state string) (n int) {
		if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs WHERE session_id = $1 AND state = $2 AND id <> $3", session, state, running.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("s1", "queued")+count("s1", "held") != 0 || count("s1", "cancelled") != 2 || count("s2", "queued") != 1 {
		t.Fatalf("s1 queued=%d held=%d cancelled=%d, s2 queued=%d", count("s1", "queued"), count("s1", "held"), count("s1", "cancelled"), count("s2", "queued"))
	}
}
