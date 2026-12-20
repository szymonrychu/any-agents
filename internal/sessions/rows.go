package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Channel is the NOTIFY channel that says "a session or an item of one changed"; the payload is the
// session id. Like every channel it is a hint.
var Channel = strings.ReplaceAll(brand.Name, "-", "_") + "_sessions"

// row is a session as stored, with the counts the contract shows.
type row struct {
	ID               string             `db:"id"`
	Name             string             `db:"name"`
	Agent            string             `db:"agent"`
	State            string             `db:"state"`
	RunID            *int64             `db:"run_id"`
	ParentSessionID  *string            `db:"parent_session_id"`
	RootSessionID    string             `db:"root_session_id"`
	Project          string             `db:"project"`
	ProjectID        string             `db:"project_id"`
	Creator          string             `db:"creator"`
	CreatedAt        time.Time          `db:"created_at"`
	LastActivityAt   time.Time          `db:"last_activity_at"`
	CurrentActivity  *contract.Activity `db:"current_activity"`
	Cause            string             `db:"cause"`
	Archived         bool               `db:"archived"`
	Origin           string             `db:"origin"`
	TurnID           string             `db:"turn_id"`
	UpdatedAt        time.Time          `db:"updated_at"`
	PendingApprovals int                `db:"pending_approvals"`
	Changes          int                `db:"changes"`
	ChildCount       int                `db:"child_count"`
}

const rowCols = `s.id, s.name, s.agent, s.state, s.run_id, s.parent_session_id, s.root_session_id, s.project, COALESCE(s.project_id, '') AS project_id, s.creator, s.created_at,
	s.last_activity_at, s.current_activity, s.cause, s.archived, s.origin, s.turn_id, s.updated_at,
	(SELECT count(*) FROM approvals a WHERE a.session_id = s.id AND a.state = 'pending')::int AS pending_approvals,
	(SELECT count(*) FROM changes c WHERE c.session_id = s.id)::int AS changes,
	(SELECT count(*) FROM sessions k WHERE k.parent_session_id = s.id)::int AS child_count`

func getRow(ctx context.Context, db store.DB, id string) (row, error) {
	r, err := store.One[row](ctx, db, "SELECT "+rowCols+" FROM sessions s WHERE s.id = $1", id)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, ops.NotFound("session not found")
	}
	return r, err
}

// creatorOf reads the creator column, which holds the actor as JSON (or, for what an older writer
// left, a bare subject).
func creatorOf(text string) contract.Actor {
	var a contract.Actor
	if json.Unmarshal([]byte(text), &a) == nil && a.Subject != "" {
		return a
	}
	return contract.Actor{Subject: text, Name: text, Kind: ops.ActorPerson}
}

func creatorJSON(a contract.Actor) string {
	b, _ := json.Marshal(a)
	return string(b)
}

func agentRef(s string) contract.AgentRef {
	ns, name, _ := strings.Cut(s, "/")
	return contract.AgentRef{Namespace: ns, Name: name}
}

func (s *Service) toSession(r row) contract.Session {
	out := contract.Session{
		ID: r.ID, Name: s.o.Mask(r.Name), Agent: agentRef(r.Agent), State: contract.SessionState(r.State), RootSessionID: r.RootSessionID,
		Project: r.Project, ProjectID: r.ProjectID, Creator: creatorOf(r.Creator), CreatedAt: r.CreatedAt, LastActivityAt: r.LastActivityAt, CurrentActivity: r.CurrentActivity,
		PendingApprovals: r.PendingApprovals, Changes: r.Changes, ChildCount: r.ChildCount, Archived: r.Archived, Cause: contract.Cause(r.Cause),
	}
	if r.RunID != nil {
		out.RunID = itoa(*r.RunID)
	}
	if r.ParentSessionID != nil {
		out.ParentSessionID = *r.ParentSessionID
	}
	if out.CurrentActivity != nil {
		a := *out.CurrentActivity
		a.Text = s.o.Mask(a.Text)
		out.CurrentActivity = &a
	}
	return out
}

func roomsOf(ctx context.Context, db store.DB, id string) ([]contract.SessionRoom, error) {
	return store.Many[contract.SessionRoom](ctx, db, `SELECT r.name, m.role, r.state FROM session_room_members m JOIN session_rooms r ON r.id = m.room_id
		WHERE m.session_id = $1 AND r.state <> 'abandoned' ORDER BY r.id`, id)
}

// emit writes the event of a session in the transaction of its change.
func (s *Service) emit(ctx context.Context, tx pgx.Tx, typ string, r row, actor store.Actor) error {
	a := actor
	_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: typ, Subject: store.Subject{Kind: "session", ID: r.ID}, Actor: &a, Data: s.toSession(r)})
	return err
}

func notify(ctx context.Context, db store.DB, id string) {
	_, _ = db.Exec(ctx, "SELECT pg_notify($1, $2)", Channel, id)
}
