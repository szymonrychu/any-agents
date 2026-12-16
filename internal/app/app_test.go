package app_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestServicesAnswerNotBuiltUntilAnAreaIsPlugged(t *testing.T) {
	s := app.NewServices()
	var _ contract.Service = s
	_, err := s.SystemGet(t.Context(), contract.None{})
	if e, _ := ops.FromError(err); e.Code != ops.CodeUnavailable {
		t.Fatalf("err = %v", err)
	}
	s.Agents = fixedAgents{}
	out, err := s.AgentList(t.Context(), contract.AgentListIn{})
	if err != nil || len(out.Items) != 1 {
		t.Fatalf("out = %+v, err %v", out, err)
	}
}

type fixedAgents struct{}

func (fixedAgents) AgentList(context.Context, contract.AgentListIn) (ops.List[contract.Agent], error) {
	return ops.List[contract.Agent]{Items: []contract.Agent{{Name: "a"}}}, nil
}

// leaderOn starts a leader on the database of pool that counts its terms and keeps a loop running.
type term struct {
	started atomic.Int32
	running atomic.Int32
}

func leaderOn(t *testing.T, url string, tm *term) *app.Leader {
	t.Helper()
	l := app.NewLeader(app.LeaderOptions{
		URL: url, Retry: 50 * time.Millisecond, Check: 50 * time.Millisecond,
		Loops: func() []app.Loop {
			return []app.Loop{{Name: "test", Run: func(ctx context.Context) error {
				tm.started.Add(1)
				tm.running.Add(1)
				defer tm.running.Add(-1)
				<-ctx.Done()
				return ctx.Err()
			}}}
		},
	})
	return l
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestTwoReplicasHaveOneLeader(t *testing.T) {
	pool := storetest.New(t)
	url := pool.Config().ConnString()
	var a, b term
	la, lb := leaderOn(t, url, &a), leaderOn(t, url, &b)
	ctxA, stopA := context.WithCancel(t.Context())
	defer stopA()
	go func() { _ = la.Run(ctxA) }()
	waitFor(t, "the first replica to lead", func() bool { return a.running.Load() == 1 && la.IsLeader() })
	go func() { _ = lb.Run(t.Context()) }()
	time.Sleep(300 * time.Millisecond)
	if b.running.Load() != 0 || lb.IsLeader() || a.running.Load() != 1 {
		t.Fatalf("running a=%d b=%d, leaders a=%v b=%v", a.running.Load(), b.running.Load(), la.IsLeader(), lb.IsLeader())
	}
	if !app.LeaderHeld(t.Context(), pool) {
		t.Fatal("the database does not show the lock")
	}
	stopA()
	waitFor(t, "the other replica to take over", func() bool { return b.running.Load() == 1 && lb.IsLeader() })
	if a.running.Load() != 0 {
		t.Fatal("the loops of the replica that stopped are still running")
	}
}

func TestLostConnectionLosesLeadershipAndStopsTheLoops(t *testing.T) {
	pool := storetest.New(t)
	var tm term
	l := leaderOn(t, pool.Config().ConnString(), &tm)
	go func() { _ = l.Run(t.Context()) }()
	waitFor(t, "leadership", func() bool { return tm.running.Load() == 1 && l.IsLeader() })
	killLeaderConnection(t, pool)
	waitFor(t, "the loops to stop", func() bool { return tm.running.Load() == 0 })
	// It is a candidate again and wins a new term on a new connection.
	waitFor(t, "a new term", func() bool { return tm.started.Load() == 2 && l.IsLeader() })
}

func killLeaderConnection(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var n int
	err := pool.QueryRow(t.Context(), `SELECT count(pg_terminate_backend(pid)) FROM pg_locks WHERE locktype = 'advisory' AND granted
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatalf("terminated %d backends, err %v", n, err)
	}
}

func TestLoopsStopWhenTheLeaderIsStopped(t *testing.T) {
	pool := storetest.New(t)
	var tm term
	l := leaderOn(t, pool.Config().ConnString(), &tm)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- l.Run(ctx) }()
	waitFor(t, "leadership", func() bool { return tm.running.Load() == 1 })
	stop()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Run returned nil after a stop")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
	if tm.running.Load() != 0 || l.IsLeader() {
		t.Fatalf("running %d, leader %v", tm.running.Load(), l.IsLeader())
	}
	if app.LeaderHeld(context.Background(), pool) {
		t.Fatal("the lock is still held after the stop")
	}
}

func TestAnotherDatabaseOnTheServerIsNeitherSeenNorKilled(t *testing.T) {
	pool, other := storetest.New(t), storetest.New(t)
	conn, err := other.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock(42)"); err != nil {
		t.Fatal(err)
	}
	if app.LeaderHeld(t.Context(), pool) {
		t.Fatal("a lock of another database counts as the leader")
	}
	var tm term
	l := leaderOn(t, pool.Config().ConnString(), &tm)
	go func() { _ = l.Run(t.Context()) }()
	waitFor(t, "leadership", func() bool { return tm.running.Load() == 1 && l.IsLeader() })
	killLeaderConnection(t, pool)
	if err := conn.Conn().Ping(t.Context()); err != nil {
		t.Fatalf("the connection of another database was killed: %v", err)
	}
}
