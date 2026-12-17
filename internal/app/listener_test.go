package app_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func TestAnAgentIdentityIsOnlyAcceptedOnTheAgentsListener(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	agents := w.start(t, oidcEnv(p))
	srv := httptest.NewServer(agents.PublicHandler())
	t.Cleanup(srv.Close)
	public := &replica{App: agents.App, base: srv.URL}

	tok := signintest.ActorJWT("actor/agents/a1", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", "s1")
	agent, person := bearer(tok), bearer(p.Sign(p.Claims("ada", "api", "web")))
	runs := httpapi.Prefix + "/runs"

	if code := public.as(t, agent, "GET", runs, ""); code != http.StatusUnauthorized {
		t.Fatalf("an agent on the public listener, API = %d", code)
	}
	if cs, err := public.connect(agent); err == nil {
		_ = cs.Close()
		t.Fatal("an agent connected to MCP on the public listener")
	}
	if n := w.fake.CallCount("ResolveAgentIdentity"); n != 0 {
		t.Fatalf("kagent was asked %d times for a token of the public listener", n)
	}
	if code := agents.as(t, agent, "GET", runs, ""); code != http.StatusOK {
		t.Fatalf("an agent on the agents listener = %d", code)
	}
	if cs, err := agents.connect(agent); err != nil {
		t.Fatalf("an agent on the agents listener, MCP: %v", err)
	} else {
		_ = cs.Close()
	}
	for name, r := range map[string]*replica{"public": public, "agents": agents} {
		if code := r.as(t, person, "GET", runs, ""); code != http.StatusOK {
			t.Errorf("a person on the %s listener = %d", name, code)
		}
	}
}
