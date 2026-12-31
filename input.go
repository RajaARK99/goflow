package goflow

import (
	"errors"
	"fmt"
	"iter"
	"mime"
	"net/http"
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
	inCookie = "cookie"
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

// FromCookie takes a field from a cookie. Browsers send cookies with requests
// that other websites cause, so the request is checked with
// [Context.CheckCrossOrigin].
func FromCookie(field, cookie string) InputOption {
	return func(b *ProcedureBuilder) {
		b.sources = append(slices.Clip(b.sources), fieldSource{field, inCookie, cookie})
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
	form   string // the content type, if some fields come from a form
	cookie bool
}

// planInput finds the source of every field.
func planInput(b ProcedureBuilder, method string, params []string) (*textInput, error) {
	bodyless := method == http.MethodGet || method == http.MethodHead || method == http.MethodDelete
	obj, isObject := b.input.(*z.ObjectSchema)
	if b.form != "" && bodyless {
		return nil, fmt.Errorf("%s requests have no form in their body", method)
	}
	if !isObject || obj == nil {
		if b.form != "" {
			return nil, errors.New("the input of a form must be an Object")
		}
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
			} else if b.form != "" {
				s.in = inForm
			}
		}
		param := -1
		switch s.in {
		case inBody:
			if b.form != "" {
				errs = append(errs, fmt.Errorf("the input field %q cannot come from a JSON body, because the body is a form", name))
			}
			plan.body = true
			continue
		case inForm:
			plan.form = b.form
		case inCookie:
			plan.cookie = true
			if (&http.Cookie{Name: s.key}).Valid() != nil {
				errs = append(errs, fmt.Errorf("invalid cookie name %q", s.key))
			}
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
			if err := checkInputHeader(s.key); err != nil {
				errs = append(errs, err)
			}
		}
		plan.params = append(plan.params, param)
		plan.fields = append(plan.fields, z.TextField{
			Field: name, In: s.in, Key: s.key, Multiple: s.in == inQuery || s.in == inForm, Required: s.in == inPath, Form: s.in == inForm,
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
	form  *formData
	one   [1]string // avoids allocating a slice per path parameter
}

// Text implements [z.TextSource].
func (t *requestText) Text(i int) []string {
	f := &t.plan.fields[i]
	switch f.In {
	case inPath:
		t.one[0] = t.c.param(t.plan.params[i])
		return t.one[:]
	case inQuery:
		return t.query[f.Key]
	case inForm:
		return t.form.values[f.Key]
	case inCookie:
		var values []string
		for _, c := range t.c.req.CookiesNamed(f.Key) {
			values = append(values, c.Value)
		}
		return values
	default:
		return t.c.req.Header.Values(f.Key)
	}
}

// ExtraKeys implements [z.TextSource].
func (t *requestText) ExtraKeys() iter.Seq2[string, []string] {
	return func(yield func(string, []string) bool) {
		if t.plan.query {
			var extra []string
			for k := range t.query {
				if !slices.Contains(t.plan.keys, k) {
					extra = append(extra, k)
				}
			}
			slices.Sort(extra) // the order of a map is random
			if !yield(inQuery, extra) {
				return
			}
		}
		if t.form != nil {
			extra := slices.Clone(t.form.extra)
			for k := range t.form.values {
				if !t.plan.inForm(k) {
					extra = append(extra, k)
				}
			}
			slices.Sort(extra)
			yield(inForm, slices.Compact(extra))
		}
	}
}

// Files implements [z.FileSource].
func (t *requestText) Files(i int) []File {
	if t.form == nil {
		return nil
	}
	return t.form.files[t.plan.fields[i].Key]
}

// inForm reports whether a field comes from the form.
func (p *textInput) inForm(name string) bool {
	return slices.ContainsFunc(p.fields, func(f z.TextField) bool { return f.In == inForm && f.Key == name })
}

// inputReader returns the function that fills the input of a handler.
func inputReader[I any](b ProcedureBuilder, method string, params []string) (func(*Context, *I) error, error) {
	if isNone[I]() {
		if b.input != nil || b.extInput != nil {
			return nil, errors.New("an input schema needs an input type other than None")
		}
		return func(*Context, *I) error { return nil }, nil
	}
	if b.extInput != nil {
		return externalReader[I](b, method, params)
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

		var form *formData
		if plan.form != "" {
			if form, err = c.readForm(plan.form, plan.inForm); err != nil {
				return err
			}
		} else if plan.cookie {
			if err := c.CheckCrossOrigin(); err != nil {
				return err
			}
		}

		opts := make([]z.ParseOption, 0, 2)
		if len(plan.fields) > 0 || plan.query {
			opts = append(opts, z.WithText(&requestText{c: c, plan: plan, query: query, form: form}))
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
		return c.invalidInput(invalid.Issues)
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
