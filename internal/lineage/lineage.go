// Package lineage: which sessions an actor may read (an agent: its own and what it started) and how deep a chain of agent starts is.
package lineage

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
)

type Scope struct {
	All bool
	IDs []string
}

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

// Of is the one place to widen what an agent may read: its own session and what it started, and the sessions of the
// agents that reads lists for it, all of its own project.
func Of(ctx context.Context, db store.DB, reads map[string][]string, projectOf func(string) string) (Scope, error) {
	a, ok := ops.ActorFrom(ctx)
	if !ok || a.Kind != ops.ActorAgent {
		return Scope{All: true}, nil
	}
	own, _ := signin.SessionOf(a)
	if own == "" {
		return Scope{}, nil
	}
	project := Project(ctx, projectOf, "")
	wider := reads[signin.AgentOf(a)]
	var rows pgx.Rows
	var err error
	switch {
	case slices.Contains(wider, "*") && project == "":
		return Scope{All: true}, nil
	case slices.Contains(wider, "*"):
		rows, err = db.Query(ctx, `SELECT id FROM sessions WHERE project_id = $1`, project)
	default:
		rows, err = db.Query(ctx, `WITH RECURSIVE d(id) AS (SELECT $1::text UNION SELECT l.id FROM d JOIN (`+links+`) l ON l.parent = d.id)
			SELECT id FROM d UNION SELECT id FROM sessions WHERE agent = ANY($2) AND ($3 = '' OR project_id = $3)`, own, wider, project)
	}
	if err != nil {
		return Scope{}, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return Scope{IDs: ids}, err
}

// Project is the project a read is limited to: an agent's own, whatever it asked for; for anyone else what was asked.
func Project(ctx context.Context, projectOf func(string) string, requested string) string {
	if a, ok := ops.ActorFrom(ctx); ok && a.Kind == ops.ActorAgent && projectOf != nil {
		return projectOf(signin.AgentOf(a))
	}
	return requested
}

func Depth(ctx context.Context, db store.DB, session string) (int, error) {
	var d int
	err := db.QueryRow(ctx, `WITH RECURSIVE u(id, n) AS (SELECT $1::text, 0 UNION SELECT l.parent, u.n + 1 FROM u JOIN (`+links+`) l ON l.id = u.id WHERE u.n < 16)
		SELECT max(n) FROM u`, session).Scan(&d)
	return d, err
}

const links = `SELECT parent_session_id AS parent, session_id AS id FROM runs WHERE session_id <> '' AND parent_session_id <> ''
	UNION SELECT parent_session_id, id FROM sessions WHERE parent_session_id IS NOT NULL`
