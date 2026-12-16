package asks_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/asks"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type rows struct{}

func (rows) Create(ctx context.Context, tx pgx.Tx, _ store.Actor, a asks.Ask) (id string, err error) {
	err = tx.QueryRow(ctx, `INSERT INTO approvals (kind, state, session_id, run_id, title, created_at) VALUES ($1, 'pending', $2, 1, $3, now()) RETURNING id::text`,
		string(a.Kind), a.SessionID, a.Title).Scan(&id)
	return id, err
}

func (rows) Close(ctx context.Context, tx pgx.Tx, _ store.Actor, id string, state contract.ApprovalState) error {
	_, err := tx.Exec(ctx, "UPDATE approvals SET state = $2 WHERE id = $1::bigint", id, string(state))
	return err
}

func pending(t *testing.T, s *asks.Service, pool *pgxpool.Pool, kind string) contract.Approval {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for range 2 { // a second look must not add a row
			if err := s.Step(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		list, err := store.Many[struct{ ID, Kind, Session string }](t.Context(), pool, "SELECT id::text AS id, kind, session_id AS session FROM approvals WHERE state = 'pending'")
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 1 && list[0].Kind == kind {
			return contract.Approval{ID: list[0].ID, Kind: contract.ApprovalKind(kind), SessionID: list[0].Session, State: contract.ApprovalPending}
		}
	}
	t.Fatalf("no %s", kind)
	return contract.Approval{}
}

func TestADecisionReachesExactlyTheAskItWasMadeFor(t *testing.T) {
	pool, fake := storetest.New(t), fakekagent.New(t)
	ref := kagent.AgentRef{Namespace: "agents", Name: "chat"}
	fake.AddAgent(ref, "chat", true)
	answered, decided := make(chan [][]string, 1), make(chan []fakekagent.Decision, 1)
	fake.OnTurn(func(tn fakekagent.Turn) {
		a, _ := tn.Ask(fakekagent.Question{Text: "which one?", Choices: []string{"a", "b"}})
		answered <- a
		d, _ := tn.AskApproval("bash")
		decided <- d
		tn.Finish()
	})
	c, err := kagent.New(kagent.Config{URL: fake.URL, OwnerIssuer: "https://id.example.com", OwnerSubject: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	st, err := c.StartTurn(t.Context(), ref, "run/1/1", "go", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO runs (id, agent, source, state, session_id, max_attempts, created_at, queued_at, updated_at) VALUES (1, 'agents/chat', 'manual', 'waiting_input', $1, 1, now(), now(), now())",
		"INSERT INTO run_attempts (run_id, number, kind, message_id, state, turn_id, created_at) VALUES (1, 1, 'start', 'run/1/1', 'started', $1, now())",
	} {
		arg := st.SessionID
		if sql[12:24] == "run_attempts" {
			arg = st.TaskID
		}
		if _, err := pool.Exec(t.Context(), sql, arg); err != nil {
			t.Fatal(err)
		}
	}
	s := asks.New(asks.Options{Pool: pool, Kagent: c, Rows: rows{}, Every: time.Second, Log: slog.New(slog.DiscardHandler)})
	decide := func(a contract.Approval, in contract.ApprovalDecideIn) ops.Code {
		t.Helper()
		err := store.InTx(t.Context(), pool, func(tx pgx.Tx) error {
			if err := s.Decide(t.Context(), tx, a, in); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), "UPDATE approvals SET state = 'approved' WHERE id = $1::bigint", a.ID)
			return err
		})
		var e *ops.Error
		if err != nil && !errors.As(err, &e) {
			t.Fatal(err)
		}
		if e == nil {
			return ""
		}
		return e.Code
	}

	q := pending(t, s, pool, "question")
	if got := decide(q, contract.ApprovalDecideIn{Decision: contract.DecisionApprove}); got != ops.CodeInvalid {
		t.Fatalf("no answer: %q", got)
	}
	yes := contract.ApprovalDecideIn{Decision: contract.DecisionApprove, Answers: []contract.Answer{{QuestionID: "q1", Values: []string{"b"}}}}
	if got := decide(q, yes); got != "" {
		t.Fatalf("answer: %q", got)
	}
	if a := <-answered; !reflect.DeepEqual(a, [][]string{{"b"}}) {
		t.Fatalf("answers %v", a)
	}
	tool := pending(t, s, pool, "tool")
	if got := decide(q, yes); got != ops.CodeConflict {
		t.Fatalf("a decision about the ask before: %q", got)
	}
	if got := decide(tool, contract.ApprovalDecideIn{Decision: contract.DecisionReject, Comment: "not today"}); got != "" {
		t.Fatalf("reject: %q", got)
	}
	if d := <-decided; len(d) != 1 || d[0].Approved || d[0].Reason != "not today" {
		t.Fatalf("decisions %+v", d)
	}
}
