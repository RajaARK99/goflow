// Package ws connects WebSockets to goflow, with typed messages that are
// checked by schemas in both directions:
//
//	chat := ws.Handler(ws.Config{}, MessageSchema, ReplySchema,
//		func(ctx *goflow.Context, conn *ws.Conn[Message, Reply]) error {
//			for {
//				msg, err := conn.Receive()
//				if err != nil {
//					return err
//				}
//				if err := conn.Send(Reply{Text: msg.Text}); err != nil {
//					return err
//				}
//			}
//		})
//
//	api.GET("/chat", chat, goflow.Hidden()) // OpenAPI cannot describe it
//
// The protocol is that of github.com/coder/websocket.
package ws

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

// Defaults of Config.
const (
	defaultMaxMessage   = 64 << 10 // bytes
	defaultSendTimeout  = 10 * time.Second
	defaultPingInterval = 30 * time.Second
)

// Config has the limits of a connection. The zero value is fine.
type Config struct {
	// MaxMessage is the largest message in bytes. The default is 64 KiB.
	MaxMessage int64
	// SendTimeout is how long a client may take to accept a message before
	// the connection is closed. The default is 10 seconds.
	SendTimeout time.Duration
	// PingInterval is how often the client has to prove that it is there. The
	// default is 30 seconds.
	PingInterval time.Duration
}

// ErrClosed is returned when the connection has ended. Return it, or an error
// that wraps it, to end the handler; it is not logged as a failure.
var ErrClosed = errors.New("ws: the connection is closed")

// Conn is a connection that receives In and sends Out.
type Conn[In, Out any] struct {
	conn *websocket.Conn
	ctx  context.Context
	cfg  Config
	in   *z.Validator[In]
	out  *z.Validator[Out]

	messages chan []byte // from the reader, which also handles pings
	waiting  atomic.Bool // the reader waits for Receive
	reason   error       // why the reader ended; set before messages is closed
}

// Context ends when the connection does, or when the server is asked to stop.
func (c *Conn[In, Out]) Context() context.Context { return c.ctx }

// Receive waits for the next message. If the message does not satisfy its
// schema, the error is a [*z.Error] and the connection can still be used: tell
// the client, or return the error to close the connection. Any other error
// wraps [ErrClosed]. Receive must not be called by several goroutines.
func (c *Conn[In, Out]) Receive() (In, error) {
	var zero In
	select {
	case <-c.ctx.Done():
		return zero, ErrClosed
	case data, ok := <-c.messages:
		if !ok {
			return zero, c.reason
		}
		v, err := c.in.Parse(data)
		if errors.Is(err, z.ErrInvalidJSON) {
			err = &z.Error{Issues: []z.Issue{{Code: z.Custom, Message: "Invalid JSON"}}}
		}
		return v, err
	}
}

// Send sends a message. It may be called by several goroutines, also during
// Receive.
func (c *Conn[In, Out]) Send(v Out) error {
	var buf bytes.Buffer
	if err := c.out.Encode(&buf, v); err != nil {
		// Not wrapped, so that it is not taken for a mistake of the client.
		return fmt.Errorf("ws: the message does not satisfy its schema: %v", err)
	}
	if c.ctx.Err() != nil {
		return ErrClosed
	}
	// Not c.ctx: ending the context of a write breaks the connection, and the
	// client would not be told why.
	ctx, cancel := context.WithTimeout(context.Background(), c.cfg.SendTimeout)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, buf.Bytes()); err != nil {
		return fmt.Errorf("%w: %w", ErrClosed, err)
	}
	return nil
}

// read receives messages until the connection is closed.
func (c *Conn[In, Out]) read(end context.CancelFunc) {
	defer end()
	defer close(c.messages)
	for {
		typ, data, err := c.conn.Read(context.Background())
		if err == nil && typ != websocket.MessageText {
			c.conn.Close(websocket.StatusUnsupportedData, "messages are JSON text")
			err = errors.New("the client sent a binary message")
		}
		if err != nil {
			c.reason = fmt.Errorf("%w: %w", ErrClosed, err)
			return
		}
		c.waiting.Store(true)
		select {
		case c.messages <- data:
		case <-c.ctx.Done():
			c.reason = ErrClosed
			return
		}
		c.waiting.Store(false)
	}
}

// ping finds connections whose other end has disappeared without a word.
func (c *Conn[In, Out]) ping(end context.CancelFunc) {
	t := time.NewTicker(c.cfg.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), c.cfg.SendTimeout)
		err := c.conn.Ping(ctx)
		cancel()
		// While the handler is busy with a message, nobody reads the answer.
		if err != nil && !c.waiting.Load() {
			end()
			return
		}
	}
}

type handler[In, Out any] struct {
	cfg Config
	in  *z.Validator[In]
	out *z.Validator[Out]
	fn  func(*goflow.Context, *Conn[In, Out]) error
}

// Handler makes an endpoint for WebSocket connections. The messages of the
// client have to satisfy in, and those of the server out. Register it for GET,
// with [goflow.Hidden], because OpenAPI cannot describe the messages.
//
// Browsers may connect from the same host and from the websites that
// [goflow.WithCORS] allows to use credentials. They cannot send an
// Authorization header, so check the user with a cookie, or with a token in
// the first message.
//
// The connection ends when fn returns: normally for nil, with the code of a
// [goflow.Error] as the reason, and as an internal error otherwise, which is
// logged. The context ends when the server is asked to stop.
//
// Mistakes in the schemas make [goflow.Router.Finalize] fail.
func Handler[In, Out any](cfg Config, in, out z.Schema, fn func(ctx *goflow.Context, conn *Conn[In, Out]) error) *goflow.Endpoint {
	if cfg.MaxMessage == 0 {
		cfg.MaxMessage = defaultMaxMessage
	}
	if cfg.SendTimeout == 0 {
		cfg.SendTimeout = defaultSendTimeout
	}
	if cfg.PingInterval == 0 {
		cfg.PingInterval = defaultPingInterval
	}
	h := handler[In, Out]{cfg: cfg, fn: fn}
	var errs []error
	var err error
	if h.in, err = z.Compile[In](in); err != nil {
		errs = append(errs, fmt.Errorf("incoming messages: %w", err))
	}
	if h.out, err = z.Compile[Out](out, z.ForOutput()); err != nil {
		errs = append(errs, fmt.Errorf("outgoing messages: %w", err))
	}
	if fn == nil {
		errs = append(errs, errors.New("the handler is nil"))
	}
	if cfg.MaxMessage < 0 || cfg.SendTimeout < 0 || cfg.PingInterval < 0 {
		errs = append(errs, errors.New("a limit is negative"))
	}
	p := goflow.Procedure()
	if err := errors.Join(errs...); err != nil {
		p = p.Use(goflow.InvalidMiddleware(fmt.Errorf("ws: %w", err)))
	}
	return p.Handler(func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) { return goflow.None{}, h.serve(ctx) })
}

func (h *handler[In, Out]) serve(c *goflow.Context) error {
	if err := c.CheckOrigin(); err != nil {
		return err
	}
	conn, err := websocket.Accept(c.Writer(), c.Request(), &websocket.AcceptOptions{InsecureSkipVerify: true}) // checked above
	if err != nil {
		return nil // Accept has answered: the request was not for a WebSocket
	}
	conn.SetReadLimit(h.cfg.MaxMessage)

	stopping, done := c.StreamContext()
	defer done()
	ctx, end := context.WithCancel(stopping)
	defer end()
	ws := &Conn[In, Out]{conn: conn, ctx: ctx, cfg: h.cfg, in: h.in, out: h.out, messages: make(chan []byte)}
	var background sync.WaitGroup
	background.Go(func() { ws.read(end) })
	background.Go(func() { ws.ping(end) })
	defer func() { // also after a panic
		end()
		conn.CloseNow()
		background.Wait()
	}()

	err = h.fn(c, ws)
	code, reason := websocket.StatusNormalClosure, ""
	switch e, public := errors.AsType[*goflow.Error](err); {
	case err == nil:
	case public:
		code, reason, err = websocket.StatusPolicyViolation, e.Code, nil
	case isInvalid(err):
		code, reason, err = websocket.StatusPolicyViolation, "invalid_message", nil
	case stopping.Err() != nil:
		code, reason, err = websocket.StatusGoingAway, "the server is stopping", nil
	case errors.Is(err, ErrClosed), errors.Is(err, context.Canceled) && ctx.Err() != nil:
		err = nil
	default:
		code = websocket.StatusInternalError
	}
	end() // the reader must not wait for Receive any more
	_ = conn.Close(code, reason)
	return err // is logged
}

func isInvalid(err error) bool {
	_, ok := errors.AsType[*z.Error](err)
	return ok
}
