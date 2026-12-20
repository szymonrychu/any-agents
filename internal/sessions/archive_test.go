package sessions

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

type tree struct {
	root, child string
	ageHours    int
	childState  string
}

func archiveFixture(t *testing.T, trees ...tree) *Service {
	t.Helper()
	pool := storetest.New(t)
	for _, tr := range trees {
		for _, s := range []struct{ id, parent, state string }{{tr.root, "", "idle"}, {tr.child, tr.root, tr.childState}} {
			var parent any
			if s.parent != "" {
				parent = s.parent
			}
			if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, parent_session_id, root_session_id, creator, created_at, last_activity_at, origin)
				VALUES ($1, $1, 'agents/chat', $2, $3, $4, '{}', now() - make_interval(hours => $5), now() - make_interval(hours => $5), 'console')`,
				s.id, s.state, parent, tr.root, tr.ageHours); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &Service{o: Options{Pool: pool, Mask: transcript.Mask, Poll: time.Second}}
}

func archivedIDs(t *testing.T, s *Service) map[string]bool {
	t.Helper()
	rows, err := s.o.Pool.Query(t.Context(), "SELECT id, archived FROM sessions")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		var archived bool
		if err := rows.Scan(&id, &archived); err != nil {
			t.Fatal(err)
		}
		out[id] = archived
	}
	return out
}

func TestArchiveIdleTakesIdleTreesOnly(t *testing.T) {
	s := archiveFixture(t,
		tree{"old", "old-c", 25, "idle"},
		tree{"fresh", "fresh-c", 23, "idle"},
		tree{"busy", "busy-c", 25, "working"},
		tree{"asks", "asks-c", 25, "waiting_approval"},
		tree{"queued", "queued-c", 25, "idle"},
	)
	if _, err := s.o.Pool.Exec(t.Context(), `INSERT INTO runs (agent, source, state, session_id, continue_session_id, attempt, max_attempts, created_at, queued_at, updated_at)
		VALUES ('agents/chat', 'manual', 'queued', '', 'queued-c', 0, 3, now(), now(), now())`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ArchiveIdle(t.Context(), 24*time.Hour); err != nil || n != 2 {
		t.Fatalf("archived %d, %v; want 2", n, err)
	}
	want := map[string]bool{"old": true, "old-c": true}
	for id, got := range archivedIDs(t, s) {
		if got != want[id] {
			t.Errorf("archived[%s] = %v, want %v", id, got, want[id])
		}
	}
	var n int
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM events WHERE type = 'session.updated' AND subject_id IN ('old', 'old-c') AND (data->>'archived')::bool").Scan(&n); err != nil || n != 2 {
		t.Fatalf("archive events = %d, %v; want 2", n, err)
	}
}

func TestActivityOnAnArchivedChildBringsTheTreeBack(t *testing.T) {
	s := archiveFixture(t, tree{"old", "old-c", 25, "idle"})
	if _, err := s.ArchiveIdle(t.Context(), 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	w := &Watcher{s: s}
	if err := w.touch(t.Context(), "old-c", nil); err != nil {
		t.Fatal(err)
	}
	for id, archived := range archivedIDs(t, s) {
		if archived {
			t.Errorf("%s is still archived after activity", id)
		}
	}
	var n int
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM events WHERE type = 'session.updated' AND subject_id IN ('old', 'old-c') AND NOT (data->>'archived')::bool").Scan(&n); err != nil || n != 2 {
		t.Fatalf("unarchive events = %d, %v; want 2", n, err)
	}
}

func TestASyncOfAnUntouchedOldSessionDoesNotUnarchiveIt(t *testing.T) {
	s := archiveFixture(t, tree{"old", "old-c", 30, "idle"})
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET origin = 'unknown', archived = true WHERE id = 'old'"); err != nil {
		t.Fatal(err)
	}
	var at time.Time
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT last_activity_at FROM sessions WHERE id = 'old'").Scan(&at); err != nil {
		t.Fatal(err)
	}
	if err := s.moveActivity(t.Context(), "old", kagent.Change{At: at, State: kagent.StateFailed}); err != nil {
		t.Fatal(err)
	}
	if !archivedIDs(t, s)["old"] {
		t.Fatal("the sync unarchived a session nobody touched")
	}
	if err := s.moveActivity(t.Context(), "old", kagent.Change{At: time.Now(), State: kagent.StateWorking}); err != nil {
		t.Fatal(err)
	}
	if archivedIDs(t, s)["old"] {
		t.Fatal("the sync of a new turn left the session archived")
	}
}

func TestSessionTreeOfRootsIncludesArchived(t *testing.T) {
	s := archiveFixture(t, tree{"old", "old-c", 25, "idle"}, tree{"other", "other-c", 25, "idle"})
	if _, err := s.ArchiveIdle(t.Context(), 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionTree(t.Context(), contract.SessionTreeIn{Roots: []string{"old"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || len(got.Groups[0].Sessions) != 1 || got.Groups[0].Sessions[0].ID != "old" ||
		len(got.Groups[0].Sessions[0].Children) != 1 || got.Groups[0].Sessions[0].Children[0].ID != "old-c" {
		t.Fatalf("tree = %+v; want old with child old-c only", got)
	}
}
