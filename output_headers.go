package goflow

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/textproto"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/z"
)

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

const del = 0x7f // the control character that is not below the space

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
			if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' && r != '\t' || r == del }) {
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
