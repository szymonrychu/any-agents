package sessions

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"

	"github.com/szymonrychu/any-agents/internal/store/storetest"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

func newWatcher(t *testing.T) *Watcher {
	t.Helper()
	pool := storetest.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
		VALUES ('s1', 'n', 'agents/chat', 'working', 's1', '{}', now(), now(), 'console')`); err != nil {
		t.Fatal(err)
	}
	s := &Service{o: Options{Pool: pool, Mask: transcript.Mask, Poll: time.Second}}
	return &Watcher{s: s}
}

func item(id, text string) transcript.Item {
	return transcript.Item{ID: id, TurnID: "t1", At: time.Now(), Role: transcript.RoleAgent, Kind: transcript.KindText, Text: text}
}

func seqs(t *testing.T, w *Watcher) map[string]int64 {
	t.Helper()
	rows, err := w.s.o.Pool.Query(t.Context(), "SELECT item_id, seq FROM session_items WHERE session_id = 's1'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var seq int64
		if err := rows.Scan(&id, &seq); err != nil {
			t.Fatal(err)
		}
		out[id] = seq
	}
	return out
}

func TestConcurrentWritersGiveEveryItemItsOwnSeqWithoutGaps(t *testing.T) {
	w := newWatcher(t)
	const writers, per = 8, 5
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := range writers {
		wg.Go(func() {
			for j := range per {
				if err := w.storeItems(t.Context(), "s1", []transcript.Item{item(fmt.Sprintf("w%d-%d", i, j), "x")}); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	got := seqs(t, w)
	if len(got) != writers*per {
		t.Fatalf("%d items stored, want %d", len(got), writers*per)
	}
	seen := map[int64]bool{}
	for _, s := range got {
		if s < 1 || s > writers*per || seen[s] {
			t.Fatalf("seq %d is out of range or used twice: %v", s, got)
		}
		seen[s] = true
	}
	var next int64
	if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT next_seq FROM sessions WHERE id = 's1'").Scan(&next); err != nil || next != writers*per+1 {
		t.Fatalf("next_seq = %d, err %v", next, err)
	}
}

func TestTheSameItemWrittenAgainOrGrownKeepsItsSeqAndIsNotDuplicated(t *testing.T) {
	w := newWatcher(t)
	var wg sync.WaitGroup
	for range 6 { // the stream and the poll both store the same two items
		wg.Go(func() {
			if err := w.storeItems(t.Context(), "s1", []transcript.Item{item("a", "one"), item("b", "two")}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := seqs(t, w)
	if len(got) != 2 || got["a"]+got["b"] != 3 {
		t.Fatalf("items = %v", got)
	}
	if err := w.storeItems(t.Context(), "s1", []transcript.Item{item("a", "one grown")}); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT text FROM session_items WHERE item_id = 'a'").Scan(&text); err != nil || text != "one grown" {
		t.Fatalf("text = %q, err %v", text, err)
	}
	if after := seqs(t, w); after["a"] != got["a"] || len(after) != 2 {
		t.Fatalf("seqs moved: %v -> %v", got, after)
	}
}

func TestTheGrowingLastItemIsHeldBackUntilTheTurnEnds(t *testing.T) {
	ts := newTurnState()
	ts.add([]transcript.Item{item("a", "he")})
	if got := ts.pending(false); len(got) != 0 {
		t.Fatalf("a text that may still grow was stored: %v", got)
	}
	ts.add([]transcript.Item{item("a", "hello"), {ID: "b", TurnID: "t1", At: time.Now(), Role: transcript.RoleAgent, Kind: transcript.KindToolCall}, item("c", "wor")})
	got := ts.pending(false)
	if len(got) != 2 || got[0].ID != "a" || got[0].Text != "hello" || got[1].ID != "b" {
		t.Fatalf("pending = %v, want a and b, with the growing c held back", got)
	}
	for _, it := range got {
		ts.stored[it.ID] = it
	}
	if got := ts.pending(true); len(got) != 1 || got[0].ID != "c" {
		t.Fatalf("at the end of the turn: %v", got)
	}
}

func TestItemsPageBackFromTheTailAndForwardFromItsCursor(t *testing.T) {
	w := newWatcher(t)
	w.s.o.Hub = events.NewHub(w.s.o.Pool, 0)
	for i := 1; i <= 5; i++ {
		if err := w.storeItems(t.Context(), "s1", []transcript.Item{item(fmt.Sprintf("i%d", i), "x")}); err != nil {
			t.Fatal(err)
		}
	}
	page := func(in contract.SessionItemsIn) ([]int64, string) {
		t.Helper()
		in.ID, in.Limit = "s1", 2
		out, err := w.s.SessionItems(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		for _, it := range out.Items {
			got = append(got, it.Seq)
		}
		return got, out.NextCursor
	}
	check := func(name string, got []int64, cursor string, want []int64, wantCursor string) {
		t.Helper()
		if !slices.Equal(got, want) || cursor != wantCursor {
			t.Fatalf("%s: seqs %v cursor %q, want %v %q", name, got, cursor, want, wantCursor)
		}
	}
	got, tailCursor := page(contract.SessionItemsIn{Tail: true})
	check("tail", got, tailCursor, []int64{4, 5}, "5")
	got, c := page(contract.SessionItemsIn{Before: "4"})
	check("before 4", got, c, []int64{2, 3}, "3")
	got, c = page(contract.SessionItemsIn{Before: "2"})
	check("before 2", got, c, []int64{1}, "1")
	got, c = page(contract.SessionItemsIn{Before: "1"})
	check("before 1", got, c, nil, "0")
	if err := w.storeItems(t.Context(), "s1", []transcript.Item{item("i6", "x")}); err != nil {
		t.Fatal(err)
	}
	got, c = page(contract.SessionItemsIn{After: tailCursor})
	check("after tail", got, c, []int64{6}, "6")
	for _, in := range []contract.SessionItemsIn{
		{After: "1", Tail: true}, {After: "1", Before: "3"}, {Before: "3", Tail: true}, {Before: "3", Wait: "1s"}, {Tail: true, Wait: "1s"}, {Before: "x"},
	} {
		in.ID = "s1"
		if _, err := w.s.SessionItems(t.Context(), in); err == nil {
			t.Fatalf("%+v: want invalid", in)
		}
	}
}

func TestProjectIDIsSetAtRunCreateAndAdoptionAndBackfilled(t *testing.T) {
	w := newWatcher(t)
	pool := w.s.o.Pool
	of := projects.New(projects.Options{Titles: map[string]string{"mtg": "M", "default": "D"}, Agents: map[string]string{"agents/chat": "mtg"},
		Global: map[string]config.GlobalAgent{"agents/matrix": {Matrix: "mtg"}, "agents/free": {}}})
	w.s.o.Binding = of.Binding
	q, err := queue.New(pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	q.SetProjectOf(of.ProjectOf)
	res, err := q.Enqueue(t.Context(), store.System, queue.EnqueueInput{Agent: "agents/chat", Source: "manual", Prompt: "x"})
	if err != nil || res.Run.ProjectID != "mtg" {
		t.Fatalf("run = %+v, %v", res.Run, err)
	}
	if err := w.s.adopt(t.Context(), kagent.Session{ID: "s2", Name: "n", Agent: kagent.AgentRef{Namespace: "agents", Name: "chat"}}); err != nil {
		t.Fatal(err)
	}
	projectOf := func(id string) (p *string) {
		if err := pool.QueryRow(t.Context(), "SELECT project_id FROM sessions WHERE id = $1", id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := projectOf("s2"); p == nil || *p != "mtg" {
		t.Fatalf("adopted project_id = %v", p)
	}
	if err := w.s.adopt(t.Context(), kagent.Session{ID: "s3", Name: "n", Agent: kagent.AgentRef{Namespace: "kagent", Name: "claude-code"}}); err != nil {
		t.Fatal(err)
	}
	if p := projectOf("s3"); p == nil || *p != "default" {
		t.Fatalf("unknown agent project_id = %v", p)
	}
	for id, agent := range map[string]string{"g1": "matrix", "g2": "free"} {
		if err := w.s.adopt(t.Context(), kagent.Session{ID: id, Name: "n", Agent: kagent.AgentRef{Namespace: "agents", Name: agent}}); err != nil {
			t.Fatal(err)
		}
	}
	if p := projectOf("g1"); p == nil || *p != "mtg" {
		t.Fatalf("adopted global agent with a matrix project: %v", p)
	}
	if p := projectOf("g2"); p == nil || *p != "global" {
		t.Fatalf("adopted global agent without one: %v", p)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
		VALUES ('g3', 'g3', 'agents/matrix', 'idle', 'g3', '{}', now(), now(), 'console')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE sessions SET project_id = 'default' WHERE id = 's2'"); err != nil {
		t.Fatal(err)
	}
	if _, err := of.Backfill(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	if p := projectOf("g3"); p != nil {
		t.Fatalf("a global agent's unbound session was given %s", *p)
	}
	if p := projectOf("s1"); p == nil || *p != "mtg" {
		t.Fatalf("backfilled project_id = %v", p)
	}
	if p := projectOf("s2"); p == nil || *p != "default" {
		t.Fatalf("a filled row changed: %v", p)
	}
}

func TestAnAgentSeesOnlySessionsOfItsProject(t *testing.T) {
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET project_id = CASE WHEN agent = 'agents/b' THEN 'b' ELSE 'a' END"); err != nil {
		t.Fatal(err)
	}
	s.o.ProjectOf = func(agent string) string {
		if agent == "agents/b" {
			return "b"
		}
		return "a"
	}
	s.o.Reads = map[string][]string{"agents/a": {"*"}}
	agent := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})
	ids := func(ctx context.Context, project string) []string {
		out, err := s.SessionList(ctx, contract.SessionListIn{ProjectID: project})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range out.Items {
			got = append(got, it.ID)
		}
		slices.Sort(got)
		return got
	}
	if got := ids(agent, "b"); !slices.Equal(got, []string{"a1", "a1c"}) {
		t.Fatalf("agent asking for b: %v", got)
	}
	if got := ids(t.Context(), "b"); !slices.Equal(got, []string{"b1"}) {
		t.Fatalf("person asking for b: %v", got)
	}
	if _, err := s.SessionGet(agent, contract.SessionIDIn{ID: "b1"}); err == nil {
		t.Fatal("session_get of another project was served to an agent")
	}
	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "b1", Text: "hi"}); err == nil {
		t.Fatal("session_send into another project was accepted")
	}
}

func TestAdoptTakesTheBindingOfTheRunThatOwnsTheSession(t *testing.T) {
	w := newWatcher(t)
	pool := w.s.o.Pool
	of := projects.New(projects.Options{Titles: map[string]string{"mtg": "M", "a": "A"}, Global: map[string]config.GlobalAgent{"agents/matrix": {Matrix: "mtg"}}})
	w.s.o.Binding = of.Binding
	q, err := queue.New(pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	res, err := q.Enqueue(t.Context(), store.System, queue.EnqueueInput{Agent: "agents/matrix", Source: "manual", Prompt: "x", ProjectID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE runs SET session_id = 's9' WHERE id = $1", res.Run.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.s.adopt(t.Context(), kagent.Session{ID: "s9", Name: "n", Agent: kagent.AgentRef{Namespace: "agents", Name: "matrix"}}); err != nil {
		t.Fatal(err)
	}
	var p string
	if err := pool.QueryRow(t.Context(), "SELECT project_id FROM sessions WHERE id = 's9'").Scan(&p); err != nil || p != "a" {
		t.Fatalf("adopted project_id = %q, %v", p, err)
	}
}

func TestSessionGetShowsTheRoomsOfAParentAndOfItsChild(t *testing.T) {
	pool := storetest.New(t)
	for _, sql := range []string{
		`INSERT INTO sessions (id, agent, state, root_session_id, created_at, last_activity_at) VALUES ('p', 'agents/chat', 'idle', 'p', now(), now()), ('c', 'agents/chat', 'idle', 'p', now(), now())`,
		`INSERT INTO session_rooms (id, parent_session_id, name, seq, state) VALUES (1, 'p', 'spawn-p-1', 1, 'archived'), (2, 'p', 'spawn-p-2', 2, 'open'), (3, 'p', 'spawn-p-3', 3, 'abandoned')`,
		`INSERT INTO session_room_members (room_id, session_id, role) VALUES (1, 'p', 'parent'), (2, 'p', 'parent'), (2, 'c', 'child'), (3, 'p', 'parent')`,
	} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{o: Options{Pool: pool, Mask: transcript.Mask}}
	for id, want := range map[string][]contract.SessionRoom{
		"p": {{Name: "spawn-p-1", Role: "parent", State: "archived"}, {Name: "spawn-p-2", Role: "parent", State: "open"}},
		"c": {{Name: "spawn-p-2", Role: "child", State: "open"}},
	} {
		got, err := s.SessionGet(t.Context(), contract.SessionIDIn{ID: id})
		if err != nil || !slices.Equal(got.Rooms, want) {
			t.Fatalf("%s: rooms %v, %v", id, got.Rooms, err)
		}
	}
}
