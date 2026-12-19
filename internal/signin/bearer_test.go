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
)

func TestABearerLoginOverMCPIsAHelperOfThePerson(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.bearer("u-ops")
	mcp, err := e.Auth.Authenticate(request("POST", "/mcp", tok))
	if err != nil {
		t.Fatal(err)
	}
	if mcp.Kind != ops.ActorHelper || mcp.Subject != "u-ops" || mcp.Via != ops.ViaMCP || mcp.Client != "claude" || mcp.Name != "Olga" {
		t.Fatalf("mcp actor = %+v", mcp)
	}
	api, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", tok))
	if err != nil {
		t.Fatal(err)
	}
	if api.Kind != ops.ActorPerson || api.Via != ops.ViaAPI || api.Subject != "u-ops" {
		t.Fatalf("api actor = %+v", api)
	}
	if mcp.Credential.Reveal() != tok {
		t.Fatal("the actor keeps the token it used")
	}
}

func TestRolesComeFromGroups(t *testing.T) {
	e := newEnv(t, nil)
	for sub, want := range map[string]ops.Role{"u-viewer": ops.RoleViewer, "u-ops": ops.RoleOperator, "u-admin": ops.RoleAdmin} {
		a, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", e.bearer(sub)))
		if err != nil {
			t.Fatalf("%s: %v", sub, err)
		}
		for _, r := range []ops.Role{ops.RoleViewer, ops.RoleOperator, ops.RoleAdmin} {
			allowed := a.Allows(ops.Op{Role: r})
			rank := map[ops.Role]int{ops.RoleViewer: 1, ops.RoleOperator: 2, ops.RoleAdmin: 3}
			if allowed != (rank[r] <= rank[want]) {
				t.Errorf("%s with %s: role %s allowed = %v", sub, want, r, allowed)
			}
		}
	}
	// A person in none of the groups is refused, not given a role.
	if _, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", e.bearer("u-none"))); errCode(err) != ops.CodeForbidden {
		t.Fatalf("no group: %v", err)
	}
}

func TestBadTokensAreRefused(t *testing.T) {
	e := newEnv(t, nil)
	claims := func(f func(map[string]any)) map[string]any {
		c := e.P.Claims("u-ops", "console", "claude")
		f(c)
		return c
	}
	cases := map[string]string{
		"expired":           e.P.Sign(claims(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })),
		"no expiry":         e.P.Sign(claims(func(c map[string]any) { delete(c, "exp") })),
		"not yet valid":     e.P.Sign(claims(func(c map[string]any) { c["nbf"] = time.Now().Add(time.Hour).Unix() })),
		"foreign issuer":    e.P.Sign(claims(func(c map[string]any) { c["iss"] = "https://idp.example.org" })),
		"foreign audience":  e.P.Sign(claims(func(c map[string]any) { c["aud"], c["azp"] = "other", "other" })),
		"an id token":       e.P.Sign(claims(func(c map[string]any) { c["typ"] = "ID" })),
		"a refresh token":   e.P.Sign(claims(func(c map[string]any) { c["typ"] = "Refresh" })),
		"a logout token":    e.P.Sign(claims(func(c map[string]any) { c["typ"] = "Logout" })),
		"an offline token":  e.P.Sign(claims(func(c map[string]any) { c["typ"] = "Offline" })),
		"an empty typ":      e.P.Sign(claims(func(c map[string]any) { c["typ"] = "" })),
		"no typ":            e.P.Sign(claims(func(c map[string]any) { delete(c, "typ") })),
		"no subject":        e.P.Sign(claims(func(c map[string]any) { delete(c, "sub") })),
		"wrong signature":   e.P.SignForeign(e.P.Claims("u-admin", "console", "claude")),
		"alg none":          e.P.SignNone(e.P.Claims("u-admin", "console", "claude")),
		"hs256 confusion":   e.P.SignHS256(e.P.Claims("u-admin", "console", "claude")),
		"not a token":       "abc.def.ghi",
		"empty signature":   strings.TrimRight(e.bearer("u-ops"), "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"),
		"truncated payload": strings.SplitN(e.bearer("u-ops"), ".", 2)[0],
	}
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", tok))
			if errCode(err) != ops.CodeUnauthenticated {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAudienceOrAuthorizedPartyFromTheList(t *testing.T) {
	e := newEnv(t, nil)
	byAud := e.P.Sign(e.P.Claims("u-ops", "console", "someone-else"))
	byAzp := e.P.Sign(e.P.Claims("u-ops", "unlisted-api", "claude"))
	for name, tok := range map[string]string{"audience": byAud, "azp": byAzp} {
		if _, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", tok)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnEllipticCurveSignatureFromTheKeySetIsAccepted(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", e.P.SignES256(e.P.Claims("u-ops", "console", "claude")))); err != nil {
		t.Fatal(err)
	}
}

func TestServiceAccountsAreRefusedUnlessListed(t *testing.T) {
	e := newEnv(t, func(s *signin.Settings, _ *signin.Options) { s.ServiceAccounts = []string{"rag-push"} })
	e.P.AddUser("sa-1", "service-account-mcp-login", "ops")
	sa := func(client string) string {
		c := e.P.Claims("sa-1", "console", client)
		c["clientId"] = client
		return e.P.Sign(c)
	}
	if _, err := e.Auth.Authenticate(request("POST", "/mcp", sa("claude"))); errCode(err) != ops.CodeForbidden {
		t.Fatalf("unlisted service account: %v", err)
	}
	a, err := e.Auth.Authenticate(request("POST", "/mcp", sa("rag-push")))
	if err != nil || a.Kind != ops.ActorHelper || a.Client != "rag-push" {
		t.Fatalf("listed service account: %+v %v", a, err)
	}
}

func TestAnAgentProxyWithoutItsOwnIdentityIsRefused(t *testing.T) {
	e := newEnv(t, nil)
	r := request("POST", "/mcp", e.bearer("u-admin"))
	r.Header.Set("X-Agent-Key", "k")
	if _, err := e.Auth.Authenticate(r); errCode(err) != ops.CodeUnauthenticated {
		t.Fatalf("a fixed agent key: %v", err)
	}
}

func TestChallengeCarriesTheProtectedResourceMetadata(t *testing.T) {
	e := newEnv(t, nil)
	srv := httptest.NewServer(httpapi.Authenticated(e.Auth, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	defer srv.Close()
	get := func(token string) (int, http.Header) {
		req, _ := http.NewRequest("POST", srv.URL+"/mcp", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode, resp.Header
	}
	wantMeta := `resource_metadata="` + publicURL + `/.well-known/oauth-protected-resource/mcp"`
	status, h := get("")
	if status != 401 || !has(h.Get("WWW-Authenticate"), "Bearer", wantMeta, `scope="openid"`) || strings.Contains(h.Get("WWW-Authenticate"), "error=") {
		t.Fatalf("no token: %d %v", status, h)
	}
	status, h = get(e.P.SignForeign(e.P.Claims("u-ops", "console", "claude")))
	if status != 401 || !has(h.Get("WWW-Authenticate"), wantMeta, `error="invalid_token"`) {
		t.Fatalf("bad token: %d %v", status, h)
	}
	if status, _ = get(e.bearer("u-none")); status != 403 {
		t.Fatalf("a valid token without a group is 403, got %d", status)
	}
}

func TestProtectedResourceMetadata(t *testing.T) {
	e := newEnv(t, nil)
	mux := httpapi.NewMux()
	e.Auth.Mount(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/.well-known/oauth-protected-resource/mcp", nil))
	body := rec.Body.String()
	if rec.Code != 200 || !has(body, `"resource":"`+publicURL+`/mcp"`, `"authorization_servers":["`+e.P.Issuer+`"]`, `"scopes_supported":["openid"]`, `"header"`) {
		t.Fatalf("%d %s", rec.Code, body)
	}
}

func TestAnIssuerThatIsDownIsUnavailableNotUnauthenticated(t *testing.T) {
	e := newEnv(t, nil)
	e.P.SetDown(true)
	if _, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", e.bearer("u-ops"))); errCode(err) != ops.CodeUnavailable {
		t.Fatalf("got %v", err)
	}
	e.P.SetDown(false)
	if _, err := e.Auth.Authenticate(request("GET", "/api/v1/runs", e.bearer("u-ops"))); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
}

func TestSettingsAreChecked(t *testing.T) {
	e := newEnv(t, nil)
	good := settings(e.P)
	for name, mod := range map[string]func(*signin.Settings){
		"no issuer":        func(s *signin.Settings) { s.Issuer = "" },
		"plain http":       func(s *signin.Settings) { s.Issuer = "http://idp.example.org" },
		"no public url":    func(s *signin.Settings) { s.PublicURL = "" },
		"no client":        func(s *signin.Settings) { s.ClientID = "" },
		"nothing accepted": func(s *signin.Settings) { s.Audiences, s.Clients = nil, nil },
		"no group at all":  func(s *signin.Settings) { s.ViewerGroups, s.OperatorGroups, s.AdminGroups = nil, nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := good
			mod(&s)
			if _, err := signin.New(t.Context(), signin.Options{Settings: s}); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestTheAgentAudienceDefaultsToAnyAgents(t *testing.T) {
	if (signin.Settings{}).Audience() != "any-agents" || (signin.Settings{AgentAudience: "x"}).Audience() != "x" {
		t.Fatal("wrong audience")
	}
}
