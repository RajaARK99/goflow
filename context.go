package goflow

import (
	"context"
	"net/http"
	"net/url"

	"github.com/RajaARK99/goflow/internal/route"
)

// Context is the state of one request. It is valid until the handler returns
// and must not be used by several goroutines at once. To continue work in
// another goroutine, copy the values and pass [Context.Context].
type Context struct {
	router *Router
	req    *http.Request
	orig   *http.Request // as received from the server
	res    *response
	root   response

	route  *compiled // nil for unmatched requests
	path   string    // the matched path, of which the parameters are parts
	params [inlineParams]route.Span
	values *contextValue
	lazy   *lazyState

	escaped bool // the parameters must be decoded

	implicit bool // a net/http handler ran, so an empty response is a 200
	failed   bool // a failure was already reported and rendered
	closed   bool
}

// lazyState is what many requests do not need. Keeping it apart makes the
// Context, which every request allocates, smaller.
type lazyState struct {
	allow  string       // methods of an unmatched path
	params []route.Span // of routes with many parameters

	query    url.Values
	queryErr error

	body    []byte
	bodyErr error
	hasBody bool
	form    *formData
}

func (c *Context) more() *lazyState {
	if c.lazy == nil {
		c.lazy = new(lazyState)
	}
	return c.lazy
}

// Request returns the current request.
func (c *Context) Request() *http.Request { return c.req }

// Writer returns the response writer. Optional features are available through
// [http.NewResponseController].
func (c *Context) Writer() http.ResponseWriter { return c.res }

// Context returns the request's context.
func (c *Context) Context() context.Context { return c.req.Context() }

// SetContext replaces the request's context for the layers that run after it.
func (c *Context) SetContext(ctx context.Context) { c.req = c.req.WithContext(ctx) }

// Param returns a decoded path parameter, or "" if the route has none with
// that name.
func (c *Context) Param(name string) string {
	if c.route != nil {
		for i, n := range c.route.names {
			if n == name {
				return c.param(i)
			}
		}
	}
	return ""
}

// param returns the decoded value of the parameter with index i.
func (c *Context) param(i int) string {
	spans := c.params[:]
	if len(c.route.names) > len(spans) {
		spans = c.lazy.params
	}
	v := c.path[spans[i].Start:spans[i].End]
	if c.escaped {
		v = route.Unescape(v)
	}
	return v
}

// Query returns the first value of a query parameter, or "".
func (c *Context) Query(name string) string { return c.QueryValues().Get(name) }

// QueryValues returns all query parameters. Malformed pairs are left out.
func (c *Context) QueryValues() url.Values {
	l := c.more()
	if l.query == nil {
		l.query, l.queryErr = url.ParseQuery(c.req.URL.RawQuery)
	}
	return l.query
}

// Header returns the first value of a request header, or "".
func (c *Context) Header(name string) string { return c.req.Header.Get(name) }

// RoutePattern returns the pattern that matched, such as "/users/:id", or ""
// for unmatched requests. Unlike the path, it is suitable as a metric label.
func (c *Context) RoutePattern() string {
	if c.route == nil {
		return ""
	}
	return c.route.pattern
}

func (c *Context) close() {
	c.closed = true
	if c.lazy != nil && c.lazy.form != nil {
		c.lazy.form.remove(c)
	}
}
