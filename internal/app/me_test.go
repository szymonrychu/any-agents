package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func TestMeOfAnAgentSessionKnownOnlyByItsRunAnswersTheRunProject(t *testing.T) {
	p := signintest.NewProvider(t)
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	tok := signintest.ActorJWT("actor/agents/a-s9", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", "s9")
	if _, err := r.Pool.Exec(t.Context(), `INSERT INTO runs (agent, source, state, session_id, project_id, max_attempts, created_at, queued_at, updated_at)
		VALUES ('agents/chat', 'session', 'running', 's9', 'mtg', 1, now(), now(), now())`); err != nil {
		t.Fatal(err)
	}
	code, body := r.get(t, bearer(tok), httpapi.Prefix+"/me")
	if code != http.StatusOK || !strings.Contains(body, `"project_id":"mtg"`) {
		t.Fatalf("/me = %d %s", code, body)
	}
}
