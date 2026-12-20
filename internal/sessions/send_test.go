package sessions

import (
	"errors"
	"testing"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

func TestSessionSendKeepsAnAgentToItsScope(t *testing.T) {
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	agent := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})

	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "a1c", Text: "hi"}); err != nil {
		t.Fatalf("a started session: %v", err)
	}
	var e *ops.Error
	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "b1", Text: "hi"}); !errors.As(err, &e) || e.Code != ops.CodeNotFound {
		t.Fatalf("out of scope: %v", err)
	}
	if _, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "b1", Text: "hi"}); err != nil {
		t.Fatalf("human: %v", err)
	}
}

func TestASendIntoABoundSessionKeepsItsBinding(t *testing.T) {
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	q.SetProjectOf(func(string) string { return "global" })
	s.o.Queue = q
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET project_id = 'a' WHERE id = 'a1'"); err != nil {
		t.Fatal(err)
	}
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT project_id FROM runs WHERE id::text = $1", out.RunID).Scan(&project); err != nil || project != "a" {
		t.Fatalf("run project_id = %q, %v", project, err)
	}
}
