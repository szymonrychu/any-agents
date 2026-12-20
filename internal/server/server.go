// Package server assembles the HTTP API, the MCP endpoint, the SSE streams and
// the health probes around one operation registry.
package server

import (
	"context"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/mcpserver"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Options configure New.
type Options struct {
	Registry *ops.Registry
	Auth     httpapi.Authenticator
	// Identity reads how long the login behind a stream lasts; nil means no end.
	Identity httpapi.IdentitySource
	// Events backs the two SSE streams; nil answers them with unavailable.
	Events httpapi.EventSource
	// Ready reports whether the dependencies are up; nil means always ready.
	Ready        func(ctx context.Context) error
	Instructions string
	MaxBody      int64
	Heartbeat    time.Duration
	Web          http.Handler
	Mount        func(*httpapi.Mux)
	Upstreams    func(*httpapi.Mux, httpapi.Authenticator)
}

// Server is the assembled service.
type Server struct {
	Mux *httpapi.Mux
	MCP *mcp.Server
}

// New mounts everything. Every route goes through the Mux so tests can list them.
func New(o Options) *Server {
	ho := httpapi.Options{Auth: o.Auth, Identity: o.Identity, MaxBody: o.MaxBody, Heartbeat: o.Heartbeat}
	mo := mcpserver.Options{Instructions: o.Instructions, MaxBody: o.MaxBody}
	s := &Server{Mux: httpapi.NewMux(), MCP: mcpserver.New(o.Registry, mo)}
	httpapi.MountOps(s.Mux, o.Registry, ho)
	events := o.Events
	if events == nil {
		events = noEvents{}
	}
	httpapi.MountStreams(s.Mux, events, ho)
	s.Mux.Handle("", "/mcp", httpapi.Authenticated(o.Auth, mcpserver.Handler(s.MCP, mo)))
	s.Mux.Handle(http.MethodGet, "/healthz", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	}))
	s.Mux.Handle(http.MethodGet, "/readyz", ready(o.Ready))
	if o.Mount != nil {
		o.Mount(s.Mux)
	}
	if o.Upstreams != nil {
		o.Upstreams(s.Mux, o.Auth)
	}
	if o.Web != nil {
		s.Mux.Handle("", "/metrics", http.NotFoundHandler())
		s.Mux.Handle("", "/", o.Web)
	}
	return s
}

// Handler is the whole service.
func (s *Server) Handler() http.Handler { return s.Mux }

func ready(f func(context.Context) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f != nil {
			if err := f(r.Context()); err != nil {
				e := ops.Unavailable("not ready")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(e.HTTPStatus())
				_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"not ready","retryable":true}}` + "\n"))
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
}

// noEvents answers both streams with unavailable until an event log exists.
type noEvents struct{}

func (noEvents) Events(context.Context, string, string) (<-chan httpapi.Event, error) {
	return nil, ops.Unavailable("the event log is not built yet")
}

func (noEvents) SessionStream(context.Context, string, string) (<-chan httpapi.Event, error) {
	return nil, ops.Unavailable("the session stream is not built yet")
}
