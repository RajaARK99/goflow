package goflow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/RajaARK99/goflow/z"
)

// Error is an error that is safe to show to clients. Everything except its
// cause may be sent.
type Error struct {
	Status  int    // 400 to 599
	Code    string // stable and machine-readable
	Message string
	Details any       // optional; encoded as JSON
	Issues  []z.Issue // what is wrong with the input

	cause error
}

// NewError creates an error. Keep it in a package variable and use
// [Error.WithCause] or [Error.WithDetails] where it occurs.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Error describes the error for logs, including its cause.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	s := e.Code + ": " + e.Message
	if e.cause != nil {
		s += ": " + e.cause.Error()
	}
	return s
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Is reports whether target is an [Error] with the same code, so that copies
// match the variable they were made from.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && e != nil && t != nil && e.Code == t.Code
}

// WithCause returns a copy that wraps err. The cause is logged, not sent.
func (e *Error) WithCause(err error) *Error {
	c := *e
	c.cause = err
	return &c
}

// WithDetails returns a copy with additional data for the client.
func (e *Error) WithDetails(v any) *Error {
	c := *e
	c.Details = v
	return &c
}

// ErrorEvent describes a failed request to the hook of [WithErrorHook]. It
// contains internal details and must not be sent to clients.
type ErrorEvent struct {
	Err       error  // as returned by the handler
	Public    *Error // what the client is told
	Panic     any    // the value, if the handler panicked
	Stack     []byte
	Committed bool // the response had already been started
}

var (
	errNotFound         = NewError(http.StatusNotFound, "not_found", "The requested resource does not exist.")
	errMethodNotAllowed = NewError(http.StatusMethodNotAllowed, "method_not_allowed", "The resource does not support this method.")
	errMalformedJSON    = NewError(http.StatusBadRequest, "malformed_json", "The request body is not valid JSON.")
	errMalformedQuery   = NewError(http.StatusBadRequest, "malformed_query", "The query string is not valid.")
	errMediaType        = NewError(http.StatusUnsupportedMediaType, "unsupported_media_type", "The request body must be application/json in UTF-8.")
	errBodyRequired     = NewError(http.StatusBadRequest, "body_required", "A request body is required.")
	errBodyRead         = NewError(http.StatusBadRequest, "body_read_failed", "The request body could not be read.")
	errBodyTooLarge     = NewError(http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large.")
	errValidation       = NewError(http.StatusUnprocessableEntity, "validation_failed", "The request is not valid.")
	errTimeout          = NewError(http.StatusServiceUnavailable, "timeout", "The request took too long.")
	internalError       = NewError(http.StatusInternalServerError, "internal", "An internal error occurred.")

	// errClientGone is reported to the hook but never written: there is
	// nobody left to read it. 499 is a common convention in access logs.
	errClientGone = NewError(499, "client_disconnected", "The client disconnected.")
)

// run calls the handler and turns its outcome into a response.
func (c *Context) run(h HandlerFunc) {
	defer func() {
		if v := recover(); v != nil {
			c.recovered(v)
		}
	}()
	c.finish(h(c))
}

// finish completes the response after a [WrapHTTP] layer or the whole chain
// has returned. A failure that an inner layer already handled is not handled
// again.
func (c *Context) finish(err error) {
	if c.failed {
		return
	}
	if err != nil {
		c.fail(ErrorEvent{Err: err, Public: c.resolve(err)})
		return
	}
	if !c.Committed() && !c.implicit {
		c.router.cfg.logger.LogAttrs(c.Context(), slog.LevelWarn, "goflow: handler returned without a response",
			append([]slog.Attr{slog.String("code", "no_response"), slog.String("method", c.req.Method), slog.String("route", c.RoutePattern())}, c.logAttrs()...)...)
		c.res.WriteHeader(http.StatusNoContent)
	}
}

func (c *Context) recovered(v any) {
	if v == http.ErrAbortHandler {
		panic(v)
	}
	err, ok := v.(error)
	if ok {
		err = fmt.Errorf("panic: %w", err)
	} else {
		err = fmt.Errorf("panic: %v", v)
	}
	committed := c.Committed()
	c.fail(ErrorEvent{Err: err, Public: internalError, Panic: v, Stack: debug.Stack()})
	if committed {
		// Break the connection, so that the client does not take a truncated
		// response for a complete one.
		panic(http.ErrAbortHandler)
	}
}

// resolve decides what the client is told about err.
func (c *Context) resolve(err error) *Error {
	// A body that is too slow also ends the context, but the client is there.
	if errors.Is(c.orig.Context().Err(), context.Canceled) && !errors.Is(err, errBodyTimeout) {
		return errClientGone
	}
	if errors.Is(err, context.DeadlineExceeded) && errors.Is(c.Context().Err(), context.DeadlineExceeded) {
		return errTimeout
	}
	var e *Error
	if m := c.router.cfg.mapError; m != nil {
		c.guard("error mapper", func() { e = m(err) })
	}
	if e == nil {
		e, _ = errors.AsType[*Error](err)
	}
	if e == nil || e.Status < 400 || e.Status > 599 || e.Code == "" {
		return internalError
	}
	public := *e
	public.cause = nil
	return &public
}

// fail logs and reports a failure and, if possible, writes the response.
func (c *Context) fail(ev ErrorEvent) {
	c.failed = true
	cfg := &c.router.cfg
	ev.Committed = c.Committed()

	level := slog.LevelDebug
	if ev.Public.Status >= 500 {
		level = slog.LevelError
	}
	attrs := []slog.Attr{
		slog.String("code", ev.Public.Code), slog.Int("status", ev.Public.Status),
		slog.String("method", c.req.Method), slog.String("route", c.RoutePattern()),
		slog.Bool("committed", ev.Committed), slog.Any("error", ev.Err),
	}
	if ev.Stack != nil {
		attrs = append(attrs, slog.String("stack", string(ev.Stack)))
	}
	cfg.logger.LogAttrs(c.Context(), level, "goflow: request failed", append(attrs, c.logAttrs()...)...)

	if cfg.hook != nil {
		c.guard("error hook", func() { cfg.hook(c, ev) })
	}
	if ev.Public == errClientGone {
		return
	}
	if cfg.handleError != nil && !c.Committed() {
		c.guard("error handler", func() { cfg.handleError(c, ev.Public) })
	}
	if !c.Committed() {
		c.writeProblem(ev.Public)
	}
}

// guard keeps a panic in an application callback from hiding the original
// failure.
func (c *Context) guard(what string, f func()) {
	defer func() {
		if v := recover(); v != nil {
			c.router.cfg.logger.ErrorContext(c.Context(), "goflow: "+what+" panicked",
				"panic", v, "stack", string(debug.Stack()))
		}
	}()
	f()
}

// problem is the RFC 9457 response body. The "type" member is left out, which
// means "about:blank".
type problem struct {
	Title   string    `json:"title"`
	Status  int       `json:"status"`
	Detail  string    `json:"detail"`
	Code    string    `json:"code"`
	Details any       `json:"details,omitempty"`
	Errors  []z.Issue `json:"errors,omitempty"`
}

func problemOf(e *Error) problem {
	return problem{http.StatusText(e.Status), e.Status, e.Message, e.Code, e.Details, e.Issues}
}

func (c *Context) writeProblem(e *Error) {
	buf := getBuffer()
	defer putBuffer(buf)
	if err := encodeJSON(buf, problemOf(e)); err != nil {
		c.router.cfg.logger.ErrorContext(c.Context(), "goflow: error details cannot be encoded", "code", e.Code, "error", err)
		c.writeProblem(internalError)
		return
	}
	if err := c.Bytes(e.Status, "application/problem+json", buf.Bytes()); err != nil {
		c.router.cfg.logger.DebugContext(c.Context(), "goflow: error response not sent", "error", err)
	}
}
