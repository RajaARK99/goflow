package goflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/z"
)

const (
	eventStream = "text/event-stream"
	jsonLines   = "application/jsonl"
)

// Changed by tests only.
var (
	heartbeat    = 15 * time.Second
	eventTimeout = 10 * time.Second
)

// ErrStreamClosed is returned by the methods of [Stream] if the client has
// gone or reads too slowly. Return it, or any error that wraps it, to end the
// handler; it is not logged as a failure.
var ErrStreamClosed = errors.New("goflow: the stream is closed")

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

// streamFormat turns values into the bytes of a stream.
type streamFormat[E any] struct {
	v     *z.Validator[E]
	lines bool
}

func (f *streamFormat[E]) append(buf *bytes.Buffer, id, name string, v E) error {
	if !f.lines {
		if strings.ContainsAny(id+name, "\r\n\x00") {
			return errors.New("the ID and name of an event must not contain line breaks")
		}
		if id != "" {
			buf.WriteString("id: " + id + "\n")
		}
		if name != "" {
			buf.WriteString("event: " + name + "\n")
		}
		buf.WriteString("data: ")
	}
	if err := f.v.Encode(buf, v); err != nil {
		return fmt.Errorf("the event does not satisfy its schema: %w", err)
	}
	buf.WriteByte('\n')
	if !f.lines {
		buf.WriteByte('\n')
	}
	return nil
}

// Event is a value with the other fields of a server-sent event. To send one
// value to many clients, make one Event and give it to all of their streams:
// it is checked and encoded only once. Do not change it after that.
type Event[E any] struct {
	// ID is what a browser sends as Last-Event-ID when it reconnects.
	ID string
	// Name selects the listener in the browser; the default is "message".
	Name string
	Data E

	encoded atomic.Pointer[encodedEvent]
}

type encodedEvent struct {
	format any // the *streamFormat that made it
	data   []byte
}

// Stream sends values to one client. Its methods may be called by several
// goroutines, but not after the handler has returned.
type Stream[E any] struct {
	c      *Context
	format *streamFormat[E]
	flush  *http.ResponseController

	mu     sync.Mutex
	open   bool
	closed bool
	failed error
	timer  *time.Timer
}

// Open starts the response. Send does it too, so it is only needed if the
// first value may take a while and the client should know that it is
// connected. Headers cannot be set afterwards.
func (s *Stream[E]) Open() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(nil)
}

// Send sends a value.
func (s *Stream[E]) Send(v E) error { return s.SendAll(v) }

// SendAll sends several values at once, which costs less than one by one.
func (s *Stream[E]) SendAll(values ...E) error {
	buf := getBuffer()
	defer putBuffer(buf)
	for _, v := range values {
		if err := s.format.append(buf, "", "", v); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(buf.Bytes())
}

// SendEvent sends a value with an ID and a name, or one that many clients
// get. With [JSONLines], only its data is sent.
func (s *Stream[E]) SendEvent(ev *Event[E]) error {
	enc := ev.encoded.Load()
	if enc == nil || enc.format != any(s.format) {
		var buf bytes.Buffer
		if err := s.format.append(&buf, ev.ID, ev.Name, ev.Data); err != nil {
			return err
		}
		enc = &encodedEvent{s.format, buf.Bytes()}
		ev.encoded.Store(enc)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(enc.data)
}

// LastEventID returns the ID of the last event that a reconnecting browser
// received, or "".
func (s *Stream[E]) LastEventID() string { return s.c.Header("Last-Event-ID") }

// write sends data, after the header if necessary.
func (s *Stream[E]) write(data []byte) error {
	if s.closed || s.failed != nil {
		return ErrStreamClosed
	}
	if !s.open {
		if err := s.c.canRespond(http.StatusOK); err != nil {
			return err
		}
		s.open = true
		h := s.c.res.Header()
		h.Set("Content-Type", eventStream)
		if s.format.lines {
			h.Set("Content-Type", jsonLines)
		}
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no") // nginx would collect the events
		s.c.res.WriteHeader(http.StatusOK)
		if !s.format.lines {
			s.timer = time.AfterFunc(heartbeat, s.beat)
		}
	}
	if s.timer != nil {
		s.timer.Reset(heartbeat)
	}
	_ = s.flush.SetWriteDeadline(time.Now().Add(eventTimeout)) // not every server has it
	_, err := s.c.res.Write(data)
	if err == nil {
		err = s.flush.Flush()
	}
	if errors.Is(err, http.ErrNotSupported) {
		s.failed = err
		return errors.New("goflow: a stream cannot flush, because a middleware hides the response writer; it needs a method Unwrap() http.ResponseWriter")
	}
	if err != nil {
		s.failed = err
		return fmt.Errorf("%w: %w", ErrStreamClosed, err)
	}
	return nil
}

// beat sends a comment, so that proxies do not take the connection for dead.
func (s *Stream[E]) beat() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.write([]byte(":\n\n"))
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

func (s *Stream[E]) opened() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open
}

// end makes sure that a stream without values is still a stream.
func (s *Stream[E]) end() error {
	if s.opened() {
		return nil
	}
	_ = s.Open()
	return nil
}

// StreamContext returns a context for work that has no end of its own, such
// as a connection that stays open. Unlike [Context.Context], it also ends when
// the server is asked to stop. Call done when the work has ended; [Router.Run]
// waits for that. Procedures with [ProcedureBuilder.Stream] already use it.
func (c *Context) StreamContext() (ctx context.Context, done context.CancelFunc) {
	r := c.router
	ctx, cancel := context.WithCancel(c.Context())
	unlink := context.AfterFunc(r.stopping, cancel)
	r.streams.Add(1)
	return ctx, sync.OnceFunc(func() {
		unlink()
		cancel()
		r.streams.Add(-1)
	})
}

// StopStreams ends the contexts of all streams, which would otherwise keep a
// server from stopping. [Router.Run] does it. For a server of your own, use
//
//	server.RegisterOnShutdown(api.StopStreams)
func (r *Router) StopStreams() { r.stopStreams() }

// waitForStreams waits until the work of all StreamContexts has ended.
func (r *Router) waitForStreams(ctx context.Context) error {
	for r.streams.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return nil
}

// streamContent describes a stream for the OpenAPI document.
func (g *generator) streamContent(op *operation) *ordered.Object {
	b := &op.reg.proc.def
	item := any(g.schemas.Convert(b.events))
	kind := jsonLines
	if !b.lines {
		kind = eventStream
		data := object1("type", "string")
		data.Set("contentMediaType", "application/json")
		data.Set("contentSchema", item)
		props := object1("data", data)
		props.Set("event", object1("type", "string"))
		props.Set("id", object1("type", "string"))
		event := object1("type", "object")
		event.Set("properties", props)
		event.Set("required", []string{"data"})
		item = event
	}
	media := new(ordered.Object)
	if g.old {
		g.report(op, "needs_openapi_3_2", "OpenAPI 3.1 cannot describe the values of a stream")
		media.Set("schema", object1("type", "string"))
	} else {
		media.Set("itemSchema", item)
	}
	return object1(kind, media)
}
