// Package mcpserver mounts the operation registry as MCP tools on the official
// go-sdk, over stateless streamable HTTP. A tool call goes through
// ops.Operation.Invoke, the same wrapper as the HTTP transport, and an error is
// the same {"error": {...}} object as there.
package mcpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// DefaultMaxBody bounds one HTTP request body when Options.MaxBody is zero.
const DefaultMaxBody = 8 << 20

// Options configure the server.
type Options struct {
	// Actor finds the caller of a tool call; nil reads the actor the HTTP
	// authentication put in the context (ops.ActorFrom).
	Actor func(ctx context.Context) (ops.Actor, bool)
	// Instructions is sent to every client in the initialize result.
	Instructions string
	// MaxBody bounds one HTTP request body (DefaultMaxBody when zero).
	MaxBody int64
	Logger  *slog.Logger
}

// New returns a server with one tool per registry operation.
func New(reg *ops.Registry, o Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: brand.Name, Version: brand.Version},
		&mcp.ServerOptions{Instructions: o.Instructions, Logger: o.Logger})
	actorOf := o.Actor
	if actorOf == nil {
		actorOf = ops.ActorFrom
	}
	for _, op := range reg.Operations() {
		s.AddTool(tool(op), func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if a, ok := actorOf(ctx); ok {
				ctx = ops.WithActor(ctx, a)
			}
			out, err := op.Invoke(ctx, req.Params.Arguments)
			if err != nil {
				e, _ := ops.FromError(err)
				b, _ := json.Marshal(ops.Envelope(e))
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
			}
			b, err := json.Marshal(out)
			if err != nil {
				e := ops.Internal()
				eb, _ := json.Marshal(ops.Envelope(e))
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(eb)}}}, nil
			}
			return &mcp.CallToolResult{StructuredContent: json.RawMessage(b), Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
	}
	return s
}

func tool(op *ops.Operation) *mcp.Tool {
	desc := op.Summary
	if d := strings.TrimSpace(op.Description); d != "" {
		desc += "\n\n" + d
	}
	destructive := op.Kind == ops.KindDestructive
	t := &mcp.Tool{
		Name: op.Name, Title: op.Summary, Description: desc,
		InputSchema: op.Input,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: op.Kind == ops.KindRead, DestructiveHint: &destructive},
	}
	if op.Output != nil && op.Output.Type == "object" {
		t.OutputSchema = op.Output
	}
	return t
}

// Handler serves the tools over stateless streamable HTTP: no session state, so
// any replica answers any request. The caller authenticates the request first.
func Handler(s *mcp.Server, o Options) http.Handler {
	maxBody := o.MaxBody
	if maxBody <= 0 {
		maxBody = DefaultMaxBody
	}
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: o.Logger, MaxRequestBodyBytes: maxBody})
}
