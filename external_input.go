package goflow

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/textproto"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/RajaARK99/goflow/z"
)

// externalPlan describes how the input of one route is put together.
type externalPlan struct {
	texts    []fieldSource // from the path, headers, and named query keys
	allQuery bool
	body     bool
}

func planExternal(b ProcedureBuilder, method string, params []string) (*externalPlan, error) {
	if b.form != "" {
		return nil, errors.New("a form needs a schema of the package z")
	}
	bodyless := method == http.MethodGet || method == http.MethodHead || method == http.MethodDelete
	plan := &externalPlan{allQuery: bodyless, body: !bodyless}
	var errs []error
	for _, name := range params {
		plan.texts = append(plan.texts, fieldSource{name, inPath, name})
	}
	seen := map[string]bool{}
	for _, s := range b.sources {
		if seen[s.field] {
			errs = append(errs, fmt.Errorf("input field %q has two sources", s.field))
		}
		seen[s.field] = true
		inRoute := slices.Contains(params, s.field)
		switch s.in {
		case inPath:
			if !inRoute {
				errs = append(errs, fmt.Errorf("the route has no parameter for the input field %q", s.field))
			}
			continue
		case inBody:
			plan.body = true
		case inCookie:
			errs = append(errs, errors.New("a cookie field needs a schema of the package z"))
		case inHeader:
			if err := checkInputHeader(s.key); err != nil {
				errs = append(errs, err)
			}
			plan.texts = append(plan.texts, s)
		case inQuery:
			if !plan.allQuery {
				plan.texts = append(plan.texts, s)
			}
		}
		if inRoute {
			errs = append(errs, fmt.Errorf("the input field %q is a parameter of the route", s.field))
		}
	}
	return plan, errors.Join(errs...)
}

// checkInputHeader refuses headers that OpenAPI does not allow as parameters.
func checkInputHeader(name string) error {
	switch h := textproto.CanonicalMIMEHeaderKey(name); h {
	case "", "Accept", "Content-Type", "Authorization":
		return fmt.Errorf("header %q cannot be an input field; read it with ctx.Header", h)
	}
	return nil
}

// externalText is a value from outside the body.
type externalText struct {
	field, in, key string
	values         []string
}

// collect reads the values from outside the body. A query key cannot replace
// a value that comes from somewhere else.
func (p *externalPlan) collect(c *Context) ([]externalText, error) {
	var query url.Values
	if p.allQuery || slices.ContainsFunc(p.texts, func(s fieldSource) bool { return s.in == inQuery }) {
		if query = c.QueryValues(); c.lazy.queryErr != nil {
			return nil, errMalformedQuery.WithCause(c.lazy.queryErr)
		}
	}
	var out []externalText
	for _, s := range p.texts {
		var values []string
		switch s.in {
		case inPath:
			values = []string{c.Param(s.field)}
		case inHeader:
			values = c.req.Header.Values(s.key)
		default:
			values = query[s.key]
		}
		out = append(out, externalText{s.field, s.in, s.key, values}) // also if absent, to refuse it elsewhere
	}
	if p.allQuery {
		var refused []string
		for _, k := range slices.Sorted(maps.Keys(query)) {
			if slices.ContainsFunc(p.texts, func(s fieldSource) bool { return s.field == k }) {
				refused = append(refused, k)
				continue
			}
			out = append(out, externalText{k, inQuery, k, query[k]})
		}
		if len(refused) > 0 {
			return nil, c.invalidInput([]z.Issue{unknownKeys(inQuery, refused)})
		}
	}
	return out, nil
}

func unknownKeys(in string, keys []string) z.Issue {
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = strconv.Quote(k)
	}
	s := "Unrecognized key: "
	if len(keys) > 1 {
		s = "Unrecognized keys: "
	}
	return z.Issue{Code: z.UnrecognizedKeys, Keys: keys, In: in, Message: s + strings.Join(quoted, ", ")}
}

// invalidInput returns the error for a request that does not satisfy its
// schema.
func (c *Context) invalidInput(issues []z.Issue) *Error {
	e := *errValidation
	e.Issues = issues
	return &e
}

// merge puts texts in front of the members of body, which is a JSON object.
func (c *Context) merge(texts []externalText, body []byte) ([]byte, error) {
	out := []byte{'{'}
	var issues []z.Issue
	for _, t := range texts {
		if len(t.values) == 0 {
			continue
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(appendQuoted(out, t.field), ':')
		if len(t.values) > 1 {
			out = append(out, '[')
		}
		for i, v := range t.values {
			if !utf8.ValidString(v) {
				issues = append(issues, z.Issue{Code: z.InvalidFormat, Format: "utf8", Path: []any{t.key}, In: t.in, Message: "Invalid UTF-8 text"})
			}
			if i > 0 {
				out = append(out, ',')
			}
			out = appendQuoted(out, v)
		}
		if len(t.values) > 1 {
			out = append(out, ']')
		}
	}

	d := jsontext.NewDecoder(bytes.NewReader(body))
	if d.PeekKind() != jsontext.KindBeginObject {
		return nil, c.invalidInput(append(issues, z.Issue{Code: z.InvalidType, Expected: "object", Path: []any{}, In: inBody, Message: "Invalid input: expected object"}))
	}
	if _, err := d.ReadToken(); err != nil {
		return nil, err
	}
	var refused []string
	for d.PeekKind() != jsontext.KindEndObject {
		name, err := d.ReadToken()
		if err != nil {
			return nil, err
		}
		key := name.String()
		value, err := d.ReadValue()
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(texts, func(t externalText) bool { return t.field == key }) {
			refused = append(refused, key) // the body must not replace the path
			continue
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(append(appendQuoted(out, key), ':'), value...)
	}
	if len(refused) > 0 {
		issues = append(issues, unknownKeys(inBody, refused))
	}
	if len(issues) > 0 {
		return nil, c.invalidInput(issues)
	}
	return append(out, '}'), nil
}

func appendQuoted(dst []byte, s string) []byte {
	dst, _ = jsontext.AppendQuote(dst, s) // invalid UTF-8 is replaced
	return dst
}

func externalReader[I any](b ProcedureBuilder, method string, params []string) (func(*Context, *I) error, error) {
	plan, err := planExternal(b, method, params)
	if err != nil {
		return nil, err
	}
	if err := b.extInput.Bind(reflect.TypeFor[I]()); err != nil {
		return nil, fmt.Errorf("input: %w", err)
	}
	return func(c *Context, in *I) error {
		texts, err := plan.collect(c)
		if err != nil {
			return err
		}
		var data []byte
		if plan.body {
			if data, err = c.jsonBody(); err != nil {
				return err
			}
			if len(data) > 0 && !jsontext.Value(data).IsValid() {
				return decodeJSON(data, new(any)) // says what is wrong
			}
		}
		empty := len(data) == 0
		if empty {
			if plan.body && len(texts) == 0 {
				return errBodyRequired
			}
			data = []byte("{}")
		}
		if len(texts) > 0 {
			if data, err = c.merge(texts, data); err != nil {
				return err
			}
		}
		err = b.extInput.DecodeJSON(data, in)
		if err == nil {
			return nil
		}
		invalid, ok := errors.AsType[*z.Error](err)
		if !ok {
			return fmt.Errorf("external input schema: %w", err)
		}
		rest := inBody
		if !plan.body {
			rest = inQuery
		}
		issues := slices.Clone(invalid.Issues)
		for i := range issues {
			locate(&issues[i], texts, rest)
			if empty && plan.body && issues[i].In == inBody {
				return errBodyRequired
			}
		}
		return c.invalidInput(issues)
	}, nil
}

// locate says where the value of an issue came from.
func locate(iss *z.Issue, texts []externalText, rest string) {
	iss.In = rest
	if len(iss.Path) == 0 {
		return
	}
	for _, t := range texts {
		if iss.Path[0] == any(t.field) {
			iss.In = t.in
			iss.Path = append([]any{t.key}, iss.Path[1:]...)
			return
		}
	}
}
