package system

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestUsageGetBucketsPerAgentAndTotal(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	s := &Service{o: Options{Pool: pool, Clock: &store.Clock{}}}
	now, err := s.o.Clock.Now(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	end := now.UTC().Truncate(time.Hour)
	day := end.Truncate(24 * time.Hour)
	session := func(id, agent string, at time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO sessions (id, agent, state, root_session_id, created_at, last_activity_at) VALUES ($1, $2, 'idle', $1, $3, $3)`, id, agent, at); err != nil {
			t.Fatal(err)
		}
	}
	run := func(agent, state string, started, finished time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `WITH r AS (
			INSERT INTO runs (agent, source, state, max_attempts, created_at, queued_at, started_at, finished_at, updated_at)
			VALUES ($1, 'manual', $2, 1, $3, $3, $3, $4, $4) RETURNING id)
			INSERT INTO run_attempts (run_id, number, kind, message_id, state, created_at, started_at, ended_at)
			SELECT id, 1, 'start', 'run/' || id || '/1', 'ended', $3, $3, $4 FROM r`, agent, state, started, finished); err != nil {
			t.Fatal(err)
		}
	}
	session("s1", "ns/a", end)
	session("s2", "ns/a", end.Add(-90*time.Minute))
	session("s3", "ns/b", end.Add(-90*time.Minute))
	run("ns/a", "succeeded", end.Add(-90*time.Minute), end.Add(-80*time.Minute))
	run("ns/b", "failed", end.Add(-30*time.Minute), end.Add(-29*time.Minute))
	session("old", "ns/a", end.Add(-48*time.Hour))

	u, err := s.UsageGet(ctx, contract.UsageGetIn{Range: contract.Usage24h})
	if err != nil {
		t.Fatal(err)
	}
	if u.StepSeconds != 3600 || len(u.Total) != 24 || !u.Total[23].Start.Equal(end) {
		t.Fatalf("24h shape: step %d, %d buckets, last %v", u.StepSeconds, len(u.Total), u.Total[23].Start)
	}
	want := map[int]contract.UsageBucket{
		23: {Sessions: 1},
		22: {RunsFailed: 1, RunSeconds: 60},
		21: {Sessions: 2, RunsSucceeded: 1, RunSeconds: 600},
	}
	for i, b := range u.Total {
		w := want[i]
		if b.Sessions != w.Sessions || b.RunsSucceeded != w.RunsSucceeded || b.RunsFailed != w.RunsFailed || b.RunSeconds != w.RunSeconds {
			t.Errorf("total[%d] = %+v, want %+v", i, b, w)
		}
	}
	if len(u.Agents) != 2 || u.Agents[0].Agent != "ns/a" || u.Agents[1].Agent != "ns/b" {
		t.Fatalf("agents = %+v", u.Agents)
	}
	if a := u.Agents[0].Buckets; a[23].Sessions != 1 || a[21].Sessions != 1 || a[21].RunsSucceeded != 1 || a[22].RunsFailed != 0 {
		t.Errorf("ns/a buckets wrong: %+v %+v %+v", a[21], a[22], a[23])
	}
	if b := u.Agents[1].Buckets; b[22].RunsFailed != 1 || b[21].Sessions != 1 {
		t.Errorf("ns/b buckets wrong: %+v %+v", b[21], b[22])
	}

	week, err := s.UsageGet(ctx, contract.UsageGetIn{Range: contract.Usage7d})
	if err != nil {
		t.Fatal(err)
	}
	if week.StepSeconds != 86400 || len(week.Total) != 7 || !week.Total[6].Start.Equal(day) {
		t.Fatalf("7d shape: step %d, %d buckets, last %v", week.StepSeconds, len(week.Total), week.Total[6].Start)
	}
	sessions := 0
	for _, b := range week.Total {
		sessions += b.Sessions
	}
	if sessions != 4 {
		t.Errorf("7d sessions = %d, want 4 (the 48h old one included)", sessions)
	}
}

func TestUsageGetRefusesUnknownRange(t *testing.T) {
	s := &Service{o: Options{Clock: &store.Clock{}}}
	if _, err := s.UsageGet(context.Background(), contract.UsageGetIn{Range: "1y"}); err == nil {
		t.Fatal("want an error")
	}
}

func TestUsageGetCountsTokensPricesThemAndNamesAgentsWithoutUsage(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	s := &Service{o: Options{Pool: pool, Clock: &store.Clock{}, Prices: map[string]config.Price{"m": {Input: 3, Output: 15, CacheRead: 0.3}}}}
	now, err := s.o.Clock.Now(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	end := now.UTC().Truncate(time.Hour)
	for _, agent := range []string{"ns/a", "ns/b"} {
		if _, err := pool.Exec(ctx, `INSERT INTO sessions (id, agent, state, root_session_id, created_at, last_activity_at) VALUES ($1, $2, 'idle', $1, $3, $3)`, agent, agent, end); err != nil {
			t.Fatal(err)
		}
	}
	usage := func(model string, in, out, reasoning, cached int64) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO turn_usage (session_id, turn_id, model, agent, input_tokens, output_tokens, reasoning_tokens, cached_input_tokens, at)
			VALUES ('ns/a', 't-' || $1::text, $1, 'ns/a', $2, $3, $4, $5, $6)`, model, in, out, reasoning, cached, end); err != nil {
			t.Fatal(err)
		}
	}
	usage("m", 1_000_000, 500_000, 100_000, 400_000)
	usage("x", 1000, 10, 0, 0)

	u, err := s.UsageGet(ctx, contract.UsageGetIn{Range: contract.Usage24h})
	if err != nil {
		t.Fatal(err)
	}
	b := u.Total[23]
	if b.InputTokens != 1_001_000 || b.OutputTokens != 600_010 || b.CachedTokens != 400_000 || math.Abs(b.Cost-10.92) > 1e-9 {
		t.Fatalf("bucket = %+v, want 1001000 in, 600010 out, 400000 cached, cost 10.92", b)
	}
	if len(u.UnpricedModels) != 1 || u.UnpricedModels[0] != "x" {
		t.Fatalf("unpriced models = %v", u.UnpricedModels)
	}
	if len(u.AgentsWithoutUsage) != 1 || u.AgentsWithoutUsage[0] != "ns/b" {
		t.Fatalf("agents without usage = %v", u.AgentsWithoutUsage)
	}
}

func TestUsageOfAGlobalAgentCountsForTheProjectItsSessionIsBoundTo(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	s := &Service{o: Options{Pool: pool, Clock: &store.Clock{}}}
	for id, project := range map[string]string{"g-a": "a", "g-b": "b"} {
		if _, err := pool.Exec(ctx, `INSERT INTO sessions (id, agent, state, root_session_id, created_at, last_activity_at, project_id) VALUES ($1, 'ns/g', 'idle', $1, now(), now(), $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	u, err := s.UsageGet(ctx, contract.UsageGetIn{Range: contract.Usage24h, ProjectID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if n := u.Total[23].Sessions + u.Total[22].Sessions; n != 1 {
		t.Fatalf("sessions counted for a = %d, want 1", n)
	}
}
