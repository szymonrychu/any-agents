package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/auth"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/server"
)

// A page in the owner's browser must not be able to act as the developer on a
// dev server: same checks on an operation, a stream and /mcp.
func TestLoopbackRefusesBrowserAttacksOnEveryTransport(t *testing.T) {
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	s := server.New(server.Options{Registry: reg, Auth: auth.Loopback{}, Identity: auth.Loopback{}})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	targets := map[string]struct {
		method, path, body string
	}{
		"operation": {"GET", "/api/v1/system", ""},
		"stream":    {"GET", "/api/v1/events", ""},
		"mcp":       {"POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`},
	}
	cases := []struct {
		name    string
		host    string
		headers map[string]string
		refused bool
	}{
		{"plain local call", "", nil, false},
		{"localhost host with a port", "localhost:5173", nil, false},
		{"ipv6 loopback host", "[::1]:8080", nil, false},
		{"rebinding host", "evil.example.com:8080", nil, true},
		{"host that merely starts like localhost", "localhost.evil.example.com", nil, true},
		{"foreign origin", "", map[string]string{"Origin": "https://evil.example.com"}, true},
		{"null origin", "", map[string]string{"Origin": "null"}, true},
		{"origin that merely contains localhost", "", map[string]string{"Origin": "http://localhost.evil.example.com"}, true},
		{"local dev server origin", "", map[string]string{"Origin": "http://localhost:5173"}, false},
		{"loopback literal origin", "", map[string]string{"Origin": "http://127.0.0.1:5173"}, false},
		{"cross-site fetch", "", map[string]string{"Sec-Fetch-Site": "cross-site"}, true},
		{"same-site fetch from a local dev server", "", map[string]string{"Sec-Fetch-Site": "same-site"}, false},
		{"same-origin fetch", "", map[string]string{"Sec-Fetch-Site": "same-origin"}, false},
		{"forwarded", "", map[string]string{"Forwarded": "for=198.51.100.1"}, true},
		{"x-forwarded-for", "", map[string]string{"X-Forwarded-For": "198.51.100.1"}, true},
		{"x-forwarded-host", "", map[string]string{"X-Forwarded-Host": "example.com"}, true},
		{"x-forwarded-proto", "", map[string]string{"X-Forwarded-Proto": "https"}, true},
	}
	for tname, tg := range targets {
		for _, c := range cases {
			t.Run(tname+"/"+c.name, func(t *testing.T) {
				req, _ := http.NewRequest(tg.method, srv.URL+tg.path, strings.NewReader(tg.body))
				if tg.body != "" {
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Accept", "application/json, text/event-stream")
				}
				if c.host != "" {
					req.Host = c.host
				}
				for k, v := range c.headers {
					req.Header.Set(k, v)
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resp.Body.Close() }()
				b, _ := io.ReadAll(resp.Body)
				if c.refused && (resp.StatusCode != 401 || !strings.Contains(string(b), `"unauthenticated"`)) {
					t.Fatalf("got %d %s, want a JSON 401", resp.StatusCode, b)
				}
				if !c.refused && resp.StatusCode == 401 {
					t.Fatalf("a legitimate local call was refused: %s", b)
				}
			})
		}
	}
}
