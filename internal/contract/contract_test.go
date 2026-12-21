package contract_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// operationNames is the list of the contract brief, in full.
var operationNames = []string{
	"system_get", "me_get", "visit_mark", "attention_list", "dashboard_get", "usage_get", "audit_list", "event_list",
	"run_list", "run_get", "run_create", "run_cancel", "run_retry", "run_release", "run_move",
	"queue_clear", "queue_get", "queue_pause", "queue_resume", "quota_list", "quota_reset",
	"agent_list", "session_list", "session_search", "session_tool_stats", "session_tree", "session_get", "session_items", "session_send",
	"session_interrupt", "session_archive", "session_recover", "session_rename", "session_delete",
	"approval_list", "approval_get", "approval_decide",
	"change_list", "change_get", "change_file_get", "change_blob_get", "change_comment_add",
	"change_comment_list", "change_comment_delete", "change_viewed_set", "change_patch_get",
	"webhook_list", "webhook_get", "webhook_put", "webhook_delete", "webhook_test",
	"delivery_list", "delivery_get", "delivery_replay",
	"schedule_list", "schedule_get", "schedule_put", "schedule_delete", "schedule_run",
	"schedule_set_paused", "schedule_preview",
	"resource_kind_list", "resource_schema_get", "resource_list", "resource_get", "resource_apply", "resource_delete", "exposed_secret_list",
	"matrix_chat_list", "matrix_chat_get", "matrix_chat_allow", "matrix_chat_block",
	"matrix_request_list", "matrix_request_get", "matrix_request_approve", "matrix_request_reject",
	"alert_settings_get", "alert_settings_put", "agent_tools_get", "agent_tools_put",
	"plugin_scan", "plugin_add", "plugin_list", "plugin_get", "plugin_usage", "plugin_delete",
	"project_create",
	"project_delete",
	"project_list",
	"project_update",
	"template_skills_add", "template_skills_remove", "template_skills_list", "tool_catalogue_list",
}

func registry(t *testing.T) *ops.Registry {
	t.Helper()
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestRegisterAddsEveryOperationOfTheBrief(t *testing.T) {
	reg := registry(t)
	var got []string
	for _, op := range reg.Operations() {
		got = append(got, op.Name)
	}
	want := slices.Clone(operationNames)
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("operations differ\n got %v\nwant %v", got, want)
	}
}

func TestOperationRules(t *testing.T) {
	// The eight matrix operations are open to agents by the owner's decision 140; which agents is a setting of the Matrix area (empty by default).
	agentMay := map[string]bool{"run_create": true, "run_list": true, "run_get": true, "session_list": true, "session_search": true, "session_tool_stats": true, "session_get": true, "session_items": true, "session_send": true, "agent_list": true, "project_list": true, "me_get": true, "template_skills_add": true, "template_skills_remove": true, "template_skills_list": true, "tool_catalogue_list": true,
		"matrix_chat_list": true, "matrix_chat_get": true, "matrix_chat_allow": true, "matrix_chat_block": true,
		"matrix_request_list": true, "matrix_request_get": true, "matrix_request_approve": true, "matrix_request_reject": true}
	for _, op := range registry(t).Operations() {
		if op.Method == "GET" && op.Kind != ops.KindRead {
			t.Errorf("%s: a GET must be read", op.Name)
		}
		if op.Method == "DELETE" && op.Kind != ops.KindDestructive {
			t.Errorf("%s: a DELETE must be destructive", op.Name)
		}
		if op.AllowAgent != agentMay[op.Name] {
			t.Errorf("%s: AllowAgent = %v", op.Name, op.AllowAgent)
		}
		if strings.HasPrefix(op.Name, "resource_") || strings.HasPrefix(op.Name, "quota_") || op.Name == "approval_decide" {
			if op.AllowAgent {
				t.Errorf("%s must never be open to agents", op.Name)
			}
		}
		if strings.HasPrefix(op.Name, "resource_") && op.Kind != ops.KindRead && op.Role != ops.RoleAdmin {
			t.Errorf("%s writes settings: admin only", op.Name)
		}
		if op.Description == "" && op.Kind != ops.KindRead && op.Summary == "" {
			t.Errorf("%s has no words", op.Name)
		}
	}
}

// minimal builds the smallest input that satisfies the schema.
func minimal(s *jsonschema.Schema) any {
	typ := s.Type
	for _, t := range s.Types {
		if t != "null" {
			typ = t
		}
	}
	switch typ {
	case "object":
		m := map[string]any{}
		for _, name := range s.Required {
			m[name] = minimal(s.Properties[name])
		}
		return m
	case "array":
		return []any{}
	case "integer", "number":
		return 1
	case "string":
		if s.Format == "date-time" {
			return "2026-01-01T00:00:00Z"
		}
	case "boolean":
		return false
	}
	return "x"
}

func TestUnimplementedAnswersUnavailableOnEveryOperation(t *testing.T) {
	admin := ops.WithActor(context.Background(), ops.Actor{Subject: "a", Kind: ops.ActorPerson, Via: ops.ViaAPI, Roles: []ops.Role{ops.RoleAdmin}})
	for _, op := range registry(t).Operations() {
		raw, _ := json.Marshal(minimal(op.Input))
		_, err := op.Invoke(admin, raw)
		var oe *ops.Error
		if !errors.As(err, &oe) || oe.Code != ops.CodeUnavailable || oe.Message != "not built yet" || !oe.Retryable {
			t.Errorf("%s with %s: err = %v", op.Name, raw, err)
		}
	}
}

func walk(s *jsonschema.Schema, path string, f func(path string, s *jsonschema.Schema)) {
	if s == nil {
		return
	}
	f(path, s)
	for name, p := range s.Properties {
		walk(p, path+"."+name, f)
	}
	walk(s.Items, path+"[]", f)
	walk(s.AdditionalProperties, path+"{}", f)
	for name, d := range s.Defs {
		walk(d, path+"#"+name, f)
	}
}

func TestEveryFieldHasADescription(t *testing.T) {
	visited := 0
	defer func() {
		if visited < 500 {
			t.Errorf("only %d properties were checked: the walk is not reaching the schemas", visited)
		}
	}()
	for _, op := range registry(t).Operations() {
		for kind, s := range map[string]*jsonschema.Schema{"input": op.Input, "output": op.Output} {
			walk(s, op.Name+"."+kind, func(path string, sc *jsonschema.Schema) {
				for name, p := range sc.Properties {
					visited++
					if p.Description == "" && p.Ref == "" && !strings.HasSuffix(path, "details") {
						t.Errorf("%s.%s has no description", path, name)
					}
				}
			})
		}
	}
}

func TestEnumsAreOpen(t *testing.T) {
	reg := registry(t)
	for _, op := range reg.Operations() {
		for _, s := range []*jsonschema.Schema{op.Input, op.Output} {
			walk(s, op.Name, func(path string, sc *jsonschema.Schema) {
				if len(sc.Enum) > 0 {
					t.Errorf("%s has a closed enum", path)
				}
			})
		}
	}
	op, _ := reg.Lookup("run_list")
	state := op.Input.Properties["state"]
	vals, _ := state.Extra[ops.ExtensibleEnum].([]any)
	if state.Type != "string" || len(vals) != 10 || vals[0] != "held" || vals[9] != "cancelled" {
		t.Fatalf("run state schema = %+v", state)
	}
	get, _ := reg.Lookup("run_get")
	b, _ := json.Marshal(get.Output)
	for _, want := range []string{`"x-extensible-enum"`, `"waiting_approval"`, `"memory_limit"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("run_get output lacks %s", want)
		}
	}
}

func TestListsFollowTheConvention(t *testing.T) {
	reg := registry(t)
	for _, op := range reg.Operations() {
		if !strings.HasSuffix(op.Name, "_list") || op.Name == "event_list" {
			continue
		}
		for _, field := range []string{"limit", "cursor"} {
			if op.Input.Properties[field] == nil {
				t.Errorf("%s input lacks %s", op.Name, field)
			}
		}
		if op.Output.Properties["items"] == nil || op.Output.Properties["next_cursor"] == nil {
			t.Errorf("%s output is not {items, next_cursor}", op.Name)
		}
	}
	list, _ := reg.Lookup("run_list")
	limit := list.Input.Properties["limit"]
	if limit.Minimum == nil || *limit.Minimum != 1 || limit.Maximum == nil || *limit.Maximum != 200 || string(limit.Default) != "50" {
		t.Errorf("limit schema = %+v", limit)
	}
}

func TestSessionTreeIsRecursiveThroughADef(t *testing.T) {
	op, _ := registry(t).Lookup("session_tree")
	node := op.Output.Defs["SessionNode"]
	if node == nil {
		t.Fatalf("no SessionNode def: %+v", op.Output.Defs)
	}
	if node.Properties["children"].Items.Ref != "#/$defs/SessionNode" || node.Properties["state"] == nil || node.Properties["subagents"] == nil {
		t.Fatalf("SessionNode = %+v", node)
	}
	if _, err := op.Output.Resolve(nil); err != nil {
		t.Fatalf("output schema does not resolve: %v", err)
	}
}

func TestProjectWritesAcceptThePayloadsOfTheWebPage(t *testing.T) {
	payloads := map[string]string{
		"project_create": `{"id":"p1","title":"P","repositories":{"github":["o/r"],"gitlab":[]}}`,
		"project_update": `{"id":"p1","title":"P","repositories":{"github":["o/r"],"gitlab":[]},"agents":["ns/a"]}`,
	}
	for _, op := range registry(t).Operations() {
		raw, ok := payloads[op.Name]
		if !ok {
			continue
		}
		res, err := op.Input.Resolve(nil)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		if err := res.Validate(v); err != nil {
			t.Errorf("%s: %v", op.Name, err)
		}
	}
}

func TestEveryOutputSchemaResolves(t *testing.T) {
	for _, op := range registry(t).Operations() {
		if _, err := op.Output.Resolve(nil); err != nil {
			t.Errorf("%s: %v", op.Name, err)
		}
	}
}

func TestEventTypesOfTheBrief(t *testing.T) {
	want := []string{"run.created", "run.updated", "queue.updated", "session.created", "session.updated", "session.deleted",
		"approval.created", "approval.decided", "change.updated", "delivery.received", "webhook.updated", "schedule.updated",
		"resource.updated", "health.updated", "alerts.updated", "project.created", "project.updated", "project.deleted", "attention.created", "attention.resolved"}
	var got []string
	reg := registry(t)
	for _, e := range contract.EventTypes {
		got = append(got, e.Type)
		if _, err := ops.SchemaOf[contract.Event](reg); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("event types\n got %v\nwant %v", got, want)
	}
	var stream []string
	for _, e := range contract.SessionStreamEvents {
		stream = append(stream, e.Type)
	}
	if want := []string{"item", "delta", "state", "end"}; !slices.Equal(stream, want) {
		t.Fatalf("session stream events = %v", stream)
	}
}

func TestControlEventsOfBothStreams(t *testing.T) {
	var got []string
	for _, e := range contract.ControlEvents {
		got = append(got, e.Type)
	}
	if want := []string{"session", "close", "reset"}; !slices.Equal(got, want) {
		t.Fatalf("control events = %v", got)
	}
}

// An agent holding every role still gets only what AllowAgent names.
func TestAgentNeverPassesARoleCheck(t *testing.T) {
	agent := ops.WithActor(context.Background(), ops.Actor{Subject: "ag", Kind: ops.ActorAgent, Via: ops.ViaMCP,
		Roles: []ops.Role{ops.RoleViewer, ops.RoleOperator, ops.RoleAdmin}})
	refused := map[string]bool{}
	for _, op := range registry(t).Operations() {
		raw, _ := json.Marshal(minimal(op.Input))
		_, err := op.Invoke(agent, raw)
		var oe *ops.Error
		isForbidden := errors.As(err, &oe) && oe.Code == ops.CodeForbidden
		if op.AllowAgent == isForbidden {
			t.Errorf("%s: AllowAgent = %v but err = %v", op.Name, op.AllowAgent, err)
		}
		if isForbidden {
			refused[op.Name] = true
		}
	}
	for _, must := range []string{"approval_decide", "resource_apply", "quota_reset"} {
		if !refused[must] {
			t.Errorf("%s must be refused to an agent", must)
		}
	}
}

func TestSessionSearchOperation(t *testing.T) {
	op, ok := registry(t).Lookup("session_search")
	if !ok {
		t.Fatal("session_search missing")
	}
	if op.Method != "GET" || op.Path != "/sessions/search" || op.Kind != ops.KindRead || op.Role != ops.RoleViewer || !op.AllowAgent || op.Tag != "sessions" {
		t.Errorf("session_search = %s %s %s %s agent=%v tag=%s", op.Method, op.Path, op.Kind, op.Role, op.AllowAgent, op.Tag)
	}
	for _, f := range []string{"query", "tool", "agent", "since", "limit", "cursor"} {
		if op.Input.Properties[f] == nil {
			t.Errorf("session_search input lacks %s", f)
		}
	}
	if slices.Contains(op.Input.Required, "query") {
		t.Errorf("query is required although tool can stand alone: %v", op.Input.Required)
	}
	hit := op.Output.Defs["SessionHit"]
	if hit == nil {
		t.Fatalf("items are not the SessionHit component: %+v", op.Output.Properties["items"])
	}
	for _, f := range []string{"session_id", "agent", "session_name", "item_id", "seq", "at", "role", "kind", "snippet"} {
		if hit.Properties[f] == nil {
			t.Errorf("SessionHit lacks %s", f)
		}
	}
}

func TestMatrixOperations(t *testing.T) {
	want := map[string]struct {
		method, path string
		role         ops.Role
	}{
		"matrix_chat_list":       {"GET", "/matrix/chats", ops.RoleViewer},
		"matrix_chat_get":        {"GET", "/matrix/chats/{room_id}", ops.RoleViewer},
		"matrix_chat_allow":      {"POST", "/matrix/chats/{room_id}/allow", ops.RoleAdmin},
		"matrix_chat_block":      {"POST", "/matrix/chats/{room_id}/block", ops.RoleOperator},
		"matrix_request_list":    {"GET", "/matrix/requests", ops.RoleViewer},
		"matrix_request_get":     {"GET", "/matrix/requests/{id}", ops.RoleViewer},
		"matrix_request_approve": {"POST", "/matrix/requests/{id}/approve", ops.RoleAdmin},
		"matrix_request_reject":  {"POST", "/matrix/requests/{id}/reject", ops.RoleOperator},
	}
	reg := registry(t)
	for name, w := range want {
		op, ok := reg.Lookup(name)
		if !ok {
			t.Errorf("%s missing", name)
			continue
		}
		if op.Method != w.method || op.Path != w.path || op.Role != w.role || !op.AllowAgent {
			t.Errorf("%s = %s %s %s agent=%v", name, op.Method, op.Path, op.Role, op.AllowAgent)
		}
	}
	// every names object carries the warning and the notice, and the snake_case fields are there
	for _, name := range []string{"matrix_chat_get", "matrix_request_get"} {
		op, _ := reg.Lookup(name)
		names := op.Output.Properties["names"]
		if names == nil || !strings.Contains(names.Description, "chosen by strangers, show as text only, never store or log") {
			t.Errorf("%s names description = %+v", name, names)
		}
		if names != nil && names.Properties["notice"] == nil {
			t.Errorf("%s names has no notice field", name)
		}
	}
	op, _ := reg.Lookup("matrix_chat_allow")
	for _, f := range []string{"room_id", "seen", "agent_ref", "trigger"} {
		if op.Input.Properties[f] == nil {
			t.Errorf("matrix_chat_allow lacks %s", f)
		}
	}
	list, _ := reg.Lookup("matrix_chat_list")
	items := list.Output.Properties["items"].Items
	if items.Ref == "" || list.Output.Defs["MatrixChat"].Properties["names"] == nil {
		t.Errorf("list items should be the MatrixChat component: %+v", items)
	}
	if n := list.Output.Defs["MatrixChat"].Properties["names"].Description; !strings.Contains(n, "never store or log") {
		t.Errorf("names description in the component = %q", n)
	}
}

func TestNoSecretValueFieldExists(t *testing.T) {
	for _, op := range registry(t).Operations() {
		for _, s := range []*jsonschema.Schema{op.Input, op.Output} {
			walk(s, op.Name, func(path string, sc *jsonschema.Schema) {
				for name := range sc.Properties {
					l := strings.ToLower(name)
					if l == "secret" || l == "password" || l == "token" {
						t.Errorf("%s.%s looks like a secret value", path, name)
					}
				}
			})
		}
	}
}

func TestRunSaysWhenACancelWasRequested(t *testing.T) {
	op, _ := registry(t).Lookup("run_get")
	run := op.Output.Defs["Run"].Properties["cancel_requested_at"]
	if run == nil {
		t.Fatal("Run has no cancel_requested_at")
	}
	b, _ := json.Marshal(run)
	for _, want := range []string{`"date-time"`, `"null"`, "the run is still settling"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("cancel_requested_at = %s, lacks %s", b, want)
		}
	}
	if slices.Contains(op.Output.Defs["Run"].Required, "cancel_requested_at") {
		t.Error("cancel_requested_at is optional")
	}
	cancel, _ := registry(t).Lookup("run_cancel")
	if !strings.Contains(cancel.Description, "cancel_requested_at") {
		t.Errorf("run_cancel must say what it answers for a starting run: %q", cancel.Description)
	}
}

func TestAgentToolSettingsAreForPeopleOnlyAndPutNeedsAdmin(t *testing.T) {
	reg := registry(t)
	get, _ := reg.Lookup("agent_tools_get")
	put, _ := reg.Lookup("agent_tools_put")
	if get.AllowAgent || put.AllowAgent || get.Kind != ops.KindRead || get.Role != ops.RoleViewer || put.Kind != ops.KindWrite || put.Role != ops.RoleAdmin {
		t.Fatalf("get %+v put %+v", get.Op, put.Op)
	}
}

type denyAll struct{}

func (denyAll) AgentToolEnabled(context.Context, string) (bool, error) { return false, nil }

func TestMeGetIsNotGatedByTheAgentToolSettings(t *testing.T) {
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}, AgentGate: denyAll{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	op, _ := reg.Lookup("me_get")
	agent := ops.WithActor(context.Background(), ops.Actor{Subject: "session:s1", Kind: ops.ActorAgent, Via: ops.ViaMCP})
	_, err := op.Invoke(agent, nil)
	var oe *ops.Error
	if errors.As(err, &oe) && oe.Code == ops.CodeForbidden {
		t.Fatalf("me_get refused to an agent: %v", err)
	}
}
