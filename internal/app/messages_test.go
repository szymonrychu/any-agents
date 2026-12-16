package app_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

func TestAMessageOfTheGateReachesItsSessionExactlyOnce(t *testing.T) {
	w := newWorld(t, 4)
	var mu sync.Mutex
	got := map[string]int{}
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		mu.Lock()
		got[tn.Text]++
		mu.Unlock()
		tn.Finish()
	})
	r := w.start(t, nil)
	session := str(r.waitRun(t, createRun(t, r, "work"), "succeeded"), "session_id")
	gone := str(r.waitRun(t, createRun(t, r, "other work"), "succeeded"), "session_id")
	r.must(t, "DELETE", "/sessions/"+gone+"?force=true", nil)
	out := gatelink.Outbox{Pool: r.Pool}
	for _, s := range []string{session, gone} {
		for range 3 {
			if err := out.Tell(t.Context(), s, "change/7/rejected/"+s, "Change 7 is rejected for "+s); err != nil {
				t.Fatal(err)
			}
		}
	}
	open := func() (n int) {
		if err := r.Pool.QueryRow(t.Context(), "SELECT count(*) FROM gate_messages WHERE ended_at IS NULL").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	eventually(t, "both messages to end", func() bool { return open() == 0 })
	if _, err := r.Pool.Exec(t.Context(), "UPDATE gate_messages SET ended_at = NULL, after = now()"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the leader that died before it noted the end to end them again", func() bool { return open() == 0 })
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if got["Change 7 is rejected for "+session] != 1 {
		t.Fatalf("the session got %v", got)
	}
	for text := range got {
		if strings.HasSuffix(text, gone) {
			t.Fatalf("a deleted session got %q", text)
		}
	}
}
