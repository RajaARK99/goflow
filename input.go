package goflow

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/z"
)

// InputOption sets the source of input fields.
type InputOption func(*ProcedureBuilder)

const (
	inBody   = "body"
	inPath   = "path"
	inQuery  = "query"
	inHeader = "header"
)

type fieldSource struct{ field, in, key string }

func from(in string, fields []string) InputOption {
	return func(b *ProcedureBuilder) {
		for _, f := range fields {
			b.sources = append(slices.Clip(b.sources), fieldSource{f, in, f})
		}
	}
}

// FromPath takes fields from path parameters of the same name. This is the
// default for fields that the route has a parameter for; the option makes it
// a mistake to use a route without them.
func FromPath(fields ...string) InputOption { return from(inPath, fields) }

// FromQuery takes fields from the query string. A key may be repeated if the
// field is an Array.
func FromQuery(fields ...string) InputOption { return from(inQuery, fields) }

// FromBody takes fields from the JSON body.
func FromBody(fields ...string) InputOption { return from(inBody, fields) }

// FromHeader takes a field from a request header.
func FromHeader(field, header string) InputOption {
	return func(b *ProcedureBuilder) {
		b.sources = append(slices.Clip(b.sources), fieldSource{field, inHeader, header})
	}
}

// textInput describes how the input of one route is put together.
type textInput struct {
	fields []z.TextField
	params []int    // index of the path parameter, for fields from the path
	keys   []string // declared query keys
	query  bool     // the query string belongs to the input
	body   bool     // some fields come from the body, or all of it is input
	object bool
}

// planInput finds the source of every field.
func planInput(b ProcedureBuilder, method string, params []string) (*textInput, error) {
	bodyless := method == http.MethodGet || method == http.MethodHead || method == http.MethodDelete
	obj, isObject := b.input.(*z.ObjectSchema)
	if !isObject || obj == nil {
		if bodyless || len(params) > 0 || len(b.sources) > 0 {
			return nil, errors.New("the input must be an Object, because it does not only come from the body")
		}
		return &textInput{body: true}, nil
	}

	var errs []error
	explicit := make(map[string]fieldSource, len(b.sources))
	fields := obj.Fields()
	for _, s := range b.sources {
		if _, twice := explicit[s.field]; twice {
			errs = append(errs, fmt.Errorf("input field %q has two sources", s.field))
		}
		if !slices.Contains(fields, s.field) {
			errs = append(errs, fmt.Errorf("there is no input field %q", s.field))
		}
		explicit[s.field] = s
	}

	plan := &textInput{object: true, query: bodyless}
	claimed := make([]bool, len(params))
	for _, name := range fields {
		s, ok := explicit[name]
		if !ok {
			s = fieldSource{name, inBody, name}
			if slices.Contains(params, name) {
				s.in = inPath
			} else if bodyless {
				s.in = inQuery
			}
		}
		param := -1
		switch s.in {
		case inBody:
			plan.body = true
			continue
		case inPath:
			if param = slices.Index(params, name); param < 0 {
				errs = append(errs, fmt.Errorf("the route has no parameter for the input field %q", name))
				continue
			}
			claimed[param] = true
		case inQuery:
			plan.query = true
			plan.keys = append(plan.keys, s.key)
		case inHeader:
			switch h := textproto.CanonicalMIMEHeaderKey(s.key); h {
			case "", "Accept", "Content-Type", "Authorization":
				errs = append(errs, fmt.Errorf("header %q cannot be an input field; read it with ctx.Header", h))
			}
		}
		plan.params = append(plan.params, param)
		plan.fields = append(plan.fields, z.TextField{
			Field: name, In: s.in, Key: s.key, Multiple: s.in == inQuery, Required: s.in == inPath,
		})
	}
	for i, ok := range claimed {
		if !ok {
			errs = append(errs, fmt.Errorf("the parameter :%s has no input field", params[i]))
		}
	}
	return plan, errors.Join(errs...)
}

// requestText supplies the text fields of one request.
type requestText struct {
	c     *Context
	plan  *textInput
	query url.Values
	one   [1]string // avoids allocating a slice per path parameter
}

func (t *requestText) Text(i int) []string {
	f := &t.plan.fields[i]
	switch f.In {
	case inPath:
		t.one[0] = t.c.param(t.plan.params[i])
		return t.one[:]
	case inQuery:
		return t.query[f.Key]
	default:
		return t.c.req.Header.Values(f.Key)
	}
}

func (t *requestText) ExtraKeys() (string, []string) {
	if !t.plan.query {
		return "", nil
	}
	var extra []string
	for k := range t.query {
		if !slices.Contains(t.plan.keys, k) {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra) // the order of a map is random
	return inQuery, extra
}

// inputReader returns the function that fills the input of a handler.
func inputReader[I any](b ProcedureBuilder, method string, params []string) (func(*Context, *I) error, error) {
	if isNone[I]() {
		if b.input != nil {
			return nil, errors.New("an input schema needs an input type other than None")
		}
		return func(*Context, *I) error { return nil }, nil
	}
	if b.input == nil {
		return func(c *Context, in *I) error {
			data, err := c.jsonBody()
			if err != nil {
				return err
			}
			if len(data) == 0 {
				return errBodyRequired
			}
			return decodeJSON(data, in)
		}, nil
	}

	plan, err := planInput(b, method, params)
	if err != nil {
		return nil, err
	}
	dataIn := ""
	if plan.body {
		dataIn = inBody
	}
	v, err := z.Compile[I](b.input, z.WithTextFields(dataIn, plan.fields...))
	if err != nil {
		return nil, fmt.Errorf("input: %w", err)
	}

	return func(c *Context, in *I) error {
		var data []byte
		var err error
		if plan.body {
			if data, err = c.jsonBody(); err != nil {
				return err
			}
			if len(data) == 0 && !plan.object {
				return errBodyRequired
			}
		}
		empty := len(data) == 0
		if empty {
			data = []byte("{}")
		}
		var query url.Values
		if plan.query {
			if query = c.QueryValues(); c.lazy.queryErr != nil {
				return errMalformedQuery.WithCause(c.lazy.queryErr)
			}
		}

		opts := make([]z.ParseOption, 0, 2)
		if len(plan.fields) > 0 || plan.query {
			opts = append(opts, z.WithText(&requestText{c: c, plan: plan, query: query}))
		}
		if m := c.router.cfg.messages; m != nil {
			opts = append(opts, z.WithMessages(func(iss z.Issue) string { return m(c, iss) }))
		}
		if *in, err = v.Parse(data, opts...); err == nil {
			return nil
		}
		invalid, ok := errors.AsType[*z.Error](err)
		if !ok {
			return errMalformedJSON.WithCause(err)
		}
		if empty && plan.body && slices.ContainsFunc(invalid.Issues, func(i z.Issue) bool { return i.Missing && i.In == inBody }) {
			return errBodyRequired
		}
		e := *errValidation
		e.Issues = invalid.Issues
		return &e
	}, nil
}

// jsonBody returns the body after checking that it is declared as JSON.
func (c *Context) jsonBody() ([]byte, error) {
	data, err := c.Body()
	if err != nil || len(data) == 0 {
		return nil, err
	}
	// Requiring the type also keeps HTML forms of other sites from reaching a
	// procedure without a CORS preflight.
	if c.Header("Content-Type") == "application/json" { // nearly always
		return data, nil
	}
	mt, params, err := mime.ParseMediaType(c.Header("Content-Type"))
	charset := params["charset"]
	if err != nil || mt != "application/json" && !(strings.HasPrefix(mt, "application/") && strings.HasSuffix(mt, "+json")) ||
		charset != "" && !strings.EqualFold(charset, "utf-8") {
		return nil, errMediaType
	}
	return data, nil
}
