package signin_test

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// web is the whole sign-in over TLS: the service, a browser with a cookie jar and the fake provider.
type web struct {
	P        *signintest.Provider
	Auth     *signin.Auth
	Sessions *signintest.Sessions
	Srv      *httptest.Server
	Clock    *clock
	Browser  *http.Client
	Logs     *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newWeb(t *testing.T) *web {
	t.Helper()
	p := signintest.NewProvider(t)
	p.AddUser("u-viewer", "Vera", "viewers")
	p.AddUser("u-ops", "Olga", "ops")
	p.AddUser("u-admin", "Adam", "admins", "ops")
	p.AddUser("u-none", "Nobody", "strangers")
	clk := &clock{t: time.Now()}
	p.Now = clk.Now
	var handler http.Handler
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	srv.StartTLS()
	t.Cleanup(srv.Close)

	set := settings(p)
	set.PublicURL = srv.URL
	logs := &syncBuffer{}
	sessions := signintest.NewSessions(p, nil, clk.Now)
	a, err := signin.New(signin.Options{Settings: set, Sessions: sessions, Now: clk.Now, Logger: slogTo(logs)})
	if err != nil {
		t.Fatal(err)
	}
	sessions.Auth = a

	mux := httpapi.NewMux()
	a.Mount(mux)
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, _ := ops.ActorFrom(r.Context())
		roles := make([]string, 0, 3)
		for _, ro := range actor.Roles {
			roles = append(roles, string(ro))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"subject": actor.Subject, "kind": actor.Kind, "via": actor.Via, "roles": roles,
			"credential": !actor.Credential.IsZero()})
	})
	mux.Handle("", "/api/v1/whoami", httpapi.Authenticated(a, echo))
	handler = mux

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &web{P: p, Auth: a, Sessions: sessions, Srv: srv, Clock: clk, Browser: browser, Logs: logs}
}

func (w *web) do(t *testing.T, method, path string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, w.Srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := w.Browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp, read(t, resp)
}

// login plays the whole attempt for a person and returns the page it ends on.
func (w *web) login(t *testing.T, sub, next string) string {
	t.Helper()
	resp, _ := w.do(t, "GET", "/auth/login?next="+url.QueryEscape(next), nil)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	cb, err := w.P.Authorize(resp.Header.Get("Location"), sub)
	if err != nil {
		t.Fatal(err)
	}
	resp, body := w.do(t, "GET", strings.TrimPrefix(cb, w.Srv.URL), nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("callback = %d %s", resp.StatusCode, body)
	}
	return resp.Header.Get("Location")
}

func (w *web) whoami(t *testing.T, hdr map[string]string) (int, map[string]any) {
	t.Helper()
	resp, body := w.do(t, "GET", "/api/v1/whoami", hdr)
	var out map[string]any
	_ = json.Unmarshal([]byte(body), &out)
	return resp.StatusCode, out
}

func TestLoginWithCodePKCEStateAndNonce(t *testing.T) {
	w := newWeb(t)
	resp, _ := w.do(t, "GET", "/auth/login?next=/runs", nil)
	loc, _ := url.Parse(resp.Header.Get("Location"))
	q := loc.Query()
	if resp.StatusCode != 302 || !strings.HasPrefix(loc.String(), w.P.Issuer+"/authorize") {
		t.Fatalf("login = %d %s", resp.StatusCode, loc)
	}
	for k, want := range map[string]string{"response_type": "code", "client_id": signintest.ClientID, "code_challenge_method": "S256",
		"redirect_uri": w.Srv.URL + "/auth/callback", "scope": "openid offline_access"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if len(q.Get("state")) < 40 || len(q.Get("nonce")) < 40 || len(q.Get("code_challenge")) < 40 || q.Get("code_verifier") != "" {
		t.Fatalf("state, nonce or challenge too short or the verifier leaked: %v", q)
	}
	// The attempt cookie is named after its state, host-only, Secure, HttpOnly, SameSite=Lax.
	var attempt *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "__Host-login-"+q.Get("state") {
			attempt = c
		}
	}
	if attempt == nil || !attempt.Secure || !attempt.HttpOnly || attempt.SameSite != http.SameSiteLaxMode || attempt.Domain != "" || attempt.Path != "/" {
		t.Fatalf("attempt cookie = %+v", attempt)
	}

	cb, err := w.P.Authorize(loc.String(), "u-ops")
	if err != nil {
		t.Fatal(err)
	}
	resp, body := w.do(t, "GET", strings.TrimPrefix(cb, w.Srv.URL), nil)
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/runs" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("callback = %d %v %s", resp.StatusCode, resp.Header, body)
	}
	var session, cleared *http.Cookie
	for _, c := range resp.Cookies() {
		switch c.Name {
		case "__Host-session":
			session = c
		case "__Host-login-" + q.Get("state"):
			cleared = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Domain != "" || session.Path != "/" || len(session.Value) < 40 {
		t.Fatalf("session cookie = %+v", session)
	}
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("the attempt cookie must be deleted: %+v", cleared)
	}
	code, who := w.whoami(t, nil)
	if code != 200 || who["subject"] != "u-ops" || who["kind"] != "person" || who["via"] != "web" || who["credential"] != true {
		t.Fatalf("whoami = %d %v", code, who)
	}
	// The attempt is used up: the same callback again is refused.
	if resp, _ := w.do(t, "GET", strings.TrimPrefix(cb, w.Srv.URL), nil); resp.StatusCode != 400 {
		t.Fatalf("replayed callback = %d", resp.StatusCode)
	}
}

func TestACallbackWithAWrongOrMissingStateIsRefused(t *testing.T) {
	w := newWeb(t)
	resp, _ := w.do(t, "GET", "/auth/login", nil)
	cb, _ := w.P.Authorize(resp.Header.Get("Location"), "u-admin")
	u, _ := url.Parse(cb)
	good := u.Query().Get("state")
	for name, state := range map[string]string{"another state": strings.Repeat("A", len(good)), "no state": "", "odd characters": "../" + good} {
		t.Run(name, func(t *testing.T) {
			q := u.Query()
			q.Set("state", state)
			resp, body := w.do(t, "GET", "/auth/callback?"+q.Encode(), nil)
			if resp.StatusCode != 400 || !strings.Contains(body, `"invalid"`) {
				t.Fatalf("got %d %s", resp.StatusCode, body)
			}
			if code, _ := w.whoami(t, nil); code != 401 {
				t.Fatalf("a session was started: %d", code)
			}
		})
	}
	// A login attempt of another browser cannot be completed here: no cookie for the state.
	w.Browser.Jar, _ = cookiejar.New(nil)
	if resp, _ := w.do(t, "GET", "/auth/callback?"+u.Query().Encode(), nil); resp.StatusCode != 400 {
		t.Fatalf("code of an attempt without its cookie = %d", resp.StatusCode)
	}
}

func TestCallbackFailuresStartNoSession(t *testing.T) {
	w := newWeb(t)
	attempt := func() (string, url.Values) {
		resp, _ := w.do(t, "GET", "/auth/login", nil)
		cb, _ := w.P.Authorize(resp.Header.Get("Location"), "u-ops")
		u, _ := url.Parse(cb)
		return u.Path, u.Query()
	}
	path, q := attempt()
	q.Set("code", "forged")
	if resp, _ := w.do(t, "GET", path+"?"+q.Encode(), nil); resp.StatusCode != 401 {
		t.Fatalf("a forged code = %d", resp.StatusCode)
	}
	path, q = attempt()
	if resp, _ := w.do(t, "GET", path+"?error=access_denied&state="+url.QueryEscape(q.Get("state")), nil); resp.StatusCode != 401 {
		t.Fatalf("an error from the issuer = %d", resp.StatusCode)
	}
	resp, _ := w.do(t, "GET", "/auth/login", nil)
	cb, _ := w.P.Authorize(resp.Header.Get("Location"), "u-none")
	if resp, _ := w.do(t, "GET", strings.TrimPrefix(cb, w.Srv.URL), nil); resp.StatusCode != 403 {
		t.Fatalf("a person without a group = %d", resp.StatusCode)
	}
	if code, _ := w.whoami(t, nil); code != 401 || w.Sessions.Rows() != 0 {
		t.Fatalf("session after failures: %d, rows %d", code, w.Sessions.Rows())
	}
}

func TestOnlyALocalPageIsAValidNext(t *testing.T) {
	w := newWeb(t)
	for next, want := range map[string]string{"/runs?x=1": "/runs?x=1", "https://evil.example.org/": "/", "//evil.example.org": "/", `/\evil.example.org`: "/", "runs": "/", "": "/", "/a\nb": "/"} {
		if got := w.login(t, "u-ops", next); got != want {
			t.Errorf("next %q -> %q, want %q", next, got, want)
		}
	}
}

func TestAnApiCallWithoutALoginIsJSON401NeverARedirect(t *testing.T) {
	w := newWeb(t)
	resp, body := w.do(t, "GET", "/api/v1/whoami", nil)
	if resp.StatusCode != 401 || resp.Header.Get("Location") != "" || !strings.Contains(body, `"unauthenticated"`) || !strings.Contains(resp.Header.Get("Content-Type"), "json") {
		t.Fatalf("got %d %v %s", resp.StatusCode, resp.Header, body)
	}
}

func TestCrossSiteWritesWithTheSessionCookieAreRefused(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-admin", "/")
	write := func(hdr map[string]string) int {
		resp, _ := w.do(t, "POST", "/api/v1/whoami", hdr)
		return resp.StatusCode
	}
	// whoami is a GET-only helper route in the mux; the check runs in authentication, before routing matters.
	for name, hdr := range map[string]map[string]string{
		"foreign origin":   {"Origin": "https://evil.example.org"},
		"cross-site fetch": {"Sec-Fetch-Site": "cross-site"},
		"same-site fetch":  {"Sec-Fetch-Site": "same-site"},
		"null origin":      {"Origin": "null"},
	} {
		if got := write(hdr); got != 403 {
			t.Errorf("%s: %d, want 403", name, got)
		}
	}
	for name, hdr := range map[string]map[string]string{
		"own origin":    {"Origin": w.Srv.URL, "Sec-Fetch-Site": "same-origin"},
		"no browser":    {},
		"typed address": {"Sec-Fetch-Site": "none"},
	} {
		if got := write(hdr); got == 403 || got == 401 {
			t.Errorf("%s: %d, want it let through", name, got)
		}
	}
	// A read from another site is not a write: the browser keeps it from being read, and nothing changes.
	if code, _ := w.whoami(t, map[string]string{"Sec-Fetch-Site": "cross-site"}); code != 200 {
		t.Errorf("a cross-site read = %d", code)
	}
	// A bearer token is not a cookie: nothing for another site to ride on.
	tok := w.P.Sign(w.P.Claims("u-admin", "console", "claude"))
	if resp, _ := w.do(t, "POST", "/api/v1/whoami", map[string]string{"Origin": "https://evil.example.org", "Authorization": "Bearer " + tok}); resp.StatusCode == 403 {
		t.Errorf("a bearer write with a foreign origin = 403")
	}
}

func TestSessionRenewsOnUseAndAnswersTheAbsoluteExpiry(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-ops", "/")
	type answer struct {
		ExpiresAt string `json:"expires_at"`
		ExpiresIn int    `json:"expires_in"`
		Renewable bool   `json:"renewable"`
	}
	ask := func() (int, answer) {
		resp, body := w.do(t, "GET", "/auth/session", nil)
		var a answer
		_ = json.Unmarshal([]byte(body), &a)
		return resp.StatusCode, a
	}
	code, a := ask()
	if code != 200 || a.ExpiresIn < 295 || a.ExpiresIn > 300 || !a.Renewable {
		t.Fatalf("first = %d %+v", code, a)
	}
	first, err := time.Parse(time.RFC3339, a.ExpiresAt)
	if err != nil || !first.Equal(w.Clock.Now().Add(300*time.Second).Truncate(time.Second)) && first.Sub(w.Clock.Now().Add(300*time.Second)).Abs() > 2*time.Second {
		t.Fatalf("expires_at = %q (%v)", a.ExpiresAt, err)
	}
	if w.Sessions.RefreshHits != 0 {
		t.Fatal("a fresh identity must not be refreshed")
	}
	// Several token lifetimes, each time used just before the end: the login outlives them all.
	for i := range 5 {
		w.Clock.Advance(280 * time.Second) // 20 s left: less than min(30 s, a quarter)
		code, a = ask()
		if code != 200 || a.ExpiresIn < 295 {
			t.Fatalf("round %d: %d %+v", i, code, a)
		}
	}
	if w.Sessions.RefreshHits != 5 {
		t.Fatalf("refreshed %d times, want once per round", w.Sessions.RefreshHits)
	}
	// A request that is not due does not refresh either.
	w.Clock.Advance(10 * time.Second)
	if _, _ = ask(); w.Sessions.RefreshHits != 5 {
		t.Fatalf("refreshed early: %d", w.Sessions.RefreshHits)
	}
}

func TestARemovedGroupStopsWorkingAtTheNextRefresh(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-admin", "/")
	if _, who := w.whoami(t, nil); len(who["roles"].([]any)) != 2 {
		t.Fatalf("roles = %v", who["roles"])
	}
	w.P.SetGroups("u-admin", "ops") // the admin group is taken away
	if _, who := w.whoami(t, nil); len(who["roles"].([]any)) != 2 {
		t.Fatalf("not refreshed yet, the old identity still counts: %v", who["roles"])
	}
	w.Clock.Advance(280 * time.Second)
	code, who := w.whoami(t, nil)
	if code != 200 || len(who["roles"].([]any)) != 1 || who["roles"].([]any)[0] != "operator" {
		t.Fatalf("after the refresh: %d %v", code, who)
	}
	// All groups gone: the identity cannot be mapped any more, so the session ends.
	w.P.SetGroups("u-admin")
	w.Clock.Advance(280 * time.Second)
	resp, body := w.do(t, "GET", "/api/v1/whoami", nil)
	if resp.StatusCode != 401 || !strings.Contains(body, `"unauthenticated"`) {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
	if _, err := w.Auth.Peek(t.Context(), mustRequest(w, "/api/v1/events")); err == nil {
		t.Fatal("the session must be over for streams too")
	}
}

func mustRequest(w *web, path string) *http.Request {
	req := httptest.NewRequest("GET", w.Srv.URL+path, nil)
	for _, c := range w.Browser.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	return req
}

func TestARefreshWithoutAnIDTokenEndsTheSession(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-ops", "/")
	w.P.OmitIDToken = true
	w.Clock.Advance(280 * time.Second)
	if resp, _ := w.do(t, "GET", "/api/v1/whoami", nil); resp.StatusCode != 401 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestTheIssuerEndingTheSessionEndsTheLogin(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-ops", "/")
	w.P.EndSessions("u-ops")
	w.Clock.Advance(280 * time.Second)
	if resp, _ := w.do(t, "GET", "/api/v1/whoami", nil); resp.StatusCode != 401 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestAnIssuerThatIsDownNeverEndsTheLogin(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-ops", "/")
	w.P.SetDown(true)
	w.Clock.Advance(280 * time.Second) // due, but the identity is still valid for 20 s
	if code, _ := w.whoami(t, nil); code != 200 {
		t.Fatalf("within the identity's life: %d", code)
	}
	w.Clock.Advance(60 * time.Second) // beyond expiry plus skew
	resp, body := w.do(t, "GET", "/api/v1/whoami", nil)
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") != "5" || !strings.Contains(body, `"unavailable"`) {
		t.Fatalf("got %d %v %s", resp.StatusCode, resp.Header, body)
	}
	resp, _ = w.do(t, "GET", "/auth/session", nil)
	if resp.StatusCode != 503 {
		t.Fatalf("/auth/session = %d", resp.StatusCode)
	}
	w.P.SetDown(false)
	if code, _ := w.whoami(t, nil); code != 200 {
		t.Fatalf("after recovery: %d", code)
	}
}

func TestOpenStreamsReadTheLoginWithoutRenewingIt(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-ops", "/")
	before := w.P.TokenCalls()
	w.Clock.Advance(290 * time.Second) // due: a request would renew
	id, err := w.Auth.Peek(t.Context(), mustRequest(w, "/api/v1/events"))
	if err != nil || id.Actor.Subject != "u-ops" || id.Actor.Kind != ops.ActorPerson || id.ExpiresAt.IsZero() {
		t.Fatalf("peek = %+v %v", id, err)
	}
	if w.P.TokenCalls() != before {
		t.Fatal("an open stream renewed the login")
	}
	// The same through a bearer token: its end is the token's own.
	tok := w.P.Sign(w.P.Claims("u-ops", "console", "claude"))
	r := httptest.NewRequest("GET", "/api/v1/events", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	if id, err := w.Auth.Peek(t.Context(), r); err != nil || id.ExpiresAt.IsZero() {
		t.Fatalf("bearer peek = %+v %v", id, err)
	}
	// An expired token and a login that is over are the same to a stream: ended.
	w.Clock.Advance(time.Hour)
	if _, err := w.Auth.Peek(t.Context(), r); err != httpapi.ErrEnded {
		t.Fatalf("expired token: %v", err)
	}
}

func TestLogoutEndsTheSessionAndAsksTheIssuerToo(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-ops", "/")
	if resp, _ := w.do(t, "POST", "/auth/logout", map[string]string{"Origin": "https://evil.example.org"}); resp.StatusCode != 403 {
		t.Fatalf("a cross-site logout = %d", resp.StatusCode)
	}
	if code, _ := w.whoami(t, nil); code != 200 {
		t.Fatal("a refused logout must leave the session alone")
	}
	if resp, _ := w.do(t, "GET", "/auth/logout", nil); resp.StatusCode != 405 {
		t.Fatalf("logout by GET = %d", resp.StatusCode)
	}
	resp, body := w.do(t, "POST", "/auth/logout", map[string]string{"Origin": w.Srv.URL})
	var out struct {
		LogoutURL string `json:"logout_url"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if resp.StatusCode != 200 || !strings.HasPrefix(out.LogoutURL, w.P.Issuer+"/logout?") || !strings.Contains(out.LogoutURL, "id_token_hint=") {
		t.Fatalf("logout = %d %s", resp.StatusCode, body)
	}
	if w.Sessions.Rows() != 0 {
		t.Fatal("the session row must be gone")
	}
	if code, _ := w.whoami(t, nil); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
	// Logging out again, with no session, still gets the issuer's logout address.
	resp, body = w.do(t, "POST", "/auth/logout", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "logout_url") {
		t.Fatalf("second logout = %d %s", resp.StatusCode, body)
	}
}

func TestTheSessionCookieIsNotAnMCPCredential(t *testing.T) {
	w := newWeb(t)
	w.login(t, "u-admin", "/")
	req := httptest.NewRequest("POST", w.Srv.URL+"/mcp", nil)
	for _, c := range w.Browser.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	if _, err := w.Auth.Authenticate(req); errCode(err) != ops.CodeUnauthenticated {
		t.Fatalf("MCP takes bearer tokens only: %v", err)
	}
}
