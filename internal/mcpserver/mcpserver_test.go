package mcpserver_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/mcpserver"
	"github.com/szymonrychu/any-agents/internal/ops"
)

type getIn struct {
	ID string `json:"id" jsonschema:"the run id"`
}

type delIn struct {
	ID    string `json:"id"`
	Force bool   `json:"force,omitempty"`
}

type out struct {
	Note string `json:"note,omitempty"`
	ID   string `json:"id"`
}

func registry(t *testing.T) *ops.Registry {
	t.Helper()
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "run_get", Summary: "Get a run", Description: "Reads one run.", Method: "GET", Path: "/runs/{id}", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, in getIn) (out, error) {
			if in.ID == "gone" {
				return out{}, ops.NotFound("run gone is not there")
			}
			return out{ID: in.ID}, nil
		})
	ops.Add(r, ops.Op{Name: "run_cancel", Summary: "Cancel a run", Method: "POST", Path: "/runs/{id}/cancel", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(_ context.Context, in getIn) (out, error) { return out{ID: in.ID}, nil })
	ops.Add(r, ops.Op{Name: "run_delete", Summary: "Delete a run", Method: "DELETE", Path: "/runs/{id}", Kind: ops.KindDestructive, Role: ops.RoleAdmin},
		func(_ context.Context, in delIn) (out, error) { return out{ID: in.ID}, nil })
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return r
}

func connect(t *testing.T, actor *ops.Actor) *mcp.ClientSession {
	t.Helper()
	s := mcpserver.New(registry(t), mcpserver.Options{Actor: func(context.Context) (ops.Actor, bool) {
		if actor == nil {
			return ops.Actor{}, false
		}
		return *actor, true
	}})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

var viewer = &ops.Actor{Subject: "v", Kind: ops.ActorPerson, Via: ops.ViaMCP, Roles: []ops.Role{ops.RoleViewer}}
var admin = &ops.Actor{Subject: "a", Kind: ops.ActorPerson, Via: ops.ViaMCP, Roles: []ops.Role{ops.RoleAdmin}}

func TestToolsMirrorTheRegistry(t *testing.T) {
	cs := connect(t, viewer)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*mcp.Tool{}
	for _, tl := range res.Tools {
		by[tl.Name] = tl
	}
	if len(by) != 3 {
		t.Fatalf("tools = %v", by)
	}
	get := by["run_get"]
	if !get.Annotations.ReadOnlyHint {
		t.Error("read operation must be readOnlyHint")
	}
	if !strings.Contains(get.Description, "Get a run") || !strings.Contains(get.Description, "Reads one run.") {
		t.Errorf("description = %q", get.Description)
	}
	if by["run_cancel"].Annotations.ReadOnlyHint || *by["run_cancel"].Annotations.DestructiveHint {
		t.Errorf("write is neither read-only nor destructive: %+v", by["run_cancel"].Annotations)
	}
	if d := by["run_delete"].Annotations.DestructiveHint; d == nil || !*d || by["run_delete"].Annotations.ReadOnlyHint {
		t.Errorf("destructive hint missing: %+v", by["run_delete"].Annotations)
	}
	in, _ := json.Marshal(get.InputSchema)
	if !strings.Contains(string(in), `"the run id"`) || !strings.Contains(string(in), `"required":["id"]`) {
		t.Errorf("input schema = %s", in)
	}
	if get.OutputSchema == nil {
		t.Error("output schema missing")
	}
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestCallReturnsStructuredOutput(t *testing.T) {
	res := call(t, connect(t, viewer), "run_get", map[string]any{"id": "r1"})
	if res.IsError {
		t.Fatalf("error: %s", text(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	if string(b) != `{"id":"r1"}` || text(res) != `{"id":"r1"}` {
		t.Fatalf("structured %s, text %s", b, text(res))
	}
}

func TestErrorsAreTheSameObjectAsOnHTTP(t *testing.T) {
	cs := connect(t, viewer)
	cases := []struct {
		name string
		tool string
		args any
		code ops.Code
	}{
		{"handler error", "run_get", map[string]any{"id": "gone"}, ops.CodeNotFound},
		{"unknown field", "run_get", map[string]any{"id": "r", "bogus": 1}, ops.CodeInvalid},
		{"missing field", "run_get", map[string]any{}, ops.CodeInvalid},
		{"wrong role for a write", "run_cancel", map[string]any{"id": "r"}, ops.CodeForbidden},
		{"wrong role for a destructive", "run_delete", map[string]any{"id": "r"}, ops.CodeForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := call(t, cs, c.tool, c.args)
			if !res.IsError {
				t.Fatalf("expected a tool error, got %s", text(res))
			}
			var env ops.ErrorBody
			if err := json.Unmarshal([]byte(text(res)), &env); err != nil || env.Error == nil || env.Error.Code != c.code {
				t.Fatalf("body %s (err %v), want code %s", text(res), err, c.code)
			}
		})
	}
}

func TestAdminMayDestroyAndNoActorIsUnauthenticated(t *testing.T) {
	if res := call(t, connect(t, admin), "run_delete", map[string]any{"id": "r"}); res.IsError {
		t.Fatalf("admin refused: %s", text(res))
	}
	res := call(t, connect(t, nil), "run_get", map[string]any{"id": "r"})
	if !res.IsError || !strings.Contains(text(res), `"unauthenticated"`) {
		t.Fatalf("got %s", text(res))
	}
}

type nestedOut struct {
	Rows []struct {
		Tags []string `json:"tags"`
	} `json:"rows"`
}

func TestNilListsAreEmptyArraysOverMCP(t *testing.T) {
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "n_get", Summary: "s", Method: "GET", Path: "/n", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, _ struct{}) (nestedOut, error) {
			return nestedOut{Rows: make([]struct {
				Tags []string `json:"tags"`
			}, 1)}, nil
		})
	s := mcpserver.New(r, mcpserver.Options{Actor: func(context.Context) (ops.Actor, bool) { return *viewer, true }})
	ct, st := mcp.NewInMemoryTransports()
	if _, err := s.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	res := call(t, cs, "n_get", map[string]any{})
	if text(res) != `{"rows":[{"tags":[]}]}` {
		t.Fatalf("text = %s", text(res))
	}
}
