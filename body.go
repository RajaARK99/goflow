package goflow

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

const (
	defaultBodyTimeout = 30 * time.Second
	// slowest is the speed that is enough to go on after the time for the
	// body, in bytes per second.
	slowest = 16 << 10
)

var errBodyTimeout = NewError(http.StatusRequestTimeout, "body_timeout", "The request body arrived too slowly.")

// WithBodyTimeout sets how long a client may take to send a request body. A
// large one may take longer, as long as it arrives with 16 KiB per second on
// average. The default is 30 seconds, and 0 means no limit. It applies to
// procedures and to the methods of [Context] that read the body. A ReadTimeout
// of your own [http.Server] takes precedence.
func WithBodyTimeout(d time.Duration) Option {
	return func(c *config) {
		if d < 0 {
			c.registerErrs = append(c.registerErrs, errors.New("WithBodyTimeout: the time is negative"))
		}
		c.bodyTimeout = d
	}
}

// limitedBody returns the body of the request with its limits for size and
// time. Call done after reading.
func (c *Context) limitedBody() (body io.Reader, done func()) {
	limit := c.router.cfg.maxBody
	if c.route != nil {
		limit = c.route.maxBody
	}
	body = http.MaxBytesReader(c.root.ResponseWriter, c.req.Body, limit)
	d := c.router.cfg.bodyTimeout
	if d == 0 {
		return body, func() {}
	}
	if srv, ok := c.req.Context().Value(http.ServerContextKey).(*http.Server); !ok || srv.ReadTimeout > 0 {
		return body, func() {}
	}
	set := deadlineSetter(c.root.ResponseWriter)
	start := time.Now()
	if set(start.Add(d)) != nil {
		return body, func() {} // the server does not support it
	}
	t := &timedBody{r: body, set: set, start: start, timeout: d, next: slowest * 4}
	return t, func() {
		if t.err == nil || t.err == io.EOF {
			_ = set(time.Time{})
		}
	}
}

func deadlineSetter(w http.ResponseWriter) func(time.Time) error {
	if s, ok := w.(interface{ SetReadDeadline(time.Time) error }); ok {
		return s.SetReadDeadline // without the cost of a ResponseController
	}
	return http.NewResponseController(w).SetReadDeadline
}

// timedBody moves the deadline while enough data arrives.
type timedBody struct {
	r       io.Reader
	set     func(time.Time) error
	start   time.Time
	timeout time.Duration
	read    int64
	next    int64 // amount at which the deadline is moved again
	err     error
}

func (t *timedBody) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	t.err = err
	if t.read += int64(n); t.read >= t.next && err == nil {
		t.next = t.read + slowest*4
		_ = t.set(t.start.Add(t.timeout + time.Duration(t.read/slowest)*time.Second))
	}
	return n, err
}

// bodyError explains a failure to read the body. other is used for failures
// that are not about the body as a whole.
func bodyError(err error, other *Error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errBodyTooLarge.WithCause(err)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return errBodyTimeout.WithCause(err)
	}
	return other.WithCause(err)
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
	body, done := c.limitedBody()
	defer done()
	var buf bytes.Buffer
	if n := c.req.ContentLength; n > 0 {
		// A client can claim any length, so do not trust a large one.
		buf.Grow(int(min(n, 1<<20)) + bytes.MinRead)
	}
	if _, err := buf.ReadFrom(body); err != nil {
		return nil, bodyError(err, errBodyRead)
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
