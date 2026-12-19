package sessions

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

func TestASessionWokenOutsideTheConsoleFollowsItsTurn(t *testing.T) {
	w := newWatcher(t)
	fake := fakekagent.New(t)
	agent := kagent.AgentRef{Namespace: "agents", Name: "chat"}
	fake.AddAgent(agent, "chat", true)
	turn := make(chan fakekagent.Turn, 1)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	fake.OnTurn(func(tn fakekagent.Turn) {
		turn <- tn
		select {
		case <-tn.Stopped():
		case <-done:
		}
	})
	c, err := kagent.New(kagent.Config{URL: fake.URL, OwnerIssuer: "https://id.example.com", OwnerSubject: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	w.s.o.Kagent = c
	st, err := c.StartTurn(t.Context(), agent, "m1", "hello", "outside")
	if err != nil {
		t.Fatal(err)
	}
	stateOf := func(want string) {
		t.Helper()
		if err := w.s.SyncKagent(t.Context()); err != nil {
			t.Fatal(err)
		}
		if r, err := getRow(t.Context(), w.s.o.Pool, st.SessionID); err != nil || string(r.State) != want {
			t.Fatalf("state = %q, %v; want %q", r.State, err, want)
		}
	}
	stateOf("working")
	(<-turn).Finish()
	stateOf("idle")
}
