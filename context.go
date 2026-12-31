package goflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"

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
	params [5]route.Span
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
}

func (c *Context) more() *lazyState {
	if c.lazy == nil {
		c.lazy = new(lazyState)
	}
	return c.lazy
}

type contextValue struct {
	key, value any
	next       *contextValue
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

// Body reads and caches the request body. A body over the limit is an [Error]
// with status 413. The limit does not apply to code that reads
// Request().Body itself.
func (c *Context) Body() ([]byte, error) {
	l := c.more()
	if !l.hasBody {
		l.hasBody = true
		l.body, l.bodyErr = c.readBody()
	}
	return l.body, l.bodyErr
}

func (c *Context) readBody() ([]byte, error) {
	if c.req.Body == nil {
		return nil, nil
	}
	limit := c.router.cfg.maxBody
	if c.route != nil {
		limit = c.route.maxBody
	}
	var buf bytes.Buffer
	if n := c.req.ContentLength; n > 0 {
		// A client can claim any length, so do not trust a large one.
		buf.Grow(int(min(n, limit, 1<<20)) + bytes.MinRead)
	}
	_, err := buf.ReadFrom(http.MaxBytesReader(c.root.ResponseWriter, c.req.Body, limit))
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return nil, errBodyTooLarge.WithCause(err)
	}
	if err != nil {
		return nil, errBodyRead.WithCause(err)
	}
	return buf.Bytes(), nil
}

// BindJSON decodes the request body into dst without validation. Member names
// are case-sensitive, duplicate names are rejected, and unknown members are
// ignored.
func (c *Context) BindJSON(dst any) error {
	b, err := c.Body()
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return errBodyRequired
	}
	return decodeJSON(b, dst)
}

// SetHeader sets a response header. It has no effect once the response has
// been started.
func (c *Context) SetHeader(name, value string) { c.res.Header().Set(name, value) }

// AddHeader adds a response header value.
func (c *Context) AddHeader(name, value string) { c.res.Header().Add(name, value) }

// Committed reports whether the response has been started.
func (c *Context) Committed() bool { return c.res.status != 0 }

// Status returns the response status, or 0 if the response has not started.
func (c *Context) Status() int { return c.res.status }

var buffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// maxPooledBuffer keeps one large response from pinning memory.
const maxPooledBuffer = 64 << 10

func getBuffer() *bytes.Buffer {
	buf := buffers.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func putBuffer(buf *bytes.Buffer) {
	if buf.Cap() <= maxPooledBuffer {
		buffers.Put(buf)
	}
}

// JSON writes v as JSON. Nothing is sent if v cannot be encoded.
func (c *Context) JSON(status int, v any) error {
	buf := getBuffer()
	defer putBuffer(buf)
	if err := encodeJSON(buf, v); err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	return c.Bytes(status, "application/json", buf.Bytes())
}

// Text writes a plain-text response.
func (c *Context) Text(status int, s string) error {
	return c.Bytes(status, "text/plain; charset=utf-8", []byte(s))
}

// Bytes writes a response with the given content type.
func (c *Context) Bytes(status int, contentType string, b []byte) error {
	if err := c.canRespond(status); err != nil {
		return err
	}
	h := c.res.Header()
	h.Set("Content-Type", contentType)
	if h.Get("Content-Encoding") == "" {
		h.Set("Content-Length", strconv.Itoa(len(b)))
	}
	c.res.WriteHeader(status)
	if c.req.Method == http.MethodHead {
		return nil
	}
	if _, err := c.res.Write(b); err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return nil
}

// NoContent sends 204 without a body.
func (c *Context) NoContent() error {
	if err := c.canRespond(http.StatusNoContent); err != nil {
		return err
	}
	c.res.WriteHeader(http.StatusNoContent)
	return nil
}

// logAttrs returns the attributes of the values of the request.
func (c *Context) logAttrs() (attrs []slog.Attr) {
	for e := c.values; e != nil; e = e.next {
		if v, ok := e.value.(interface{ LogAttr() slog.Attr }); ok {
			c.guard("LogAttr", func() { attrs = append(attrs, v.LogAttr()) })
		}
	}
	return attrs
}

func (c *Context) canRespond(status int) error {
	switch {
	case c.closed:
		return errors.New("goflow: response after the handler returned")
	case c.Committed():
		return fmt.Errorf("goflow: response already started with status %d", c.Status())
	case status < 200 || status > 999:
		return fmt.Errorf("goflow: invalid response status %d", status)
	}
	return nil
}

func (c *Context) close() { c.closed = true }

// Key is a typed key for values that live as long as the request. Keys are
// compared by identity, so two keys never collide, even with the same name.
//
// If a value has a method LogAttr() slog.Attr, the attribute is added to what
// Goflow logs about the request.
type Key[T any] struct{ name string }

// NewKey creates a key. The name is only used for debugging.
func NewKey[T any](name string) *Key[T] { return &Key[T]{name: name} }

// String returns the name of the key.
func (k *Key[T]) String() string { return k.name }

// Set stores v in the request.
func (k *Key[T]) Set(c *Context, v T) {
	for e := c.values; e != nil; e = e.next {
		if e.key == any(k) {
			e.value = v
			return
		}
	}
	c.values = &contextValue{k, v, c.values}
}

// Get returns the stored value and whether there is one.
func (k *Key[T]) Get(c *Context) (v T, ok bool) {
	for e := c.values; e != nil; e = e.next {
		if e.key == any(k) {
			v, _ = e.value.(T) // a nil interface value stays the zero T
			return v, true
		}
	}
	return v, false
}
