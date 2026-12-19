package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/mcpserver"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/server"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/upstream"
	"github.com/szymonrychu/any-agents/internal/webui"
)

// transportOnly is the one place a route may exist without being an operation.
// Everything else on the HTTP side must be a registry operation and have an MCP
// tool. An entry is added in the same change that builds its route, so it shows
// in that diff, and each has a reason.
var transportOnly = []struct{ pattern, reason string }{
	{"GET /api/v1/events", "SSE stream; MCP has event_list, a long poll over the same data"},
	{"GET /api/v1/sessions/{id}/stream", "SSE stream; MCP has session_items with wait"},
	{"GET /healthz", "liveness probe, not part of the API"},
	{"GET /readyz", "readiness probe, not part of the API"},
	{"/mcp", "the MCP transport itself"},
	{"/api/", "JSON 404 for any unknown path under /api"},
	{"/", "the files of the web app"},
	{"/metrics", "a plain 404: the numbers are on a listener of their own"},
	{"GET /auth/login", "a browser redirect to the identity provider"},
	{"GET /auth/callback", "the way back from the identity provider"},
	{"POST /auth/logout", "ends the cookie of a browser; an MCP client has none"},
	{"GET /auth/session", "how long the cookie of a browser lasts"},
	{"GET /.well-known/oauth-protected-resource/mcp", "RFC 9728: tells an MCP client where to sign in"},
	{"/api/rag/", "reverse proxy of the any-rag API, forwarding the caller's own token"},
	{"/api/sdd/", "reverse proxy of the any-sdd API, forwarding the caller's own token"},
	{"/api/skills/", "reverse proxy of the any-skills API, forwarding the caller's own token"},
	{"/mcp/rag", "MCP passthrough to any-rag, bearer only"},
	{"/mcp/sdd", "MCP passthrough to any-sdd, bearer only"},
	{"/mcp/skills", "MCP passthrough to any-skills, bearer only"},
	{"GET /.well-known/oauth-protected-resource/mcp/rag", "RFC 9728: tells an MCP client where to sign in for the any-rag passthrough"},
	{"GET /.well-known/oauth-protected-resource/mcp/sdd", "RFC 9728: tells an MCP client where to sign in for the any-sdd passthrough"},
	{"GET /.well-known/oauth-protected-resource/mcp/skills", "RFC 9728: tells an MCP client where to sign in for the any-skills passthrough"},
}

func allowed(pattern string) bool {
	for _, e := range transportOnly {
		if e.pattern == pattern {
			return true
		}
	}
	return false
}

func pattern(r httpapi.Route) string {
	if r.Method == "" {
		return r.Path
	}
	return r.Method + " " + r.Path
}

// parity returns one line per disagreement between the registry, the HTTP routes
// and the MCP tools; empty means the two transports serve the same operations
// with the same input schemas.
func parity(reg *ops.Registry, routes []httpapi.Route, tools []*mcp.Tool) []string {
	var out []string
	httpOps := map[string]httpapi.Route{}
	for _, r := range routes {
		if r.Operation == "" {
			if !allowed(pattern(r)) {
				out = append(out, fmt.Sprintf("route %s is neither a registry operation nor on the transport-only list", pattern(r)))
			}
			continue
		}
		if _, ok := reg.Lookup(r.Operation); !ok {
			out = append(out, fmt.Sprintf("route %s serves %s, which is not in the registry", pattern(r), r.Operation))
		}
		httpOps[r.Operation] = r
	}
	mcpOps := map[string]*mcp.Tool{}
	for _, t := range tools {
		mcpOps[t.Name] = t
	}
	for _, op := range reg.Operations() {
		r, onHTTP := httpOps[op.Name]
		t, onMCP := mcpOps[op.Name]
		switch {
		case !onHTTP:
			out = append(out, fmt.Sprintf("operation %s has no HTTP route", op.Name))
		case !onMCP:
			out = append(out, fmt.Sprintf("operation %s has no MCP tool", op.Name))
		case !sameJSON(r.Schema, t.InputSchema):
			out = append(out, fmt.Sprintf("operation %s: HTTP and MCP input schemas differ", op.Name))
		}
		if onHTTP && r.Method+" "+r.Path != op.Method+" "+httpapi.Prefix+op.Path {
			out = append(out, fmt.Sprintf("operation %s is routed at %s", op.Name, pattern(r)))
		}
	}
	for name := range mcpOps {
		if _, ok := reg.Lookup(name); !ok {
			out = append(out, fmt.Sprintf("tool %s is not in the registry", name))
		}
	}
	sort.Strings(out)
	return out
}

func sameJSON(a, b any) bool {
	norm := func(v any) any {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var x any
		_ = json.Unmarshal(raw, &x)
		return x
	}
	return reflect.DeepEqual(norm(a), norm(b))
}

type in struct {
	ID string `json:"id"`
}

type result struct {
	OK bool `json:"ok"`
}

func baseRegistry(t *testing.T) *ops.Registry {
	t.Helper()
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "thing_get", Summary: "s", Method: "GET", Path: "/things/{id}", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(context.Context, in) (result, error) { return result{}, nil })
	ops.Add(r, ops.Op{Name: "thing_poke", Summary: "s", Method: "POST", Path: "/things/{id}/poke", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(context.Context, in) (result, error) { return result{}, nil })
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return r
}

func tools(t *testing.T, s *server.Server) []*mcp.Tool {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.MCP.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "parity", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

func full(t *testing.T, reg *ops.Registry) *server.Server {
	t.Helper()
	a, err := signin.New(t.Context(), signin.Options{Store: store.NewLogins(nil), SessionKey: strings.Repeat("k", 32), Settings: signin.Settings{
		Issuer: signintest.NewProvider(t).Issuer, ClientID: "web", PublicURL: "https://agents.example.com", Audiences: []string{"api"}, AdminGroups: []string{"admins"}}})
	if err != nil {
		t.Fatal(err)
	}
	web, err := webui.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	px, err := upstream.New(upstream.Options{Services: map[string]string{"rag": "http://rag.example.com", "sdd": "http://sdd.example.com", "skills": "http://skills.example.com"},
		PublicURL: "https://agents.example.com", Issuer: "https://id.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	return server.New(server.Options{Registry: reg, Auth: a, Identity: a, Web: web, Mount: a.Mount, Upstreams: px.Mount})
}

func TestParityHoldsForTheBuiltServer(t *testing.T) {
	reg := baseRegistry(t)
	s := full(t, reg)
	if diff := parity(reg, s.Mux.Routes(), tools(t, s)); len(diff) != 0 {
		t.Fatalf("transports disagree:\n%v", diff)
	}
}

func TestParityCheckerReportsADifferenceOnEitherSide(t *testing.T) {
	reg := baseRegistry(t)
	build := func(extra func(*httpapi.Mux)) (*server.Server, []httpapi.Route) {
		s := server.New(server.Options{Registry: reg})
		if extra != nil {
			extra(s.Mux)
		}
		return s, s.Mux.Routes()
	}

	t.Run("a route on the HTTP side only", func(t *testing.T) {
		s, routes := build(func(m *httpapi.Mux) {
			m.Handle("GET", "/api/v1/rogue", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		})
		diff := parity(reg, routes, tools(t, s))
		if len(diff) != 1 || !strings.Contains(diff[0], "GET /api/v1/rogue") {
			t.Fatalf("diff = %v", diff)
		}
	})

	t.Run("an operation served by HTTP only", func(t *testing.T) {
		wider := baseRegistry(t)
		ops.Add(wider, ops.Op{Name: "thing_extra", Summary: "s", Method: "GET", Path: "/extra", Kind: ops.KindRead, Role: ops.RoleViewer},
			func(context.Context, struct{}) (result, error) { return result{}, nil })
		s := server.New(server.Options{Registry: reg}) // MCP and HTTP of the narrow registry
		onlyExtra := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(onlyExtra, ops.Op{Name: "thing_extra", Summary: "s", Method: "GET", Path: "/extra", Kind: ops.KindRead, Role: ops.RoleViewer},
			func(context.Context, struct{}) (result, error) { return result{}, nil })
		httpapi.MountOps(s.Mux, onlyExtra, httpapi.Options{})
		diff := parity(wider, s.Mux.Routes(), tools(t, s))
		if !anyContains(diff, "thing_extra has no MCP tool") {
			t.Fatalf("diff = %v", diff)
		}
	})

	t.Run("an operation served by MCP only", func(t *testing.T) {
		wider := baseRegistry(t)
		ops.Add(wider, ops.Op{Name: "thing_extra", Summary: "s", Method: "GET", Path: "/extra", Kind: ops.KindRead, Role: ops.RoleViewer},
			func(context.Context, struct{}) (result, error) { return result{}, nil })
		s := server.New(server.Options{Registry: reg})
		s.MCP = mcpserver.New(wider, mcpserver.Options{})
		diff := parity(wider, s.Mux.Routes(), tools(t, s))
		if !anyContains(diff, "thing_extra has no HTTP route") {
			t.Fatalf("diff = %v", diff)
		}
	})

	t.Run("input schemas that differ", func(t *testing.T) {
		s, routes := build(nil)
		ts := tools(t, s)
		ts[0].InputSchema = map[string]any{"type": "object", "properties": map[string]any{"other": map[string]any{"type": "string"}}}
		diff := parity(reg, routes, ts)
		if !anyContains(diff, "input schemas differ") {
			t.Fatalf("diff = %v", diff)
		}
	})

	t.Run("a tool that is not an operation", func(t *testing.T) {
		s, routes := build(nil)
		ts := append(tools(t, s), &mcp.Tool{Name: "ghost"})
		if diff := parity(reg, routes, ts); !anyContains(diff, "tool ghost is not in the registry") {
			t.Fatalf("diff = %v", diff)
		}
	})
}

func anyContains(ss []string, sub string) bool {
	for _, s := range ss {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestParityHoldsForTheContract(t *testing.T) {
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	s := full(t, reg)
	ts := tools(t, s)
	if len(ts) != len(reg.Operations()) || len(ts) < 70 {
		t.Fatalf("%d tools for %d operations", len(ts), len(reg.Operations()))
	}
	if diff := parity(reg, s.Mux.Routes(), ts); len(diff) != 0 {
		t.Fatalf("transports disagree:\n%v", diff)
	}
}

// An entry whose route is not built is a gap in the review: it would let a later
// route in without showing in a diff.
func TestEveryAllowListEntryIsABuiltRouteWithAReason(t *testing.T) {
	s := full(t, baseRegistry(t))
	built := map[string]bool{}
	for _, r := range s.Mux.Routes() {
		built[pattern(r)] = true
	}
	for _, e := range transportOnly {
		if strings.TrimSpace(e.reason) == "" {
			t.Errorf("%s has no reason", e.pattern)
		}
		if !built[e.pattern] {
			t.Errorf("%s is on the allow list but no such route is built", e.pattern)
		}
	}
}
