package sessions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

// oldTerm is the context of a loop whose replica has lost the lead.
func oldTerm(t *testing.T, w *Watcher) context.Context {
	t.Helper()
	epoch, err := store.TakeEpoch(t.Context(), w.s.o.Pool, "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.TakeEpoch(t.Context(), w.s.o.Pool, "new"); err != nil {
		t.Fatal(err)
	}
	return store.WithEpoch(t.Context(), epoch)
}

func lastActivityOf(t *testing.T, w *Watcher) time.Time {
	t.Helper()
	last, err := w.lastActivity(t.Context(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	return last
}

func TestTheSingleWritesOfAReplicaThatLostTheLeadAreRefused(t *testing.T) {
	w := newWatcher(t)
	before := lastActivityOf(t, w)
	if err := w.touch(oldTerm(t, w), "s1", nil); !errors.Is(err, store.ErrFenced) {
		t.Fatalf("touch = %v, want ErrFenced", err)
	}
	if after := lastActivityOf(t, w); !after.Equal(before) {
		t.Fatalf("the last activity moved from %s to %s", before, after)
	}
	if err := w.touch(t.Context(), "s1", nil); err != nil || !lastActivityOf(t, w).After(before) {
		t.Fatalf("touch of the leader: %v", err)
	}
}

func TestANameFromKagentIsNotTakenOverByAReplicaThatLostTheLead(t *testing.T) {
	w := newWatcher(t)
	fake := fakekagent.New(t)
	agent := kagent.AgentRef{Namespace: "agents", Name: "chat"}
	fake.AddAgent(agent, "chat", true)
	fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	c, err := kagent.New(kagent.Config{URL: fake.URL, OwnerIssuer: "https://id.example.com", OwnerSubject: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	w.s.o.Kagent = c
	st, err := c.StartTurn(t.Context(), agent, "m1", "hello", "first name")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.SyncKagent(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RenameSession(t.Context(), st.SessionID, "second name"); err != nil {
		t.Fatal(err)
	}
	if err := w.s.SyncKagent(oldTerm(t, w)); !errors.Is(err, store.ErrFenced) {
		t.Fatalf("sync = %v, want ErrFenced", err)
	}
	if r, err := getRow(t.Context(), w.s.o.Pool, st.SessionID); err != nil || r.Name != "first name" {
		t.Fatalf("row = %+v, %v", r, err)
	}
}

func TestReadingTheSameTurnAgainIsNoActivity(t *testing.T) {
	w := newWatcher(t)
	f := &follower{}
	read := func(items ...transcript.Item) {
		t.Helper()
		ts := newTurnState() // every look after a lost stream begins anew
		ts.add(items)
		if err := w.flush(t.Context(), "s1", f, ts, false, false); err != nil {
			t.Fatal(err)
		}
	}
	a, b := item("a", "first"), item("b", "grow")
	moves := func(what string, want bool, items ...transcript.Item) {
		t.Helper()
		before := lastActivityOf(t, w)
		read(items...)
		if got := lastActivityOf(t, w).After(before); got != want {
			t.Fatalf("%s: activity = %v, want %v", what, got, want)
		}
	}
	moves("new items", true, a, b)
	moves("the same again", false, a, b)
	b.Text = "growing"
	moves("the last text grew", true, a, b)
	moves("the same again", false, a, b)
	moves("an item after it", true, a, b, item("c", "new"))
}
