package sessions

import (
	"fmt"
	"sync"
	"testing"
	"time"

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
