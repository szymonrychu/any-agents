package gatelink_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func codeOf(err error) ops.Code {
	if e, ok := errors.AsType[*ops.Error](err); ok {
		return e.Code
	}
	return ""
}

func TestOnlyAProvenSessionIsAnAgentOfTheGate(t *testing.T) {
	fake := fakekagent.New(t)
	client, err := kagent.New(kagent.Config{URL: fake.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	agents := gatelink.Agents{Resolver: client.AgentResolver(gatelink.Audience)}
	token := func(known bool, ttl time.Duration, aud ...string) string {
		tok := signintest.ActorJWT("actor/agents/s1", map[string]any{"aud": aud, "exp": time.Now().Add(ttl).Unix(), "jti": time.Now().UnixNano()})
		if known {
			fake.AddActorToken(tok, "agents", "chat", "uid", "s1")
		}
		return tok
	}
	request := func(authorization ...string) *http.Request {
		r := httptest.NewRequest("GET", "http://agents%2Fadmin:s2@gate/forge.example.com/o/a/info/refs?service=git-receive-pack", nil)
		r.Header["X-Agent-Key"], r.Header["X-Session-Id"], r.Header["User-Agent"] = []string{"agents/admin"}, []string{"s2"}, []string{"agents/admin"}
		r.Header["Authorization"] = authorization
		return r
	}
	git, api := token(true, time.Hour, "kagent-agent-info", gatelink.Audience), token(true, time.Hour, "kagent-agent-info", brand.Name)
	who, err := agents.Agent(request("Bearer " + git))
	if err != nil || who.String() != "agents/chat" || who.SessionID != "s1" {
		t.Fatalf("who = %v, err %v", who, err)
	}
	for name, r := range map[string]*http.Request{
		"no token":                     request(),
		"a token for the API":          request("Bearer " + api),
		"a token for kagent only":      request("Bearer " + token(true, time.Hour, "kagent-agent-info")),
		"a token kagent does not know": request("Bearer " + token(false, time.Hour, "kagent-agent-info", gatelink.Audience)),
		"an expired token":             request("Bearer " + token(true, -time.Hour, "kagent-agent-info", gatelink.Audience)),
		"basic":                        request("Basic YWdlbnRzL2NoYXQ6czE="),
		"two tokens":                   request("Bearer "+git, "Bearer "+git),
		"no token behind bearer":       request("Bearer "),
	} {
		if who, err := agents.Agent(r); codeOf(err) != ops.CodeUnauthenticated || who != (gitgate.Agent{}) {
			t.Errorf("%s: %v, %v", name, who, err)
		}
	}
	if _, err := client.AgentResolver(brand.Name).Resolve(t.Context(), git); !errors.Is(err, signin.ErrUnknownAgent) {
		t.Errorf("the API took a token for the gate: %v", err)
	}
	fake.SetDown(true)
	if _, err := agents.Agent(request("Bearer " + token(true, time.Hour, "kagent-agent-info", gatelink.Audience))); codeOf(err) != ops.CodeUnavailable {
		t.Errorf("kagent is away: %v", err)
	}
}
