package goflow

import (
	"errors"
	"log/slog"
	"time"

	"github.com/RajaARK99/goflow/z"
)

const defaultMaxBody = 1 << 20

// Option configures a [Router].
type Option func(*config)

type config struct {
	maxBody      int64
	logger       *slog.Logger
	mapError     func(error) *Error
	handleError  func(*Context, *Error)
	hook         func(*Context, ErrorEvent)
	messages     func(*Context, z.Issue) string
	openAPI      *OpenAPIConfig
	cors         *cors
	uploadMemory int64
	bodyTimeout  time.Duration
	registerErrs []error
}

var errBodyLimit = errors.New("body limit must be positive")

// WithMaxBodyBytes sets the limit for [Context.Body] and [Context.BindJSON].
// The default is 1 MiB. It must be positive.
func WithMaxBodyBytes(n int64) Option {
	return func(c *config) {
		if n <= 0 {
			c.registerErrs = append(c.registerErrs, errBodyLimit)
			return
		}
		c.maxBody = n
	}
}

// WithLogger sets the logger. The default is [slog.Default].
func WithLogger(l *slog.Logger) Option {
	return func(c *config) {
		if l != nil {
			c.logger = l
		}
	}
}

// WithErrorMapper translates application errors into client-safe ones. It
// runs before the search for an [Error] in the chain. Returning nil leaves
// the error to the default rules.
func WithErrorMapper(fn func(err error) *Error) Option {
	return func(c *config) { c.mapError = fn }
}

// WithErrorHandler replaces the writing of error responses. e is safe to send
// and does not carry its cause. If fn writes nothing, the default response is
// sent.
func WithErrorHandler(fn func(ctx *Context, e *Error)) Option {
	return func(c *config) { c.handleError = fn }
}

// WithMessages supplies messages for input issues whose rule and schema have
// none, for example in the language of the user. Returning "" selects the
// English text.
func WithMessages(fn func(ctx *Context, iss z.Issue) string) Option {
	return func(c *config) { c.messages = fn }
}

// WithErrorHook observes every failed request exactly once, before the
// response is written. Use it for metrics and error tracking.
func WithErrorHook(fn func(ctx *Context, ev ErrorEvent)) Option {
	return func(c *config) { c.hook = fn }
}
