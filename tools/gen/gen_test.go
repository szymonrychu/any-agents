package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi-validator/schema_validation"

	"github.com/szymonrychu/any-agents/internal/contract"
)

func generated(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := build()
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// The committed files are what the registry generates now. Run
// "mise run generate" and commit when this fails.
func TestCommittedFilesAreNotStale(t *testing.T) {
	for name, want := range generated(t) {
		got, err := os.ReadFile(filepath.Join("..", "..", "api", name))
		if err != nil {
			t.Fatalf("%s: %v (run mise run generate)", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("api/%s is stale: run mise run generate and commit", name)
		}
	}
}

func TestOutputIsDeterministic(t *testing.T) {
	a, b := generated(t), generated(t)
	for name := range a {
		if !bytes.Equal(a[name], b[name]) {
			t.Errorf("%s differs between two runs", name)
		}
	}
}

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOpenAPIIsAValid31Document(t *testing.T) {
	raw := generated(t)["openapi.json"]
	doc, err := libopenapi.NewDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	if v := doc.GetSpecInfo().Version; v != "3.1.0" {
		t.Fatalf("version = %s", v)
	}
	ok, errs := schema_validation.ValidateOpenAPIDocument(doc)
	if !ok {
		for _, e := range errs {
			t.Errorf("%s: %s", e.Message, e.Reason)
		}
		t.FailNow()
	}
	model, err := doc.BuildV3Model()
	if err != nil {
		t.Fatalf("model errors: %v", err)
	}
	if model.Model.Paths.PathItems.Len() == 0 {
		t.Fatal("no paths")
	}
}

func TestOpenAPIOperations(t *testing.T) {
	doc := decode(t, generated(t)["openapi.json"])
	paths := doc["paths"].(map[string]any)

	get := func(path, method string) map[string]any {
		t.Helper()
		item, ok := paths[path].(map[string]any)
		if !ok {
			t.Fatalf("no path %s", path)
		}
		op, ok := item[strings.ToLower(method)].(map[string]any)
		if !ok {
			t.Fatalf("no %s %s", method, path)
		}
		return op
	}

	ids := map[string]bool{}
	n := 0
	for _, item := range paths {
		for _, op := range item.(map[string]any) {
			o := op.(map[string]any)
			id := o["operationId"].(string)
			if ids[id] {
				t.Errorf("operationId %s twice", id)
			}
			ids[id] = true
			n++
		}
	}
	if n != 84+2 {
		t.Errorf("%d operations, want 84 registry operations and 2 streams", n)
	}

	cancel := get("/api/v1/runs/{id}/cancel", "POST")
	if cancel["operationId"] != "run_cancel" || cancel["x-mcp-tool"] != "run_cancel" || cancel["x-kind"] != "destructive" || cancel["x-role"] != "operator" {
		t.Errorf("run_cancel = %v", cancel)
	}
	params := cancel["parameters"].([]any)
	if len(params) != 1 || params[0].(map[string]any)["in"] != "path" || params[0].(map[string]any)["name"] != "id" || params[0].(map[string]any)["required"] != true {
		t.Errorf("run_cancel parameters = %v", params)
	}
	body := cancel["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if _, hasID := body["properties"].(map[string]any)["id"]; hasID || body["properties"].(map[string]any)["reason"] == nil {
		t.Errorf("request body must hold the reason and not the path parameter: %v", body)
	}

	list := get("/api/v1/runs", "GET")
	if _, has := list["requestBody"]; has {
		t.Error("a GET has no body")
	}
	names := map[string]bool{}
	for _, p := range list["parameters"].([]any) {
		pm := p.(map[string]any)
		names[pm["name"].(string)] = true
		if pm["in"] != "query" {
			t.Errorf("parameter %v is not in the query", pm)
		}
	}
	for _, want := range []string{"limit", "cursor", "state", "agent", "source", "group_key", "session_id", "since"} {
		if !names[want] {
			t.Errorf("run_list lacks the query parameter %s", want)
		}
	}
	if get("/api/v1/runs", "POST")["x-allow-agent"] != true {
		t.Error("run_create must say agents may call it")
	}

	recover := get("/api/v1/sessions/{id}/recover", "POST")
	if _, has := recover["requestBody"]; has {
		t.Errorf("session_recover has only a path parameter: no body, got %v", recover["requestBody"])
	}

	resp := get("/api/v1/runs/{id}", "GET")["responses"].(map[string]any)
	if resp["200"] == nil || resp["default"] == nil {
		t.Errorf("responses = %v", resp)
	}
}

func TestOpenAPIKeepsEnumsOpenAndRefsResolve(t *testing.T) {
	raw := string(generated(t)["openapi.json"])
	if strings.Contains(raw, `"enum"`) {
		t.Error("a closed enum is in the document")
	}
	if !strings.Contains(raw, `"x-extensible-enum"`) {
		t.Error("no open enum in the document")
	}
	if strings.Contains(raw, `$defs`) {
		t.Error("a $defs is left: definitions belong in components.schemas")
	}
	doc := decode(t, []byte(raw))
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	if schemas["SessionNode"] == nil || schemas["ErrorBody"] == nil || schemas["Event"] == nil {
		t.Errorf("components.schemas = %v", keys(schemas))
	}
	for _, ref := range refs(doc) {
		if ref == "#/components/responses/Error" {
			continue
		}
		name, ok := strings.CutPrefix(ref, "#/components/schemas/")
		if !ok || schemas[name] == nil {
			t.Errorf("dangling or foreign $ref %s", ref)
		}
	}
}

func keys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func refs(v any) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if s, ok := val.(string); ok && k == "$ref" {
				out = append(out, s)
			} else {
				out = append(out, refs(val)...)
			}
		}
	case []any:
		for _, val := range x {
			out = append(out, refs(val)...)
		}
	}
	return out
}

func TestOpenAPIStreams(t *testing.T) {
	doc := decode(t, generated(t)["openapi.json"])
	paths := doc["paths"].(map[string]any)
	for path, wantEvents := range map[string][]string{
		"/api/v1/events":               {"run.created", "reset", "close", "session", "attention.resolved"},
		"/api/v1/sessions/{id}/stream": {"item", "delta", "state", "session", "close", "reset", "end"},
	} {
		op := paths[path].(map[string]any)["get"].(map[string]any)
		content := op["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)
		sse := content["text/event-stream"].(map[string]any)
		got := map[string]bool{}
		for _, e := range sse["x-events"].([]any) {
			em := e.(map[string]any)
			got[em["event"].(string)] = true
			if em["data"] == nil {
				t.Errorf("%s %v has no data schema", path, em["event"])
			}
		}
		for _, w := range wantEvents {
			if !got[w] {
				t.Errorf("%s lacks event %s", path, w)
			}
		}
	}
	events := paths["/api/v1/events"].(map[string]any)["get"].(map[string]any)
	if events["x-mcp-tool"] != "event_list" {
		t.Errorf("x-mcp-tool = %v", events["x-mcp-tool"])
	}
}

func TestOperationsJSON(t *testing.T) {
	var ops []map[string]any
	if err := json.Unmarshal(generated(t)["operations.json"], &ops); err != nil {
		t.Fatal(err)
	}
	if len(ops) != 84 {
		t.Fatalf("%d operations", len(ops))
	}
	var run map[string]any
	for _, o := range ops {
		if o["name"] == "run_get" {
			run = o
		}
	}
	for _, k := range []string{"name", "method", "path", "kind", "role", "summary", "input", "output"} {
		if run[k] == nil {
			t.Errorf("run_get lacks %s: %v", k, run)
		}
	}
	if run["method"] != "GET" || run["path"] != "/api/v1/runs/{id}" || run["kind"] != "read" || run["role"] != "viewer" {
		t.Errorf("run_get = %v", run)
	}
	if run["input"].(map[string]any)["properties"].(map[string]any)["id"] == nil {
		t.Errorf("input schema = %v", run["input"])
	}
}

func TestEventsJSON(t *testing.T) {
	var evs []map[string]any
	if err := json.Unmarshal(generated(t)["events.json"], &evs); err != nil {
		t.Fatal(err)
	}
	if want := len(contract.EventTypes) + len(contract.SessionStreamEvents) + 2*len(contract.ControlEvents); len(evs) != want {
		t.Fatalf("%d events, want %d", len(evs), want)
	}
	for _, e := range evs {
		if e["type"] == nil || e["payload"] == nil || e["stream"] == nil {
			t.Errorf("event = %v", e)
		}
	}
}

func TestGeneratedOutputsAreOpenAndNeverNullLists(t *testing.T) {
	files := generated(t)
	var doc map[string]any
	_ = json.Unmarshal(files["openapi.json"], &doc)
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	if hasNullableArray(schemas) {
		t.Error("a component has a list that may be null")
	}
	for path, item := range doc["paths"].(map[string]any) {
		for method, op := range item.(map[string]any) {
			if hasNullableArray(op.(map[string]any)["responses"]) {
				t.Errorf("%s %s answers with a list that may be null", method, path)
			}
		}
	}
	var evs []any
	_ = json.Unmarshal(files["events.json"], &evs)
	if hasNullableArray(evs) {
		t.Error("an event payload has a list that may be null")
	}
	var opsList []map[string]any
	_ = json.Unmarshal(files["operations.json"], &opsList)
	for _, o := range opsList {
		if hasNullableArray(o["output"]) {
			t.Errorf("%v output has a list that may be null", o["name"])
		}
		if hasClosed(o["output"]) {
			t.Errorf("%v output is closed to new fields", o["name"])
		}
	}
	if hasClosed(schemas) || hasClosed(evs) {
		t.Error("an output or event schema says additionalProperties false")
	}
	op := doc["paths"].(map[string]any)["/api/v1/runs"].(map[string]any)["post"].(map[string]any)
	body := op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if body["additionalProperties"] != false {
		t.Errorf("an input schema must stay closed: %v", body["additionalProperties"])
	}
}

func hasClosed(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if x["additionalProperties"] == false {
			return true
		}
		for _, c := range x {
			if hasClosed(c) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if hasClosed(c) {
				return true
			}
		}
	}
	return false
}

func hasNullableArray(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if ts, ok := x["type"].([]any); ok && len(ts) == 2 {
			s := fmt.Sprint(ts)
			if strings.Contains(s, "null") && strings.Contains(s, "array") {
				return true
			}
		}
		for _, c := range x {
			if hasNullableArray(c) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if hasNullableArray(c) {
				return true
			}
		}
	}
	return false
}
