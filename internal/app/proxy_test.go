package app_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/auth/authtest"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

type service struct {
	*httptest.Server
	mu   sync.Mutex
	auth map[string]string
}

func (s *service) seen(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auth[path]
}

func newService(t *testing.T, routes map[string]http.HandlerFunc) *service {
	t.Helper()
	s := &service{auth: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	for path, h := range routes {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			s.auth[r.URL.Path] = r.Header.Get("Authorization")
			s.mu.Unlock()
			h(w, r)
		})
	}
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestTheServicesAreReachedThroughAnyAgentsAsTheCaller(t *testing.T) {
	iss := authtest.New(t)
	iss.SetLogin(map[string]any{"sub": "ada", "name": "Ada", "groups": []string{"admins"}})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	rag := newService(t, map[string]http.HandlerFunc{
		"GET /api/v1/search": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{}") },
		"GET /api/v1/sync/changes": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "{\"n\":1}\n")
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
		},
	})
	sdd := newService(t, map[string]http.HandlerFunc{})
	skills := newService(t, map[string]http.HandlerFunc{
		"GET /api/v1/whoami": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{}") },
	})

	srv := httptest.NewUnstartedServer(nil)
	publicURL := "http://" + srv.Listener.Addr().String()
	env := []string{}
	for k, v := range map[string]string{
		"AUTH_MODE": "oidc", "AUTH_ISSUER": iss.URL, "AUTH_CLIENT_ID": "web", "AUTH_AUDIENCES": "api", "AUTH_ADMIN_GROUPS": "admins",
		"AUTH_SESSION_KEY": strings.Repeat("k", 32), "PUBLIC_URL": publicURL,
		"UPSTREAMS_RAG": rag.URL, "UPSTREAMS_SDD": sdd.URL, "UPSTREAMS_SKILLS": skills.URL,
	} {
		env = append(env, brand.EnvPrefix+k+"="+v)
	}
	w := newWorld(t, 4)
	agents := w.start(t, env)
	srv.Config.Handler = agents.PublicHandler()
	srv.Start()
	t.Cleanup(srv.Close)
	public := &replica{App: agents.App, base: srv.URL}

	person := bearer(iss.Token(t, map[string]any{"sub": "ada", "name": "Ada", "aud": "api", "azp": "web", "typ": "Bearer", "groups": []string{"admins"}}))
	if code := public.as(t, person, "GET", "/api/skills/v1/whoami", ""); code != http.StatusOK {
		t.Fatalf("a bearer user through /api/skills = %d", code)
	}
	if got := skills.seen("/api/v1/whoami"); got != "Bearer "+string(person) {
		t.Fatalf("skills saw %q", got)
	}

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	hop := func(u string) *http.Response {
		t.Helper()
		resp, err := browser.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp
	}
	next := hop(srv.URL + "/auth/login?next=/").Header.Get("Location")
	callback, err := url.Parse(hop(next).Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if code := hop(srv.URL + callback.RequestURI()).StatusCode; code != http.StatusSeeOther {
		t.Fatalf("callback = %d", code)
	}
	if code := hop(srv.URL + "/api/rag/v1/search").StatusCode; code != http.StatusOK {
		t.Fatalf("a cookie user through /api/rag = %d", code)
	}
	if got := rag.seen("/api/v1/search"); !strings.HasPrefix(got, "Bearer access-") {
		t.Fatalf("rag saw %q, want the access token of the session", got)
	}

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/rag/v1/sync/changes", nil)
	req.Header.Set("Authorization", "Bearer "+string(person))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	line := make(chan string, 1)
	go func() {
		l, _ := bufio.NewReader(resp.Body).ReadString('\n')
		line <- l
	}()
	select {
	case l := <-line:
		if l != "{\"n\":1}\n" {
			t.Fatalf("stream line = %q", l)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not arrive line by line")
	}

	tok := signintest.ActorJWT("actor/agents/a1", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix()})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", "s1")
	if code := agents.as(t, bearer(tok), "GET", "/api/rag/v1/search", ""); code != http.StatusForbidden {
		t.Fatalf("an agent through /api/rag = %d", code)
	}

	mcp, err := http.Post(srv.URL+"/mcp/sdd", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = mcp.Body.Close()
	if want := `resource_metadata="` + publicURL + `/.well-known/oauth-protected-resource/mcp/sdd"`; mcp.StatusCode != http.StatusUnauthorized || !strings.Contains(mcp.Header.Get("WWW-Authenticate"), want) {
		t.Fatalf("MCP without a token = %d %q", mcp.StatusCode, mcp.Header.Get("WWW-Authenticate"))
	}

	sdd.Close()
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+httpapi.Prefix+"/dashboard", nil)
	req.Header.Set("Authorization", "Bearer "+string(person))
	dash, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dash.Body.Close() })
	var d struct {
		Health []struct{ Component, Status string }
	}
	if err := json.NewDecoder(dash.Body).Decode(&d); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, h := range d.Health {
		status[h.Component] = h.Status
	}
	if status["any-sdd"] != "down" || status["any-rag"] != "ok" || status["any-skills"] != "ok" {
		t.Fatalf("health = %v", status)
	}
	if code := public.as(t, "", "GET", "/readyz", ""); code != http.StatusOK {
		t.Fatalf("readyz = %d", code)
	}
}
