// Package approval owns the approvals table and serves contract.Approvals.
//
// An approval is something that waits for a person: a push, a tool call or a
// question. The part that needs one creates it with Create inside its own
// transaction. New takes one Decider per kind, which carries a decision out; a
// kind without one cannot be decided. The push gate (internal/gitgate) is the
// Decider of push.
//
// An agent can never decide. The registry refuses it, and ApprovalDecide
// refuses it again on its own: only a person, or a helper that acts for one.
//
// New needs no configuration values and has no background loop.
package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

// maxComment is the longest comment of a decision, in bytes.
const maxComment = 16 << 10

// Decider carries out the decisions of one kind of approval.
type Decider interface {
	// Decide does its part of the decision in tx. The approval is locked and was
	// pending. An error (an *ops.Error for the caller) undoes everything.
	Decide(ctx context.Context, tx pgx.Tx, a contract.Approval, in contract.ApprovalDecideIn) error
	// Decided is called after the commit, with the decided approval. It must not block.
	Decided(a contract.Approval)
}

// Options configure New.
type Options struct {
	Pool *pgxpool.Pool
	// Clock is nil for the database time.
	Clock    *store.Clock
	Deciders map[contract.ApprovalKind]Decider
}

// Service implements contract.Approvals.
type Service struct{ o Options }

var _ contract.Approvals = (*Service)(nil)

// New returns the service.
func New(o Options) *Service { return &Service{o} }

// Request is a new approval.
type Request struct {
	Kind      contract.ApprovalKind
	SessionID string
	Title     string
	// ChangeID is the change of a push.
	ChangeID  string
	Tools     []contract.ToolRequest
	Questions []contract.Question
	// Forge is the call of a forge approval.
	Forge *contract.ForgeCall
}

const cols = `id, kind, state, session_id, run_id, title, created_at, decided_at, decided_by, comment, change_id, tools, questions, forge, forge_until, forge_used_at`

type row struct {
	ID         int64
	Kind       string
	State      string
	SessionID  string
	RunID      *int64
	Title      string
	CreatedAt  time.Time
	DecidedAt  *time.Time
	DecidedBy  *contract.Actor
	Comment    string
	ChangeID   *int64
	Tools      []contract.ToolRequest
	Questions  []contract.Question
	Forge      *contract.ForgeCall
	ForgeUntil *time.Time `db:"forge_until"`
	ForgeUsed  *time.Time `db:"forge_used_at"`
}

func (r row) approval() contract.Approval {
	if r.Forge != nil {
		r.Forge.ExpiresAt, r.Forge.UsedAt = r.ForgeUntil, r.ForgeUsed
	}
	return contract.Approval{
		ID: strconv.FormatInt(r.ID, 10), Kind: contract.ApprovalKind(r.Kind), State: contract.ApprovalState(r.State),
		SessionID: r.SessionID, RunID: idText(r.RunID), Title: r.Title, CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt,
		DecidedBy: r.DecidedBy, Comment: r.Comment, ChangeID: idText(r.ChangeID), Tools: r.Tools, Questions: r.Questions, Forge: r.Forge,
	}
}

func idText(id *int64) string {
	if id == nil {
		return ""
	}
	return strconv.FormatInt(*id, 10)
}

// parseID returns 0, which no row has, for a text that is not an id.
func parseID(s string) int64 {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// Create stores a pending approval and its event in tx. Texts that come from the
// agent are masked. The run is the newest one of the session.
func Create(ctx context.Context, tx pgx.Tx, clock *store.Clock, by store.Actor, r Request) (contract.Approval, error) {
	now, err := clock.Now(ctx, tx)
	if err != nil {
		return contract.Approval{}, err
	}
	tools, err := jsonList(r.Tools)
	if err != nil {
		return contract.Approval{}, err
	}
	questions, err := jsonList(r.Questions)
	if err != nil {
		return contract.Approval{}, err
	}
	var forge []byte
	if r.Forge != nil {
		if forge, err = jsonOne(r.Forge); err != nil {
			return contract.Approval{}, err
		}
	}
	created, err := store.One[row](ctx, tx, `INSERT INTO approvals (kind, state, session_id, run_id, title, created_at, change_id, tools, questions, forge)
		VALUES ($1, 'pending', $2, (SELECT id FROM runs WHERE session_id = $2 AND $2 <> '' ORDER BY id DESC LIMIT 1), $3, $4, NULLIF($5::bigint, 0), $6, $7, $8)
		RETURNING `+cols, string(r.Kind), r.SessionID, transcript.Mask(r.Title), now, parseID(r.ChangeID), tools, questions, forge)
	if err != nil {
		return contract.Approval{}, fmt.Errorf("create approval: %w", err)
	}
	a := created.approval()
	return a, appendEvent(ctx, tx, "approval.created", by, a)
}

// jsonList encodes a list with every string in it masked; nil for an empty one.
func jsonList[T any](list []T) ([]byte, error) {
	if len(list) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return json.Marshal(maskAll(v))
}

func jsonOne(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var any1 any
	if err := json.Unmarshal(b, &any1); err != nil {
		return nil, err
	}
	return json.Marshal(maskAll(any1))
}

func maskAll(v any) any {
	switch x := v.(type) {
	case string:
		return transcript.Mask(x)
	case []any:
		for i := range x {
			x[i] = maskAll(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = maskAll(x[k])
		}
	}
	return v
}

// Lock locks an approval until the end of tx and returns it.
func Lock(ctx context.Context, tx pgx.Tx, id string) (contract.Approval, error) {
	r, err := store.One[row](ctx, tx, "SELECT "+cols+" FROM approvals WHERE id = $1 FOR UPDATE", parseID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Approval{}, ops.NotFound("approval %.40q does not exist", id)
	}
	return r.approval(), err
}

// Close ends a pending approval without a decision of a person: superseded or
// expired. It does nothing to an approval that is not pending.
func Close(ctx context.Context, tx pgx.Tx, clock *store.Clock, by store.Actor, id string, state contract.ApprovalState) error {
	now, err := clock.Now(ctx, tx)
	if err != nil {
		return err
	}
	return change(ctx, tx, "approval.decided", by, `UPDATE approvals SET state = $2, decided_at = $3
		WHERE id = $1 AND state = 'pending' RETURNING `+cols, parseID(id), string(state), now)
}

// Void ends an approval that is pending or approved and not used, as superseded or expired.
func Void(ctx context.Context, tx pgx.Tx, clock *store.Clock, by store.Actor, id string, state contract.ApprovalState) error {
	now, err := clock.Now(ctx, tx)
	if err != nil {
		return err
	}
	return change(ctx, tx, "approval.decided", by, `UPDATE approvals SET state = $2, decided_at = coalesce(decided_at, $3)
		WHERE id = $1 AND state IN ('pending', 'approved') AND forge_used_at IS NULL RETURNING `+cols, parseID(id), string(state), now)
}

// Reopen makes an approved approval pending again, because what was approved
// could not be carried out and a person has to look once more.
func Reopen(ctx context.Context, tx pgx.Tx, by store.Actor, id string) error {
	return change(ctx, tx, "approval.created", by, `UPDATE approvals SET state = 'pending', decided_at = NULL, decided_by = NULL, comment = ''
		WHERE id = $1 AND state = 'approved' RETURNING `+cols, parseID(id))
}

func change(ctx context.Context, tx pgx.Tx, event string, by store.Actor, sql string, args ...any) error {
	r, err := store.One[row](ctx, tx, sql, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return appendEvent(ctx, tx, event, by, r.approval())
}

func appendEvent(ctx context.Context, tx pgx.Tx, typ string, by store.Actor, a contract.Approval) error {
	_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: typ, Subject: store.Subject{Kind: "approval", ID: a.ID}, Actor: &by, Data: a})
	return err
}

// StoreActor is the actor as events store it.
func StoreActor(a ops.Actor) store.Actor {
	return store.Actor{Subject: a.Subject, Name: a.Name, Kind: string(a.Kind), Via: string(a.Via), Client: a.Client}
}

// ApprovalList implements contract.Approvals, newest first.
func (s *Service) ApprovalList(ctx context.Context, in contract.ApprovalListIn) (ops.List[contract.Approval], error) {
	var out ops.List[contract.Approval]
	before := int64(0)
	if in.Cursor != "" {
		if before = parseID(in.Cursor); before <= 0 {
			return out, ops.Invalid("cursor is not one of this list")
		}
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	rows, err := store.Many[row](ctx, s.o.Pool, "SELECT "+cols+` FROM approvals
		WHERE ($1 = 0 OR id < $1) AND ($2 = '' OR state = $2) AND ($3 = '' OR kind = $3) AND ($4 = '' OR session_id = $4)
		AND ($6 = '' OR coalesce((SELECT r.project_id FROM runs r WHERE r.id = approvals.run_id), (SELECT s.project_id FROM sessions s WHERE s.id = approvals.session_id)) = $6)
		ORDER BY id DESC LIMIT $5`, before, string(in.State), string(in.Kind), in.SessionID, limit+1, in.ProjectID)
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextCursor = strconv.FormatInt(rows[limit-1].ID, 10)
	}
	for _, r := range rows {
		out.Items = append(out.Items, r.approval())
	}
	return out, nil
}

// ApprovalGet implements contract.Approvals.
func (s *Service) ApprovalGet(ctx context.Context, in contract.ApprovalIDIn) (contract.Approval, error) {
	r, err := store.One[row](ctx, s.o.Pool, "SELECT "+cols+" FROM approvals WHERE id = $1", parseID(in.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Approval{}, ops.NotFound("approval %.40q does not exist", in.ID)
	}
	return r.approval(), err
}

// ApprovalDecide implements contract.Approvals. The row lock makes the first of
// two decisions win; the other one gets a conflict with the approval as it is.
func (s *Service) ApprovalDecide(ctx context.Context, in contract.ApprovalDecideIn) (contract.Approval, error) {
	actor, ok := ops.ActorFrom(ctx)
	if !ok {
		return contract.Approval{}, ops.Unauthenticated("no authenticated actor")
	}
	if actor.Kind != ops.ActorPerson && actor.Kind != ops.ActorHelper {
		return contract.Approval{}, ops.Forbidden("only a person or their helper may decide an approval")
	}
	state := contract.ApprovalApproved
	switch in.Decision {
	case contract.DecisionApprove:
	case contract.DecisionReject:
		state = contract.ApprovalRejected
	default:
		return contract.Approval{}, ops.Invalid("decision must be approve or reject")
	}
	if len(in.Comment) > maxComment || strings.ContainsRune(in.Comment, 0) {
		return contract.Approval{}, ops.Invalid("the comment must be text of at most %d bytes", maxComment)
	}
	in.Comment = transcript.Mask(in.Comment)

	var decided contract.Approval
	var decider Decider
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		a, err := Lock(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if a.State != contract.ApprovalPending {
			return ops.Conflict("the approval is already "+string(a.State), a)
		}
		if decider = s.o.Deciders[a.Kind]; decider == nil {
			return ops.Unavailable("approvals of kind %s cannot be decided yet", a.Kind)
		}
		now, err := s.o.Clock.Now(ctx, tx)
		if err != nil {
			return err
		}
		if err := decider.Decide(ctx, tx, a, in); err != nil {
			return err
		}
		by, err := json.Marshal(actor)
		if err != nil {
			return err
		}
		r, err := store.One[row](ctx, tx, `UPDATE approvals SET state = $2, decided_at = $3, decided_by = $4, comment = $5
			WHERE id = $1 RETURNING `+cols, parseID(a.ID), string(state), now, by, in.Comment)
		if err != nil {
			return err
		}
		decided = r.approval()
		return appendEvent(ctx, tx, "approval.decided", StoreActor(actor), decided)
	})
	if err != nil {
		return contract.Approval{}, err
	}
	decider.Decided(decided)
	return decided, nil
}
