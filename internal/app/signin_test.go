package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

func oidcEnv(p *signintest.Provider) []string {
	env := []string{}
	for k, v := range map[string]string{
		"AUTH_MODE": "oidc", "AUTH_ISSUER": p.Issuer, "AUTH_CLIENT_ID": "web", "AUTH_AUDIENCES": "api", "AUTH_ADMIN_GROUPS": "admins",
		"AUTH_SESSION_KEY": strings.Repeat("k", 32), "PUBLIC_URL": "https://agents.example.com",
	} {
		env = append(env, brand.EnvPrefix+k+"="+v)
	}
	return env
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (r *replica) as(t *testing.T, token bearer, method, path, body string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, r.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Transport: token, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (r *replica) connect(token bearer) (*mcp.ClientSession, error) {
	return mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: r.base + "/mcp", HTTPClient: &http.Client{Transport: token}}, nil)
}

func paths(r *replica) map[string]string {
	out := map[string]string{}
	for _, op := range r.Registry.Operations() {
		p := httpapi.Prefix + op.Path
		for _, part := range strings.Split(op.Path, "/") {
			if strings.HasPrefix(part, "{") {
				p = strings.Replace(p, part, "1", 1)
			}
		}
		out[op.Name] = op.Method + " " + p
	}
	return out
}

func TestWithSignInNobodyUnknownReachesAnything(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	foreign := bearer(p.SignForeign(p.Claims("ada", "api", "web")))
	wrongAudience := bearer(p.Sign(p.Claims("ada", "elsewhere", "other")))
	for name, route := range paths(r) {
		method, path, _ := strings.Cut(route, " ")
		for _, tok := range []bearer{"", foreign, wrongAudience} {
			if code := r.as(t, tok, method, path, "{}"); code != http.StatusUnauthorized {
				t.Errorf("%s (%s) without a person = %d", name, route, code)
			}
		}
	}
	for _, path := range []string{httpapi.Prefix + "/events", httpapi.Prefix + "/sessions/x/stream", "/mcp"} {
		if code := r.as(t, "", "GET", path, ""); code != http.StatusUnauthorized {
			t.Errorf("%s = %d", path, code)
		}
	}
	if _, err := r.connect(""); err == nil {
		t.Error("an anonymous caller connected to MCP")
	}
	if code := r.as(t, bearer(p.Sign(p.Claims("ada", "api", "web"))), "GET", httpapi.Prefix+"/me", ""); code != 200 {
		t.Fatalf("a person = %d", code)
	}
	for path, want := range map[string]int{"/": 200, "/healthz": 200, "/readyz": 200, "/.well-known/oauth-protected-resource/mcp": 200, "/hooks/github": 404, "/api/v1/nope": 404} {
		if code := r.as(t, "", "GET", path, ""); code != want {
			t.Errorf("%s = %d, want %d", path, code, want)
		}
	}
	eventually(t, "the login page to be offered", func() bool { return r.as(t, "", "GET", "/auth/login", "")/100 == 3 })
}

func TestAnAgentMayNotDecideReleaseOrChangeSettings(t *testing.T) {
	p := signintest.NewProvider(t)
	c := newConnector(t)
	w := newWorld(t, 4)
	r := w.start(t, append(c.env(), oidcEnv(p)...))
	token := func(aud ...string) bearer {
		tok := signintest.ActorJWT("actor/agents/a1", map[string]any{"aud": aud, "groups": []string{"admins"}, "exp": time.Now().Add(time.Hour).Unix()})
		w.fake.AddActorToken(tok, "agents", "chat", "uid", "s1")
		return bearer(tok)
	}
	if code := r.as(t, token("kagent-agent-info"), "GET", httpapi.Prefix+"/runs", ""); code != http.StatusUnauthorized {
		t.Fatalf("a token meant for kagent only = %d", code)
	}
	agent := token("kagent-agent-info", brand.Name)
	if code := r.as(t, agent, "GET", httpapi.Prefix+"/runs", ""); code != 200 {
		t.Fatalf("an agent reads runs = %d", code)
	}
	cs, err := r.connect(agent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	routes := paths(r)
	names := []string{"approval_decide", "run_release", "run_cancel", "queue_pause", "queue_resume", "quota_reset", "webhook_put", "webhook_delete",
		"schedule_put", "schedule_delete", "schedule_set_paused", "resource_apply", "resource_delete", "alert_settings_put", "delivery_replay", "session_send"}
	var matrixOps []string
	for name := range routes {
		if strings.HasPrefix(name, "matrix_") {
			matrixOps = append(matrixOps, name)
		}
	}
	names = append(names, matrixOps...)
	r.allowAgentOps(t, matrixOps...)
	for _, name := range names {
		method, path, ok := strings.Cut(routes[name], " ")
		if !ok {
			t.Fatalf("no operation %s", name)
		}
		args := map[string]any{}
		if strings.HasPrefix(name, "matrix_") && !strings.HasSuffix(name, "_list") {
			args["room_id"], args["id"], args["seen"] = "!a:example.com", 1, "x"
			if strings.Contains(name, "request") {
				delete(args, "room_id")
			} else {
				delete(args, "id")
			}
			if strings.HasSuffix(name, "_get") {
				delete(args, "seen")
			}
		}
		body, _ := json.Marshal(map[string]any{"seen": args["seen"]})
		path = strings.Replace(path, "/chats/1", "/chats/"+url.PathEscape("!a:example.com"), 1)
		reason := "forbidden"
		if strings.HasPrefix(name, "matrix_") {
			reason = "not allowed to use the Matrix operations"
		}
		if code, text := r.send(t, agent, method, path, string(body)); code != http.StatusForbidden || !strings.Contains(text, reason) {
			t.Errorf("%s over HTTP = %d %s, want 403 %q", name, code, text, reason)
		}
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err == nil && (!res.IsError || !strings.Contains(textOf(res), reason)) {
			t.Errorf("%s over MCP = %s, want %q", name, textOf(res), reason)
		}
	}
	c.read(func() {
		if len(c.started) != 0 {
			t.Errorf("the Matrix connector was asked %d times for an agent that is not listed", len(c.started))
		}
	})
}

func textOf(res *mcp.CallToolResult) string {
	var out strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			out.WriteString(tc.Text)
		}
	}
	return out.String()
}
