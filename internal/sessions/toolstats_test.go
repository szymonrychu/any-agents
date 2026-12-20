package sessions

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestSessionToolStatsCountsToolsAndSequences(t *testing.T) {
	pool := storetest.New(t)
	ctx := t.Context()
	for id, calls := range map[string][]string{"s1": {"a", "b", "c"}, "s2": {"a", "b", "c"}, "s3": {"a", "b", "c"}, "s4": {"a", "c"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
			VALUES ($1, $1, 'agents/a', 'idle', $1, '{}', $2, $2, 'console')`, id, t0); err != nil {
			t.Fatal(err)
		}
		for i, c := range calls {
			if _, err := pool.Exec(ctx, `INSERT INTO session_items (session_id, item_id, seq, at, role, kind, tool) VALUES ($1, $2, $3, $4, 'agent', 'tool_call', jsonb_build_object('name', $5::text))`,
				id, fmt.Sprintf("%s-%d", id, i), i+1, t0.Add(time.Duration(i)*time.Minute), c); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := &Service{o: Options{Pool: pool}}
	out, err := s.SessionToolStats(ctx, contract.SessionToolStatsIn{Since: t0.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, c := range out.Tools {
		counts[c.Name] = c.Count
	}
	if counts["a"] != 4 || counts["b"] != 3 || counts["c"] != 4 {
		t.Errorf("tool counts = %v", counts)
	}
	top := out.Sequences[0]
	if !slices.Equal(top.Tools, []string{"a", "b", "c"}) || top.Count != 3 || !slices.Equal(top.SessionIDs, []string{"s1", "s2", "s3"}) {
		t.Errorf("top sequence = %+v", top)
	}
	out, err = s.SessionToolStats(ctx, contract.SessionToolStatsIn{Since: t0.Add(time.Minute)})
	if err != nil || len(out.Tools) != 2 || out.Tools[0].Name != "c" || out.Tools[0].Count != 4 {
		t.Errorf("since filter = %+v, %v", out, err)
	}
}
