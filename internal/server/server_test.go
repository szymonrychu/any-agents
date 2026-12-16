package server_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/server"
)

type authFunc func(*http.Request) (ops.Actor, error)

func (f authFunc) Authenticate(r *http.Request) (ops.Actor, error) { return f(r) }

var operator = ops.Actor{Subject: "u", Kind: ops.ActorPerson, Via: ops.ViaMCP, Roles: []ops.Role{ops.RoleOperator}}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestHealthAndReadiness(t *testing.T) {
	var ready error
	s := server.New(server.Options{Registry: baseRegistry(t), Ready: func(context.Context) error { return ready }})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	if code, _ := get(t, srv.URL+"/healthz"); code != 200 {
		t.Fatalf("healthz = %d", code)
	}
	if code, _ := get(t, srv.URL+"/readyz"); code != 200 {
		t.Fatalf("readyz = %d", code)
	}
	ready = errors.New("db down")
	code, body := get(t, srv.URL+"/readyz")
	if code != 503 || !strings.Contains(body, `"unavailable"`) || strings.Contains(body, "db down") {
		t.Fatalf("readyz = %d %s", code, body)
	}
}

func TestStreamsAreUnavailableWithoutAnEventSource(t *testing.T) {
	s := server.New(server.Options{Registry: baseRegistry(t), Auth: authFunc(func(*http.Request) (ops.Actor, error) { return operator, nil })})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	if code, body := get(t, srv.URL+"/api/v1/events"); code != 503 || !strings.Contains(body, `"unavailable"`) {
		t.Fatalf("got %d %s", code, body)
	}
}

// The actor the HTTP authentication finds reaches the tool call over real
// streamable HTTP: the same call is allowed for an operator and refused for nobody.
func TestMCPOverHTTPUsesTheAuthenticatedActor(t *testing.T) {
	var actor *ops.Actor
	s := server.New(server.Options{Registry: baseRegistry(t), Auth: authFunc(func(*http.Request) (ops.Actor, error) {
		if actor == nil {
			return ops.Actor{}, errors.New("no")
		}
		return *actor, nil
	})})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	call := func() (*mcp.CallToolResult, error) {
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).
			Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp"}, nil)
		if err != nil {
			return nil, err
		}
		defer func() { _ = cs.Close() }()
		return cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "thing_poke", Arguments: map[string]any{"id": "x"}})
	}
	if _, err := call(); err == nil {
		t.Fatal("an unauthenticated MCP call must be refused")
	}
	actor = &operator
	res, err := call()
	if err != nil || res.IsError {
		t.Fatalf("operator call: %v %+v", err, res)
	}
}
