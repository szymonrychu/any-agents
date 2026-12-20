package rooms_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/rooms"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func addSession(t *testing.T, p *pgxpool.Pool, id, state, parent, runID string) {
	t.Helper()
	var par, run any
	if parent != "" {
		par = parent
	}
	if runID != "" {
		run = runID
	}
	if _, err := p.Exec(t.Context(), `INSERT INTO sessions (id, agent, state, run_id, parent_session_id, root_session_id, created_at, last_activity_at)
		VALUES ($1, 'agents/chat', $2, $3::bigint, $4, $1, now(), now())`, id, state, run, par); err != nil {
		t.Fatal(err)
	}
}

func addRun(t *testing.T, p *pgxpool.Pool, state, session, parent string) int64 {
	t.Helper()
	var id int64
	if err := p.QueryRow(t.Context(), `INSERT INTO runs (agent, source, state, session_id, parent_session_id, max_attempts, created_at, queued_at, updated_at)
		VALUES ('agents/chat', 'session', $1, $2, $3, 1, now(), now(), now()) RETURNING id`, state, session, parent).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func allocate(t *testing.T, p *pgxpool.Pool, parent string, runID int64, session string) rooms.Room {
	t.Helper()
	var room rooms.Room
	err := store.InTx(t.Context(), p, func(tx pgx.Tx) error {
		var err error
		room, err = rooms.Allocate(t.Context(), tx, parent, runID, session)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return room
}

func TestConcurrentAllocateLeavesOneLiveRoom(t *testing.T) {
	p := storetest.New(t)
	var wg sync.WaitGroup
	for range 10 {
		id := addRun(t, p, "queued", "", "parent")
		wg.Go(func() {
			err := store.InTx(context.Background(), p, func(tx pgx.Tx) error {
				_, err := rooms.Allocate(context.Background(), tx, "parent", id, "")
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var live, children int
	if err := p.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM session_rooms WHERE state IN ('pending', 'open')),
		(SELECT count(*) FROM session_room_members WHERE role = 'child')`).Scan(&live, &children); err != nil {
		t.Fatal(err)
	}
	if live != 1 || children != 10 {
		t.Fatalf("live rooms %d, child rows %d", live, children)
	}
}

func TestPendingChildKeepsTheRoomAndArchivingOpensTheNextSeq(t *testing.T) {
	p := storetest.New(t)
	addSession(t, p, "parent", "idle", "", "")
	run := addRun(t, p, "queued", "", "parent")
	room := allocate(t, p, "parent", run, "")
	if room.Name != "spawn-parent-1" {
		t.Fatalf("name %q", room.Name)
	}
	if _, err := p.Exec(t.Context(), "UPDATE session_rooms SET state = 'open'"); err != nil {
		t.Fatal(err)
	}
	var moved string
	err := store.InTx(t.Context(), p, func(tx pgx.Tx) (err error) { moved, err = rooms.MarkArchiving(t.Context(), tx, room.ID); return })
	if err != nil || moved != "" {
		t.Fatalf("a room with a queued child was marked: %q %v", moved, err)
	}
	if _, err := p.Exec(t.Context(), "UPDATE runs SET state = 'cancelled'"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(t.Context(), "UPDATE session_room_members SET state = 'gone' WHERE role = 'child'"); err != nil {
		t.Fatal(err)
	}
	err = store.InTx(t.Context(), p, func(tx pgx.Tx) (err error) { moved, err = rooms.MarkArchiving(t.Context(), tx, room.ID); return })
	if err != nil || moved != "archiving" {
		t.Fatalf("a room without children: %q %v", moved, err)
	}
	if next := allocate(t, p, "parent", 0, "child"); next.Name != "spawn-parent-2" || next.ID == room.ID {
		t.Fatalf("after archiving: %+v", next)
	}
}

func TestParentOfSurvivesTheDeleteOfTheParentRow(t *testing.T) {
	p := storetest.New(t)
	addSession(t, p, "parent", "idle", "", "")
	run := addRun(t, p, "running", "child", "parent")
	addSession(t, p, "child", "idle", "parent", "")
	if _, err := p.Exec(t.Context(), "UPDATE sessions SET run_id = $1 WHERE id = 'child'", run); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(t.Context(), "DELETE FROM sessions WHERE id = 'parent'"); err != nil {
		t.Fatal(err)
	}
	if got, err := rooms.ParentOf(t.Context(), p, "child"); err != nil || got != "parent" {
		t.Fatalf("parent %q %v", got, err)
	}
	if ended, err := rooms.Ended(t.Context(), p, "parent"); err != nil || !ended {
		t.Fatalf("a missing parent is ended: %v %v", ended, err)
	}
	addSession(t, p, "failed", "failed", "", "")
	addSession(t, p, "idle", "idle", "", "")
	for id, want := range map[string]bool{"failed": true, "idle": false} {
		if got, err := rooms.Ended(t.Context(), p, id); err != nil || got != want {
			t.Fatalf("%s ended = %v %v", id, got, err)
		}
	}
}

func TestName(t *testing.T) {
	if got := rooms.Name("0F3A-bc/de", 2); got != "spawn-0f3a-bc-de-2" {
		t.Fatalf("name %q", got)
	}
	long := rooms.Name(strings.Repeat("a", 70), 12)
	if len(long) > 64 || !strings.HasPrefix(long, "spawn-") {
		t.Fatalf("name %q", long)
	}
}
