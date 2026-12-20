package httpapi_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
)

type getIn struct {
	ID string `json:"id"`
}

type listIn struct {
	ops.Page
	State  string   `json:"state,omitempty"`
	Topics []string `json:"topics,omitempty"`
	Wait   int      `json:"wait,omitempty"`
	Force  bool     `json:"force,omitempty"`
}

type createIn struct {
	Agent string `json:"agent"`
	Seq   int    `json:"seq,omitempty"`
}

type updIn struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type echo struct {
	Got any `json:"got"`
}

type fixedAuth struct {
	actor ops.Actor
	err   error
}

func (f fixedAuth) Authenticate(*http.Request) (ops.Actor, error) { return f.actor, f.err }

var operator = ops.Actor{Subject: "u", Kind: ops.ActorPerson, Via: ops.ViaAPI, Roles: []ops.Role{ops.RoleOperator}}
var viewer = ops.Actor{Subject: "v", Kind: ops.ActorPerson, Via: ops.ViaAPI, Roles: []ops.Role{ops.RoleViewer}}

func registry(t *testing.T) *ops.Registry {
	t.Helper()
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "run_get", Summary: "s", Method: "GET", Path: "/runs/{id}", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, in getIn) (echo, error) {
			if in.ID == "gone" {
				return echo{}, ops.NotFound("run gone is not there")
			}
			if in.ID == "stale" {
				return echo{}, ops.Conflict("stale", map[string]any{"id": "stale", "version": "2"})
			}
			return echo{in}, nil
		})
	ops.Add(r, ops.Op{Name: "run_list", Summary: "s", Method: "GET", Path: "/runs", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, in listIn) (echo, error) { return echo{in}, nil })
	ops.Add(r, ops.Op{Name: "run_create", Summary: "s", Method: "POST", Path: "/runs", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(_ context.Context, in createIn) (echo, error) { return echo{in}, nil })
	ops.Add(r, ops.Op{Name: "run_rename", Summary: "s", Method: "PATCH", Path: "/runs/{id}", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(_ context.Context, in updIn) (echo, error) { return echo{in}, nil })
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return r
}

func server(t *testing.T, auth httpapi.Authenticator) (*httptest.Server, *httpapi.Mux) {
	t.Helper()
	m := httpapi.NewMux()
	httpapi.MountOps(m, registry(t), httpapi.Options{Auth: auth, MaxBody: 1 << 10})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv, m
}

func do(t *testing.T, method, url, body string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestDecodesPathQueryAndBody(t *testing.T) {
	srv, _ := server(t, fixedAuth{actor: operator})
	cases := []struct {
		name, method, path, body, want string
		status                         int
	}{
		{"path parameter", "GET", "/api/v1/runs/r1", "", `{"got":{"id":"r1"}}`, 200},
		{"query: typed scalars and a repeated list", "GET", "/api/v1/runs?limit=5&state=queued&topics=a&topics=b&wait=3&force=true&cursor=c", "",
			`{"got":{"limit":5,"cursor":"c","state":"queued","topics":["a","b"],"wait":3,"force":true}}`, 200},
		{"empty query value is absent", "GET", "/api/v1/runs?state=&limit=", "", `{"got":{}}`, 200},
		{"json body", "POST", "/api/v1/runs", `{"agent":"a","seq":7}`, `{"got":{"agent":"a","seq":7}}`, 200},
		{"path plus body", "PATCH", "/api/v1/runs/r2", `{"name":"n"}`, `{"got":{"id":"r2","name":"n"}}`, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body, hdr := do(t, c.method, srv.URL+c.path, c.body)
			if status != c.status || strings.TrimSpace(body) != c.want {
				t.Fatalf("got %d %s, want %d %s", status, body, c.status, c.want)
			}
			if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("Content-Type = %q", ct)
			}
		})
	}
}

func TestBadRequestsAreInvalid(t *testing.T) {
	srv, _ := server(t, fixedAuth{actor: operator})
	cases := []struct{ name, method, path, body string }{
		{"unknown query parameter", "GET", "/api/v1/runs?nope=1", ""},
		{"integer that is not one", "GET", "/api/v1/runs?limit=abc", ""},
		{"boolean that is not one", "GET", "/api/v1/runs?force=maybe", ""},
		{"limit out of range", "GET", "/api/v1/runs?limit=999", ""},
		{"unknown body field", "POST", "/api/v1/runs", `{"agent":"a","bogus":1}`},
		{"body is not an object", "POST", "/api/v1/runs", `[1]`},
		{"body is not json", "POST", "/api/v1/runs", `{`},
		{"stray closing brace after the object", "POST", "/api/v1/runs", `{"agent":"a"}}`},
		{"second value after the object", "POST", "/api/v1/runs", `{"agent":"a"} {"agent":"b"}`},
		{"missing required field", "POST", "/api/v1/runs", `{}`},
		{"body larger than the limit", "POST", "/api/v1/runs", `{"agent":"` + strings.Repeat("x", 2<<10) + `"}`},
		{"body repeats a path parameter", "PATCH", "/api/v1/runs/r1", `{"id":"other","name":"n"}`},
		{"query on a body method", "POST", "/api/v1/runs?agent=a", `{"agent":"a"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body, _ := do(t, c.method, srv.URL+c.path, c.body)
			var env ops.ErrorBody
			if err := json.Unmarshal([]byte(body), &env); err != nil || env.Error == nil {
				t.Fatalf("not an error body: %s", body)
			}
			if status != 400 || env.Error.Code != ops.CodeInvalid {
				t.Fatalf("got %d %s", status, body)
			}
		})
	}
}

func TestErrorShapeAndStatuses(t *testing.T) {
	srv, _ := server(t, fixedAuth{actor: viewer})
	status, body, _ := do(t, "GET", srv.URL+"/api/v1/runs/gone", "")
	if status != 404 || strings.TrimSpace(body) != `{"error":{"code":"not_found","message":"run gone is not there","retryable":false}}` {
		t.Fatalf("not_found: %d %s", status, body)
	}
	status, body, _ = do(t, "GET", srv.URL+"/api/v1/runs/stale", "")
	var env ops.ErrorBody
	_ = json.Unmarshal([]byte(body), &env)
	if status != 409 || env.Error == nil || env.Error.Details["current"] == nil {
		t.Fatalf("conflict must carry details.current: %d %s", status, body)
	}
	status, body, _ = do(t, "POST", srv.URL+"/api/v1/runs", `{"agent":"a"}`)
	if status != 403 || !strings.Contains(body, `"forbidden"`) {
		t.Fatalf("wrong role: %d %s", status, body)
	}
}

func TestUnauthenticatedIsJSONNeverARedirect(t *testing.T) {
	srv, _ := server(t, fixedAuth{err: errors.New("no credential")})
	status, body, hdr := do(t, "GET", srv.URL+"/api/v1/runs/r1", "")
	if status != 401 || hdr.Get("Location") != "" || !strings.Contains(body, `"unauthenticated"`) {
		t.Fatalf("got %d %s %v", status, body, hdr)
	}
	if !strings.HasPrefix(hdr.Get("Content-Type"), "application/json") {
		t.Fatalf("Content-Type = %q", hdr.Get("Content-Type"))
	}
}

func TestNoAuthenticatorMeansNobodyIsLetIn(t *testing.T) {
	srv, _ := server(t, nil)
	status, _, _ := do(t, "GET", srv.URL+"/api/v1/runs/r1", "")
	if status != 401 {
		t.Fatalf("status = %d", status)
	}
}

func TestUnknownPathUnderAPIIsJSON404(t *testing.T) {
	srv, _ := server(t, fixedAuth{actor: viewer})
	for _, p := range []string{"/api/nope", "/api/v1/nope", "/api/"} {
		status, body, hdr := do(t, "GET", srv.URL+p, "")
		if status != 404 || !strings.Contains(body, `"not_found"`) || !strings.HasPrefix(hdr.Get("Content-Type"), "application/json") {
			t.Errorf("%s: %d %s %v", p, status, body, hdr)
		}
	}
}

func TestRoutesRecordEveryRegistration(t *testing.T) {
	_, m := server(t, fixedAuth{actor: viewer})
	m.Handle("GET", "/healthz", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	var got []string
	for _, r := range m.Routes() {
		got = append(got, r.Method+" "+r.Path+" "+r.Operation)
	}
	for _, want := range []string{"GET /api/v1/runs/{id} run_get", "POST /api/v1/runs run_create", "PATCH /api/v1/runs/{id} run_rename", "GET /healthz ", " /api/ "} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("route %q missing from %q", want, got)
		}
	}
	for _, r := range m.Routes() {
		if r.Operation != "" && r.Schema == nil {
			t.Errorf("operation route %s has no schema", r.Operation)
		}
	}
}

// ---- SSE

type fakeSource struct {
	mu       sync.Mutex
	after    []string
	events   []httpapi.Event
	err      error
	sessions []string
}

func (f *fakeSource) Events(_ context.Context, after, _ string) (<-chan httpapi.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.after = append(f.after, after)
	return f.stream()
}

func (f *fakeSource) SessionStream(_ context.Context, id, after string) (<-chan httpapi.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = append(f.sessions, id)
	f.after = append(f.after, after)
	return f.stream()
}

func (f *fakeSource) stream() (<-chan httpapi.Event, error) {
	if f.err != nil {
		return nil, f.err
	}
	ch := make(chan httpapi.Event, len(f.events))
	for _, e := range f.events {
		ch <- e
	}
	return ch, nil // left open: the stream ends when the client goes
}

func sse(t *testing.T, src httpapi.EventSource, auth httpapi.Authenticator) *httptest.Server {
	t.Helper()
	m := httpapi.NewMux()
	httpapi.MountStreams(m, src, httpapi.Options{Auth: auth, Heartbeat: 20 * time.Millisecond})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv
}

// readLines reads lines until stop returns true or the deadline passes.
func readLines(t *testing.T, resp *http.Response, stop func([]string) bool) []string {
	t.Helper()
	var lines []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines = append(lines, sc.Text())
			if stop(lines) {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout, lines so far: %q", lines)
	}
	return lines
}

func TestEventsStreamIsSSEWithCursorsAndHeartbeats(t *testing.T) {
	src := &fakeSource{events: []httpapi.Event{
		{ID: "7", Name: "run.created", Data: json.RawMessage(`{"id":"7"}`)},
		{ID: "8", Name: "run.updated", Data: json.RawMessage(`{"id":"8"}`)},
	}}
	srv := sse(t, src, fixedAuth{actor: viewer})

	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events?after=3", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	lines := readLines(t, resp, func(l []string) bool { return strings.Contains(strings.Join(l, "\n"), ": heartbeat") })
	got := strings.Join(lines, "\n")
	for _, want := range []string{"id: 7\nevent: run.created\ndata: {\"id\":\"7\"}\n", "id: 8\nevent: run.updated\ndata: {\"id\":\"8\"}\n", ": heartbeat"} {
		if !strings.Contains(got, want) {
			t.Errorf("stream lacks %q:\n%s", want, got)
		}
	}
	if src.after[0] != "3" {
		t.Errorf("after = %q, want 3 from ?after", src.after[0])
	}
}

func TestLastEventIDWinsOverNothingAndResumes(t *testing.T) {
	src := &fakeSource{}
	srv := sse(t, src, fixedAuth{actor: viewer})
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
	req.Header.Set("Last-Event-ID", "42")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err == nil {
		_ = resp.Body.Close()
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if len(src.after) == 0 || src.after[0] != "42" {
		t.Fatalf("after = %q, want 42 from Last-Event-ID", src.after)
	}
}

func TestStaleCursorGetsAResyncEventAndTheStreamEnds(t *testing.T) {
	src := &fakeSource{err: httpapi.ErrCursorTooOld}
	srv := sse(t, src, fixedAuth{actor: viewer})
	resp, err := http.Get(srv.URL + "/api/v1/events?after=1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "event: reset\n") || !strings.Contains(string(b), `data: {"reason":"cursor_too_old"}`) {
		t.Fatalf("body = %q", b)
	}
}

func TestSessionStreamPassesIDAndAfter(t *testing.T) {
	src := &fakeSource{events: []httpapi.Event{{ID: "3", Name: "item", Data: json.RawMessage(`{"seq":3}`)}, {Name: "end", Data: json.RawMessage(`{}`)}}}
	srv := sse(t, src, fixedAuth{actor: viewer})
	resp, err := http.Get(srv.URL + "/api/v1/sessions/s-9/stream?after=2")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	lines := readLines(t, resp, func(l []string) bool { return strings.Contains(strings.Join(l, "\n"), "event: end\ndata: {}") })
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, "id: 3\nevent: item\ndata: {\"seq\":3}") || !strings.Contains(got, "event: end\ndata: {}") {
		t.Fatalf("stream:\n%s", got)
	}
	if strings.Contains(got, "event: end\nid") || strings.Contains(got, "id: \n") {
		t.Errorf("an event without a cursor must not print an id line:\n%s", got)
	}
	if src.sessions[0] != "s-9" || src.after[0] != "2" {
		t.Errorf("session %v after %v", src.sessions, src.after)
	}
}

func TestStreamsNeedAnActorWithARole(t *testing.T) {
	src := &fakeSource{}
	agent := ops.Actor{Subject: "ag", Kind: ops.ActorAgent, Via: ops.ViaMCP}
	for name, c := range map[string]struct {
		auth   httpapi.Authenticator
		status int
	}{
		"unauthenticated": {fixedAuth{err: errors.New("x")}, 401},
		"agent":           {fixedAuth{actor: agent}, 403},
	} {
		t.Run(name, func(t *testing.T) {
			srv := sse(t, src, c.auth)
			status, body, _ := do(t, "GET", srv.URL+"/api/v1/events", "")
			if status != c.status || !strings.Contains(body, `"error"`) {
				t.Fatalf("got %d %s", status, body)
			}
		})
	}
}

func TestUnavailableSourceIsAJSONError(t *testing.T) {
	src := &fakeSource{err: ops.Unavailable("event log is not built yet")}
	srv := sse(t, src, fixedAuth{actor: viewer})
	status, body, _ := do(t, "GET", srv.URL+"/api/v1/events", "")
	if status != 503 || !strings.Contains(body, `"unavailable"`) {
		t.Fatalf("got %d %s", status, body)
	}
}

type nested struct {
	Rows []struct {
		Tags []string `json:"tags"`
	} `json:"rows"`
}

func TestNilListsAreEmptyArraysOverHTTP(t *testing.T) {
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "n_get", Summary: "s", Method: "GET", Path: "/n", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, _ struct{}) (nested, error) {
			n := nested{Rows: make([]struct {
				Tags []string `json:"tags"`
			}, 1)}
			return n, nil
		})
	m := httpapi.NewMux()
	httpapi.MountOps(m, r, httpapi.Options{Auth: fixedAuth{actor: viewer}})
	srv := httptest.NewServer(m)
	defer srv.Close()
	_, body, _ := do(t, "GET", srv.URL+"/api/v1/n", "")
	if strings.TrimSpace(body) != `{"rows":[{"tags":[]}]}` {
		t.Fatalf("body = %s", body)
	}
}

// ---- login lifetime on open streams

// fakeIdentity is an IdentitySource the test scripts. Peek never renews.
type fakeIdentity struct {
	mu        sync.Mutex
	actor     ops.Actor
	expiresAt time.Time
	err       error
	peeks     int
}

func (f *fakeIdentity) Peek(context.Context, *http.Request) (httpapi.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.peeks++
	return httpapi.Identity{Actor: f.actor, ExpiresAt: f.expiresAt}, f.err
}

func (f *fakeIdentity) set(fn func(*fakeIdentity)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func lifetimeServer(t *testing.T, id httpapi.IdentitySource) *httptest.Server {
	t.Helper()
	m := httpapi.NewMux()
	src := &fakeSource{}
	httpapi.MountStreams(m, src, httpapi.Options{Auth: fixedAuth{actor: viewer}, Identity: id, Heartbeat: time.Hour, Skew: 20 * time.Millisecond})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv
}

func openStream(t *testing.T, srv *httptest.Server) *http.Response {
	t.Helper()
	resp, err := http.Get(srv.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestStreamTellsTheLoginLifetimeAtOpen(t *testing.T) {
	id := &fakeIdentity{actor: viewer, expiresAt: time.Now().Add(90 * time.Second)}
	resp := openStream(t, lifetimeServer(t, id))
	lines := readLines(t, resp, func(l []string) bool { return strings.Contains(strings.Join(l, "\n"), "data: ") })
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, "event: session\ndata: {\"expires_in\":") {
		t.Fatalf("stream = %q", got)
	}
	if strings.Contains(got, `"expires_in":0`) || strings.Contains(got, "id: ") {
		t.Errorf("a login lifetime is not a stored event and is not 0: %q", got)
	}
}

func TestRenewedInTimeTheStreamGoesOnWithANewLifetime(t *testing.T) {
	id := &fakeIdentity{actor: viewer, expiresAt: time.Now().Add(60 * time.Millisecond)}
	resp := openStream(t, lifetimeServer(t, id))
	id.set(func(f *fakeIdentity) { f.expiresAt = time.Now().Add(1 * time.Hour) }) // the page renewed over /auth/session
	lines := readLines(t, resp, func(l []string) bool { return strings.Contains(strings.Join(l, "\n"), `"expires_in":3600`) })
	got := strings.Join(lines, "\n")
	if strings.Contains(got, "event: close") {
		t.Fatalf("closed although renewed: %q", got)
	}
	if !strings.Contains(got, `"expires_in":3600`) {
		t.Errorf("the new lifetime is not announced: %q", got)
	}
}

func TestNotRenewedTheStreamIsPaused(t *testing.T) {
	id := &fakeIdentity{actor: viewer, expiresAt: time.Now().Add(30 * time.Millisecond)}
	resp := openStream(t, lifetimeServer(t, id))
	b, _ := io.ReadAll(resp.Body) // the server closes after the close event
	if !strings.Contains(string(b), "event: close\ndata: {\"reason\":\"paused\"}") {
		t.Fatalf("body = %q", b)
	}
	if id.peeks < 2 {
		t.Errorf("the stream must ask the identity source again, peeks = %d", id.peeks)
	}
}

func TestUnreachableIdentityPausesAndEndedEnds(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		reason string
	}{
		"issuer unreachable": {errors.New("keycloak down"), "paused"},
		"session ended":      {httpapi.ErrEnded, "ended"},
	} {
		t.Run(name, func(t *testing.T) {
			id := &fakeIdentity{actor: viewer, expiresAt: time.Now().Add(30 * time.Millisecond)}
			resp := openStream(t, lifetimeServer(t, id))
			id.set(func(f *fakeIdentity) { f.err = c.err })
			b, _ := io.ReadAll(resp.Body)
			if !strings.Contains(string(b), `event: close`+"\n"+`data: {"reason":"`+c.reason+`"}`) {
				t.Fatalf("body = %q", b)
			}
		})
	}
}

func TestRemovedGroupClosesTheStreamForbidden(t *testing.T) {
	id := &fakeIdentity{actor: viewer, expiresAt: time.Now().Add(30 * time.Millisecond)}
	resp := openStream(t, lifetimeServer(t, id))
	id.set(func(f *fakeIdentity) {
		f.actor = ops.Actor{Subject: "v", Kind: ops.ActorPerson, Via: ops.ViaWeb} // no role any more
		f.expiresAt = time.Now().Add(time.Hour)
	})
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "event: close\ndata: {\"reason\":\"forbidden\"}") {
		t.Fatalf("body = %q", b)
	}
}

func TestEndedSessionIsRefusedAtOpen(t *testing.T) {
	id := &fakeIdentity{err: httpapi.ErrEnded}
	srv := lifetimeServer(t, id)
	status, body, _ := do(t, "GET", srv.URL+"/api/v1/events", "")
	if status != 401 || !strings.Contains(body, `"unauthenticated"`) {
		t.Fatalf("got %d %s", status, body)
	}
}

func TestBodiesMustBeJSON(t *testing.T) {
	srv, _ := server(t, fixedAuth{actor: operator})
	for name, ct := range map[string]string{
		"missing":    "",
		"text":       "text/plain",
		"form":       "application/x-www-form-urlencoded",
		"multipart":  "multipart/form-data; boundary=x",
		"other json": "application/jsonx",
		"unparsable": "application/json; charset",
	} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequest("POST", srv.URL+"/api/v1/runs", strings.NewReader(`{"agent":"a"}`))
			if ct != "" {
				req.Header.Set("Content-Type", ct)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			b, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != 400 || !strings.Contains(string(b), `"invalid"`) || !strings.Contains(string(b), "application/json") {
				t.Fatalf("got %d %s", resp.StatusCode, b)
			}
		})
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8"} {
		req, _ := http.NewRequest("POST", srv.URL+"/api/v1/runs", strings.NewReader(`{"agent":"a"}`))
		req.Header.Set("Content-Type", ct)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("%s: status %d", ct, resp.StatusCode)
		}
	}
	// a call with no body needs no content type
	req, _ := http.NewRequest("PATCH", srv.URL+"/api/v1/runs/r1", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == 415 {
		t.Error("an empty body must not need a content type")
	}
}

func TestEventNamesAndIDsCannotInjectLines(t *testing.T) {
	src := &fakeSource{events: []httpapi.Event{
		{ID: "1\nevent: evil", Name: "run.created", Data: json.RawMessage(`{}`)},
		{ID: "2", Name: "x\rdata: evil", Data: json.RawMessage(`{}`)},
		{ID: "3\x00", Name: "run.created", Data: json.RawMessage(`{}`)},
		{ID: "4", Name: "run.created", Data: json.RawMessage("{\"a\":1}\revent: evil\r\ndata: 2")},
	}}
	srv := sse(t, src, fixedAuth{actor: viewer})
	resp, err := http.Get(srv.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	lines := readLines(t, resp, func(l []string) bool {
		return strings.Contains(strings.Join(l, "\n"), "id: 4") && strings.HasSuffix(strings.Join(l, "\n"), "data: 2")
	})
	got := strings.Join(lines, "\n")
	if strings.Contains(got, "id: 1") || strings.Contains(got, "id: 2") || strings.Contains(got, "id: 3") {
		t.Errorf("an event with a bad id or name was sent: %q", got)
	}
	if strings.Count(got, "event: evil") != 0 && !strings.Contains(got, "data: event: evil") {
		t.Errorf("a carriage return in data started a new field: %q", got)
	}
	if !strings.Contains(got, "id: 4\nevent: run.created\ndata: {\"a\":1}\ndata: event: evil\ndata: data: 2") && !strings.Contains(got, "data: {\"a\":1}\ndata: event: evil") {
		t.Errorf("the valid event lost its lines: %q", got)
	}
}

// A client that stops reading must not hold the handler for ever.
func TestAStalledReaderIsDropped(t *testing.T) {
	big := make([]httpapi.Event, 300)
	payload := json.RawMessage(`{"x":"` + strings.Repeat("a", 64<<10) + `"}`)
	for i := range big {
		big[i] = httpapi.Event{ID: fmt.Sprint(i), Name: "run.updated", Data: payload}
	}
	done := make(chan struct{})
	src := &ctxSource{events: big, done: done}
	m := httpapi.NewMux()
	httpapi.MountStreams(m, src, httpapi.Options{Auth: fixedAuth{actor: viewer}, Heartbeat: 20 * time.Millisecond})
	srv := httptest.NewServer(m)
	defer srv.Close()

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprintf(conn, "GET /api/v1/events HTTP/1.1\r\nHost: x\r\n\r\n") // and never read
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler still holds a client that does not read")
	}
}

type ctxSource struct {
	events []httpapi.Event
	done   chan struct{}
}

func (c *ctxSource) Events(ctx context.Context, _ string, _ string) (<-chan httpapi.Event, error) {
	ch := make(chan httpapi.Event, len(c.events))
	for _, e := range c.events {
		ch <- e
	}
	go func() { <-ctx.Done(); close(c.done) }()
	return ch, nil
}

func (c *ctxSource) SessionStream(ctx context.Context, _, _ string) (<-chan httpapi.Event, error) {
	return c.Events(ctx, "", "")
}

type challengeErr struct{ err *ops.Error }

func (e challengeErr) Error() string { return e.err.Error() }
func (e challengeErr) Unwrap() error { return e.err }
func (challengeErr) Headers() http.Header {
	return http.Header{"Www-Authenticate": {`Bearer resource_metadata="https://example.com/m"`}, "Retry-After": {"5"}}
}

// The authenticator may answer forbidden or unavailable, and may add headers
// (the OAuth challenge of RFC 9728, Retry-After); anything else is a plain 401.
func TestAuthenticationFailuresKeepTheirStatusAndHeaders(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		status int
	}{
		"forbidden":   {ops.Forbidden("no group"), 403},
		"unavailable": {ops.Unavailable("issuer down"), 503},
		"with header": {challengeErr{ops.Unauthenticated("expired")}, 401},
		"unknown":     {errors.New("boom"), 401},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := server(t, fixedAuth{err: c.err})
			status, body, hdr := do(t, "GET", srv.URL+"/api/v1/runs/r1", "")
			if status != c.status || !strings.Contains(body, `"error"`) || strings.Contains(body, "boom") {
				t.Fatalf("got %d %s", status, body)
			}
			if name == "with header" && (hdr.Get("WWW-Authenticate") == "" || hdr.Get("Retry-After") != "5") {
				t.Fatalf("headers lost: %v", hdr)
			}
		})
	}
}
