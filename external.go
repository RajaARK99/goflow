package goflow

import (
	stdjson "encoding/json"
	"fmt"
	"reflect"
)

// ExternalSchema connects a schema of another library to procedures, through
// [ProcedureBuilder.InputExternal] and [ProcedureBuilder.OutputExternal]. It
// must be safe for concurrent use.
//
// Data that does not satisfy the schema is reported as a [*z.Error]. Any other
// error is an internal failure.
type ExternalSchema interface {
	// Bind is called while the router is finalized. It reports whether values
	// that the schema accepts can be stored in a t.
	Bind(t reflect.Type) error
	// DecodeJSON checks valid JSON and stores the result in dst, which is a
	// pointer to the type given to Bind.
	DecodeJSON(data []byte, dst any) error
	// CheckJSON checks the JSON form of a result.
	CheckJSON(data []byte) error
	// JSONSchema returns the schema in JSON Schema draft 2020-12, and
	// describes what that cannot express. References may only point into
	// "#/$defs/" or to "#".
	JSONSchema() (schema stdjson.RawMessage, limitations []string, err error)
}

// InputExternal is like Input for a schema of another library. Goflow cannot
// see the fields of such a schema, so:
//
//   - Path parameters are always input. For GET, HEAD, and DELETE the whole
//     query string is, and for other methods the JSON body and the query keys
//     named by [FromQuery].
//   - Values from outside the body are passed as JSON text, and as an array of
//     texts if a query key is repeated. The library has to convert them.
//   - It is up to the library whether unknown fields are refused.
func (b ProcedureBuilder) InputExternal(s ExternalSchema, opts ...InputOption) ProcedureBuilder {
	if b.input != nil || b.extInput != nil {
		return b.problem("the input has two schemas")
	}
	if s == nil {
		return b.problem("the input schema is nil")
	}
	b.extInput = s
	for _, opt := range opts {
		opt(&b)
	}
	return b
}

// OutputExternal is like Output for a schema of another library.
func (b ProcedureBuilder) OutputExternal(s ExternalSchema, opts ...OutputOption) ProcedureBuilder {
	if b.output != nil || b.extOutput != nil {
		return b.problem("the output has two schemas")
	}
	if s == nil {
		return b.problem("the output schema is nil")
	}
	b.extOutput = s
	for _, opt := range opts {
		opt(&b)
	}
	return b
}

func externalWriter[O any](b ProcedureBuilder, status int) (func(*Context, O) error, error) {
	if err := b.extOutput.Bind(reflect.TypeFor[O]()); err != nil {
		return nil, fmt.Errorf("output: %w", err)
	}
	if b.documentOnly {
		return func(c *Context, out O) error { return c.JSON(status, out) }, nil
	}
	return func(c *Context, out O) error {
		if err := c.canRespond(status); err != nil {
			return err
		}
		buf := getBuffer()
		defer putBuffer(buf)
		if err := encodeJSON(buf, out); err != nil {
			return fmt.Errorf("encode response: %w", err)
		}
		if err := b.extOutput.CheckJSON(buf.Bytes()); err != nil {
			return fmt.Errorf("the output does not satisfy its schema: %w", err)
		}
		return c.Bytes(status, "application/json", buf.Bytes())
	}, nil
}
