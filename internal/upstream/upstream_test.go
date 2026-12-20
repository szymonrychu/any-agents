package upstream_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

type asActor ops.Actor

func (a asActor) Authenticate(*http.Request) (ops.Actor, error) { return ops.Actor(a), nil }

func person(token string) ops.Actor {
	return ops.Actor{Subject: "u", Kind: ops.ActorPerson, Via: ops.ViaAPI, Access: actorcred.New(token)}
}

func front(t *testing.T, actor ops.Actor, services map[string]string) *httptest.Server {
	t.Helper()
	p, err := upstream.New(upstream.Options{Services: services, PublicURL: "https://agents.example.com", Issuer: "https://id.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	m := httpapi.NewMux()
	p.Mount(m, asActor(actor))
	s := httptest.NewServer(m)
	t.Cleanup(s.Close)
	return s
}

func TestAPersonReachesTheUpstreamWithOnlyTheirToken(t *testing.T) {
	var got *http.Request
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		http.SetCookie(w, &http.Cookie{Name: "leak", Value: "1"})
		_, _ = w.Write([]byte("ok"))
	}))
	defer up.Close()
	s := front(t, person("access-token"), map[string]string{"rag": up.URL})
	req, _ := http.NewRequest(http.MethodGet, s.URL+"/api/rag/v1/search?q=x", nil)
	req.Header.Set("Cookie", "any-agents_session=secret")
	req.Header.Set("Authorization", "Bearer other")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Any-Rag-Tenant", "t")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	if got == nil || got.RequestURI != "/api/v1/search?q=x" {
		t.Fatalf("upstream saw %v", got)
	}
	if h := got.Header.Get("Authorization"); h != "Bearer access-token" {
		t.Fatalf("Authorization = %q", h)
	}
	for _, k := range []string{"Cookie", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "Forwarded"} {
		if got.Header.Get(k) != "" {
			t.Fatalf("%s reached the upstream", k)
		}
	}
	if got.Header.Get("X-Any-Rag-Tenant") != "t" {
		t.Fatal("the tenant header was dropped")
	}
	if res.Header.Get("Set-Cookie") != "" {
		t.Fatal("an upstream cookie reached the caller")
	}
}

func TestViewsMountForwardsToken(t *testing.T) {
	var views, rest *http.Request
	vs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { views = r }))
	defer vs.Close()
	rs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { rest = r }))
	defer rs.Close()
	p, err := upstream.New(upstream.Options{Services: map[string]string{"rag": rs.URL}, Views: map[string]string{"rag": vs.URL}})
	if err != nil {
		t.Fatal(err)
	}
	m := httpapi.NewMux()
	p.Mount(m, asActor(person("access-token")))
	s := httptest.NewServer(m)
	defer s.Close()
	get := func(path string) {
		req, _ := http.NewRequest(http.MethodGet, s.URL+path, nil)
		req.Header.Set("Cookie", "any-agents_session=secret")
		req.Header.Set("X-Any-Rag-Tenant", "t")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	get("/api/rag/views/graph?limit=50")
	get("/api/rag/v1/search?q=x")
	if views == nil || views.RequestURI != "/views/graph?limit=50" {
		t.Fatalf("views target saw %v", views)
	}
	if views.Header.Get("Authorization") != "Bearer access-token" || views.Header.Get("X-Any-Rag-Tenant") != "t" || views.Header.Get("Cookie") != "" {
		t.Fatalf("views headers = %v", views.Header)
	}
	if rest == nil || rest.RequestURI != "/api/v1/search?q=x" {
		t.Fatalf("rest target saw %v", rest)
	}
}

func TestAStreamIsFlushedBeforeItEnds(t *testing.T) {
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "{\"n\":1}\n")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer up.Close()
	defer close(release)
	s := front(t, person("tok"), map[string]string{"rag": up.URL})
	res, err := http.Get(s.URL + "/api/rag/v1/sync/changes")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	line := make(chan string, 1)
	go func() {
		l, _ := bufio.NewReader(res.Body).ReadString('\n')
		line <- l
	}()
	select {
	case l := <-line:
		if l != "{\"n\":1}\n" {
			t.Fatalf("line = %q", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first line did not arrive before the upstream ended")
	}
}

type endless struct{ left int }

func (e *endless) Read(p []byte) (int, error) {
	if e.left <= 0 {
		return 0, io.EOF
	}
	n := min(len(p), e.left)
	e.left -= n
	return n, nil
}

func TestTheProxyRefusesWhatItMustNotForward(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	down := httptest.NewServer(http.NotFoundHandler())
	downURL := down.URL
	down.Close()
	agent := ops.Actor{Subject: "a", Kind: ops.ActorAgent, Via: ops.ViaAPI, Access: actorcred.New("tok")}
	cases := []struct {
		name   string
		actor  ops.Actor
		url    string
		upstr  string
		body   io.Reader
		status int
		retry  bool
	}{
		{"agent", agent, "/api/rag/v1/x", up.URL, nil, 403, false},
		{"no access token", ops.Actor{Subject: "u", Kind: ops.ActorPerson}, "/api/rag/v1/x", up.URL, nil, 403, false},
		{"stale access token", ops.Actor{Subject: "u", Kind: ops.ActorPerson, Access: actorcred.New("t").Stale()}, "/api/rag/v1/x", up.URL, nil, 503, true},
		{"metrics", person("tok"), "/api/rag/metrics", up.URL, nil, 404, false},
		{"versionless", person("tok"), "/api/rag/v1", up.URL, nil, 404, false},
		{"upstream down", person("tok"), "/api/rag/v1/x", downURL, nil, 503, true},
		{"body over 64 MiB", person("tok"), "/api/rag/v1/x", up.URL, &endless{left: 64<<20 + 1}, 413, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hits.Store(0)
			s := front(t, c.actor, map[string]string{"rag": c.upstr})
			req, _ := http.NewRequest(http.MethodPost, s.URL+c.url, c.body)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = res.Body.Close() })
			if res.StatusCode != c.status {
				t.Fatalf("status = %d, want %d", res.StatusCode, c.status)
			}
			if (res.Header.Get("Retry-After") != "") != c.retry {
				t.Fatalf("Retry-After = %q", res.Header.Get("Retry-After"))
			}
			if c.status != 503 && c.status != 413 && hits.Load() != 0 {
				t.Fatal("the upstream was reached")
			}
			if b, _ := io.ReadAll(res.Body); !strings.Contains(string(b), `"error"`) {
				t.Fatalf("not an ops error: %s", b)
			}
		})
	}
}

func TestMCPIsPassedThroughAndPointsClientsAtAnyAgents(t *testing.T) {
	var path string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://rag.example.com/.well-known/oauth-protected-resource/mcp", error="invalid_token"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer up.Close()
	s := front(t, person("tok"), map[string]string{"rag": up.URL})
	res, err := http.Post(s.URL+"/mcp/rag", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	if path != "/mcp" {
		t.Fatalf("upstream path = %q", path)
	}
	h := res.Header.Get("WWW-Authenticate")
	if !strings.Contains(h, `resource_metadata="https://agents.example.com/.well-known/oauth-protected-resource/mcp/rag"`) ||
		!strings.Contains(h, `error="invalid_token"`) || strings.Contains(h, "rag.example.com") {
		t.Fatalf("WWW-Authenticate = %q", h)
	}

	res, err = http.Get(s.URL + "/.well-known/oauth-protected-resource/mcp/rag")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	var meta struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
	}
	if err := json.NewDecoder(res.Body).Decode(&meta); err != nil {
		t.Fatal(err)
	}
	if meta.Resource != "https://agents.example.com/mcp/rag" || len(meta.Servers) != 1 || meta.Servers[0] != "https://id.example.com" {
		t.Fatalf("metadata = %+v", meta)
	}
}

func TestMessagesReachesItsServiceWithTheTokenAndTenant(t *testing.T) {
	var seen []*http.Request
	up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = append(seen, r) }))
	defer up.Close()
	s := front(t, person("access-token"), map[string]string{"messages": up.URL})
	for _, path := range []string{"/api/messages/v1/channels", "/mcp/messages"} {
		req, _ := http.NewRequest(http.MethodPost, s.URL+path, strings.NewReader("{}"))
		req.Header.Set("X-Any-Messages-Tenant", "t")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	if len(seen) != 2 || seen[0].URL.Path != "/api/v1/channels" || seen[1].URL.Path != "/mcp" {
		t.Fatalf("upstream saw %v", seen)
	}
	for _, r := range seen {
		if r.Header.Get("Authorization") != "Bearer access-token" || r.Header.Get("X-Any-Messages-Tenant") != "t" {
			t.Fatalf("headers = %v", r.Header)
		}
	}
}

func TestSkillsReaderCurrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/tenants":
			_ = json.NewEncoder(w).Encode(map[string]any{"tenants": []string{"default", "broken"}})
		case "/api/v1/skills":
			if r.Header.Get("X-Any-Skills-Tenant") == "broken" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, `[{"name":"a","artifact":"reg/skills/default/categories/x@sha256:1","artifact_path":"a"},{"name":"b"}]`)
		}
	}))
	defer srv.Close()
	got, read, err := upstream.SkillsReader{URL: srv.URL, Prefix: "reg/skills/", HTTP: srv.Client()}.Current(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["default/a"] != (upstream.Pin{Ref: "reg/skills/default/categories/x@sha256:1", Path: "a"}) || got["default/b"] != (upstream.Pin{}) {
		t.Errorf("current = %v", got)
	}
	if len(read) != 1 || read[0] != "default" {
		t.Errorf("read = %v", read)
	}
}
