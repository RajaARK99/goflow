package goflow

import (
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/RajaARK99/goflow/z"
)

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
