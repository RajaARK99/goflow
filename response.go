package goflow

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
)

// response records whether, and with which status, a response was started.
type response struct {
	http.ResponseWriter
	status int
}

// WriteHeader records the status and passes it on.
func (w *response) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write starts the response if necessary.
func (w *response) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets [http.ResponseController] reach the original writer.
func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// FlushError is found by [http.ResponseController]. A flush sends the header.
func (w *response) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err == nil && w.status == 0 {
		w.status = http.StatusOK
	}
	return err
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
