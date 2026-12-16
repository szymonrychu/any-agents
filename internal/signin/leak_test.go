package signin_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

// No token, signature or session handle may reach a log or an error answer,
// whether the call succeeds or fails.
func TestNoTokenReachesALogOrAnErrorAnswer(t *testing.T) {
	agents := signintest.NewAgents()
	e := newEnv(t, func(_ *signin.Settings, o *signin.Options) { o.Agents = agents })
	good := e.bearer("u-ops")
	bad := e.P.SignForeign(e.P.Claims("u-admin", "console", "claude"))
	expired := e.P.Sign(func() map[string]any {
		c := e.P.Claims("u-ops", "console", "claude")
		c["exp"] = time.Now().Add(-time.Hour).Unix()
		return c
	}())
	actor := signintest.ActorJWT("actor/kagent/session-s1", adminClaims)
	unknownActor := signintest.ActorJWT("actor/kagent/session-zz", adminClaims)
	agents.Add(actor, signin.AgentIdentity{Namespace: "kagent", Name: "implementor", Session: "s1"})
	e.P.AddUser("sa-1", "service-account-x", "ops")
	svc := e.P.Claims("sa-1", "console", "claude")
	svc["clientId"] = "claude"
	serviceTok := e.P.Sign(svc)

	srv := httptest.NewServer(httpapi.Authenticated(e.Auth, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, _ := ops.ActorFrom(r.Context())
		_, _ = w.Write([]byte(a.Subject))
	})))
	defer srv.Close()

	var answers strings.Builder
	for _, tok := range []string{good, bad, expired, actor, unknownActor, serviceTok, "abc.def.ghi"} {
		req, _ := http.NewRequest("POST", srv.URL+"/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		answers.WriteString(read(t, resp))
		for k, v := range resp.Header {
			answers.WriteString(k + ": " + strings.Join(v, ",") + "\n")
		}
	}
	e.P.SetDown(true)
	req, _ := http.NewRequest("POST", srv.URL+"/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+e.P.Sign(e.P.Claims("u-ops", "console", "claude")))
	if resp, err := http.DefaultClient.Do(req); err == nil {
		answers.WriteString(read(t, resp))
	}
	all := answers.String() + e.Logs.String()
	for _, tok := range []string{good, bad, expired, actor, unknownActor, serviceTok} {
		parts := strings.Split(tok, ".")
		for _, secret := range []string{tok, parts[1], parts[2]} {
			if strings.Contains(all, secret) {
				t.Fatalf("a token or a part of it leaked:\n%s", all)
			}
		}
	}
}
