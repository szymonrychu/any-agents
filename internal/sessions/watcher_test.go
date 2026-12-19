package sessions

import (
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"
)

func TestTheUsageOfATurnReadAgainIsStoredOnce(t *testing.T) {
	w := newWatcher(t)
	task := func(in int64) *a2a.Task {
		md := map[string]any{}
		u := kagenta2a.Usage{TokenCounts: kagenta2a.TokenCounts{InputTokens: in, OutputTokens: 5}, Models: []kagenta2a.ModelUsage{{Model: "m", TokenCounts: kagenta2a.TokenCounts{InputTokens: in, OutputTokens: 5}}}}
		if err := kagenta2a.AttachUsage(md, u); err != nil {
			t.Fatal(err)
		}
		return &a2a.Task{Metadata: md}
	}
	read := func(in int64) {
		t.Helper()
		if err := w.recordUsage(t.Context(), "s1", "t1", time.Now(), task(in)); err != nil {
			t.Fatal(err)
		}
	}
	read(10)
	read(10)
	read(30)
	var rows int
	var input int64
	var agent string
	if err := w.s.o.Pool.QueryRow(t.Context(), "SELECT count(*), max(input_tokens), max(agent) FROM turn_usage WHERE session_id = 's1'").Scan(&rows, &input, &agent); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || input != 30 || agent != "agents/chat" {
		t.Fatalf("rows = %d, input = %d, agent = %q, want 1 row of 30 for agents/chat", rows, input, agent)
	}
}
