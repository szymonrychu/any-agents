package sessions

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	maxSequences   = 20
	maxSeqExamples = 5
	minSeqLen      = 2
	maxSeqLen      = 4
)

type callRow struct {
	SessionID string `db:"session_id"`
	Name      string `db:"name"`
}

type seqStat struct {
	tools    []string
	count    int
	sessions []string
}

// SessionToolStats implements contract.Sessions: calls per tool and the most frequent runs of consecutive calls.
func (s *Service) SessionToolStats(ctx context.Context, in contract.SessionToolStatsIn) (contract.SessionToolStats, error) {
	if in.Since.IsZero() {
		return contract.SessionToolStats{}, ops.Invalid("since is required")
	}
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf, s.o.CrossRead)
	if err != nil {
		return contract.SessionToolStats{}, err
	}
	pin, err := lineage.ReadProject(ctx, s.o.Pool, s.o.ProjectOf, s.o.CrossRead, in.ProjectID)
	if err != nil {
		return contract.SessionToolStats{}, err
	}
	rows, err := store.Many[callRow](ctx, s.o.Pool, `SELECT i.session_id, i.tool->>'name' AS name
		FROM session_items i JOIN sessions s ON s.id = i.session_id
		WHERE ($1 OR s.id = ANY($2)) AND s.state <> 'deleted' AND ($3 = '' OR s.agent = $3) AND i.at >= $4
		AND i.kind = 'tool_call' AND i.tool->>'name' IS NOT NULL AND ($5 = '' OR s.project_id = $5)
		ORDER BY i.session_id, i.seq`, scope.All, scope.IDs, in.Agent, in.Since.Truncate(time.Microsecond), pin)
	if err != nil {
		return contract.SessionToolStats{}, err
	}
	counts := map[string]int{}
	seqs := map[string]*seqStat{}
	for start := 0; start < len(rows); {
		end := start
		for end < len(rows) && rows[end].SessionID == rows[start].SessionID {
			end++
		}
		names := make([]string, 0, end-start)
		for _, r := range rows[start:end] {
			names = append(names, r.Name)
			counts[r.Name]++
		}
		for n := minSeqLen; n <= maxSeqLen; n++ {
			for i := 0; i+n <= len(names); i++ {
				key := strings.Join(names[i:i+n], "\x00")
				st := seqs[key]
				if st == nil {
					st = &seqStat{tools: slices.Clone(names[i : i+n])}
					seqs[key] = st
				}
				st.count++
				if len(st.sessions) < maxSeqExamples && !slices.Contains(st.sessions, rows[start].SessionID) {
					st.sessions = append(st.sessions, rows[start].SessionID)
				}
			}
		}
		start = end
	}
	out := contract.SessionToolStats{Tools: []contract.ToolCount{}, Sequences: []contract.ToolSequence{}}
	for name, n := range counts {
		out.Tools = append(out.Tools, contract.ToolCount{Name: name, Count: n})
	}
	slices.SortFunc(out.Tools, func(a, b contract.ToolCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Name, b.Name)
	})
	all := make([]*seqStat, 0, len(seqs))
	for _, st := range seqs {
		all = append(all, st)
	}
	slices.SortFunc(all, func(a, b *seqStat) int {
		if a.count != b.count {
			return b.count - a.count
		}
		if len(a.tools) != len(b.tools) {
			return len(b.tools) - len(a.tools)
		}
		return slices.Compare(a.tools, b.tools)
	})
	for _, st := range all[:min(len(all), maxSequences)] {
		out.Sequences = append(out.Sequences, contract.ToolSequence{Tools: st.tools, Count: st.count, SessionIDs: st.sessions})
	}
	return out, nil
}
