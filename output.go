package goflow

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"reflect"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/z"
)

// Check adds a function that runs when the input is valid, and before the
// handler. It is the place for questions such as whether this user may change
// this record. An error ends the request like one of the handler. I must be
// the input type of the handler. Checks run in the order in which they are
// added.
func (b ProcedureBuilder) Check[I any](fn func(ctx *Context, in I) error) ProcedureBuilder {
	if fn == nil {
		return b.problem("a check is nil")
	}
	b.checks = append(slices.Clip(b.checks), fn)
	return b
}

// checksFor returns the checks as functions of the input type.
func checksFor[I any](b ProcedureBuilder) ([]func(*Context, I) error, error) {
	var out []func(*Context, I) error
	var errs []error
	for _, c := range b.checks {
		if fn, ok := c.(func(*Context, I) error); ok {
			out = append(out, fn)
		} else {
			errs = append(errs, fmt.Errorf("a check takes a %v, but the input of the handler is a %v", reflect.TypeOf(c).In(1), reflect.TypeFor[I]()))
		}
	}
	return out, errors.Join(errs...)
}

// ToHeader sends a top-level field of the output as a response header instead
// of in the body, like [FromHeader] for the input. The field is text, a number,
// or a boolean. If it is absent or null, so is the header.
func ToHeader(field, header string) OutputOption {
	return func(b *ProcedureBuilder) {
		b.headers = append(slices.Clip(b.headers), fieldSource{field, inHeader, header})
	}
}

// checkOutputHeaders finds mistakes in the ToHeader options of b.
func checkOutputHeaders[O any](b ProcedureBuilder) error {
	if len(b.headers) == 0 {
		return nil
	}
	if _, ok := b.output.(*z.ObjectSchema); !ok {
		return errors.New("ToHeader needs an output schema that is an Object")
	}
	var fields []z.TextField
	seen := map[string]bool{}
	for _, h := range b.headers {
		name := textproto.CanonicalMIMEHeaderKey(h.key)
		switch {
		case checkMethod(h.key) != nil: // the same characters are allowed
			return fmt.Errorf("invalid header name %q", h.key)
		case slices.Contains([]string{"Content-Type", "Content-Length", "Content-Encoding", "Transfer-Encoding", "Connection", "Set-Cookie"}, name):
			return fmt.Errorf("the header %s cannot come from an output field", name)
		case seen[name]:
			return fmt.Errorf("two output fields have the header %s", name)
		}
		seen[name] = true
		fields = append(fields, z.TextField{Field: h.field, In: inHeader, Key: h.key})
	}
	// What can be read from a header can also be written to one.
	_, err := z.Compile[O](b.output, z.WithTextFields(inBody, fields...))
	return err
}

// splitHeaders moves the fields of a JSON object to response headers and
// returns the rest.
func (c *Context) splitHeaders(data []byte, fields []fieldSource) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	out := make([]byte, 0, len(data))
	out = append(out, '{')
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	for dec.PeekKind() == '"' {
		raw, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		label := slices.Clone(raw)
		name, err := jsontext.AppendUnquote(nil, label)
		if err != nil {
			return nil, err
		}
		value, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(fields, func(f fieldSource) bool { return f.field == string(name) })
		if i < 0 {
			if len(out) > 1 {
				out = append(out, ',')
			}
			out = append(append(append(out, label...), ':'), value...)
			continue
		}
		text := string(value)
		switch value.Kind() {
		case 'n':
			continue
		case '"':
			b, err := jsontext.AppendUnquote(nil, value)
			if err != nil {
				return nil, err
			}
			text = string(b)
			if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f }) {
				return nil, fmt.Errorf("the output field %q has characters that a header cannot hold", name)
			}
		}
		c.SetHeader(fields[i].key, text)
	}
	return append(out, '}'), nil
}

// sendJSON writes the encoded output of a procedure.
func (c *Context) sendJSON(status int, data []byte, headers []fieldSource) error {
	if len(headers) > 0 {
		var err error
		if data, err = c.splitHeaders(data, headers); err != nil {
			return fmt.Errorf("output headers: %w", err)
		}
	}
	return c.Bytes(status, "application/json", data)
}

// Response is one of the successful responses of a procedure, made by [On].
type Response struct {
	typ    reflect.Type
	def    ProcedureBuilder
	writer func(ProcedureBuilder) (func(*Context, any) error, error)
}

// On describes the response to an output of the type T. For a response
// without a body, T is [None] and the schema is nil.
func On[T any](status int, s z.Schema, opts ...OutputOption) Response {
	def := ProcedureBuilder{}.Status(status)
	switch {
	case s != nil:
		def = def.Output(s, opts...)
	case !isNone[T]():
		def = def.problem("the response %d needs a schema for %v", status, reflect.TypeFor[T]())
	}
	return Response{reflect.TypeFor[T](), def, func(def ProcedureBuilder) (func(*Context, any) error, error) {
		write, err := outputWriter[T](def)
		if err != nil {
			return nil, err
		}
		return func(c *Context, v any) error { return write(c, v.(T)) }, nil
	}}
}

// Responses declares several successful responses in place of Output and
// Status. The output type of the handler is an interface, such as any, and the
// type of the value that it returns selects the response:
//
//	Responses(
//		goflow.On[Report](200, ReportSchema),
//		goflow.On[Job](202, JobSchema), // not ready yet
//	).
//	Handler(func(ctx *goflow.Context, in GetReport) (any, error) { ... })
//
// A value of any other type is an internal error.
func (b ProcedureBuilder) Responses(responses ...Response) ProcedureBuilder {
	if b.responses != nil {
		return b.problem("Responses is called twice")
	}
	if len(responses) == 0 {
		return b.problem("Responses needs a response")
	}
	b.responses = slices.Clone(responses)
	return b
}

// responsesWriter returns the function that writes one of several responses.
func responsesWriter[O any](b ProcedureBuilder) (func(*Context, O) error, error) {
	if b.output != nil || b.extOutput != nil || b.status != 0 {
		return nil, errors.New("Responses replaces Output and Status; use one of them")
	}
	want := reflect.TypeFor[O]()
	if want.Kind() != reflect.Interface {
		return nil, fmt.Errorf("with Responses, the output type of the handler must be an interface, not %v", want)
	}
	var errs []error
	writers := map[reflect.Type]func(*Context, any) error{}
	statuses := map[int]bool{}
	for _, r := range b.responses {
		fail := func(err error) { errs = append(errs, fmt.Errorf("response %d: %w", r.def.status, err)) }
		if r.typ == nil {
			errs = append(errs, errors.New("a response was not made by On"))
			continue
		}
		for _, err := range r.def.problems {
			fail(err)
		}
		if len(r.def.problems) > 0 {
			continue
		}
		if !r.typ.Implements(want) {
			fail(fmt.Errorf("%v does not implement %v", r.typ, want))
		}
		if r.typ.Kind() == reflect.Interface {
			fail(fmt.Errorf("%v is an interface; name the type of the values", r.typ))
		}
		if writers[r.typ] != nil {
			fail(fmt.Errorf("another response also has the type %v", r.typ))
		}
		if statuses[r.def.status] {
			fail(errors.New("another response has the same status"))
		}
		statuses[r.def.status] = true
		write, err := r.writer(r.def)
		if err != nil {
			fail(err)
			continue
		}
		writers[r.typ] = write
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return func(c *Context, out O) error {
		if write := writers[reflect.TypeOf(out)]; write != nil {
			return write(c, out)
		}
		if c.Committed() {
			return nil // the handler has responded itself
		}
		return fmt.Errorf("the handler returned a %T, for which there is no response", out)
	}, nil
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
