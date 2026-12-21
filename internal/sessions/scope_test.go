package sessions

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

func TestSessionScopeAnswersFromTheRunBeforeTheSessionRowExists(t *testing.T) {
	pool := storetest.New(t)
	s := &Service{o: Options{Pool: pool, Mask: transcript.Mask, Poll: time.Second}}
	if _, _, err := s.SessionScope(t.Context(), "s9"); err == nil {
		t.Fatal("no session and no run must stay not found")
	} else if e, _ := ops.FromError(err); e == nil || e.Code != ops.CodeNotFound {
		t.Fatalf("err = %v", err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO runs (agent, source, state, session_id, project_id, max_attempts, created_at, queued_at, updated_at)
		VALUES ('agents/chat', 'session', 'running', 's9', 'mtg', 1, now(), now(), now())`); err != nil {
		t.Fatal(err)
	}
	agent, project, err := s.SessionScope(t.Context(), "s9")
	if err != nil || agent != "agents/chat" || project != "mtg" {
		t.Fatalf("scope = %q %q %v", agent, project, err)
	}
}
