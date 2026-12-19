package signin_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/auth/authtest"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

const webClient = "console-web"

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

// web is the whole web login: two replicas of the service on one Postgres, a browser with a cookie jar and an
// issuer with tokens of a minute and refresh token rotation on. A request picks its replica with X-Replica.
type web struct {
	Iss     *authtest.Issuer
	Auths   []*signin.Auth
	pool    *pgxpool.Pool
	public  string
	Srv     *httptest.Server
	Clock   *clock
	Browser *http.Client
	Logs    *syncBuffer
	query   func(sql string) []string
	Matrix  *connector
}

func newWeb(t *testing.T) *web {
	t.Helper()
	iss := authtest.New(t)
	clk := &clock{t: time.Now()}
	iss.SetClock(clk.Now)
	iss.SetLifetimes(time.Minute, 10*time.Minute)
	iss.SetRotation(true)
	setGroups(iss, "ops")
	pool := storetest.New(t)
	logs := &syncBuffer{}
	srv := httptest.NewUnstartedServer(nil)
	t.Cleanup(srv.Close)
	w := &web{Iss: iss, Srv: srv, Clock: clk, Logs: logs, Matrix: newConnector(t)}
	public := "http://" + srv.Listener.Addr().String()
	w.pool, w.public = pool, public
	var handlers []http.Handler
	for range 2 {
		_, h := w.replica(t)
		handlers = append(handlers, h)
	}
	for _, h := range handlers {
		waitReady(t, h)
	}
	srv.Config.Handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		handlers[map[string]int{"1": 1}[r.Header.Get("X-Replica")]].ServeHTTP(rw, r)
	})
	srv.Start()
	jar, _ := cookiejar.New(nil)
	w.Browser = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	w.query = func(sql string) []string {
		rows, err := pool.Query(t.Context(), sql)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	return w
}

// waitReady waits for the replica to have read the issuer: until then the web login answers 503.
func waitReady(t *testing.T, h http.Handler) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/auth/login", nil))
		if rec.Code != 503 {
			return
		}
	}
	t.Fatal("the replica never read the issuer")
}

// replica starts one more copy of the service on the shared database.
func (w *web) replica(t *testing.T) (*signin.Auth, http.Handler) {
	t.Helper()
	a, err := signin.New(t.Context(), signin.Options{
		Settings: signin.Settings{Issuer: w.Iss.URL, ClientID: webClient, PublicURL: w.public, Audiences: []string{"console"}, Clients: []string{"claude"},
			ViewerGroups: []string{"viewers"}, OperatorGroups: []string{"ops"}, AdminGroups: []string{"admins"}},
		Store: store.NewLogins(w.pool), SessionKey: strings.Repeat("k", 32), Now: w.Clock.Now, Logger: slogTo(w.Logs),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := httpapi.NewMux()
	a.Mount(mux)
	mux.Handle("", "/api/v1/whoami", httpapi.Authenticated(a, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		actor, _ := ops.ActorFrom(r.Context())
		roles := make([]string, 0, 3)
		for _, ro := range actor.Roles {
			roles = append(roles, string(ro))
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{"subject": actor.Subject, "kind": actor.Kind, "via": actor.Via, "roles": roles})
	})))
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, matrixOnly{Unimplemented: contract.Unimplemented{}, client: w.Matrix.client(t)}); err != nil {
		t.Fatal(err)
	}
	httpapi.MountOps(mux, reg, httpapi.Options{Auth: a})
	w.Auths = append(w.Auths, a)
	return a, a.Middleware(mux)
}

func setGroups(iss *authtest.Issuer, groups ...string) {
	iss.SetLogin(map[string]any{"sub": "u-9f3a1c7e-person", "name": "Olga", "groups": groups})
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
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// start opens a login attempt and plays the issuer: it returns the issuer's request and the callback URL it sends back.
func (w *web) start(t *testing.T, next string) (authURL *url.URL, callback string) {
	t.Helper()
	resp, _ := w.do(t, "GET", "/auth/login?next="+url.QueryEscape(next), nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	authURL, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	approved, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(authURL.String())
	if err != nil {
		t.Fatal(err)
	}
	_ = approved.Body.Close()
	return authURL, strings.TrimPrefix(approved.Header.Get("Location"), w.Srv.URL)
}

// login plays a whole attempt and returns the page it ends on.
func (w *web) login(t *testing.T, next string) string {
	t.Helper()
	_, cb := w.start(t, next)
	resp, body := w.do(t, "GET", cb, nil)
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

func (w *web) cookies() []*http.Cookie {
	u, _ := url.Parse(w.Srv.URL)
	return w.Browser.Jar.Cookies(u)
}

func (w *web) peek(t *testing.T, path string) (httpapi.Identity, error) {
	t.Helper()
	req := httptest.NewRequest("GET", w.Srv.URL+path, nil)
	for _, c := range w.cookies() {
		req.AddCookie(c)
	}
	return w.Auths[0].Peek(t.Context(), req)
}

func TestFullLoginWithCodePKCEStateAndNonce(t *testing.T) {
	w := newWeb(t)
	authURL, cb := w.start(t, "/runs")
	q := authURL.Query()
	for k, want := range map[string]string{"response_type": "code", "client_id": webClient, "code_challenge_method": "S256",
		"redirect_uri": w.Srv.URL + "/auth/callback", "scope": "openid profile any-agents-upstreams"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if len(q.Get("state")) < 20 || len(q.Get("nonce")) < 20 || len(q.Get("code_challenge")) < 40 || q.Get("code_verifier") != "" {
		t.Fatalf("state, nonce or challenge too short or the verifier leaked: %v", q)
	}
	if code, _ := w.whoami(t, nil); code != 401 {
		t.Fatalf("a login that is not finished counts: %d", code)
	}
	resp, body := w.do(t, "GET", cb, nil)
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/runs" {
		t.Fatalf("callback = %d %v %s", resp.StatusCode, resp.Header, body)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if strings.HasSuffix(c.Name, "_session") {
			session = c
		}
	}
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Path != "/" || len(session.Value) < 40 {
		t.Fatalf("session cookie = %+v", session)
	}
	code, who := w.whoami(t, nil)
	if code != 200 || who["subject"] != "u-9f3a1c7e-person" || who["kind"] != "person" || who["via"] != "web" || who["roles"].([]any)[0] != "operator" {
		t.Fatalf("whoami = %d %v", code, who)
	}
	// The attempt is used up, and a code without its attempt cookie is no login.
	if resp, _ := w.do(t, "GET", cb, nil); resp.StatusCode != 401 {
		t.Fatalf("replayed callback = %d", resp.StatusCode)
	}
	other, _ := cookiejar.New(nil)
	w.Browser.Jar = other
	_, cb = w.start(t, "/")
	w.Browser.Jar, _ = cookiejar.New(nil)
	if resp, _ := w.do(t, "GET", cb, nil); resp.StatusCode != 401 {
		t.Fatalf("the code of another browser's attempt = %d", resp.StatusCode)
	}
}

func TestOnlyALocalPageIsAValidNext(t *testing.T) {
	w := newWeb(t)
	for next, want := range map[string]string{"/runs?x=1": "/runs?x=1", "/approvals/42?tab=diff&line=3": "/approvals/42?tab=diff&line=3", "https://evil.example.org/": "/", "//evil.example.org": "/", `/\evil.example.org`: "/", "runs": "/", "": "/", "/a\nb": "/"} {
		if got := w.login(t, next); got != want {
			t.Errorf("next %q -> %q, want %q", next, got, want)
		}
	}
}

func TestAPersonWithoutARoleGroupGetsNoSession(t *testing.T) {
	w := newWeb(t)
	setGroups(w.Iss, "strangers")
	_, cb := w.start(t, "/")
	if resp, _ := w.do(t, "GET", cb, nil); resp.StatusCode != 401 {
		t.Fatalf("callback = %d", resp.StatusCode)
	}
	if code, _ := w.whoami(t, nil); code != 401 {
		t.Fatalf("whoami = %d", code)
	}
	if rows := w.query(`SELECT id FROM logins`); len(rows) != 0 {
		t.Fatalf("rows = %v", rows)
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
	setGroups(w.Iss, "admins")
	w.login(t, "/")
	write := func(hdr map[string]string) int {
		resp, _ := w.do(t, "POST", "/api/v1/whoami", hdr)
		return resp.StatusCode
	}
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
	if code, _ := w.whoami(t, map[string]string{"Sec-Fetch-Site": "cross-site"}); code != 200 {
		t.Errorf("a cross-site read = %d", code)
	}
	tok := w.Iss.Token(t, map[string]any{"aud": "console", "azp": "claude", "typ": "Bearer", "groups": []string{"ops"}})
	if resp, _ := w.do(t, "POST", "/api/v1/whoami", map[string]string{"Origin": "https://evil.example.org", "Authorization": "Bearer " + tok}); resp.StatusCode == 403 {
		t.Errorf("a bearer write with a foreign origin = 403")
	}
}

func TestTheSessionCookieIsNotAnMCPCredential(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	req := httptest.NewRequest("POST", w.Srv.URL+"/mcp", nil)
	for _, c := range w.cookies() {
		req.AddCookie(c)
	}
	if _, err := w.Auths[0].Authenticate(req); errCode(err) != ops.CodeUnauthenticated {
		t.Fatalf("MCP takes bearer tokens only: %v", err)
	}
}

func TestARefreshRereadsTheGroupsAndARemovedOneStopsWorking(t *testing.T) {
	w := newWeb(t)
	setGroups(w.Iss, "admins", "ops")
	w.login(t, "/")
	if _, who := w.whoami(t, nil); len(who["roles"].([]any)) != 2 {
		t.Fatalf("roles = %v", who["roles"])
	}
	setGroups(w.Iss, "ops") // the admin group is taken away
	if _, who := w.whoami(t, nil); len(who["roles"].([]any)) != 2 || w.Iss.Refreshes() != 0 {
		t.Fatalf("nothing is due yet, the identity of the login still counts: %v", who["roles"])
	}
	w.Clock.Advance(50 * time.Second)
	code, who := w.whoami(t, nil)
	if code != 200 || len(who["roles"].([]any)) != 1 || who["roles"].([]any)[0] != "operator" || w.Iss.Refreshes() != 1 {
		t.Fatalf("after the refresh: %d %v", code, who)
	}
	resp, body := w.do(t, "GET", "/auth/session", nil)
	var s struct {
		ExpiresIn int `json:"expires_in"`
	}
	_ = json.Unmarshal([]byte(body), &s)
	if resp.StatusCode != 200 || s.ExpiresIn < 55 || s.ExpiresIn > 60 {
		t.Fatalf("/auth/session = %d %s", resp.StatusCode, body)
	}
	// Every role group gone: the identity cannot be mapped any more, so the login ends, for streams too.
	setGroups(w.Iss, "strangers")
	w.Clock.Advance(50 * time.Second)
	if resp, body := w.do(t, "GET", "/api/v1/whoami", nil); resp.StatusCode != 401 || !strings.Contains(body, `"unauthenticated"`) {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
	if _, err := w.peek(t, "/api/v1/events"); err != httpapi.ErrEnded {
		t.Fatalf("the stream's login must be over: %v", err)
	}
}

func TestTwoReplicasRefreshOneLoginOnce(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	w.Iss.SetTokenDelay(300 * time.Millisecond)
	w.Clock.Advance(50 * time.Second)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Go(func() {
			codes[i], _ = w.whoami(t, map[string]string{"X-Replica": string(rune('0' + i%2))})
		})
	}
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("request %d = %d", i, c)
		}
	}
	// With rotation on, a refresh token used twice would have destroyed the login at the issuer.
	if w.Iss.Refreshes() != 1 {
		t.Fatalf("refreshes = %d, want 1", w.Iss.Refreshes())
	}
	w.Clock.Advance(50 * time.Second)
	if code, _ := w.whoami(t, map[string]string{"X-Replica": "1"}); code != 200 || w.Iss.Refreshes() != 2 {
		t.Fatalf("the next refresh, on the other replica: %d, refreshes %d", code, w.Iss.Refreshes())
	}
}

func TestLogoutRevokesEndsTheLoginAndSendsTheBrowserToTheIssuer(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	if resp, _ := w.do(t, "POST", "/auth/logout", map[string]string{"Origin": "https://evil.example.org"}); resp.StatusCode != 403 {
		t.Fatalf("a cross-site logout = %d", resp.StatusCode)
	}
	if code, _ := w.whoami(t, nil); code != 200 {
		t.Fatal("a refused logout must leave the login alone")
	}
	if resp, _ := w.do(t, "GET", "/auth/logout", nil); resp.StatusCode != 405 {
		t.Fatalf("logout by GET = %d", resp.StatusCode)
	}
	resp, body := w.do(t, "POST", "/auth/logout", map[string]string{"Origin": w.Srv.URL, "X-Replica": "1"})
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") || resp.Header.Get("Location") != "" {
		t.Fatalf("logout = %d %v", resp.StatusCode, resp.Header)
	}
	if !strings.Contains(body, `http-equiv="refresh"`) || !strings.Contains(body, w.Iss.URL+"/logout?") || !strings.Contains(body, "id_token_hint=") {
		t.Fatalf("the page does not send the browser on to the issuer: %s", body)
	}
	if w.Iss.Revokes() != 1 || len(w.query(`SELECT id FROM logins`)) != 0 {
		t.Fatalf("revokes %d, rows %d", w.Iss.Revokes(), len(w.query(`SELECT id FROM logins`)))
	}
	if code, _ := w.whoami(t, nil); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
	// The same cookie on the other replica is no login either.
	if code, _ := w.whoami(t, map[string]string{"X-Replica": "1"}); code != 401 {
		t.Fatalf("after logout, other replica: %d", code)
	}
}

func TestAnOpenStreamNeverRenewsAndEndsWhenItsLoginIsNotRenewed(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	w.Clock.Advance(50 * time.Second) // due: a request would renew
	id, err := w.peek(t, "/api/v1/events")
	if err != nil || id.Actor.Subject != "u-9f3a1c7e-person" || id.Actor.Kind != ops.ActorPerson || id.ExpiresAt.IsZero() || w.Iss.Refreshes() != 0 {
		t.Fatalf("peek = %+v %v, refreshes %d", id, err, w.Iss.Refreshes())
	}
	// Nobody used the login: past its expiry and the skew the stream is over, though the issuer would still renew it.
	w.Clock.Advance(time.Minute)
	if _, err := w.peek(t, "/api/v1/events"); err != httpapi.ErrEnded || w.Iss.Refreshes() != 0 {
		t.Fatalf("peek of a login nobody renewed: %v, refreshes %d", err, w.Iss.Refreshes())
	}
	// A request that is use renews it, and the stream reads the new expiry.
	if code, _ := w.whoami(t, nil); code != 200 || w.Iss.Refreshes() != 1 {
		t.Fatalf("whoami = %d, refreshes %d", code, w.Iss.Refreshes())
	}
	if id, err := w.peek(t, "/api/v1/events"); err != nil || !id.ExpiresAt.After(w.Clock.Now()) {
		t.Fatalf("peek after the renewal = %+v %v", id, err)
	}
}

func TestAnIssuerThatIsDownNeverEndsTheLoginButAnswers503AfterItsExpiry(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	w.Iss.SetDown(true)
	w.Clock.Advance(50 * time.Second)
	if code, _ := w.whoami(t, nil); code != 200 {
		t.Fatalf("within the identity's life: %d", code)
	}
	w.Clock.Advance(time.Minute)
	resp, body := w.do(t, "GET", "/api/v1/whoami", nil)
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") != "5" || !strings.Contains(body, `"unavailable"`) {
		t.Fatalf("got %d %v %s", resp.StatusCode, resp.Header, body)
	}
	w.Iss.SetDown(false)
	w.Clock.Advance(10 * time.Second)
	if code, _ := w.whoami(t, nil); code != 200 {
		t.Fatalf("after recovery: %d", code)
	}
}

func TestNoTokenReachesTheLogsTheAnswersOrTheDatabaseInPlain(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	var seen strings.Builder
	for range 3 {
		w.Clock.Advance(50 * time.Second)
		_, body := w.do(t, "GET", "/api/v1/whoami", nil)
		seen.WriteString(body)
		_, body = w.do(t, "POST", "/api/v1/whoami", map[string]string{"Origin": "https://evil.example.org"})
		seen.WriteString(body)
	}
	w.Iss.SetDown(true)
	w.Clock.Advance(time.Hour)
	_, body := w.do(t, "GET", "/api/v1/whoami", nil)
	seen.WriteString(body)
	_, body = w.do(t, "GET", "/auth/session", nil)
	seen.WriteString(body)
	w.Iss.SetDown(false)
	w.Clock.Advance(10 * time.Second)
	_, body = w.do(t, "GET", "/auth/session", nil)
	seen.WriteString(body)

	var handle string
	for _, c := range w.cookies() {
		if strings.HasSuffix(c.Name, "_session") {
			handle = c.Value
		}
	}
	rows := w.query(`SELECT id || '|' || version || '|' || data || '|' || coalesce(refresh_at::text, '') FROM logins`)
	if len(rows) != 1 || handle == "" {
		t.Fatalf("rows %v, handle %q", rows, handle)
	}
	_, body = w.do(t, "POST", "/auth/logout", map[string]string{"Origin": w.Srv.URL})
	idToken := regexp.MustCompile(`id_token_hint=([^&"]+)`).FindStringSubmatch(body)[1]
	for place, text := range map[string]string{"the answers": seen.String(), "the logs": w.Logs.String(), "the database": rows[0]} {
		secrets := map[string]string{"id token": idToken, "its payload": strings.Split(idToken, ".")[1], "its signature": strings.Split(idToken, ".")[2], "session handle": handle}
		if place == "the database" {
			secrets["name"], secrets["subject"] = "Olga", "u-9f3a1c7e-person"
		}
		for name, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("the %s is in %s:\n%s", name, place, text)
			}
		}
	}
}

func TestAnIssuerThatIsAwayAtStartKeepsTheCookieAnd503sUntilItIsBack(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	w.Iss.SetDown(true)
	_, h := w.replica(t) // a restart during the outage: New must not fail
	ask := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", w.Srv.URL+"/api/v1/whoami", nil)
		for _, c := range w.cookies() {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := ask()
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("with the issuer away: %d %v", rec.Code, rec.Header())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", w.Srv.URL+"/auth/login", nil))
	if rec.Code != 503 {
		t.Fatalf("login with the issuer away = %d", rec.Code)
	}
	if rec = httptest.NewRecorder(); true {
		h.ServeHTTP(rec, httptest.NewRequest("GET", w.Srv.URL+"/api/v1/whoami", nil))
		if rec.Code != 401 {
			t.Fatalf("a request without a cookie = %d, want the plain 401", rec.Code)
		}
	}
	w.Iss.SetDown(false)
	deadline := time.Now().Add(10 * time.Second)
	for rec = ask(); rec.Code == 503 && time.Now().Before(deadline); rec = ask() {
		time.Sleep(100 * time.Millisecond)
	}
	if rec.Code != 200 {
		t.Fatalf("after the issuer came back: %d %s", rec.Code, rec.Body)
	}
}
