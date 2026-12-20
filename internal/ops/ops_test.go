package ops_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/ops"
)

type getIn struct {
	ID string `json:"id" jsonschema:"the run id"`
}

type listIn struct {
	ops.Page
	State string `json:"state,omitempty" jsonschema:"filter by state"`
}

type createIn struct {
	Agent  string `json:"agent"`
	Prompt string `json:"prompt"`
	Token  string `json:"token,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type item struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

type recorder struct {
	mu      sync.Mutex
	entries []ops.AuditEntry
}

func (r *recorder) Record(_ context.Context, e ops.AuditEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
}

func (r *recorder) all() []ops.AuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ops.AuditEntry(nil), r.entries...)
}

func person(roles ...ops.Role) context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: "u1", Name: "Una", Kind: ops.ActorPerson, Via: ops.ViaAPI, Roles: roles})
}

func newReg(t *testing.T) (*ops.Registry, *recorder) {
	t.Helper()
	rec := &recorder{}
	r := ops.NewRegistry(ops.Options{Auditor: rec})
	ops.Add(r, ops.Op{Name: "run_get", Summary: "Get a run", Method: "GET", Path: "/runs/{id}", Kind: ops.KindRead, Role: ops.RoleViewer, Tag: "runs"},
		func(_ context.Context, in getIn) (item, error) {
			if in.ID == "missing" {
				return item{}, ops.NotFound("run %s not found", in.ID)
			}
			return item{ID: in.ID}, nil
		})
	ops.Add(r, ops.Op{Name: "run_list", Summary: "List runs", Method: "GET", Path: "/runs", Kind: ops.KindRead, Role: ops.RoleViewer, Tag: "runs"},
		func(_ context.Context, in listIn) (ops.List[item], error) {
			return ops.List[item]{Items: []item{{ID: in.State + "-" + string(rune('0'+in.Limit.Or(50)/10))}}}, nil
		})
	ops.Add(r, ops.Op{Name: "run_create", Summary: "Create a run", Method: "POST", Path: "/runs", Kind: ops.KindWrite, Role: ops.RoleOperator, AllowAgent: true, Tag: "runs"},
		func(_ context.Context, in createIn) (item, error) { return item{ID: in.Agent}, nil })
	ops.Add(r, ops.Op{Name: "run_delete", Summary: "Delete a run", Method: "DELETE", Path: "/runs/{id}", Kind: ops.KindDestructive, Role: ops.RoleAdmin, Tag: "runs"},
		func(_ context.Context, in getIn) (item, error) {
			return item{}, errors.New("db password=hunter2 unreachable")
		})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return r, rec
}

func TestRegistrationRejectsBadOperations(t *testing.T) {
	h := func(_ context.Context, in getIn) (item, error) { return item{}, nil }
	good := ops.Op{Name: "thing_get", Summary: "s", Method: "GET", Path: "/things/{id}", Kind: ops.KindRead, Role: ops.RoleViewer, Tag: "t"}
	with := func(f func(*ops.Op)) ops.Op { o := good; f(&o); return o }
	cases := []struct {
		name string
		op   ops.Op
		want string
	}{
		{"name not snake_case", with(func(o *ops.Op) { o.Name = "ThingGet" }), "snake_case"},
		{"name with dash", with(func(o *ops.Op) { o.Name = "thing-get" }), "snake_case"},
		{"empty summary", with(func(o *ops.Op) { o.Summary = "" }), "summary"},
		{"bad method", with(func(o *ops.Op) { o.Method = "TRACE" }), "method"},
		{"path without slash", with(func(o *ops.Op) { o.Path = "things/{id}" }), "path"},
		{"unknown kind", with(func(o *ops.Op) { o.Kind = "peek" }), "kind"},
		{"formerly name is not snake_case", with(func(o *ops.Op) { o.Formerly = []string{"Old-Name"} }), "formerly"},
		{"unknown role", with(func(o *ops.Op) { o.Role = "root" }), "role"},
		{"path parameter is not an input field", with(func(o *ops.Op) { o.Path = "/things/{thing}" }), "thing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
			ops.Add(r, c.op, h)
			err := r.Err()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Err() = %v, want mention of %q", err, c.want)
			}
		})
	}

	t.Run("unique name", func(t *testing.T) {
		r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(r, good, h)
		ops.Add(r, with(func(o *ops.Op) { o.Path = "/other/{id}" }), h)
		if err := r.Err(); err == nil || !strings.Contains(err.Error(), "duplicate name") {
			t.Fatalf("Err() = %v", err)
		}
	})
	t.Run("unique formerly", func(t *testing.T) {
		r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(r, with(func(o *ops.Op) { o.Formerly = []string{"old_thing"} }), h)
		ops.Add(r, with(func(o *ops.Op) { o.Name = "thing_other"; o.Path = "/other/{id}"; o.Formerly = []string{"old_thing"} }), h)
		if err := r.Err(); err == nil || !strings.Contains(err.Error(), "old_thing") {
			t.Fatalf("Err() = %v", err)
		}
	})
	t.Run("unique method and path, parameter names do not matter", func(t *testing.T) {
		type nameIn struct {
			Name string `json:"name"`
		}
		r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(r, good, h)
		ops.Add(r, ops.Op{Name: "thing_other", Summary: "s", Method: "GET", Path: "/things/{name}", Kind: ops.KindRead, Role: ops.RoleViewer},
			func(_ context.Context, in nameIn) (item, error) { return item{}, nil })
		if err := r.Err(); err == nil || !strings.Contains(err.Error(), "duplicate route") {
			t.Fatalf("Err() = %v", err)
		}
	})
	t.Run("GET input must be query-encodable", func(t *testing.T) {
		type nested struct {
			ID     string         `json:"id"`
			Filter map[string]any `json:"filter,omitempty"`
		}
		r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(r, good, func(_ context.Context, in nested) (item, error) { return item{}, nil })
		if err := r.Err(); err == nil || !strings.Contains(err.Error(), "query") {
			t.Fatalf("Err() = %v", err)
		}
	})
	t.Run("GET input with scalar and array-of-scalar fields is fine", func(t *testing.T) {
		type okIn struct {
			ID     string   `json:"id"`
			Topics []string `json:"topics,omitempty"`
			Wait   int      `json:"wait,omitempty"`
			Force  bool     `json:"force,omitempty"`
		}
		r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(r, good, func(_ context.Context, in okIn) (item, error) { return item{}, nil })
		if err := r.Err(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvokeReturnsTheHandlerResult(t *testing.T) {
	r, _ := newReg(t)
	op, _ := r.Lookup("run_get")
	out, err := op.Invoke(person(ops.RoleViewer), json.RawMessage(`{"id":"r1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := out.(item); got.ID != "r1" {
		t.Fatalf("out = %+v", got)
	}
}

func TestInvokeRejectsBadInput(t *testing.T) {
	r, _ := newReg(t)
	get, _ := r.Lookup("run_get")
	list, _ := r.Lookup("run_list")
	for name, c := range map[string]struct {
		op  *ops.Operation
		raw string
	}{
		"unknown field":     {get, `{"id":"r1","extra":1}`},
		"missing required":  {get, `{}`},
		"wrong type":        {get, `{"id":5}`},
		"not an object":     {get, `[1]`},
		"not json":          {get, `{`},
		"limit below range": {list, `{"limit":0}`},
		"limit above range": {list, `{"limit":201}`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.op.Invoke(person(ops.RoleViewer), json.RawMessage(c.raw))
			var oe *ops.Error
			if !errors.As(err, &oe) || oe.Code != ops.CodeInvalid {
				t.Fatalf("err = %v, want invalid", err)
			}
		})
	}
}

func TestInvokeAppliesTheListDefault(t *testing.T) {
	r, _ := newReg(t)
	list, _ := r.Lookup("run_list")
	out, err := list.Invoke(person(ops.RoleViewer), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.(ops.List[item]).Items[0].ID; got != "-5" {
		t.Fatalf("item = %q (limit default 50 expected)", got)
	}
}

func TestHandlerErrorsKeepTheirCodeAndHideTheRest(t *testing.T) {
	r, _ := newReg(t)
	get, _ := r.Lookup("run_get")
	_, err := get.Invoke(person(ops.RoleViewer), json.RawMessage(`{"id":"missing"}`))
	var oe *ops.Error
	if !errors.As(err, &oe) || oe.Code != ops.CodeNotFound || oe.Message != "run missing not found" {
		t.Fatalf("err = %#v", err)
	}
	del, _ := r.Lookup("run_delete")
	_, err = del.Invoke(person(ops.RoleAdmin), json.RawMessage(`{"id":"x"}`))
	if !errors.As(err, &oe) || oe.Code != ops.CodeInternal || strings.Contains(oe.Message, "hunter2") {
		t.Fatalf("plain errors must become a generic internal error, got %#v", err)
	}
}

func TestRoleCheckIsOneWrapper(t *testing.T) {
	r, _ := newReg(t)
	create, _ := r.Lookup("run_create")
	del, _ := r.Lookup("run_delete")
	in := json.RawMessage(`{"agent":"a","prompt":"p"}`)
	agent := ops.WithActor(context.Background(), ops.Actor{Subject: "ag", Kind: ops.ActorAgent, Via: ops.ViaMCP})
	cases := []struct {
		name string
		op   *ops.Operation
		ctx  context.Context
		code ops.Code
	}{
		{"viewer cannot write", create, person(ops.RoleViewer), ops.CodeForbidden},
		{"operator can write", create, person(ops.RoleOperator), ""},
		{"admin can write", create, person(ops.RoleAdmin), ""},
		{"operator cannot destroy", del, person(ops.RoleOperator), ops.CodeForbidden},
		{"agent may call an allow-listed operation", create, agent, ""},
		{"agent may not call another", del, agent, ops.CodeForbidden},
		{"no actor is unauthenticated", create, context.Background(), ops.CodeUnauthenticated},
		{"actor without roles is forbidden", create, person(), ops.CodeForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw := in
			if c.op == del {
				raw = json.RawMessage(`{"id":"x"}`)
			}
			_, err := c.op.Invoke(c.ctx, raw)
			var oe *ops.Error
			switch {
			case c.code == "" && err != nil:
				t.Fatalf("unexpected error %v", err)
			case c.code != "" && (!errors.As(err, &oe) || oe.Code != c.code):
				t.Fatalf("err = %v, want %s", err, c.code)
			}
		})
	}
}

func TestAuditCoversWritesDestructivesAndRefusals(t *testing.T) {
	r, rec := newReg(t)
	get, _ := r.Lookup("run_get")
	create, _ := r.Lookup("run_create")
	del, _ := r.Lookup("run_delete")

	_, _ = get.Invoke(person(ops.RoleViewer), json.RawMessage(`{"id":"r1"}`))
	if n := len(rec.all()); n != 0 {
		t.Fatalf("a successful read must not be audited, got %d entries", n)
	}

	ctx := person(ops.RoleOperator)
	_, _ = create.Invoke(ctx, json.RawMessage(`{"agent":"a","prompt":"p","token":"s3cret","reason":"because"}`))
	_, _ = del.Invoke(ctx, json.RawMessage(`{"id":"r9"}`)) // refused: operator is not admin
	_, _ = del.Invoke(person(ops.RoleAdmin), json.RawMessage(`{"id":"r9"}`))
	_, _ = create.Invoke(ctx, json.RawMessage(`{"agent":"a"}`)) // invalid input

	es := rec.all()
	if len(es) != 4 {
		t.Fatalf("entries = %d: %+v", len(es), es)
	}
	ok, refused, failed, invalid := es[0], es[1], es[2], es[3]
	if ok.Operation != "run_create" || ok.Outcome != ops.OutcomeOK || ok.Actor.Subject != "u1" || ok.Kind != ops.KindWrite || ok.Target != "/runs" || ok.At.IsZero() {
		t.Errorf("ok entry = %+v", ok)
	}
	if strings.Contains(string(ok.Input), "s3cret") || strings.Contains(string(ok.Input), "token") || !strings.Contains(string(ok.Input), "because") {
		t.Errorf("input must drop secret-looking fields and keep the rest: %s", ok.Input)
	}
	if refused.Outcome != ops.OutcomeRefused || refused.Code != ops.CodeForbidden || refused.Target != "/runs/r9" {
		t.Errorf("refused entry = %+v", refused)
	}
	if failed.Outcome != ops.OutcomeError || failed.Code != ops.CodeInternal {
		t.Errorf("failed entry = %+v", failed)
	}
	if invalid.Outcome != ops.OutcomeError || invalid.Code != ops.CodeInvalid {
		t.Errorf("invalid entry = %+v", invalid)
	}
}

func TestRedactDropsSecretLookingFieldsAtAnyDepth(t *testing.T) {
	in := map[string]any{
		"name": "x", "api_key": "k", "Password": "p",
		"nested":          map[string]any{"client_secret": "s", "keep": 1, "list": []any{map[string]any{"bearer_token": "t", "ok": true}}},
		"idempotency_key": "abc",
	}
	got, _ := json.Marshal(ops.Redact(in))
	want := `{"idempotency_key":"abc","name":"x","nested":{"keep":1,"list":[{"ok":true}]}}`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestRedactDropsNamesAndSeen(t *testing.T) {
	in := map[string]any{"room_id": "!a:b", "seen": "tok", "names": map[string]any{"title": "stranger"},
		"nested": []any{map[string]any{"seen": "x", "unseen_count": 2}}}
	got, _ := json.Marshal(ops.Redact(in))
	want := `{"nested":[{"unseen_count":2}],"room_id":"!a:b"}`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestErrorCodesMapToHTTPStatuses(t *testing.T) {
	want := map[ops.Code]int{
		ops.CodeInvalid: 400, ops.CodeUnauthenticated: 401, ops.CodeForbidden: 403, ops.CodeNotFound: 404,
		ops.CodeConflict: 409, ops.CodeManagedByCode: 409, ops.CodePreconditionFailed: 412,
		ops.CodeLimitReached: 429, ops.CodeUnavailable: 503, ops.CodeInternal: 500,
	}
	for code, status := range want {
		if got := (&ops.Error{Code: code}).HTTPStatus(); got != status {
			t.Errorf("%s -> %d, want %d", code, got, status)
		}
	}
	if got := (&ops.Error{Code: "mystery"}).HTTPStatus(); got != http.StatusInternalServerError {
		t.Errorf("unknown code -> %d", got)
	}
}

func TestErrorWireShape(t *testing.T) {
	e := ops.Conflict("stale version", map[string]any{"id": "r1"})
	b, _ := json.Marshal(ops.Envelope(e))
	want := `{"error":{"code":"conflict","message":"stale version","details":{"current":{"id":"r1"}},"retryable":false}}`
	if string(b) != want {
		t.Fatalf("got %s\nwant %s", b, want)
	}
	if !ops.Unavailable("down").Retryable || ops.Invalid("x").Retryable {
		t.Fatal("unavailable is retryable, invalid is not")
	}
}

func TestSchemaServesBothSides(t *testing.T) {
	r, _ := newReg(t)
	list, _ := r.Lookup("run_list")
	b, _ := json.Marshal(list.Input)
	for _, want := range []string{`"limit"`, `"minimum":1`, `"maximum":200`, `"default":50`, `"cursor"`, `"filter by state"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("input schema lacks %s: %s", want, b)
		}
	}
	if !strings.Contains(string(mustJSON(t, list.Output)), `"next_cursor"`) {
		t.Errorf("output schema lacks next_cursor")
	}
}

func TestExtensibleEnum(t *testing.T) {
	type state string
	type in struct {
		State state `json:"state,omitempty"`
	}
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.EnumOf[state](r, "idle", "working")
	ops.Add(r, ops.Op{Name: "x_list", Summary: "s", Method: "GET", Path: "/x", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, in in) (item, error) { return item{}, nil })
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	op, _ := r.Lookup("x_list")
	s := string(mustJSON(t, op.Input))
	if !strings.Contains(s, `"x-extensible-enum":["idle","working"]`) || strings.Contains(s, `"enum"`) {
		t.Fatalf("schema = %s", s)
	}
	// an unknown value is accepted: enums are open
	if _, err := op.Invoke(person(ops.RoleViewer), json.RawMessage(`{"state":"from-the-future"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestActorContext(t *testing.T) {
	if _, ok := ops.ActorFrom(context.Background()); ok {
		t.Fatal("empty context has an actor")
	}
	a, ok := ops.ActorFrom(person(ops.RoleAdmin))
	if !ok || a.Subject != "u1" {
		t.Fatalf("actor = %+v %v", a, ok)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTimesAreRFC3339Strings(t *testing.T) {
	type in struct {
		At time.Time `json:"at"`
	}
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "x_get", Summary: "s", Method: "GET", Path: "/x", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, in in) (item, error) { return item{}, nil })
	op, _ := r.Lookup("x_get")
	if s := string(mustJSON(t, op.Input)); !strings.Contains(s, `"at":{"type":"string","format":"date-time"}`) {
		t.Fatalf("schema = %s", s)
	}
}

type owner struct {
	Name string `json:"name" jsonschema:"owner name"`
}

type doc struct {
	Title string `json:"title" jsonschema:"title"`
	Owner *owner `json:"owner,omitempty" jsonschema:"who owns it"`
	Other owner  `json:"other" jsonschema:"someone else"`
}

func TestComponentsAreRefsInOutputsOnly(t *testing.T) {
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Components(r, reflect.TypeFor[owner](), reflect.TypeFor[doc]())
	ops.Add(r, ops.Op{Name: "doc_put", Summary: "s", Method: "POST", Path: "/docs", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(_ context.Context, in doc) (doc, error) { return in, nil })
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	op, _ := r.Lookup("doc_put")
	in, out := string(mustJSON(t, op.Input)), string(mustJSON(t, op.Output))
	if strings.Contains(in, "$ref") || strings.Contains(in, "$defs") {
		t.Errorf("an input stays inline: %s", in)
	}
	if !strings.Contains(out, `"title"`) || strings.Contains(out, `"$ref":"#/$defs/doc"`) {
		t.Errorf("the output root stays inline: %s", out)
	}
	if got := strings.Count(out, `"$ref":"#/$defs/owner"`); got != 2 {
		t.Errorf("owner is a ref in both fields, got %d: %s", got, out)
	}
	if strings.Contains(out, `"type":["null"]`) {
		t.Errorf("a pointer to a component must not demand null: %s", out)
	}
	if !strings.Contains(out, `"$defs":{"owner":{`) {
		t.Errorf("the definition is missing: %s", out)
	}
}

type leaf struct {
	Tags []string `json:"tags" jsonschema:"tags"`
}

type tree struct {
	Items  []leaf          `json:"items" jsonschema:"items"`
	ByName map[string]leaf `json:"by_name" jsonschema:"by name"`
	Ptr    *leaf           `json:"ptr,omitempty" jsonschema:"ptr"`
	Any    any             `json:"any,omitempty" jsonschema:"any"`
}

func treeReg(t *testing.T) *ops.Registry {
	t.Helper()
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "tree_get", Summary: "s", Method: "GET", Path: "/tree", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, _ struct{}) (tree, error) {
			return tree{Items: []leaf{{}, {Tags: []string{"a"}}}, ByName: map[string]leaf{"x": {}}, Ptr: &leaf{}, Any: map[string]any{"l": leaf{}}}, nil
		})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestOutputListsAreNeverNull(t *testing.T) {
	op, _ := treeReg(t).Lookup("tree_get")
	out, err := op.Invoke(person(ops.RoleViewer), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	want := `{"items":[{"tags":[]},{"tags":["a"]}],"by_name":{"x":{"tags":[]}},"ptr":{"tags":[]},"any":{"l":{"tags":[]}}}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}

func TestOutputSchemasAreArraysAndOpen(t *testing.T) {
	op, _ := treeReg(t).Lookup("tree_get")
	out := string(mustJSON(t, op.Output))
	if strings.Contains(out, `"type":["null","array"]`) || strings.Contains(out, `"additionalProperties":false`) {
		t.Errorf("output schema must say array and stay open to new fields: %s", out)
	}
	type in struct {
		A string `json:"a"`
	}
	r := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	ops.Add(r, ops.Op{Name: "x_get", Summary: "s", Method: "GET", Path: "/x", Kind: ops.KindRead, Role: ops.RoleViewer},
		func(_ context.Context, in in) (tree, error) { return tree{}, nil })
	x, _ := r.Lookup("x_get")
	if !strings.Contains(string(mustJSON(t, x.Input)), `"additionalProperties":false`) {
		t.Error("input schemas stay closed")
	}
}

func TestWriteOperationsNeedAnAuditor(t *testing.T) {
	h := func(_ context.Context, in getIn) (item, error) { return item{}, nil }
	write := ops.Op{Name: "thing_poke", Summary: "s", Method: "POST", Path: "/things/{id}/poke", Kind: ops.KindWrite, Role: ops.RoleOperator}
	destructive := ops.Op{Name: "thing_drop", Summary: "s", Method: "DELETE", Path: "/things/{id}", Kind: ops.KindDestructive, Role: ops.RoleAdmin}
	read := ops.Op{Name: "thing_get", Summary: "s", Method: "GET", Path: "/things/{id}", Kind: ops.KindRead, Role: ops.RoleViewer}

	for _, op := range []ops.Op{write, destructive} {
		r := ops.NewRegistry(ops.Options{})
		ops.Add(r, op, h)
		if err := r.Err(); err == nil || !strings.Contains(err.Error(), "Auditor") {
			t.Errorf("%s without an Auditor: Err() = %v", op.Name, err)
		}
		if _, ok := r.Lookup(op.Name); ok {
			t.Errorf("%s was registered without an Auditor", op.Name)
		}
		r = ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
		ops.Add(r, op, h)
		if err := r.Err(); err != nil {
			t.Errorf("%s with an Auditor: %v", op.Name, err)
		}
	}
	r := ops.NewRegistry(ops.Options{})
	ops.Add(r, read, h)
	if err := r.Err(); err != nil {
		t.Errorf("a read-only registry needs no Auditor: %v", err)
	}
}

func TestSlogAuditorLogsTheCallWithoutSecrets(t *testing.T) {
	var buf bytes.Buffer
	r := ops.NewRegistry(ops.Options{Auditor: ops.NewSlogAuditor(slog.New(slog.NewTextHandler(&buf, nil)))})
	ops.Add(r, ops.Op{Name: "run_create", Summary: "s", Method: "POST", Path: "/runs", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(_ context.Context, in createIn) (item, error) { return item{ID: in.Agent}, nil })
	op, _ := r.Lookup("run_create")
	if _, err := op.Invoke(person(ops.RoleOperator), json.RawMessage(`{"agent":"a","prompt":"p","token":"s3cret"}`)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"audit", "operation=run_create", "outcome=ok", "actor=u1", "target=/runs"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "s3cret") {
		t.Errorf("a secret reached the log: %s", out)
	}
}

func TestSlogAuditorShowsPersonAndHelper(t *testing.T) {
	var buf bytes.Buffer
	r := ops.NewRegistry(ops.Options{Auditor: ops.NewSlogAuditor(slog.New(slog.NewTextHandler(&buf, nil)))})
	ops.Add(r, ops.Op{Name: "run_create", Summary: "s", Method: "POST", Path: "/runs", Kind: ops.KindWrite, Role: ops.RoleOperator},
		func(_ context.Context, in createIn) (item, error) { return item{ID: in.Agent}, nil })
	op, _ := r.Lookup("run_create")
	helper := ops.Actor{Subject: "u1", Kind: ops.ActorHelper, Via: ops.ViaMCP, Client: "claude-code", Roles: []ops.Role{ops.RoleOperator}}
	if _, err := op.Invoke(ops.WithActor(context.Background(), helper), json.RawMessage(`{"agent":"a","prompt":"p"}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"actor=u1", "actor_kind=helper", "via=mcp", "client=claude-code"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log lacks %q: %s", want, buf.String())
		}
	}
}

func TestAnActorPrintsNoCredential(t *testing.T) {
	a := ops.Actor{Subject: "u1", Credential: actorcred.New("canary-9f3a")}
	if s := fmt.Sprintf("%v %+v %#v", a, a, a); strings.Contains(s, "canary-9f3a") {
		t.Fatalf("credential printed: %s", s)
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "canary-9f3a") || strings.Contains(string(b), "credential") {
		t.Fatalf("credential marshalled: %s", b)
	}
}

type agentGate map[string]bool

func (g agentGate) AgentToolEnabled(_ context.Context, name string) (bool, error) {
	return g[name], nil
}

func TestAgentGateRefusesADisabledOperationOnlyForAgents(t *testing.T) {
	r := ops.NewRegistry(ops.Options{Auditor: &recorder{}, AgentGate: agentGate{"run_get": true}})
	ops.Add(r, ops.Op{Name: "run_get", Summary: "Get a run", Method: "GET", Path: "/runs/{id}", Kind: ops.KindRead, Role: ops.RoleViewer, AllowAgent: true, Tag: "runs"},
		func(_ context.Context, in getIn) (item, error) { return item{ID: in.ID}, nil })
	ops.Add(r, ops.Op{Name: "run_list", Summary: "List runs", Method: "GET", Path: "/runs", Kind: ops.KindRead, Role: ops.RoleViewer, AllowAgent: true, Tag: "runs"},
		func(_ context.Context, _ listIn) (ops.List[item], error) { return ops.List[item]{}, nil })
	agent := ops.WithActor(context.Background(), ops.Actor{Subject: "a", Kind: ops.ActorAgent, Via: ops.ViaMCP})
	get, _ := r.Lookup("run_get")
	list, _ := r.Lookup("run_list")

	if _, err := get.Invoke(agent, []byte(`{"id":"r1"}`)); err != nil {
		t.Fatalf("an enabled operation: %v", err)
	}
	_, err := list.Invoke(agent, nil)
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeForbidden || !strings.Contains(e.Message, "agents may not call run_list: disabled in settings") {
		t.Fatalf("a disabled operation: %v", err)
	}
	if _, err := list.Invoke(person(ops.RoleViewer), nil); err != nil {
		t.Fatalf("a person is not gated: %v", err)
	}
}
