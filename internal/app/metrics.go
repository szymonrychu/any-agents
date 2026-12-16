package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	eventlog "github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/store"
)

// metricsTimeout bounds one scrape; metricsFresh is how long a rendered answer is reused, so that
// scrapes (however many, from whoever can reach the listener) cost the database one pass per period.
const (
	metricsTimeout = 5 * time.Second
	metricsFresh   = 10 * time.Second
)

// serveMetrics serves /metrics on a listener of its own, not the public one; without a setting
// there is none. They are counts of what is in the database and the state of the leader and the
// loops: no names, no text from agents.
func (a *App) serveMetrics(ctx context.Context) error {
	if a.Config.Metrics.Listen == "" {
		return nil
	}
	ln, err := net.Listen("tcp", a.Config.Metrics.Listen)
	if err != nil {
		return err
	}
	a.metrics = ln.Addr()
	a.metricsCache.TTL = metricsFresh
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", a.metricsHandler())
	srv := httpapi.NewServer(mux)
	go func() { _ = srv.Serve(ln) }()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	return nil
}

// MetricsAddr is where the metrics are served, nil when they are off or not started.
func (a *App) MetricsAddr() net.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.metrics
}

func (a *App) metricsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), metricsTimeout)
		defer cancel()
		text, err := a.metricsCache.Get(ctx, func(ctx context.Context) (string, error) {
			var b strings.Builder
			err := a.writeMetrics(ctx, &b)
			return b.String(), err
		})
		if err != nil {
			http.Error(w, "metrics are not available", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(text))
	})
}

func gauge(b *strings.Builder, name, help string, v float64, labels ...string) {
	if help != "" {
		fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
	}
	if len(labels) > 0 {
		fmt.Fprintf(b, "%s{%s} %g\n", name, strings.Join(labels, ","), v)
		return
	}
	fmt.Fprintf(b, "%s %g\n", name, v)
}

func (a *App) writeMetrics(ctx context.Context, b *strings.Builder) error {
	type count struct {
		State string `db:"state"`
		N     int    `db:"n"`
	}
	for _, q := range []struct{ name, help, sql string }{
		{"any_agents_runs", "Runs by state.", "SELECT state, count(*)::int AS n FROM runs GROUP BY state"},
		{"any_agents_sessions", "Sessions by state.", "SELECT state, count(*)::int AS n FROM sessions GROUP BY state"},
	} {
		counts, err := store.Many[count](ctx, a.Pool, q.sql)
		if err != nil {
			return err
		}
		sort.Slice(counts, func(i, j int) bool { return counts[i].State < counts[j].State })
		fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n", q.name, q.help, q.name)
		for _, c := range counts {
			gauge(b, q.name, "", float64(c.N), fmt.Sprintf("state=%q", c.State))
		}
	}
	// The size of the event log is the planner's estimate: an exact count scans the table.
	var pending, events int
	if err := a.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM approvals WHERE state = 'pending')::int,
		(SELECT greatest(reltuples, 0)::bigint FROM pg_class WHERE oid = 'events'::regclass)::int`).Scan(&pending, &events); err != nil {
		return err
	}
	gauge(b, "any_agents_event_rewrite_errors", "Events skipped because their payload could not be shown.", float64(eventlog.RewriteErrors()))
	gauge(b, "any_agents_approvals_pending", "Approvals that wait for a person.", float64(pending))
	gauge(b, "any_agents_events", "Rows of the event log, estimated.", float64(events))
	leader := 0.0
	if a.Leader.IsLeader() {
		leader = 1
	}
	gauge(b, "any_agents_leader", "1 when this replica runs the background loops.", leader)
	beats, err := store.Beats(ctx, a.Pool)
	if err != nil {
		return err
	}
	fmt.Fprint(b, "# HELP any_agents_loop_last_round_seconds Seconds since a loop last finished a round.\n# TYPE any_agents_loop_last_round_seconds gauge\n")
	for _, beat := range beats {
		gauge(b, "any_agents_loop_last_round_seconds", "", beat.Age.Seconds(), fmt.Sprintf("loop=%q", beat.Name))
	}
	return nil
}
