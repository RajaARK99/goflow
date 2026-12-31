package goflow

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RajaARK99/goflow/z"
)

const (
	eventStream = "text/event-stream"
	jsonLines   = "application/jsonl"
)

// Changed by tests only.
var (
	heartbeat    = defaultHeartbeat
	eventTimeout = defaultEventTimeout
)

// ErrStreamClosed is returned by the methods of [Stream] if the client has
// gone or reads too slowly. Return it, or any error that wraps it, to end the
// handler; it is not logged as a failure.
var ErrStreamClosed = errors.New("goflow: the stream is closed")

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
