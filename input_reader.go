package goflow

import (
	"errors"
	"fmt"
	"iter"
	"mime"
	"net/url"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/z"
)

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
