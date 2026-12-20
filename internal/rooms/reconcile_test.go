package rooms_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/rooms"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type fakeMessages struct {
	mu       sync.Mutex
	down     bool
	held     map[string]bool
	archived map[string]bool
	members  map[string][]string
	gone     map[string]bool
	invites  map[string]int
	tenant   string
	deny     bool
	removes  int
}

func newFake(t *testing.T) (*fakeMessages, *httptest.Server) {
	f := &fakeMessages{held: map[string]bool{}, archived: map[string]bool{}, members: map[string][]string{}, gone: map[string]bool{}, invites: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.tenant = r.Header.Get("X-Any-Messages-Tenant")
		if f.down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case r.Method == "POST" && len(parts) == 3:
			var in struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if f.held[in.Name] && !slices.Contains(f.members[in.Name], "owned") {
				w.WriteHeader(http.StatusConflict)
				return
			}
			f.held[in.Name] = true
			f.members[in.Name] = []string{"owned"}
			w.WriteHeader(http.StatusCreated)
		case r.Method == "POST" && parts[4] == "members":
			var in struct{ Session, Trigger string }
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &in)
			if f.gone[in.Session] {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			f.invites[in.Session]++
			if in.Trigger != "all" {
				t.Errorf("trigger %q", in.Trigger)
			}
			if !slices.Contains(f.members[parts[3]], in.Session) {
				f.members[parts[3]] = append(f.members[parts[3]], in.Session)
			}
		case r.Method == "DELETE" && f.deny:
			f.removes++
			w.WriteHeader(http.StatusForbidden)
		case r.Method == "DELETE":
			f.members[parts[3]] = slices.DeleteFunc(f.members[parts[3]], func(m string) bool { return "session:"+m == parts[5] })
		case parts[4] == "archive":
			if f.archived[parts[3]] {
				w.WriteHeader(http.StatusConflict)
				return
			}
			f.archived[parts[3]] = true
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeMessages) has(room, session string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.members[room], session)
}

func (f *fakeMessages) isArchived(room string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.archived[room]
}

func rig(t *testing.T) (*pgxpool.Pool, *fakeMessages, *rooms.Reconciler) {
	t.Helper()
	p := storetest.New(t)
	f, srv := newFake(t)
	projects := map[string]string{"global-parent": "global"}
	rec := &rooms.Reconciler{Pool: p, Client: rooms.Client{URL: srv.URL, HTTP: srv.Client()}, Trigger: "all", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Scope: func(ctx context.Context, id string) (string, string, error) {
			var n int
			if err := p.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE id = $1", id).Scan(&n); err != nil || n == 0 {
				return "", "", pgx.ErrNoRows
			}
			if project, ok := projects[id]; ok {
				return "agents/chat", project, nil
			}
			return "agents/chat", "default", nil
		}}
	return p, f, rec
}

func pass(t *testing.T, rec *rooms.Reconciler) {
	t.Helper()
	if err := rec.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func setState(t *testing.T, p *pgxpool.Pool, id, state string) {
	t.Helper()
	if _, err := p.Exec(t.Context(), "UPDATE sessions SET state = $2 WHERE id = $1", id, state); err != nil {
		t.Fatal(err)
	}
}

func memberState(t *testing.T, p *pgxpool.Pool, session string) string {
	t.Helper()
	var s string
	if err := p.QueryRow(t.Context(), "SELECT state FROM session_room_members WHERE session_id = $1 ORDER BY id DESC LIMIT 1", session).Scan(&s); err != nil {
		t.Fatalf("%s: %v", session, err)
	}
	return s
}

func TestPassJoinsEveryChildAndSurvivesAnOutage(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "p", "idle", "", "")
	addSession(t, p, "c1", "working", "p", "")
	f.down = true
	pass(t, rec)
	if memberState(t, p, "c1") != "pending" || f.has("spawn-p-1", "c1") {
		t.Fatal("rows must stay pending while any-messages is down")
	}
	f.mu.Lock()
	f.down = false
	f.mu.Unlock()
	pass(t, rec)
	if !f.has("spawn-p-1", "p") || !f.has("spawn-p-1", "c1") || f.tenant != "default" {
		t.Fatalf("parent and first child must sit in spawn-p-1: %v", f.members)
	}
	addSession(t, p, "c2", "idle", "p", "")
	pass(t, rec)
	if !f.has("spawn-p-1", "c2") {
		t.Fatal("a second child joins the same room")
	}
}

func TestPassRemovesAnEndedChildAndRejoinsItWhenRevived(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "p", "idle", "", "")
	addSession(t, p, "c1", "idle", "p", "")
	addSession(t, p, "c2", "idle", "p", "")
	pass(t, rec)
	setState(t, p, "c1", "failed")
	pass(t, rec)
	if f.has("spawn-p-1", "c1") || memberState(t, p, "c1") != "removed" {
		t.Fatal("a failed child is removed")
	}
	setState(t, p, "c1", "idle")
	pass(t, rec)
	if !f.has("spawn-p-1", "c1") || memberState(t, p, "c1") != "joined" {
		t.Fatal("a revived child is invited again")
	}
	setState(t, p, "c1", "deleted")
	if _, err := p.Exec(t.Context(), "DELETE FROM sessions WHERE id = 'c2'"); err != nil {
		t.Fatal(err)
	}
	pass(t, rec)
	if !f.isArchived("spawn-p-1") {
		t.Fatal("the room is archived when the last child is gone")
	}
	setState(t, p, "c1", "idle")
	pass(t, rec)
	if !f.has("spawn-p-2", "c1") || !f.has("spawn-p-2", "p") {
		t.Fatalf("a revived child of an alive parent gets the next room: %v", f.members)
	}
}

func TestPassOpensNoRoomForAnEndedOrGlobalParentAndMovesPastTakenNames(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "child", "idle", "", "")
	run := addRun(t, p, "running", "child", "gone-parent")
	if _, err := p.Exec(t.Context(), "UPDATE sessions SET run_id = $1 WHERE id = 'child'", run); err != nil {
		t.Fatal(err)
	}
	addSession(t, p, "global-parent", "idle", "", "")
	addSession(t, p, "kid", "idle", "global-parent", "")
	addSession(t, p, "q", "idle", "", "")
	addSession(t, p, "qc", "idle", "q", "")
	f.held["spawn-q-1"] = true
	pass(t, rec)
	pass(t, rec)
	var n int
	if err := p.QueryRow(t.Context(), "SELECT count(*) FROM session_rooms WHERE parent_session_id IN ('gone-parent', 'global-parent') AND state <> 'abandoned'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("rooms for an ended or global parent: %d %v", n, err)
	}
	if !f.has("spawn-q-2", "qc") || f.held["spawn-q-3"] {
		t.Fatalf("a taken name moves to the next seq: %v", f.members)
	}
}

func TestPassEndsAnUnknownSessionAsGoneAndDoesNotCallAgain(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "p", "idle", "", "")
	addSession(t, p, "c1", "idle", "p", "")
	f.gone["c1"] = true
	pass(t, rec)
	pass(t, rec)
	if memberState(t, p, "c1") != "gone" || f.invites["c1"] != 0 {
		t.Fatalf("state %s", memberState(t, p, "c1"))
	}
	f.mu.Lock()
	f.gone["c1"] = false
	f.mu.Unlock()
	pass(t, rec)
	if f.invites["c1"] != 0 {
		t.Fatal("a gone member is not invited again")
	}
}

func TestPassJoinsAQueuedChildOnceItHasASessionAndKeepsItsRoomOpen(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "p", "idle", "", "")
	run := addRun(t, p, "queued", "", "p")
	allocate(t, p, "p", run, "")
	pass(t, rec)
	if f.isArchived("spawn-p-1") || !f.has("spawn-p-1", "p") {
		t.Fatalf("a queued child keeps the room: %v", f.members)
	}
	addSession(t, p, "c", "idle", "p", "")
	if _, err := p.Exec(t.Context(), "UPDATE runs SET state = 'running', session_id = 'c'"); err != nil {
		t.Fatal(err)
	}
	pass(t, rec)
	if !f.has("spawn-p-1", "c") {
		t.Fatalf("the child joins once its run has a session: %v", f.members)
	}
	var n int
	if err := p.QueryRow(t.Context(), "SELECT count(*) FROM session_room_members WHERE role = 'child'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("child rows %d %v", n, err)
	}
}

func TestArchiveNeverClosesARoomThatGotAPendingChildInTheMeantime(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "p", "idle", "", "")
	addSession(t, p, "c", "idle", "p", "")
	pass(t, rec)
	setState(t, p, "c", "failed")
	run := addRun(t, p, "queued", "", "p")
	tx, err := p.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Allocate(t.Context(), tx, "p", run, ""); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- rec.Pass(t.Context()) }()
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.isArchived("spawn-p-1") {
		t.Fatal("the room was archived under a pending child")
	}
}

func TestPassKeepsTheErrorOfARefusedRemoveAndDoesNotRetryIt(t *testing.T) {
	p, f, rec := rig(t)
	addSession(t, p, "p", "idle", "", "")
	addSession(t, p, "c1", "idle", "p", "")
	addSession(t, p, "c2", "idle", "p", "")
	pass(t, rec)
	f.mu.Lock()
	f.deny = true
	f.mu.Unlock()
	setState(t, p, "c1", "failed")
	pass(t, rec)
	pass(t, rec)
	var state, text string
	if err := p.QueryRow(t.Context(), "SELECT state, error FROM session_room_members WHERE session_id = 'c1'").Scan(&state, &text); err != nil {
		t.Fatal(err)
	}
	if state != "remove_failed" || text == "" || f.removes != 1 || !f.has("spawn-p-1", "c1") {
		t.Fatalf("state %q error %q removes %d", state, text, f.removes)
	}
}
