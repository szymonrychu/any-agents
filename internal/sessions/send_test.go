package sessions

import (
	"errors"
	"testing"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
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

func TestAGlobalBoundSessionReadsNoTranscriptOfTheProjectItStartedIn(t *testing.T) {
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	s.o.Hub = events.NewHub(s.o.Pool, 0)
	s.o.ProjectOf = func(string) string { return "global" }
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET project_id = CASE WHEN id = 'a1' THEN 'global' ELSE 'a' END WHERE id IN ('a1', 'a1c')"); err != nil {
		t.Fatal(err)
	}
	agent := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})
	var e *ops.Error
	if _, err := s.SessionItems(agent, contract.SessionItemsIn{ID: "a1c"}); !errors.As(err, &e) || e.Code != ops.CodeNotFound {
		t.Fatalf("items of a session bound to a project: %v", err)
	}
	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "a1c", Text: "hi"}); !errors.As(err, &e) || e.Code != ops.CodeNotFound {
		t.Fatalf("send into a session bound to a project: %v", err)
	}
	if _, err := s.SessionItems(agent, contract.SessionItemsIn{ID: "a1"}); err != nil {
		t.Fatalf("items of its own session: %v", err)
	}
}

func TestASendNeedsAWriteGrantOnTheBoundProject(t *testing.T) {
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	s.o.ProjectOf = func(string) string { return "global" }
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET project_id = 'a' WHERE id IN ('a1', 'a1c')"); err != nil {
		t.Fatal(err)
	}
	agent := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})
	s.o.CanWrite = func(string, string) bool { return false }
	var e *ops.Error
	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "a1c", Text: "hi"}); !errors.As(err, &e) || e.Code != ops.CodeForbidden {
		t.Fatalf("send on a read grant: %v", err)
	}
	s.o.CanWrite = func(agent, project string) bool { return agent == "agents/a" && project == "a" }
	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "a1c", Text: "hi"}); err != nil {
		t.Fatalf("send on a write grant: %v", err)
	}
}

func TestACrossReaderReadsEveryProjectAndSendsNothing(t *testing.T) {
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	s.o.Hub = events.NewHub(s.o.Pool, 0)
	s.o.ProjectOf = func(string) string { return "global" }
	s.o.CrossRead = func(agent string) bool { return agent == "agents/a" }
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET project_id = CASE id WHEN 'a1' THEN 'global' WHEN 'a1c' THEN 'a' ELSE 'b' END WHERE id IN ('a1', 'a1c', 'b1')"); err != nil {
		t.Fatal(err)
	}
	agent := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})
	if _, err := s.SessionItems(agent, contract.SessionItemsIn{ID: "a1c"}); err != nil {
		t.Fatalf("items of a session of another project: %v", err)
	}
	if _, err := s.SessionGet(agent, contract.SessionIDIn{ID: "b1"}); err != nil {
		t.Fatalf("get of a session of another project: %v", err)
	}
	list, err := s.SessionList(agent, contract.SessionListIn{ProjectID: "b"})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != "b1" {
		t.Fatalf("list of project b = %+v, %v", list.Items, err)
	}
	var e *ops.Error
	if _, err := s.SessionSend(agent, contract.SessionSendIn{ID: "a1c", Text: "hi"}); !errors.As(err, &e) || e.Code != ops.CodeForbidden {
		t.Fatalf("send from a session that reads every project: %v", err)
	}
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET project_id = NULL WHERE id = 'a1'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionItems(agent, contract.SessionItemsIn{ID: "a1c"}); !errors.As(err, &e) || e.Code != ops.CodeNotFound {
		t.Fatalf("items with an unbound session row: %v", err)
	}
}
