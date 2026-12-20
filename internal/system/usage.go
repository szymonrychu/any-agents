package system

import (
	"context"
	"sort"
	"time"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

var usageSteps = map[contract.UsageRange]struct {
	step    time.Duration
	buckets int
}{
	contract.Usage24h: {time.Hour, 24},
	contract.Usage7d:  {24 * time.Hour, 7},
	contract.Usage30d: {24 * time.Hour, 30},
}

const usageSQL = `
WITH ev AS (
	SELECT agent, COALESCE(project_id, '') AS project, created_at AS at, '' AS model, 1 AS sessions, 0 AS ok, 0 AS bad, 0::float8 AS secs, 0::bigint AS tin, 0::bigint AS tout, 0::bigint AS tcached FROM sessions
	UNION ALL
	SELECT agent, COALESCE(project_id, ''), finished_at, '', 0, (state = 'succeeded')::int, (state = 'failed')::int, 0, 0, 0, 0 FROM runs
		WHERE state IN ('succeeded', 'failed') AND finished_at IS NOT NULL
	UNION ALL
	SELECT r.agent, COALESCE(r.project_id, ''), a.ended_at, '', 0, 0, 0, extract(epoch FROM a.ended_at - a.started_at), 0, 0, 0
		FROM run_attempts a JOIN runs r ON r.id = a.run_id WHERE a.started_at IS NOT NULL AND a.ended_at IS NOT NULL
	UNION ALL
	SELECT u.agent, COALESCE(s.project_id, ''), u.at, u.model, 0, 0, 0, 0, u.input_tokens, u.output_tokens + u.reasoning_tokens, u.cached_input_tokens
		FROM turn_usage u LEFT JOIN sessions s ON s.id = u.session_id
)
SELECT agent, project, model, floor(extract(epoch FROM at - $1::timestamptz) / $2::float8)::int AS idx,
	sum(sessions)::int AS sessions, sum(ok)::int AS ok, sum(bad)::int AS bad, round(sum(secs))::int AS secs,
	sum(tin)::bigint AS tin, sum(tout)::bigint AS tout, sum(tcached)::bigint AS tcached
FROM ev WHERE at >= $1::timestamptz AND at < $3::timestamptz GROUP BY agent, project, model, idx`

func cost(p config.Price, in, out, cached int64) float64 {
	return (float64(in-cached)*p.Input + float64(cached)*p.CacheRead + float64(out)*p.Output) / 1e6
}

// UsageGet implements contract.System.
func (s *Service) UsageGet(ctx context.Context, in contract.UsageGetIn) (contract.Usage, error) {
	r, ok := usageSteps[in.Range]
	if !ok {
		return contract.Usage{}, ops.Invalid("range must be 24h, 7d or 30d")
	}
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return contract.Usage{}, err
	}
	pin, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, in.ProjectID)
	if err != nil {
		return contract.Usage{}, err
	}
	first := now.UTC().Truncate(r.step).Add(-time.Duration(r.buckets-1) * r.step)
	rows, err := store.Many[struct {
		Agent    string `db:"agent"`
		Project  string `db:"project"`
		Model    string `db:"model"`
		Idx      int    `db:"idx"`
		Sessions int    `db:"sessions"`
		OK       int    `db:"ok"`
		Bad      int    `db:"bad"`
		Secs     int    `db:"secs"`
		In       int64  `db:"tin"`
		Out      int64  `db:"tout"`
		Cached   int64  `db:"tcached"`
	}](ctx, s.o.Pool, usageSQL, first, r.step.Seconds(), first.Add(time.Duration(r.buckets)*r.step))
	if err != nil {
		return contract.Usage{}, err
	}
	empty := func() []contract.UsageBucket {
		b := make([]contract.UsageBucket, r.buckets)
		for i := range b {
			b[i].Start = first.Add(time.Duration(i) * r.step)
		}
		return b
	}
	out := contract.Usage{Range: in.Range, StepSeconds: int(r.step.Seconds()), Total: empty(), Agents: []contract.AgentUsage{}}
	byAgent := map[string][]contract.UsageBucket{}
	tokens := map[string]int64{}
	unpriced := map[string]bool{}
	for _, row := range rows {
		if pin != "" && row.Project != pin {
			continue
		}
		price, priced := s.o.Prices[row.Model]
		tokens[row.Agent] += row.In + row.Out
		if row.Model != "" && row.In+row.Out > 0 && !priced {
			unpriced[row.Model] = true
		}
		b, ok := byAgent[row.Agent]
		if !ok {
			b = empty()
			byAgent[row.Agent] = b
		}
		for _, at := range []*contract.UsageBucket{&b[row.Idx], &out.Total[row.Idx]} {
			at.Sessions += row.Sessions
			at.RunsSucceeded += row.OK
			at.RunsFailed += row.Bad
			at.RunSeconds += row.Secs
			at.InputTokens += row.In
			at.OutputTokens += row.Out
			at.CachedTokens += row.Cached
			if priced {
				at.Cost += cost(price, row.In, row.Out, row.Cached)
			}
		}
	}
	out.AgentsWithoutUsage, out.UnpricedModels = []string{}, []string{}
	for agent, n := range tokens {
		if n == 0 {
			out.AgentsWithoutUsage = append(out.AgentsWithoutUsage, agent)
		}
	}
	for model := range unpriced {
		out.UnpricedModels = append(out.UnpricedModels, model)
	}
	sort.Strings(out.AgentsWithoutUsage)
	sort.Strings(out.UnpricedModels)
	for agent, b := range byAgent {
		out.Agents = append(out.Agents, contract.AgentUsage{Agent: agent, Buckets: b})
	}
	sort.Slice(out.Agents, func(i, j int) bool { return out.Agents[i].Agent < out.Agents[j].Agent })
	return out, nil
}
