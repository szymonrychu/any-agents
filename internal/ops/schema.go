package ops

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// ExtensibleEnum is the schema keyword of an open enum: the listed values are
// the known ones, a client must treat any other value as unknown.
const ExtensibleEnum = "x-extensible-enum"

// schemaOf is the schema of t with every type inline, as inputs use it: an
// input is read by people and models, who should not have to follow a $ref.
func (r *Registry) schemaOf(t reflect.Type) (*jsonschema.Schema, error) {
	s, err := jsonschema.ForType(t, &jsonschema.ForOptions{TypeSchemas: r.types})
	if err != nil {
		return nil, err
	}
	return s, r.addDefs(s, nil)
}

// outputSchemaOf is the schema of t where a declared component type (see
// Components) below the root is a $ref to a named definition, so the generated
// document names Run once instead of repeating it in every operation.
func (r *Registry) outputSchemaOf(t reflect.Type) (*jsonschema.Schema, error) {
	if len(r.components) == 0 {
		s, err := r.schemaOf(t)
		if err == nil {
			openOutput(s)
		}
		return s, err
	}
	with := func(skip reflect.Type) *jsonschema.ForOptions {
		types := maps.Clone(r.types)
		for _, c := range r.components {
			if c != skip {
				types[c] = &jsonschema.Schema{Ref: "#/$defs/" + c.Name()}
			}
		}
		return &jsonschema.ForOptions{TypeSchemas: types}
	}
	s, err := jsonschema.ForType(t, with(t))
	if err != nil {
		return nil, err
	}
	dropNullOnRefs(s)
	built := map[string]*jsonschema.Schema{}
	build := func(name string) (*jsonschema.Schema, error) {
		for _, c := range r.components {
			if c.Name() == name {
				return jsonschema.ForType(c, with(c))
			}
		}
		return nil, nil
	}
	if err := r.addDefs(s, func(name string) (*jsonschema.Schema, error) {
		if d, ok := built[name]; ok {
			return d, nil
		}
		d, err := build(name)
		if d != nil {
			dropNullOnRefs(d)
			built[name] = d
		}
		return d, err
	}); err != nil {
		return nil, err
	}
	openOutput(s)
	return s, nil
}

// openOutput makes a schema fit an output: a list is an array and never null
// (Invoke guarantees it), and an object may grow fields, so that a strict
// client does not break on a new one. Inputs keep both strict.
func openOutput(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if len(s.Types) == 2 && slices.Contains(s.Types, "null") && slices.Contains(s.Types, "array") {
		s.Types, s.Type = nil, "array"
	}
	if ap := s.AdditionalProperties; ap != nil && ap.Not != nil && reflect.DeepEqual(*ap.Not, jsonschema.Schema{}) {
		s.AdditionalProperties = nil
	}
	for _, p := range s.Properties {
		openOutput(p)
	}
	openOutput(s.Items)
	if s.AdditionalProperties != nil {
		openOutput(s.AdditionalProperties)
	}
	for _, d := range s.Defs {
		openOutput(d)
	}
}

// dropNullOnRefs repairs what the generator does to a pointer to a component:
// it adds "null" to the type of the $ref schema, which would then demand null.
// The pointer fields of the contract are all omitempty, so a null never occurs.
func dropNullOnRefs(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		s.Types = nil
	}
	for _, p := range s.Properties {
		dropNullOnRefs(p)
	}
	dropNullOnRefs(s.Items)
	dropNullOnRefs(s.AdditionalProperties)
}

// addDefs puts into s.Defs every definition that s refers to, transitively.
// extra builds a definition the registry does not hold by hand.
func (r *Registry) addDefs(s *jsonschema.Schema, extra func(string) (*jsonschema.Schema, error)) error {
	for {
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		added := false
		for _, name := range refNames(string(b)) {
			if _, have := s.Defs[name]; have {
				continue
			}
			d := r.defs[name]
			if d == nil && extra != nil {
				if d, err = extra(name); err != nil {
					return err
				}
			}
			if d == nil {
				continue
			}
			if s.Defs == nil {
				s.Defs = map[string]*jsonschema.Schema{}
			}
			s.Defs[name] = d
			added = true
		}
		if !added {
			return nil
		}
	}
}

func refNames(doc string) []string {
	const prefix = `"#/$defs/`
	var out []string
	for {
		i := strings.Index(doc, prefix)
		if i < 0 {
			return out
		}
		doc = doc[i+len(prefix):]
		out = append(out, doc[:strings.IndexByte(doc, '"')])
	}
}

// Components declares struct types that output schemas refer to by name
// ($defs) instead of repeating inline. A type that is its own output root stays
// inline there. Generic types are not components.
func Components(r *Registry, types ...reflect.Type) {
	r.components = append(r.components, types...)
}

// EnumOf declares T an open enum with the known values. Its schema becomes a
// string with x-extensible-enum; there is deliberately no closed "enum".
func EnumOf[T ~string](r *Registry, values ...T) {
	vs := make([]any, len(values))
	for i, v := range values {
		vs[i] = string(v)
	}
	r.types[reflect.TypeFor[T]()] = &jsonschema.Schema{Type: "string", Extra: map[string]any{ExtensibleEnum: vs}}
}

// Override replaces the generated schema of T, for types the generator cannot
// derive (recursive types).
func Override[T any](r *Registry, s *jsonschema.Schema) {
	r.types[reflect.TypeFor[T]()] = s
}

// Define adds a named schema; any schema that refers to "#/$defs/<name>" gets
// it in its $defs.
func Define(r *Registry, name string, s *jsonschema.Schema) { r.defs[name] = s }

// QueryKind reports how a schema property is carried in a query string: its
// scalar type ("string", "integer", "number" or "boolean") and whether it is a
// list of them. ok is false for objects and nested lists.
func QueryKind(s *jsonschema.Schema) (kind string, list bool, ok bool) {
	if s == nil {
		return "", false, false
	}
	if t := nonNull(s); t == "array" {
		k, _, ok := QueryKind(s.Items)
		if !ok || s.Items == nil || nonNull(s.Items) == "array" {
			return "", false, false
		}
		return k, true, true
	} else if t == "string" || t == "integer" || t == "number" || t == "boolean" {
		return t, false, true
	}
	return "", false, false
}

func nonNull(s *jsonschema.Schema) string {
	if s.Type != "" {
		return s.Type
	}
	for _, t := range s.Types {
		if t != "null" {
			return t
		}
	}
	return ""
}

func isObject(s *jsonschema.Schema) bool { return s != nil && nonNull(s) == "object" }

func limitSchema() *jsonschema.Schema {
	one, max := 1.0, float64(MaxLimit)
	return &jsonschema.Schema{
		Type: "integer", Minimum: &one, Maximum: &max, Default: json.RawMessage(fmt.Sprint(DefaultLimit)),
	}
}

// SchemaOf returns the schema of T as the registry derives it for an input or
// output: open enums, the Limit bounds and defined recursive types included.
func SchemaOf[T any](r *Registry) (*jsonschema.Schema, error) {
	return r.schemaOf(reflect.TypeFor[T]())
}

// OutputSchemaOf is the schema of T as an output or event payload: declared
// components are $refs with their definitions in $defs.
func OutputSchemaOf[T any](r *Registry) (*jsonschema.Schema, error) {
	return r.outputSchemaOf(reflect.TypeFor[T]())
}

// OutputSchemaOfType is OutputSchemaOf for a type known only at run time.
func OutputSchemaOfType(r *Registry, t reflect.Type) (*jsonschema.Schema, error) {
	return r.outputSchemaOf(t)
}
