package goflow

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"

	"github.com/RajaARK99/goflow/z"
)

// None as the input or output type of a procedure means that there is none.
type None struct{}

// Endpoint is a finished procedure. It can be registered on several routes.
type Endpoint struct {
	mw    []Middleware
	build func(method string, params []string) (HandlerFunc, error)
}

// handler prepares the procedure for one route.
func (e *Endpoint) handler(method string, params []string) (HandlerFunc, error) {
	if e.build == nil {
		return nil, errors.New("the endpoint was not made by Procedure")
	}
	h, err := e.build(method, params)
	if err != nil {
		return nil, err
	}
	return compose(e.mw, h)
}

// ProcedureBuilder defines a procedure step by step. It is an immutable
// value: every method returns a changed copy, so a common base can be reused.
type ProcedureBuilder struct {
	mw       []Middleware
	input    z.Schema
	output   z.Schema
	sources  []fieldSource
	status   int
	problems []error
}

// Procedure starts the definition of a procedure:
//
//	getUser := goflow.Procedure().
//		Input(GetUserSchema).
//		Output(UserSchema).
//		Handler(func(ctx *goflow.Context, in GetUser) (User, error) { ... })
//
// Mistakes are reported by [Router.Finalize].
func Procedure() ProcedureBuilder { return ProcedureBuilder{} }

func (b ProcedureBuilder) problem(format string, args ...any) ProcedureBuilder {
	b.problems = append(slices.Clip(b.problems), fmt.Errorf(format, args...))
	return b
}

// Use adds middleware that runs inside the middleware of the route, and
// before the input is read.
func (b ProcedureBuilder) Use(mw ...Middleware) ProcedureBuilder {
	b.mw = append(slices.Clip(b.mw), mw...)
	return b
}

// Input declares the schema of the input. A request that does not satisfy it
// is answered with status 422, and the handler does not run.
//
// Each top-level field of an Object has one source. Without an option, that
// is the path if the route has a parameter with the name of the field. If
// not, it is the query for GET, HEAD, and DELETE, and the JSON body for other
// methods. Any other schema describes the whole body.
func (b ProcedureBuilder) Input(s z.Schema, opts ...InputOption) ProcedureBuilder {
	if b.input != nil {
		return b.problem("Input is called twice; use Extend to combine schemas")
	}
	if s == nil {
		return b.problem("the input schema is nil")
	}
	b.input = s
	for _, opt := range opts {
		opt(&b)
	}
	return b
}

// Output declares the schema of the result. The result is checked before
// anything is sent; if it does not satisfy the schema, the client gets a
// generic 500 and the details are logged. Without a schema there is no check.
func (b ProcedureBuilder) Output(s z.Schema) ProcedureBuilder {
	if b.output != nil {
		return b.problem("Output is called twice")
	}
	if s == nil {
		return b.problem("the output schema is nil")
	}
	b.output = s
	return b
}

// Status sets the status of a successful response, from 200 to 299. The
// default is 200, or 204 if the output type is [None].
func (b ProcedureBuilder) Status(code int) ProcedureBuilder {
	if code < 200 || code > 299 {
		return b.problem("status %d is not a success", code)
	}
	b.status = code
	return b
}

// Handler finishes the procedure. I and O are inferred from fn. Use [None]
// for a procedure without input or output.
//
// If I is not None but no schema is declared, the JSON body is decoded into
// it without validation.
func (b ProcedureBuilder) Handler[I, O any](fn func(ctx *Context, in I) (O, error)) *Endpoint {
	if fn == nil {
		b = b.problem("the handler is nil")
	}
	return &Endpoint{
		mw: b.mw,
		build: func(method string, params []string) (HandlerFunc, error) {
			read, inErr := inputReader[I](b, method, params)
			write, outErr := outputWriter[O](b)
			if err := errors.Join(append(slices.Clone(b.problems), inErr, outErr)...); err != nil {
				return nil, err
			}
			return func(c *Context) error {
				var in I
				if err := read(c, &in); err != nil {
					return err
				}
				out, err := fn(c, in)
				if err != nil {
					return err
				}
				return write(c, out)
			}, nil
		},
	}
}

func isNone[T any]() bool { return reflect.TypeFor[T]() == reflect.TypeFor[None]() }

func outputWriter[O any](b ProcedureBuilder) (func(*Context, O) error, error) {
	status := b.status
	if isNone[O]() {
		if b.output != nil {
			return nil, errors.New("an output schema needs an output type other than None")
		}
		if status == 0 {
			status = http.StatusNoContent
		}
		return func(c *Context, _ O) error {
			if !c.Committed() {
				c.res.WriteHeader(status)
			}
			return nil
		}, nil
	}

	switch status {
	case 0:
		status = http.StatusOK
	case http.StatusNoContent, http.StatusResetContent:
		return nil, fmt.Errorf("a response with status %d has no body, so the output type must be None", status)
	}
	if b.output == nil {
		return func(c *Context, out O) error { return c.JSON(status, out) }, nil
	}
	v, err := z.Compile[O](b.output, z.ForOutput())
	if err != nil {
		return nil, fmt.Errorf("output: %w", err)
	}
	return func(c *Context, out O) error {
		if err := c.canRespond(status); err != nil {
			return err
		}
		buf := getBuffer()
		defer putBuffer(buf)
		if err := v.Encode(buf, out); err != nil {
			return fmt.Errorf("the output does not satisfy its schema: %w", err)
		}
		return c.Bytes(status, "application/json", buf.Bytes())
	}, nil
}
