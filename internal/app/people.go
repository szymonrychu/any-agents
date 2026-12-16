package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/alerts"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/matrix"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	kagentAwayAfter = 15 * time.Minute
	alertWindow     = 72 * time.Hour
	maxAncestors    = 50
	startAudit      = "run_start"
)

func (a *App) composeMatrix() error {
	m := a.Config.Matrix
	if m.URL == "" {
		return nil
	}
	c, err := matrix.New(matrix.Options{BaseURL: m.URL, Token: matrix.TokenFile(m.TokenFile), Origins: origins{a.Pool}, Agents: m.Agents, Logger: a.Log})
	if err != nil {
		return err
	}
	al, err := alerts.New(alerts.Options{Pool: a.Pool, Clock: a.Clock, Source: waiting{a.Pool, a.Clock}, Sender: c, PublicURL: a.Config.PublicURL, ListPath: "/", Log: a.Log})
	if err != nil {
		return err
	}
	a.Services.Matrix, a.Services.Alerts = c, al
	a.AddLoop(Loop{Name: "alerts", Run: func(ctx context.Context) error { al.Run(ctx); return ctx.Err() }})
	return nil
}

// waiting is the alerts.Source. The gate adds its held pushes as rows of approvals with the kind push.
type waiting struct {
	pool  *pgxpool.Pool
	clock *store.Clock
}

func (w waiting) Items(ctx context.Context) ([]alerts.Item, error) {
	now, err := w.clock.Now(ctx, w.pool)
	if err != nil {
		return nil, err
	}
	rows, err := store.Many[struct {
		Kind    string    `db:"kind"`
		ID      string    `db:"id"`
		Since   time.Time `db:"since"`
		Session string    `db:"session_id"`
		Seen    bool      `db:"seen"`
	}](ctx, w.pool, `
		WITH w AS (
			SELECT CASE kind WHEN 'push' THEN 'push_held' WHEN 'question' THEN 'question' ELSE 'approval' END AS kind, id::text AS id, created_at AS since, session_id
			  FROM approvals WHERE state = 'pending'
			UNION ALL
			SELECT 'run_failed', r.id::text, r.finished_at, r.session_id FROM runs r
			 WHERE r.state = 'failed' AND r.finished_at > $1 AND NOT EXISTS (SELECT 1 FROM runs n WHERE n.parent_run_id = r.id)
			UNION ALL
			SELECT 'stop_unconfirmed', r.id::text, coalesce(r.stop_failing_since, r.updated_at), r.session_id FROM runs r WHERE r.wait_reason->>'code' = 'stop_not_confirmed'
			UNION ALL
			SELECT 'kagent_away', extract(epoch FROM down_since)::bigint::text, down_since + $3, '' FROM kagent_reach WHERE down_since <= $2::timestamptz - $3::interval
		) SELECT w.*, w.since <= coalesce((SELECT max(at) FROM visits WHERE kind = 'visit'), '-infinity') AS seen FROM w ORDER BY since`,
		now.Add(-alertWindow), now, kagentAwayAfter)
	if err != nil {
		return nil, err
	}
	out := make([]alerts.Item, 0, len(rows))
	for _, r := range rows {
		it := alerts.Item{ID: r.ID, Kind: contract.AlertKind(r.Kind), Created: r.Since, Seen: r.Seen, Path: "/"}
		if r.Session != "" {
			it.Path = "/agents/" + r.Session
			if it.Kind == contract.AlertPushHeld {
				it.Path += "/review"
			}
		}
		out = append(out, it)
	}
	return out, nil
}

type origins struct{ pool *pgxpool.Pool }

func (o origins) StartedBy(ctx context.Context, session string) ([]string, error) {
	out, seen := []string{}, map[string]bool{session: true}
	for next := []string{session}; len(next) > 0; next = next[1:] {
		parents, err := o.parents(ctx, next[0])
		if err != nil {
			return nil, err
		}
		for _, p := range parents {
			if !seen[p] {
				seen[p] = true
				out, next = append(out, p), append(next, p)
			}
		}
		if len(out) > maxAncestors {
			return nil, matrix.ErrOriginUnknown
		}
	}
	return out, nil
}

func (o origins) parents(ctx context.Context, session string) ([]string, error) {
	var origin, parent string
	err := o.pool.QueryRow(ctx, "SELECT origin, coalesce(parent_session_id, '') FROM sessions WHERE id = $1", session).Scan(&origin, &parent)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && origin != "console" {
		return nil, matrix.ErrOriginUnknown
	}
	if err != nil {
		return nil, err
	}
	rows, err := store.Many[struct {
		CreatedBy string `db:"created_by"`
		Parent    string `db:"parent_session_id"`
	}](ctx, o.pool, `
		WITH RECURSIVE r AS (
			SELECT id, created_by, parent_session_id, parent_run_id FROM runs WHERE session_id = $1 OR continue_session_id = $1
			UNION
			SELECT p.id, p.created_by, p.parent_session_id, p.parent_run_id FROM runs p JOIN r ON p.id = r.parent_run_id
		) SELECT created_by, parent_session_id FROM r ORDER BY id DESC`, session)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, matrix.ErrOriginUnknown
	}
	out := []string{parent}
	for _, r := range rows {
		if r.CreatedBy == "" {
			return nil, matrix.ErrOriginUnknown
		}
		by, _ := strings.CutPrefix(r.CreatedBy, "session:")
		if by == r.CreatedBy {
			by = ""
		}
		out = append(out, by, r.Parent)
	}
	found := out[:0]
	for _, id := range out {
		if id != "" {
			found = append(found, id)
		}
	}
	return found, nil
}

func recordStart(ctx context.Context, pool *pgxpool.Pool, r queue.Run, messageID string) error {
	if r.CreatedBy == "" {
		return fmt.Errorf("%w: nobody is recorded as the origin of the run", queue.ErrStartInvalid)
	}
	kind := ops.ActorPerson
	switch prefix, _, _ := strings.Cut(r.CreatedBy, ":"); prefix {
	case "webhook", "schedule":
		kind = ops.ActorSystem
	case "session":
		kind = ops.ActorAgent
	}
	actor := map[string]any{"subject": r.CreatedBy, "name": r.CreatedBy, "kind": kind}
	detail := map[string]any{"kind": ops.KindWrite, "input": map[string]any{"message_id": messageID, "source": r.Source, "source_ref": r.SourceRef, "agent": r.Agent}}
	_, err := pool.Exec(ctx, `INSERT INTO audit (actor, action, target, result, detail) SELECT $1, $2, $3, 'ok', $4
		WHERE NOT EXISTS (SELECT 1 FROM audit WHERE at > now() - interval '1 day' AND action = $2 AND target = $3 AND detail->'input'->>'message_id' = $5)`,
		actor, startAudit, "/runs/"+strconv.FormatInt(r.ID, 10), detail, messageID)
	if err != nil {
		return fmt.Errorf("%w: the origin could not be recorded: %w", queue.ErrUnreachable, err)
	}
	return nil
}
