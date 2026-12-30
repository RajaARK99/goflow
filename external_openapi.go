package goflow

import (
	stdjson "encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/internal/regexsyntax"
	"github.com/RajaARK99/goflow/z"
)

// externalSchema returns the JSON Schema of another library in a form that
// can be part of an OpenAPI document: its definitions become components whose
// names start with name.
func (g *generator) externalSchema(op *operation, s ExternalSchema, name string) map[string]any {
	raw, limitations, err := s.JSONSchema()
	var root map[string]any
	if err == nil {
		err = stdjson.Unmarshal(raw, &root)
	}
	if err != nil {
		g.errs = append(g.errs, fmt.Errorf("%s: external schema: %w", op.label, err))
		return map[string]any{}
	}
	for _, l := range limitations {
		g.report(op, "external_limitation", "%s", l)
	}
	defs, _ := root["$defs"].(map[string]any)
	delete(root, "$defs")
	delete(root, "$schema")
	usesRoot := false
	var fix func(v any)
	fix = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				fix(e)
			}
		case map[string]any:
			if ref, ok := v["$ref"].(string); ok {
				if def, ok := strings.CutPrefix(ref, "#/$defs/"); ok {
					v["$ref"] = schemaPrefix + name + "." + def
				} else if ref == "#" {
					v["$ref"], usesRoot = schemaPrefix+name, true
				} else {
					g.errs = append(g.errs, fmt.Errorf("%s: external schema: unsupported reference %q", op.label, ref))
				}
			}
			if p, ok := v["pattern"].(string); ok && !regexsyntax.IsPortable(p) {
				delete(v, "pattern")
				v["x-goflow-pattern"] = p
				g.report(op, "unrepresentable_pattern", "the pattern %q uses syntax that JSON Schema does not have", p)
			}
			for k, e := range v {
				if k != "enum" && k != "const" && k != "default" && k != "examples" { // values, not schemas
					fix(e)
				}
			}
		}
	}
	fix(root)
	for def, v := range defs {
		fix(v)
		g.external[name+"."+def] = v
	}
	if len(limitations) > 0 {
		root["x-goflow-limitations"] = limitations
	}
	if usesRoot {
		g.external[name] = root
		return map[string]any{"$ref": schemaPrefix + name}
	}
	return root
}

// externalInput documents the input of a procedure with InputExternal.
func (g *generator) externalInput(op *operation, out *ordered.Object, codes map[int][]string, body func(any, bool), id string) {
	b := op.reg.proc.def
	plan, err := planExternal(b, op.reg.method, op.params)
	if err != nil {
		return // was reported when the route was compiled
	}
	codes[http.StatusUnprocessableEntity] = []string{errValidation.Code}
	schema := g.externalSchema(op, b.extInput, id+"Input")
	if len(plan.texts) == 0 && !plan.allQuery {
		body(schema, true)
		return
	}

	object := schema
	if _, isRef := schema["$ref"]; isRef { // the fields are divided, so copy the component
		object = maps.Clone(g.external[id+"Input"].(map[string]any))
	}
	properties, _ := object["properties"].(map[string]any)
	required, _ := object["required"].([]any)
	needs := func(name string) bool { return slices.Contains(required, any(name)) }
	field := func(name string) z.FieldSchema {
		s, ok := properties[name]
		if !ok {
			g.report(op, "external_limitation", "the schema does not mention the input field %q", name)
			return z.FieldSchema{Schema: stdjson.RawMessage("{}")}
		}
		raw, _ := stdjson.Marshal(s) // was decoded from JSON
		return z.FieldSchema{Schema: raw, Required: needs(name)}
	}
	var params []any
	left := maps.Clone(properties)
	for i, s := range plan.texts {
		f := field(s.field)
		f.Required = f.Required || s.in == inPath
		params = append(params, g.parameter(op, s.in, s.key, i, f))
		delete(left, s.field)
		if s.in == inQuery {
			codes[http.StatusBadRequest] = []string{errMalformedQuery.Code}
		}
	}
	if plan.allQuery {
		codes[http.StatusBadRequest] = []string{errMalformedQuery.Code}
		if !plan.body {
			for _, name := range slices.Sorted(maps.Keys(left)) {
				params = append(params, g.parameter(op, inQuery, name, -1, field(name)))
			}
		}
	}
	if len(params) > 0 {
		out.Set("parameters", params)
	}
	if plan.body {
		rest := maps.Clone(object)
		rest["properties"] = left
		var still []any
		for _, r := range required {
			if name, _ := r.(string); left[name] != nil {
				still = append(still, r)
			}
		}
		delete(rest, "required")
		if len(still) > 0 {
			rest["required"] = still
		}
		body(rest, len(still) > 0)
	}
}
