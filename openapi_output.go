package goflow

import (
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/z"
)

func (g *generator) responses(op *operation, out *ordered.Object, codes map[int][]string, id string) {
	b := &op.reg.proc.def
	responses := new(ordered.Object)
	all := op.reg.proc.successes()
	for _, r := range slices.SortedFunc(slices.Values(all), func(a, b success) int { return a.status - b.status }) {
		suffix := "Output"
		if len(all) > 1 {
			suffix += strconv.Itoa(r.status)
		}
		responses.Set(strconv.Itoa(r.status), g.success(op, r, id+suffix))
	}

	messages := map[int][]string{}
	errs := slices.Clip(b.errs)
	for _, a := range op.reg.auth() {
		errs = append(errs, a.Errors...)
	}
	for _, e := range errs {
		if !slices.Contains(codes[e.Status], e.Code) {
			codes[e.Status] = append(codes[e.Status], e.Code)
			messages[e.Status] = append(messages[e.Status], e.Message)
		}
	}
	for _, status := range slices.Sorted(maps.Keys(codes)) {
		description := statusText(status)
		if m := messages[status]; len(m) > 0 {
			description = strings.Join(m, "; ")
		}
		schema := object1("$ref", schemaPrefix+"Problem")
		schema.Set("properties", object1("code", object1("enum", codes[status])))
		responses.Set(strconv.Itoa(status), problemResponse(description, schema))
	}
	responses.Set("default", problemResponse("Error", object1("$ref", schemaPrefix+"Problem")))
	out.Set("responses", responses)
}

func (g *generator) success(op *operation, r success, id string) *ordered.Object {
	out := object1("description", statusText(r.status))
	if r.empty {
		return out
	}
	if op.reg.proc.stream {
		out.Set("content", g.streamContent(op))
		return out
	}
	media := new(ordered.Object)
	switch {
	case r.def.extOutput != nil:
		media.Set("schema", g.externalSchema(op, r.def.extOutput, id))
	case r.def.output == nil:
		g.report(op, "missing_output_schema", "the response has no schema")
	case len(r.def.headers) == 0:
		media.Set("schema", g.schemas.Convert(r.def.output))
	default:
		obj := r.def.output.(*z.ObjectSchema)
		names := map[string]string{}
		for _, h := range r.def.headers {
			names[h.field] = h.key
		}
		headers := new(ordered.Object)
		for _, f := range g.schemas.Fields(obj) {
			if key, ok := names[f.Name]; ok {
				h := new(ordered.Object)
				setText(h, "description", f.Description)
				if f.Required {
					h.Set("required", true)
				}
				if f.Deprecated {
					h.Set("deprecated", true)
				}
				h.Set("schema", f.Schema)
				headers.Set(key, h)
			}
		}
		out.Set("headers", headers)
		rest := slices.DeleteFunc(obj.Fields(), func(name string) bool { return names[name] != "" })
		bodyID := obj.ID()
		if bodyID != "" {
			bodyID += "Body"
		}
		media.Set("schema", g.schemas.ConvertFields(obj, rest, bodyID))
	}
	out.Set("content", object1("application/json", media))
	return out
}

func statusText(status int) string {
	if s := http.StatusText(status); s != "" {
		return s
	}
	return "Status " + strconv.Itoa(status)
}

func problemResponse(description string, schema *ordered.Object) *ordered.Object {
	o := object1("description", description)
	o.Set("content", object1("application/problem+json", object1("schema", schema)))
	return o
}

const (
	problemSchema = `{"type":"object","description":"An error, as defined by RFC 9457.","properties":{` +
		`"title":{"type":"string"},"status":{"type":"integer"},"detail":{"type":"string"},` +
		`"code":{"type":"string","description":"Identifies the kind of error."},` +
		`"details":{"description":"Depends on the code."},` +
		`"errors":{"type":"array","description":"What is wrong with the input.","items":{"$ref":"` + schemaPrefix + `Issue"}}},` +
		`"required":["title","status","detail","code"]}`
	issueSchema = `{"type":"object","description":"One problem with the input. Further members depend on the code.","properties":{` +
		`"code":{"type":"string"},` +
		`"path":{"type":"array","description":"Field names and array indexes.","items":{"type":["string","integer"]}},` +
		`"message":{"type":"string"},` +
		`"in":{"type":"string","enum":["body","path","query","header","cookie","form"]}},` +
		`"required":["code","path","message"]}`
)

// streamContent describes a stream for the OpenAPI document.
func (g *generator) streamContent(op *operation) *ordered.Object {
	b := &op.reg.proc.def
	item := any(g.schemas.Convert(b.events))
	kind := jsonLines
	if !b.lines {
		kind = eventStream
		data := object1("type", "string")
		data.Set("contentMediaType", "application/json")
		data.Set("contentSchema", item)
		props := object1("data", data)
		props.Set("event", object1("type", "string"))
		props.Set("id", object1("type", "string"))
		event := object1("type", "object")
		event.Set("properties", props)
		event.Set("required", []string{"data"})
		item = event
	}
	media := new(ordered.Object)
	if g.old {
		g.report(op, "needs_openapi_3_2", "OpenAPI 3.1 cannot describe the values of a stream")
		media.Set("schema", object1("type", "string"))
	} else {
		media.Set("itemSchema", item)
	}
	return object1(kind, media)
}

// successes lists the successful responses for the OpenAPI document.
func (e *Endpoint) successes() []success {
	if e.def.responses != nil {
		var out []success
		for _, r := range e.def.responses {
			out = append(out, success{&r.def, r.def.status, r.typ == reflect.TypeFor[None]()})
		}
		return out
	}
	status := e.def.status
	if status == 0 {
		status = http.StatusOK
		if e.noOutput {
			status = http.StatusNoContent
		}
	}
	return []success{{&e.def, status, e.noOutput}}
}

type success struct {
	def    *ProcedureBuilder
	status int
	empty  bool
}
