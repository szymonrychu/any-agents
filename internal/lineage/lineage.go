// Package lineage tells which sessions an actor may read and how deep a chain of agents that start
// agents is. People and helpers see everything; an agent sees its own session and what it started,
// and what those started. Of is the one place to widen that for an agent.
package lineage

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Scope is the sessions an actor may read.
type Scope struct {
	All bool
	IDs []string
}

// Has reports whether the session is in the scope.
func (s Scope) Has(id string) bool {
	if s.All {
		return true
	}
	for _, v := range s.IDs {
		if v == id {
			return true
		}
	}
	return false
}

// Of returns the scope of the actor in ctx.
func Of(ctx context.Context, db store.DB) (Scope, error) {
	a, ok := ops.ActorFrom(ctx)
	if !ok || a.Kind != ops.ActorAgent {
		return Scope{All: true}, nil
	}
	own, _ := signin.SessionOf(a)
	if own == "" {
		return Scope{}, nil
	}
	rows, err := db.Query(ctx, `WITH RECURSIVE d(id) AS (SELECT $1::text UNION SELECT l.id FROM d JOIN (`+links+`) l ON l.parent = d.id) SELECT id FROM d`, own)
	if err != nil {
		return Scope{}, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return Scope{IDs: ids}, err
}

// Depth is how many sessions started the session, one above the other.
func Depth(ctx context.Context, db store.DB, session string) (int, error) {
	var d int
	err := db.QueryRow(ctx, `WITH RECURSIVE u(id, n) AS (SELECT $1::text, 0 UNION SELECT l.parent, u.n + 1 FROM u JOIN (`+links+`) l ON l.id = u.id WHERE u.n < 16)
		SELECT max(n) FROM u`, session).Scan(&d)
	return d, err
}

const links = `SELECT parent_session_id AS parent, session_id AS id FROM runs WHERE session_id <> '' AND parent_session_id <> ''
	UNION SELECT parent_session_id, id FROM sessions WHERE parent_session_id IS NOT NULL`
