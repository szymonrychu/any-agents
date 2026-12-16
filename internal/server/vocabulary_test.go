package server_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// consts returns the string values of the constants of one named type in a
// package directory, read from the source so that no list is kept by hand.
func consts(t *testing.T, dir, typeName string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				id, ok := vs.Type.(*ast.Ident)
				if !ok || id.Name != typeName || len(vs.Values) != 1 {
					continue
				}
				if lit, ok := vs.Values[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					out = append(out, v)
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("no constants of type %s in internal/%s", typeName, dir)
	}
	slices.Sort(out)
	return out
}

// openEnum returns the known values of a property of a schema.
func openEnum(t *testing.T, s *jsonschema.Schema, property string) []string {
	t.Helper()
	p := s.Properties[property]
	if p == nil {
		t.Fatalf("no property %s", property)
	}
	vals, _ := p.Extra[ops.ExtensibleEnum].([]any)
	var out []string
	for _, v := range vals {
		out = append(out, v.(string))
	}
	if len(out) == 0 {
		t.Fatalf("%s is not an open enum: %+v", property, p)
	}
	slices.Sort(out)
	return out
}

func contractSchemas(t *testing.T) (run, session *jsonschema.Schema, defs map[string]*jsonschema.Schema) {
	t.Helper()
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, contract.Unimplemented{}); err != nil {
		t.Fatal(err)
	}
	get, _ := reg.Lookup("run_get")
	sess, _ := reg.Lookup("session_get")
	return get.Output.Defs["Run"], sess.Output, get.Output.Defs
}

// The queue and the contract each name the states, wait reasons and causes of a
// run. They are one vocabulary: a difference is a bug on one side.
func TestQueueAndContractSpeakTheSameRunVocabulary(t *testing.T) {
	run, _, defs := contractSchemas(t)
	for name, c := range map[string]struct {
		queue    []string
		contract []string
	}{
		"run states":   {consts(t, "queue", "State"), openEnum(t, run, "state")},
		"wait reasons": {consts(t, "queue", "WaitCode"), openEnum(t, defs["WaitReason"], "code")},
		"causes":       {consts(t, "queue", "Cause"), openEnum(t, defs["Outcome"], "cause")},
	} {
		if !slices.Equal(c.queue, c.contract) {
			t.Errorf("%s differ\n queue    %v\n contract %v", name, c.queue, c.contract)
		}
	}
}

// sessionStateSources says, for every state of a session in the contract, which
// kagent turn states (internal/kagent State) and actor states (ActorState) it is
// derived from. A state of the contract with no source is the console's own.
// Where the names differ the difference is on purpose: kagent speaks of tasks
// (A2A) and actors, the console of what a person sees in a session.
var sessionStateSources = map[string]struct{ turns, actors []string }{
	"idle":             {[]string{"completed", "canceled"}, []string{"suspended", "suspending"}},
	"working":          {[]string{"submitted", "working"}, []string{"running", "resuming", "reverting"}},
	"waiting_input":    {[]string{"input_required", "auth_required"}, nil},
	"waiting_approval": {nil, nil}, // the console's own: approvals live in the console
	"stalled":          {nil, nil}, // the console's own: a working turn that went silent
	"crashed":          {nil, []string{"crashed"}},
	"failed":           {[]string{"failed", "rejected"}, nil},
	"deleted":          {nil, []string{"deleting"}},
}

func TestSessionStatesMapEveryStateOfKagent(t *testing.T) {
	_, session, _ := contractSchemas(t)
	states := openEnum(t, session, "state")
	if want := slices.Sorted(maps.Keys(sessionStateSources)); !slices.Equal(states, want) {
		t.Fatalf("the mapping and the contract differ\n mapping  %v\n contract %v", want, states)
	}
	turns, actors := map[string]bool{}, map[string]bool{}
	for _, m := range sessionStateSources {
		for _, s := range m.turns {
			turns[s] = true
		}
		for _, s := range m.actors {
			actors[s] = true
		}
	}
	// "unknown" is the client's word for a value it does not know, not a state.
	for _, s := range consts(t, "kagent", "State") {
		if s != "unknown" && !turns[s] {
			t.Errorf("kagent turn state %q is not mapped to a session state", s)
		}
	}
	for _, s := range consts(t, "kagent", "ActorState") {
		if s != "unknown" && !actors[s] {
			t.Errorf("kagent actor state %q is not mapped to a session state", s)
		}
	}
	known := func(dir, typeName string) map[string]bool {
		m := map[string]bool{}
		for _, s := range consts(t, dir, typeName) {
			m[s] = true
		}
		return m
	}
	kt, ka := known("kagent", "State"), known("kagent", "ActorState")
	for state, m := range sessionStateSources {
		for _, s := range m.turns {
			if !kt[s] {
				t.Errorf("%s maps from %q, which kagent has no turn state for", state, s)
			}
		}
		for _, s := range m.actors {
			if !ka[s] {
				t.Errorf("%s maps from %q, which kagent has no actor state for", state, s)
			}
		}
	}
}
