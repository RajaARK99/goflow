package goflow

import (
	"cmp"
	stdjson "encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/z"
)

// input documents parameters and the body. It returns the codes of the
// errors that reading them can cause, by status.
func (g *generator) input(op *operation, out *ordered.Object, id string) map[int][]string {
	codes := map[int][]string{}
	form := op.reg.proc.def.form
	body := func(schema any, required bool) {
		media := new(ordered.Object)
		if schema != nil {
			media.Set("schema", schema)
		}
		o := new(ordered.Object)
		if required {
			o.Set("required", true)
		}
		o.Set("content", object1(cmp.Or(form, "application/json"), media))
		out.Set("requestBody", o)
		if form == "" {
			codes[http.StatusBadRequest] = append(codes[http.StatusBadRequest], errMalformedJSON.Code, errBodyRequired.Code, errBodyRead.Code)
		} else {
			codes[http.StatusBadRequest] = append(codes[http.StatusBadRequest], errMalformed.Code)
			codes[http.StatusForbidden] = []string{errCrossOrigin.Code}
			encoding := new(ordered.Object)
			types := z.FileTypes(op.reg.proc.def.input.(*z.ObjectSchema))
			for _, name := range slices.Sorted(maps.Keys(types)) {
				if types[name] != "" {
					encoding.Set(name, object1("contentType", types[name]))
				}
			}
			if encoding.Len() > 0 {
				media.Set("encoding", encoding)
			}
		}
		codes[http.StatusRequestEntityTooLarge] = []string{errBodyTooLarge.Code}
		codes[http.StatusRequestTimeout] = []string{errBodyTimeout.Code}
		if form == formMultipart {
			codes[http.StatusRequestEntityTooLarge] = append(codes[http.StatusRequestEntityTooLarge], errFormTooLarge.Code)
		}
		codes[http.StatusUnsupportedMediaType] = []string{errMediaType.Code}
	}

	b := &op.reg.proc.def
	if b.extInput != nil {
		g.externalInput(op, out, codes, body, id)
		return codes
	}
	if b.input == nil {
		if p := g.pathParameters(op); len(p) > 0 {
			out.Set("parameters", p)
		}
		if !op.reg.proc.noInput {
			g.report(op, "missing_input_schema", "the body has no schema")
			body(nil, true)
			codes[http.StatusUnprocessableEntity] = []string{errValidation.Code}
		}
		return codes
	}

	codes[http.StatusUnprocessableEntity] = []string{errValidation.Code}
	plan, err := planInput(*b, op.reg.method, op.params)
	if err != nil {
		return codes // was reported when the route was compiled
	}
	if !plan.object {
		body(g.schemas.Convert(b.input), true)
		return codes
	}
	if plan.query {
		codes[http.StatusBadRequest] = append(codes[http.StatusBadRequest], errMalformedQuery.Code)
	}

	obj := b.input.(*z.ObjectSchema)
	inText := map[string]int{} // field => index in plan.fields
	for i, f := range plan.fields {
		if f.In != inForm {
			inText[f.Field] = i
		}
	}
	bodyFields := slices.DeleteFunc(obj.Fields(), func(name string) bool { _, ok := inText[name]; return ok })
	// The body comes first, so that its rules are reported with it. This also
	// reports rules about the object as a whole if there is no body.
	var bodySchema any
	if len(inText) == 0 {
		bodySchema = g.schemas.Convert(obj)
	} else {
		id := obj.ID()
		if id != "" {
			id += "Body"
		}
		bodySchema = g.schemas.ConvertFields(obj, bodyFields, id)
	}
	g.limits(op, nil)

	var params []any
	bodyRequired := false
	for _, f := range g.schemas.Fields(obj) {
		if i, ok := inText[f.Name]; ok {
			params = append(params, g.parameter(op, plan.fields[i].In, plan.fields[i].Key, plan.params[i], f))
		} else {
			bodyRequired = bodyRequired || f.Required
		}
	}
	g.limits(op, bodyFields)
	if len(params) > 0 {
		out.Set("parameters", params)
	}
	if plan.cookie {
		codes[http.StatusForbidden] = []string{errCrossOrigin.Code}
	}
	if plan.body || plan.form != "" {
		body(bodySchema, bodyRequired)
	}
	return codes
}

func (g *generator) pathParameters(op *operation) []any {
	var out []any
	for i, name := range op.params {
		out = append(out, g.parameter(op, inPath, name, i, z.FieldSchema{Schema: stdjson.RawMessage(`{"type":"string"}`), Required: true}))
	}
	return out
}

// parameter describes a value outside the body. index is that of the path
// parameter.
func (g *generator) parameter(op *operation, in, name string, index int, f z.FieldSchema) *ordered.Object {
	p := object1("name", name)
	p.Set("in", in)
	setText(p, "description", f.Description)
	if f.Required {
		p.Set("required", true)
	}
	if f.Deprecated {
		p.Set("deprecated", true)
	}
	p.Set("schema", f.Schema)
	if in == inPath && op.wildcard && index == len(op.params)-1 {
		p.Set("x-goflow-wildcard", true)
	}
	return p
}

// limits reports what the last conversions could not express, except about
// the given fields.
func (g *generator) limits(op *operation, except []string) {
	for _, l := range g.schemas.Limitations() {
		if field, _, _ := strings.Cut(strings.ReplaceAll(l.Path, "[", "."), "."); slices.Contains(except, field) {
			continue
		}
		where := cmp.Or(l.Path, "the whole value")
		g.report(op, l.Code, "%s: %s", where, l.Message)
	}
}
