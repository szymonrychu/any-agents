package app

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/store"
)

// metricsTimeout bounds one scrape.
const metricsTimeout = 5 * time.Second

// metricsHandler writes the metrics in the Prometheus text format. They are counts of what is in the
// database and the state of the leader and the loops: no names, no text from agents. It is mounted
// without a login, as scrapers have none.
func (a *App) metricsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), metricsTimeout)
		defer cancel()
		var b strings.Builder
		if err := a.writeMetrics(ctx, &b); err != nil {
			http.Error(w, "metrics are not available", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(b.String()))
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
	var pending, events int
	if err := a.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM approvals WHERE state = 'pending')::int, (SELECT count(*) FROM events)::int").Scan(&pending, &events); err != nil {
		return err
	}
	gauge(b, "any_agents_approvals_pending", "Approvals that wait for a person.", float64(pending))
	gauge(b, "any_agents_events", "Rows of the event log.", float64(events))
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
