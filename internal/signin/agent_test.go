package signin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/server"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

// adminClaims is what a hostile or confused agent token might claim.
var adminClaims = map[string]any{"groups": []string{"admins", "ops"}, "roles": []string{"admin"}, "realm_access": map[string]any{"roles": []string{"admin"}}}

func agentEnv(t *testing.T) (*env, *signintest.Agents, string) {
	t.Helper()
	agents := signintest.NewAgents()
	e := newEnv(t, func(_ *signin.Settings, o *signin.Options) { o.Agents = agents })
	tok := signintest.ActorJWT("actor/kagent/session-s1", adminClaims)
	agents.Add(tok, signin.AgentIdentity{Namespace: "kagent", Name: "implementor", Session: "s1"})
	return e, agents, tok
}

func TestAnActorTokenIsAnAgentWithoutRolesWhateverItClaims(t *testing.T) {
	e, _, tok := agentEnv(t)
	for _, path := range []string{"/mcp", "/api/v1/runs"} {
		a, err := e.Auth.Authenticate(request("POST", path, tok))
		if err != nil {
			t.Fatal(err)
		}
		if a.Kind != ops.ActorAgent || a.Subject != "session:s1" || a.Name != "kagent/implementor" || len(a.Roles) != 0 || a.Credential.Reveal() != tok {
			t.Fatalf("%s: actor = %+v", path, a)
		}
		if a.Allows(ops.Op{Role: ops.RoleViewer}) || !a.Allows(ops.Op{Role: ops.RoleAdmin, AllowAgent: true}) {
			t.Fatalf("%s: an agent passes only AllowAgent operations", path)
		}
	}
}

func TestAnActorTokenIsNeverTreatedAsALogin(t *testing.T) {
	e, agents, _ := agentEnv(t)
	// Signed by the issuer with an admin's groups, but with an actor subject: the resolver decides, and refuses.
	c := e.P.Claims("u-admin", "console", "claude")
	c["sub"] = "actor/kagent/session-s2"
	if _, err := e.Auth.Authenticate(request("POST", "/mcp", e.P.Sign(c))); errCode(err) != ops.CodeUnauthenticated {
		t.Fatalf("got %v", err)
	}
	if agents.Calls() != 1 {
		t.Fatalf("the resolver was asked %d times", agents.Calls())
	}
	// And a login of a person never reaches the resolver.
	if _, err := e.Auth.Authenticate(request("POST", "/mcp", e.bearer("u-admin"))); err != nil || agents.Calls() != 1 {
		t.Fatalf("login: %v, calls %d", err, agents.Calls())
	}
}

func TestAnUnknownOrUnreachableAgentCheckRefuses(t *testing.T) {
	e, agents, _ := agentEnv(t)
	stranger := signintest.ActorJWT("actor/kagent/session-zz", adminClaims)
	if _, err := e.Auth.Authenticate(request("POST", "/mcp", stranger)); errCode(err) != ops.CodeUnauthenticated {
		t.Fatalf("unknown: %v", err)
	}
	agents.Err = signin.ErrUnreachable
	if _, err := e.Auth.Authenticate(request("POST", "/mcp", stranger)); errCode(err) != ops.CodeUnavailable {
		t.Fatalf("unreachable: %v", err)
	}
	// Without a resolver nothing counts as an agent.
	bare := newEnv(t, nil)
	if _, err := bare.Auth.Authenticate(request("POST", "/mcp", stranger)); errCode(err) != ops.CodeUnauthenticated {
		t.Fatalf("no resolver: %v", err)
	}
}

type tokenTransport struct{ token string }

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	return http.DefaultTransport.RoundTrip(r)
}

// An agent gets forbidden on approval_decide and on every other operation that
// is not open to agents, on both transports, with an admin group in its token.
func TestAnAgentIsForbiddenOnEveryClosedOperationOnBothTransports(t *testing.T) {
	e, _, tok := agentEnv(t)
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server.New(server.Options{Registry: reg, Auth: e.Auth}).Handler())
	defer srv.Close()

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: tokenTransport{tok}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()

	closed, open := 0, 0
	sawDecide := false
	for _, op := range reg.Operations() {
		path := op.Path
		for _, p := range op.PathParams() {
			path = strings.ReplaceAll(path, "{"+p+"}", "1")
		}
		req, _ := http.NewRequest(op.Method, srv.URL+"/api/v1"+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if op.Method == "GET" || op.Method == "DELETE" {
			req, _ = http.NewRequest(op.Method, srv.URL+"/api/v1"+path, nil)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		status := resp.StatusCode
		_ = resp.Body.Close()

		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: op.Name, Arguments: map[string]any{}})
		if err != nil {
			t.Fatalf("%s: %v", op.Name, err)
		}
		code := toolErrorCode(res)
		if op.AllowAgent {
			open++
			if status == 403 || code == "forbidden" {
				t.Errorf("%s is open to agents but answered %d / %q", op.Name, status, code)
			}
			continue
		}
		closed++
		sawDecide = sawDecide || op.Name == "approval_decide"
		if status != 403 || code != "forbidden" {
			t.Errorf("%s: HTTP %d, MCP %q: an agent must be forbidden", op.Name, status, code)
		}
	}
	if !sawDecide || closed < 40 || open == 0 {
		t.Fatalf("the walk saw decide=%v closed=%d open=%d", sawDecide, closed, open)
	}
}

func toolErrorCode(res *mcp.CallToolResult) string {
	if !res.IsError || len(res.Content) == 0 {
		return ""
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		return ""
	}
	var body ops.ErrorBody
	if json.Unmarshal([]byte(tc.Text), &body) != nil || body.Error == nil {
		return ""
	}
	return string(body.Error.Code)
}
