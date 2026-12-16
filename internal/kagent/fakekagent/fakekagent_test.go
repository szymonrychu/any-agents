package fakekagent_test

import (
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

var agent = kagent.AgentRef{Namespace: "agents", Name: "chat"}

func setup(t *testing.T) (*fakekagent.Server, *kagent.Client, *fakekagent.Clock) {
	t.Helper()
	clk := fakekagent.NewClock(time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC))
	srv := fakekagent.New(t)
	srv.SetClock(clk)
	c, err := kagent.New(kagent.Config{URL: srv.URL, OwnerIssuer: "iss", OwnerSubject: "sub"}, kagent.WithClock(clk))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return srv, c, clk
}

func TestTheClockOnlyMovesWhenAdvanced(t *testing.T) {
	clk := fakekagent.NewClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	tm := clk.NewTimer(time.Minute)
	select {
	case <-tm.C():
		t.Fatal("the timer fired before the clock moved")
	case <-time.After(20 * time.Millisecond):
	}
	clk.Advance(59 * time.Second)
	if clk.Timers() != 1 {
		t.Fatalf("timers = %d", clk.Timers())
	}
	clk.Advance(time.Second)
	select {
	case at := <-tm.C():
		if !at.Equal(clk.Now()) {
			t.Fatalf("fired at %v, the clock is at %v", at, clk.Now())
		}
	case <-time.After(time.Second):
		t.Fatal("the timer did not fire")
	}
	stopped := clk.NewTimer(time.Hour)
	if !stopped.Stop() || clk.Timers() != 0 {
		t.Fatalf("stop: timers = %d", clk.Timers())
	}
}

func TestEveryTaskOpeningMessageIsDedupedByMessageID(t *testing.T) {
	srv, c, _ := setup(t)
	first, err := c.StartTurn(t.Context(), agent, "same", "hello", "")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := c.StartTurn(t.Context(), agent, "same", "hello", ""); err != nil || again.TaskID != first.TaskID {
		t.Fatalf("first send repeated: %+v %v", again, err)
	}
	waitDone := func(n int) {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			ts := srv.Turns(first.SessionID)
			if len(ts) == n && ts[n-1].State() == a2a.TaskStateCompleted {
				return
			}
		}
		t.Fatalf("turn %d did not finish", n)
	}
	waitDone(1)
	for i := 0; i < 2; i++ {
		if _, err := c.ContinueTurn(t.Context(), first.SessionID, "same-continue", "again"); err != nil {
			t.Fatal(err)
		}
		waitDone(2)
	}
	if n := len(srv.Turns(first.SessionID)); n != 2 {
		t.Fatalf("turns = %d: a continue with a repeated id must not start a second turn", n)
	}
}

func TestExpiredSessionsAnswerNotFound(t *testing.T) {
	srv, c, _ := setup(t)
	st, err := c.StartTurn(t.Context(), agent, "m", "hello", "")
	if err != nil {
		t.Fatal(err)
	}
	srv.ExpireSession(st.SessionID)
	if _, err := c.GetSession(t.Context(), st.SessionID); err == nil {
		t.Fatal("an expired session was found")
	}
}
