package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"reflect"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// AgentGate says whether an agent may call an operation now. It is the settings layer above Op.AllowAgent.
type AgentGate interface {
	AgentToolEnabled(ctx context.Context, name string) (bool, error)
}

// Options configure a Registry.
type Options struct {
	// Auditor receives audited calls. A registry that holds a write or destructive
	// operation must have one: Add refuses the operation otherwise.
	Auditor Auditor
	// AgentGate decides which AllowAgent operations an agent may call now; nil allows them all.
	AgentGate AgentGate
	// Logger receives the causes of internal errors; nil uses slog.Default.
	Logger *slog.Logger
}

// Registry holds the operations. Build it once at start, then only read it.
type Registry struct {
	auditor Auditor
	gate    AgentGate
	log     *slog.Logger
	ops     []*Operation
	byName  map[string]*Operation
	routes  map[string]string
	// formerly maps a former operation name to the operation that lists it.
	formerly map[string]string
	errs     []error
	types    map[reflect.Type]*jsonschema.Schema
	defs     map[string]*jsonschema.Schema
	// components are the types outputs refer to by name, see Components.
	components []reflect.Type
}

// NewRegistry returns an empty registry.
func NewRegistry(o Options) *Registry {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Registry{
		auditor: o.Auditor, gate: o.AgentGate, log: o.Logger,
		byName: map[string]*Operation{}, routes: map[string]string{}, formerly: map[string]string{},
		types: map[reflect.Type]*jsonschema.Schema{
			reflect.TypeFor[Limit]():     limitSchema(),
			reflect.TypeFor[time.Time](): {Type: "string", Format: "date-time"},
		},
		defs: map[string]*jsonschema.Schema{},
	}
}

// Err reports every registration that was refused, joined; nil when all is well.
func (r *Registry) Err() error { return errors.Join(r.errs...) }

// Operations returns the operations in registration order.
func (r *Registry) Operations() []*Operation { return r.ops }

// Lookup finds an operation by name.
func (r *Registry) Lookup(name string) (*Operation, bool) {
	o, ok := r.byName[name]
	return o, ok
}

// Operation is a registered operation.
type Operation struct {
	Op
	// Input and Output are the schemas both transports and the generator use.
	Input, Output *jsonschema.Schema

	reg      *Registry
	resolved *jsonschema.Resolved
	call     func(ctx context.Context, raw []byte) (any, error)
}

// Add registers an operation. A refused registration is recorded and reported by
// Registry.Err; the operation is then not served.
func Add[In, Out any](r *Registry, op Op, h func(context.Context, In) (Out, error)) {
	o, err := build(r, op, h)
	if err != nil {
		r.errs = append(r.errs, err)
		return
	}
	r.ops = append(r.ops, o)
	r.byName[op.Name] = o
	r.routes[op.routeKey()] = op.Name
	for _, n := range op.Formerly {
		r.formerly[n] = op.Name
	}
}

func build[In, Out any](r *Registry, op Op, h func(context.Context, In) (Out, error)) (*Operation, error) {
	if err := op.validate(); err != nil {
		return nil, err
	}
	if op.Kind.audited() && r.auditor == nil {
		return nil, fmt.Errorf("%s: a %s operation needs the registry to have an Auditor", op.Name, op.Kind)
	}
	if _, dup := r.byName[op.Name]; dup {
		return nil, fmt.Errorf("duplicate name %s", op.Name)
	}
	for _, n := range op.Formerly {
		if other, dup := r.formerly[n]; dup {
			return nil, fmt.Errorf("%s: formerly name %s is already listed by %s", op.Name, n, other)
		}
	}
	if other, dup := r.routes[op.routeKey()]; dup {
		return nil, fmt.Errorf("%s: duplicate route %s %s, already served by %s", op.Name, op.Method, op.Path, other)
	}
	in, err := r.schemaOf(reflect.TypeFor[In]())
	if err != nil {
		return nil, fmt.Errorf("%s: input schema: %w", op.Name, err)
	}
	if !isObject(in) {
		return nil, fmt.Errorf("%s: input must be an object (a struct)", op.Name)
	}
	out, err := r.outputSchemaOf(reflect.TypeFor[Out]())
	if err != nil {
		return nil, fmt.Errorf("%s: output schema: %w", op.Name, err)
	}
	if err := checkParams(op, in); err != nil {
		return nil, err
	}
	resolved, err := in.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("%s: resolve input schema: %w", op.Name, err)
	}
	return &Operation{Op: op, Input: in, Output: out, reg: r, resolved: resolved,
		call: func(ctx context.Context, raw []byte) (any, error) {
			var v In
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			// A number inside a free-form object keeps its digits: as float64 an integer above 2^53 changes.
			dec.UseNumber()
			if err := dec.Decode(&v); err != nil {
				return nil, Invalid("input: %v", err)
			}
			return h(ctx, v)
		}}, nil
}

func checkParams(op Op, in *jsonschema.Schema) error {
	params := map[string]bool{}
	for _, p := range op.PathParams() {
		params[p] = true
		s, ok := in.Properties[p]
		if !ok {
			return fmt.Errorf("%s: path parameter {%s} is not an input field", op.Name, p)
		}
		if kind, list, ok := QueryKind(s); !ok || list || (kind != "string" && kind != "integer") {
			return fmt.Errorf("%s: path parameter {%s} must be a string or integer field", op.Name, p)
		}
	}
	if op.Method == "GET" || op.Method == "DELETE" {
		for name, s := range in.Properties {
			if params[name] {
				continue
			}
			if _, _, ok := QueryKind(s); !ok {
				return fmt.Errorf("%s: input field %q cannot go in a query string: %s takes only scalars and lists of scalars", op.Name, name, op.Method)
			}
		}
	}
	return nil
}

// Invoke is the one wrapper both transports call. It checks that there is an
// actor and that its role allows the operation, validates raw (a JSON object,
// empty means {}) against the input schema, runs the handler, audits writes and
// destructive calls (refused ones too) and returns the output or an *Error.
func (o *Operation) Invoke(ctx context.Context, raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	var input map[string]any
	parsed := json.Unmarshal(raw, &input) == nil && input != nil

	actor, hasActor := ActorFrom(ctx)
	finish := func(outcome Outcome, e *Error) {
		if !o.Kind.audited() || o.reg.auditor == nil {
			return
		}
		entry := AuditEntry{At: time.Now().UTC(), Actor: actor, Operation: o.Name, Kind: o.Kind, Outcome: outcome}
		if e != nil {
			entry.Code = e.Code
		}
		if parsed {
			entry.Target = o.target(input)
			entry.Input, _ = json.Marshal(Redact(input))
		} else {
			entry.Target = o.Path
		}
		o.reg.auditor.Record(ctx, entry)
	}

	if !hasActor {
		e := Unauthenticated("no authenticated actor")
		finish(OutcomeRefused, e)
		return nil, e
	}
	if !actor.Allows(o.Op) {
		e := Forbidden("%s needs the %s role", o.Name, o.Role)
		if actor.Kind == ActorAgent {
			e = Forbidden("agents may not call %s", o.Name)
		}
		finish(OutcomeRefused, e)
		return nil, e
	}
	if actor.Kind == ActorAgent && o.reg.gate != nil && !o.AgentUngated {
		on, err := o.reg.gate.AgentToolEnabled(ctx, o.Name)
		if err != nil {
			o.reg.log.ErrorContext(ctx, "reading the agent tool settings failed", "operation", o.Name, "error", err)
			e := Unavailable("the agent tool settings cannot be read")
			finish(OutcomeError, e)
			return nil, e
		}
		if !on {
			e := Forbidden("agents may not call %s: disabled in settings", o.Name)
			finish(OutcomeRefused, e)
			return nil, e
		}
	}
	if !parsed {
		e := Invalid("input must be a JSON object")
		finish(OutcomeError, e)
		return nil, e
	}
	if err := o.resolved.Validate(input); err != nil {
		e := Invalid("%v", err)
		finish(OutcomeError, e)
		return nil, e
	}
	out, err := o.call(ctx, raw)
	if err != nil {
		e, cause := FromError(err)
		if cause != nil {
			o.reg.log.ErrorContext(ctx, "operation failed", "operation", o.Name, "error", cause)
		}
		finish(OutcomeError, e)
		return nil, e
	}
	finish(OutcomeOK, nil)
	return nonNilLists(out), nil
}

// target renders the path with the input's values: /runs/r1/cancel.
func (o *Operation) target(input map[string]any) string {
	return pathParam.ReplaceAllStringFunc(o.Path, func(m string) string {
		return url.PathEscape(fmt.Sprint(input[m[1:len(m)-1]]))
	})
}
