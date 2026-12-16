// Command gen writes the API contract from the operation registry:
//
//	api/openapi.json     OpenAPI 3.1, operationId = operation name
//	api/operations.json  name, method, path, kind, role, summary, input and output schema
//	api/events.json      the SSE event types and their payload schemas
//
// The files are committed; a test fails when they differ from what the
// registry generates, and the output is deterministic.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func main() {
	out := flag.String("out", "api", "directory to write the files to")
	flag.Parse()
	files, err := build()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "gen:", err)
			os.Exit(1)
		}
	}
}

// build returns the generated files by name.
func build() (map[string][]byte, error) {
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		return nil, err
	}
	g := &gen{reg: reg, components: map[string]any{}}
	openapi, err := g.openAPI()
	if err != nil {
		return nil, err
	}
	operations, err := g.operations()
	if err != nil {
		return nil, err
	}
	events, err := g.events()
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for name, v := range map[string]any{"openapi.json": openapi, "operations.json": operations, "events.json": events} {
		b, err := encode(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files[name] = b
	}
	return files, nil
}

// encode is indented JSON with sorted keys, no HTML escaping and a final newline.
func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type gen struct {
	reg *ops.Registry
	// components holds the schemas hoisted out of $defs, by name.
	components map[string]any
}

// generic converts a schema to plain JSON values.
func generic(s *jsonschema.Schema) (map[string]any, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// hoist moves the $defs of a schema into components.schemas and points its
// $refs there, for the OpenAPI document.
func (g *gen) hoist(m map[string]any) error {
	if defs, ok := m["$defs"].(map[string]any); ok {
		for name, d := range defs {
			rewriteRefs(d)
			if old, dup := g.components[name]; dup {
				a, _ := json.Marshal(old)
				b, _ := json.Marshal(d)
				if !bytes.Equal(a, b) {
					return fmt.Errorf("two different schemas are both named %s:\n%s\n%s", name, a, b)
				}
				continue
			}
			g.components[name] = d
		}
		delete(m, "$defs")
	}
	return nil
}

func rewriteRefs(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if s, ok := val.(string); ok && k == "$ref" {
				x[k] = strings.Replace(s, "#/$defs/", "#/components/schemas/", 1)
			} else {
				rewriteRefs(val)
			}
		}
	case []any:
		for _, val := range x {
			rewriteRefs(val)
		}
	}
}

// schema converts s to plain JSON for the OpenAPI document, hoisting its $defs.
func (g *gen) schema(s *jsonschema.Schema) (map[string]any, error) {
	m, err := generic(s)
	if err != nil {
		return nil, err
	}
	if err := g.hoist(m); err != nil {
		return nil, err
	}
	rewriteRefs(m)
	return m, nil
}

func (g *gen) openAPI() (map[string]any, error) {
	paths := map[string]any{}
	var tags []any
	seenTag := map[string]bool{}
	addTag := func(name string) {
		if !seenTag[name] {
			seenTag[name] = true
			tags = append(tags, map[string]any{"name": name})
		}
	}
	item := func(path string) map[string]any {
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		return paths[path].(map[string]any)
	}
	errResp := map[string]any{"$ref": "#/components/responses/Error"}

	for _, op := range g.reg.Operations() {
		addTag(op.Tag)
		in, err := g.schema(op.Input)
		if err != nil {
			return nil, err
		}
		out, err := g.schema(op.Output)
		if err != nil {
			return nil, err
		}
		o := map[string]any{
			"operationId": op.Name, "summary": op.Summary, "tags": []any{op.Tag},
			"x-mcp-tool": op.Name, "x-kind": string(op.Kind), "x-role": string(op.Role), "x-allow-agent": op.AllowAgent,
			"responses": map[string]any{
				"200":     map[string]any{"description": "The result.", "content": map[string]any{"application/json": map[string]any{"schema": out}}},
				"default": errResp,
			},
		}
		if op.Description != "" {
			o["description"] = op.Description
		}
		props, _ := in["properties"].(map[string]any)
		required := stringSet(in["required"])
		pathParams := map[string]bool{}
		var params []any
		for _, name := range op.PathParams() {
			pathParams[name] = true
			params = append(params, parameter(name, "path", true, props[name]))
		}
		if op.Method == "GET" || op.Method == "DELETE" {
			for _, name := range sortedKeys(props) {
				if !pathParams[name] {
					params = append(params, parameter(name, "query", required[name], props[name]))
				}
			}
		} else if body := bodySchema(in, pathParams); body != nil {
			o["requestBody"] = map[string]any{"required": len(body["required"].([]any)) > 0,
				"content": map[string]any{"application/json": map[string]any{"schema": body}}}
		}
		if len(params) > 0 {
			o["parameters"] = params
		}
		item(httpapi.Prefix + op.Path)[strings.ToLower(op.Method)] = o
	}

	addTag("events")
	if err := g.streams(item); err != nil {
		return nil, err
	}

	errSchema, err := ops.OutputSchemaOf[ops.ErrorBody](g.reg)
	if err != nil {
		return nil, err
	}
	eb, err := g.schema(errSchema)
	if err != nil {
		return nil, err
	}
	g.components["ErrorBody"] = eb
	evSchema, err := ops.OutputSchemaOf[contract.Event](g.reg)
	if err != nil {
		return nil, err
	}
	ev, err := g.schema(evSchema)
	if err != nil {
		return nil, err
	}
	g.components["Event"] = ev

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       brand.Name + " API",
			"version":     "v1",
			"description": "Generated from the operation registry; do not edit. Enums are open: every enum is an x-extensible-enum and a client treats an unknown value as unknown.",
		},
		"tags":  tags,
		"paths": paths,
		"components": map[string]any{
			"schemas": g.components,
			"responses": map[string]any{"Error": map[string]any{
				"description": "An error: the HTTP status follows the code, and a 409 conflict carries the current object in details.current.",
				"content":     map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorBody"}}},
			}},
		},
	}, nil
}

// streams adds the two SSE routes with their event schemas.
func (g *gen) streams(item func(string) map[string]any) error {
	type stream struct {
		path, id, summary, tool, desc string
		events                        []contract.EventDef
		pathParam                     bool
		afterDesc                     string
	}
	for _, s := range []stream{
		{httpapi.EventsPath, "events_stream", "Stream events", "event_list",
			"Server-sent events. The id of each event is its durable cursor; resume with Last-Event-ID or ?after. A comment line is sent every 15 seconds. A reset event says the position is too old: reload and start again. A session event announces the login lifetime (expires_in seconds) when the stream opens and after each renewal; the stream never renews a login. A close event (reason paused, ended or forbidden) comes before the server closes the stream.",
			slices.Concat(contract.EventTypes, contract.ControlEvents), false, "Return events after this cursor; Last-Event-ID wins when both are sent."},
		{httpapi.SessionStreamPath, "session_stream", "Stream a session", "session_items",
			"Server-sent events of one session: stored items (id is the seq), streamed deltas that are not stored, state changes of the kagent session and the end of the stream, plus the session (login lifetime), close and reset events of every stream. A comment line is sent every 15 seconds.",
			slices.Concat(contract.SessionStreamEvents, contract.ControlEvents), true, "Return items after this seq; Last-Event-ID wins when both are sent."},
	} {
		var xe []any
		for _, e := range s.events {
			sc, err := ops.OutputSchemaOfType(g.reg, e.Payload)
			if err != nil {
				return err
			}
			data, err := g.schema(sc)
			if err != nil {
				return err
			}
			xe = append(xe, map[string]any{"event": e.Type, "summary": e.Summary, "data": data})
		}
		params := []any{}
		if s.pathParam {
			params = append(params, parameter("id", "path", true, map[string]any{"type": "string", "description": "session id"}))
		}
		params = append(params,
			parameter("after", "query", false, map[string]any{"type": "string", "description": s.afterDesc}),
			parameter("Last-Event-ID", "header", false, map[string]any{"type": "string", "description": "The id of the last event received."}))
		item(s.path)["get"] = map[string]any{
			"operationId": s.id, "summary": s.summary, "description": s.desc, "tags": []any{"events"},
			"x-mcp-tool": s.tool, "x-kind": string(ops.KindRead), "x-role": string(ops.RoleViewer), "x-allow-agent": false,
			"parameters": params,
			"responses": map[string]any{
				"200": map[string]any{"description": "An event stream.", "content": map[string]any{"text/event-stream": map[string]any{
					"schema":   map[string]any{"type": "string"},
					"x-events": xe,
				}}},
				"default": map[string]any{"$ref": "#/components/responses/Error"},
			},
		}
	}
	return nil
}

func parameter(name, in string, required bool, schema any) map[string]any {
	p := map[string]any{"name": name, "in": in, "required": required, "schema": schema}
	if sm, ok := schema.(map[string]any); ok {
		if d, ok := sm["description"].(string); ok {
			p["description"] = d
		}
	}
	return p
}

// bodySchema is the input schema without the path parameters; nil when nothing is left.
func bodySchema(in map[string]any, pathParams map[string]bool) map[string]any {
	props, _ := in["properties"].(map[string]any)
	body := map[string]any{}
	for name, p := range props {
		if !pathParams[name] {
			body[name] = p
		}
	}
	if len(body) == 0 {
		return nil
	}
	req := []any{}
	for _, name := range sortedKeys(stringSetAny(in["required"])) {
		if !pathParams[name] {
			req = append(req, name)
		}
	}
	return map[string]any{"type": "object", "properties": body, "required": req, "additionalProperties": false}
}

func stringSet(v any) map[string]bool {
	out := map[string]bool{}
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok {
			out[s] = true
		}
	}
	return out
}

func stringSetAny(v any) map[string]any {
	out := map[string]any{}
	for k := range stringSet(v) {
		out[k] = true
	}
	return out
}

func sortedKeys(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }

// operations is api/operations.json: one entry per operation, schemas standalone.
func (g *gen) operations() ([]any, error) {
	out := []any{}
	for _, op := range g.reg.Operations() {
		in, err := generic(op.Input)
		if err != nil {
			return nil, err
		}
		o, err := generic(op.Output)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"name": op.Name, "method": op.Method, "path": httpapi.Prefix + op.Path, "kind": string(op.Kind),
			"role": string(op.Role), "allow_agent": op.AllowAgent, "tag": op.Tag,
			"summary": op.Summary, "description": op.Description, "input": in, "output": o,
		})
	}
	return out, nil
}

// events is api/events.json: every SSE event type with its payload schema.
func (g *gen) events() ([]any, error) {
	out := []any{}
	add := func(stream string, defs []contract.EventDef) error {
		for _, d := range defs {
			sc, err := ops.OutputSchemaOfType(g.reg, d.Payload)
			if err != nil {
				return err
			}
			m, err := generic(sc)
			if err != nil {
				return err
			}
			out = append(out, map[string]any{"stream": stream, "type": d.Type, "summary": d.Summary, "payload": m})
		}
		return nil
	}
	if err := add("events", slices.Concat(contract.EventTypes, contract.ControlEvents)); err != nil {
		return nil, err
	}
	if err := add("session", slices.Concat(contract.SessionStreamEvents, contract.ControlEvents)); err != nil {
		return nil, err
	}
	return out, nil
}
