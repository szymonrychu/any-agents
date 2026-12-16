// Package asks turns what a running session asks a person (a tool call, a question) into rows of
// approvals, and the decision of the person into the answer kagent gets.
package asks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	answerTimeout = 20 * time.Second
	maxTitle      = 200
	declined      = "The person declined to answer."
)

// Ask is what a new row holds.
type Ask struct {
	Kind      contract.ApprovalKind
	SessionID string
	Title     string
	Tools     []contract.ToolRequest
	Questions []contract.Question
}

// Rows writes the approvals.
type Rows interface {
	Create(ctx context.Context, tx pgx.Tx, by store.Actor, a Ask) (id string, err error)
	Close(ctx context.Context, tx pgx.Tx, by store.Actor, id string, state contract.ApprovalState) error
}

type Options struct {
	Pool   *pgxpool.Pool
	Kagent *kagent.Client
	Rows   Rows
	Every  time.Duration
	Log    *slog.Logger
}

type Service struct{ o Options }

func New(o Options) *Service { return &Service{o} }

var watcher = store.Actor{Subject: "watcher", Name: "session watcher", Kind: "system"}

func (s *Service) Run(ctx context.Context) error {
	for {
		if err := s.Step(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.Warn("asks", "err", transcript.Mask(err.Error()))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.o.Every):
		}
	}
}

func (s *Service) Step(ctx context.Context) error {
	if err := s.closeOld(ctx); err != nil {
		return err
	}
	runs, err := store.Many[struct {
		Session string `db:"session_id"`
		Turn    string `db:"turn_id"`
	}](ctx, s.o.Pool, `SELECT r.session_id, a.turn_id FROM runs r
		JOIN LATERAL (SELECT turn_id FROM run_attempts WHERE run_id = r.id AND state = 'started' ORDER BY number DESC LIMIT 1) a ON true
		WHERE r.state IN ('waiting_approval', 'waiting_input') AND r.cancel_requested_at IS NULL AND r.session_id <> '' ORDER BY r.id`)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range runs {
		errs = append(errs, s.look(ctx, r.Session, r.Turn))
	}
	return errors.Join(errs...)
}

func (s *Service) closeOld(ctx context.Context) error {
	old, err := store.Many[struct {
		ID   int64 `db:"id"`
		Over bool  `db:"over"`
	}](ctx, s.o.Pool, `SELECT a.id, coalesce(r.state IN ('succeeded', 'failed', 'cancelled'), true) AS over FROM approvals a LEFT JOIN runs r ON r.id = a.run_id
		WHERE a.state = 'pending' AND a.ask <> '' AND (r.id IS NULL OR r.state NOT IN ('waiting_approval', 'waiting_input'))`)
	if err != nil {
		return err
	}
	for _, o := range old {
		state := contract.ApprovalSuperseded
		if o.Over {
			state = contract.ApprovalExpired
		}
		if err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
			return s.o.Rows.Close(ctx, tx, watcher, strconv.FormatInt(o.ID, 10), state)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) look(ctx context.Context, session, turnID string) error {
	turn, err := s.o.Kagent.GetTurn(ctx, session, turnID)
	if err != nil {
		return err
	}
	if turn.State != kagent.StateInputRequired || turn.Ask == nil {
		return nil
	}
	ask := digest(turn.Ask)
	return store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		if err := store.Lock(ctx, tx, "asks:"+session); err != nil {
			return err
		}
		var known bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM approvals WHERE session_id = $1 AND turn_id = $2 AND ask = $3)", session, turnID, ask).Scan(&known); err != nil || known {
			return err
		}
		others, err := store.Many[struct {
			ID int64 `db:"id"`
		}](ctx, tx, "SELECT id FROM approvals WHERE session_id = $1 AND state = 'pending' AND ask <> ''", session)
		if err != nil {
			return err
		}
		for _, o := range others {
			if err := s.o.Rows.Close(ctx, tx, watcher, strconv.FormatInt(o.ID, 10), contract.ApprovalSuperseded); err != nil {
				return err
			}
		}
		id, err := s.o.Rows.Create(ctx, tx, watcher, rowOf(session, turn.Ask))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE approvals SET turn_id = $2, ask = $3 WHERE id = $1::bigint", id, turnID, ask)
		return err
	})
}

func digest(a *kagent.Ask) string {
	raw, _ := json.Marshal(a)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func rowOf(session string, a *kagent.Ask) Ask {
	out := Ask{Kind: contract.ApprovalQuestion, SessionID: session}
	if a.Kind == kagent.AskApproval {
		out.Kind = contract.ApprovalTool
		var names []string
		for _, t := range a.Approvals {
			names = append(names, t.Name)
			out.Tools = append(out.Tools, contract.ToolRequest{Name: t.Name, Input: t.Args})
		}
		out.Title = title("run " + strings.Join(names, ", "))
		return out
	}
	for i, q := range a.Questions {
		out.Questions = append(out.Questions, contract.Question{ID: questionID(i), Text: q.Text, Options: q.Choices, Multiple: q.Multiple})
	}
	if len(a.Questions) > 0 {
		out.Title = title(a.Questions[0].Text)
	}
	return out
}

func questionID(i int) string { return "q" + strconv.Itoa(i+1) }

func title(s string) string {
	s = strings.Join(strings.Fields(transcript.Mask(s)), " ")
	if r := []rune(s); len(r) > maxTitle {
		s = string(r[:maxTitle])
	}
	return s
}

// Decide sends the answer to kagent inside tx: nothing is recorded as decided that kagent did not take.
func (s *Service) Decide(ctx context.Context, tx pgx.Tx, a contract.Approval, in contract.ApprovalDecideIn) error {
	var turnID, ask string
	if err := tx.QueryRow(ctx, "SELECT turn_id, ask FROM approvals WHERE id = $1::bigint", a.ID).Scan(&turnID, &ask); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	turn, err := s.o.Kagent.GetTurn(ctx, a.SessionID, turnID)
	switch {
	case errors.Is(err, kagent.ErrSessionGone):
		return ops.Conflict("the session is gone, nobody waits for this decision", a)
	case err != nil:
		return ops.Unavailable("kagent does not answer; nothing was decided")
	case turn.State != kagent.StateInputRequired || turn.Ask == nil || ask == "" || digest(turn.Ask) != ask:
		return ops.Conflict("the agent no longer waits for exactly this; load it again", a)
	}
	var res kagent.ContinueResult
	if turn.Ask.Kind == kagent.AskApproval {
		decisions := make([]kagent.ApprovalDecision, 0, len(turn.Ask.Approvals))
		for _, t := range turn.Ask.Approvals {
			d := kagent.ApprovalDecision{ID: t.ID, Approved: in.Decision == contract.DecisionApprove}
			if !d.Approved {
				d.Reason = in.Comment
			}
			decisions = append(decisions, d)
		}
		res, err = s.o.Kagent.AnswerToolApproval(ctx, a.SessionID, turn, uuid.NewString(), decisions)
	} else {
		answers, aerr := answersOf(turn.Ask.Questions, in)
		if aerr != nil {
			return aerr
		}
		res, err = s.o.Kagent.AnswerQuestion(ctx, a.SessionID, turn, uuid.NewString(), answers)
	}
	switch {
	case errors.Is(err, kagent.ErrInvalid):
		return ops.Invalid("kagent does not take this answer")
	case err != nil || res.Outcome != kagent.OutcomeAccepted:
		return ops.Unavailable("kagent did not confirm the answer; look at the session and try again")
	}
	return nil
}

func (s *Service) Decided(contract.Approval) {}

func answersOf(questions []kagent.Question, in contract.ApprovalDecideIn) ([][]string, error) {
	given := map[string][]string{}
	for _, a := range in.Answers {
		given[a.QuestionID] = a.Values
	}
	out := make([][]string, 0, len(questions))
	for i, q := range questions {
		values := given[questionID(i)]
		if in.Decision == contract.DecisionReject {
			values = []string{strings.TrimSpace(declined + " " + in.Comment)}
		}
		if len(values) == 0 || strings.TrimSpace(strings.Join(values, "")) == "" || len(values) > 1 && !q.Multiple {
			return nil, ops.Invalid("question %s needs an answer, one value unless it allows more", questionID(i))
		}
		out = append(out, values)
	}
	return out, nil
}
