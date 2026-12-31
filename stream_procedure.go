package goflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/RajaARK99/goflow/z"
)

// StreamOption changes the format of a stream.
type StreamOption func(*ProcedureBuilder)

// JSONLines sends one JSON value per line with the content type
// application/jsonl, instead of server-sent events. It suits programs, while
// browsers have an EventSource for events.
func JSONLines() StreamOption { return func(b *ProcedureBuilder) { b.lines = true } }

// Events declares that the procedure answers with a stream of values that
// satisfy s. Finish it with [ProcedureBuilder.Stream].
func (b ProcedureBuilder) Events(s z.Schema, opts ...StreamOption) ProcedureBuilder {
	if b.events != nil {
		return b.problem("Events is called twice")
	}
	if s == nil {
		return b.problem("the schema of the events is nil")
	}
	b.events = s
	for _, opt := range opts {
		opt(&b)
	}
	return b
}

// Stream finishes a procedure that sends values while it runs:
//
//	goflow.Procedure().
//		Input(WatchSchema).
//		Events(PriceSchema).
//		Stream(func(ctx *goflow.Context, in Watch, out *goflow.Stream[Price]) error {
//			for price := range prices.Subscribe(ctx.Context()) {
//				if err := out.Send(price); err != nil {
//					return err
//				}
//			}
//			return nil
//		})
//
// The context ends when the client disconnects or the server is asked to
// stop, so the handler has to watch it. The stream ends when the handler
// returns.
//
// An error before the first value is an ordinary error response. Later, the
// client gets an event called "error" with the same contents, or with
// [JSONLines] a broken connection.
func (b ProcedureBuilder) Stream[I, E any](fn func(ctx *Context, in I, out *Stream[E]) error) *Endpoint {
	if fn == nil {
		b = b.problem("the handler is nil")
	}
	if b.events == nil {
		b = b.problem("Stream needs a schema, given with Events")
	}
	if b.output != nil || b.extOutput != nil || b.responses != nil || b.status != 0 {
		b = b.problem("a stream has Events instead of Output, Responses, and Status")
	}
	return &Endpoint{
		def: b, noInput: isNone[I](), stream: true,
		build: func(method string, params []string) (HandlerFunc, error) {
			read, inErr := inputReader[I](b, method, params)
			checks, checkErr := checksFor[I](b)
			var v *z.Validator[E]
			var outErr error
			if b.events != nil {
				if v, outErr = z.Compile[E](b.events, z.ForOutput()); outErr != nil {
					outErr = fmt.Errorf("events: %w", outErr)
				}
			}
			if err := errors.Join(append(b.problems[:len(b.problems):len(b.problems)], inErr, checkErr, outErr)...); err != nil {
				return nil, err
			}
			format := &streamFormat[E]{v, b.lines}
			return func(c *Context) error {
				var in I
				if err := read(c, &in); err != nil {
					return err
				}
				for _, check := range checks {
					if err := check(c, in); err != nil {
						return err
					}
				}
				return runStream(c, format, func(out *Stream[E]) error { return fn(c, in, out) })
			}, nil
		},
	}
}

func runStream[E any](c *Context, format *streamFormat[E], fn func(*Stream[E]) error) error {
	ctx, done := c.StreamContext()
	defer done()
	c.SetContext(ctx)
	s := &Stream[E]{c: c, format: format, flush: http.NewResponseController(c.res)}
	defer func() { // also after a panic
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closed = true
		if s.timer != nil {
			s.timer.Stop()
		}
		if s.open && s.failed == nil {
			_ = s.flush.SetWriteDeadline(time.Time{}) // the connection may be used again
		}
	}()
	if c.req.Method == http.MethodHead {
		return s.Open()
	}

	err := fn(s)
	switch {
	case errors.Is(err, ErrStreamClosed), err != nil && ctx.Err() != nil && errors.Is(err, context.Canceled):
		return s.end() // the client has gone, or the server stops
	case err == nil:
		return s.end()
	case !s.opened():
		return err
	case format.lines:
		c.fail(ErrorEvent{Err: err, Public: c.resolve(err)})
		panic(http.ErrAbortHandler) // or the client would take the data for complete
	}
	var buf bytes.Buffer
	buf.WriteString("event: error\ndata: ")
	e := c.resolve(err)
	if encodeJSON(&buf, problemOf(e)) == nil {
		buf.WriteString("\n\n")
		s.mu.Lock()
		_ = s.write(buf.Bytes())
		s.mu.Unlock()
	}
	return err // is logged; the response has started, so nothing else is sent
}
