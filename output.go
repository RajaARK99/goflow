package goflow

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/RajaARK99/goflow/z"
)

// Output declares the schema of the result. The result is checked before
// anything is sent; if it does not satisfy the schema, the client gets a
// generic 500 and the details are logged. Without a schema there is no check.
func (b ProcedureBuilder) Output(s z.Schema, opts ...OutputOption) ProcedureBuilder {
	if b.output != nil || b.extOutput != nil {
		return b.problem("the output has two schemas; Output can be called once")
	}
	if s == nil {
		return b.problem("the output schema is nil")
	}
	b.output = s
	for _, opt := range opts {
		opt(&b)
	}
	return b
}

// OutputOption changes how an output schema is used.
type OutputOption func(*ProcedureBuilder)

// DocumentOnly publishes the output schema without checking results against
// it. Use it where the measured cost of the check is too high.
func DocumentOnly() OutputOption { return func(b *ProcedureBuilder) { b.documentOnly = true } }

func outputWriter[O any](b ProcedureBuilder) (func(*Context, O) error, error) {
	if b.responses != nil {
		return responsesWriter[O](b)
	}
	if err := checkOutputHeaders[O](b); err != nil {
		return nil, err
	}
	status := b.status
	if isNone[O]() {
		if b.output != nil || b.extOutput != nil {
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
	if b.extOutput != nil {
		return externalWriter[O](b, status)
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
		if b.documentOnly {
			if err := encodeJSON(buf, out); err != nil {
				return fmt.Errorf("encode response: %w", err)
			}
		} else if err := v.Encode(buf, out); err != nil {
			return fmt.Errorf("the output does not satisfy its schema: %w", err)
		}
		return c.sendJSON(status, buf.Bytes(), b.headers)
	}, nil
}
