package ws_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/RajaARK99/goflow"
	ws "github.com/RajaARK99/goflow/adapters/websocket"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

type message struct {
	Text string `json:"text"`
}

var messageSchema = z.For(func(m *message, r *z.Rules) { r.String(&m.Text).Min(1).Max(200000) })

type conn = ws.Conn[message, message]

func server(t *testing.T, cfg ws.Config, fn func(*goflow.Context, *conn) error, failures *atomic.Int32) (*goflow.Router, string) {
	t.Helper()
	api := goflow.New(goflow.WithLogger(slog.New(slog.DiscardHandler)),
		goflow.WithCORS(goflow.CORSConfig{Origins: []string{"https://app.example.com"}, Credentials: true}),
		goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) {
			if ev.Public.Status >= 500 && failures != nil {
				failures.Add(1)
			}
		}))
	api.Use(middleware.Compress(), middleware.RequestID(middleware.RequestIDConfig{}))
	api.GET("/ws", ws.Handler(cfg, messageSchema, messageSchema, fn), goflow.Hidden())
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(api)
	s.Config.RegisterOnShutdown(api.StopStreams)
	t.Cleanup(s.Close)
	return api, s.URL + "/ws"
}

func dial(t *testing.T, url string, header ...string) *websocket.Conn {
	t.Helper()
	opts := &websocket.DialOptions{HTTPHeader: http.Header{}}
	for i := 0; i < len(header); i += 2 {
		opts.HTTPHeader.Set(header[i], header[i+1])
	}
	c, _, err := websocket.Dial(t.Context(), url, opts)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(1 << 20)
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func ask(t *testing.T, c *websocket.Conn, send, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if send != "" {
		if err := c.Write(ctx, websocket.MessageText, []byte(send)); err != nil {
			t.Fatal(err)
		}
	}
	if _, got, err := c.Read(ctx); err != nil || string(got) != want {
		t.Fatalf("%q, %v; want %q", got, err, want)
	}
}

func wantClose(t *testing.T, c *websocket.Conn, code websocket.StatusCode, reason string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if e, ok := errors.AsType[websocket.CloseError](err); !ok || e.Code != code || e.Reason != reason {
			t.Errorf("closed with %v, want %v %q", err, code, reason)
		}
		return
	}
}

func echo(_ *goflow.Context, c *conn) error {
	for {
		m, err := c.Receive()
		if _, invalid := errors.AsType[*z.Error](err); invalid && m.Text == "" {
			if err := c.Send(message{"what? " + err.Error()}); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := c.Send(message{"you said " + m.Text}); err != nil {
			return err
		}
	}
}

func TestWS1_Messages(t *testing.T) {
	var failures atomic.Int32
	_, url := server(t, ws.Config{}, echo, &failures)
	c := dial(t, url)
	ask(t, c, `{"text":"hi"}`, `{"text":"you said hi"}`)
	ask(t, c, `{"text":""}`, `{"text":"what? at text: Too small: expected string to have \u003e=1 characters"}`)
	ask(t, c, `{`, `{"text":"what? Invalid JSON"}`)
	ask(t, c, `{"text":"again"}`, `{"text":"you said again"}`)
	c.Close(websocket.StatusNormalClosure, "")

	c = dial(t, url)
	c.Write(t.Context(), websocket.MessageBinary, []byte("x"))
	wantClose(t, c, websocket.StatusUnsupportedData, "messages are JSON text")
	c = dial(t, url)
	c.Write(t.Context(), websocket.MessageText, []byte(`{"text":"`+strings.Repeat("x", 70000)+`"}`))
	wantClose(t, c, websocket.StatusMessageTooBig, "read limited at 65537 bytes")
	dial(t, url).CloseNow() // without a word
	time.Sleep(50 * time.Millisecond)
	if n := failures.Load(); n != 0 {
		t.Errorf("%d failures were reported", n)
	}
}

func TestWS2_Closing(t *testing.T) {
	var failures atomic.Int32
	_, url := server(t, ws.Config{}, func(_ *goflow.Context, c *conn) error {
		m, err := c.Receive()
		if err != nil {
			return err
		}
		switch m.Text {
		case "public":
			return goflow.NewError(403, "forbidden", "No").WithCause(errors.New("secret"))
		case "internal":
			return errors.New("secret")
		case "bad output":
			return c.Send(message{})
		case "panic":
			panic("secret")
		}
		return nil
	}, &failures)
	for _, tt := range []struct {
		send   string
		code   websocket.StatusCode
		reason string
	}{
		{`{"text":"bye"}`, 1000, ""}, {`{"text":"public"}`, 1008, "forbidden"}, {`{}`, 1008, "invalid_message"},
		{`{"text":"internal"}`, 1011, ""}, {`{"text":"bad output"}`, 1011, ""},
	} {
		c := dial(t, url)
		c.Write(t.Context(), websocket.MessageText, []byte(tt.send))
		wantClose(t, c, tt.code, tt.reason)
	}
	c := dial(t, url)
	c.Write(t.Context(), websocket.MessageText, []byte(`{"text":"panic"}`))
	if _, _, err := c.Read(t.Context()); err == nil {
		t.Error("still open after a panic")
	}
	time.Sleep(50 * time.Millisecond)
	if n := failures.Load(); n != 3 {
		t.Errorf("%d failures were reported, want 3", n)
	}
}

func TestWS3_Origins(t *testing.T) {
	_, url := server(t, ws.Config{}, echo, nil)
	for origin, status := range map[string]int{
		"": 101, "https://app.example.com": 101, strings.TrimSuffix(url, "/ws"): 101,
		"https://evil.org": 403, "null": 403, "https://app.example.com.evil.org": 403,
	} {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		c, res, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: h})
		if res == nil || res.StatusCode != status {
			t.Errorf("%q: %v, %v", origin, res, err)
		}
		if err == nil {
			c.CloseNow()
		}
	}
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusUpgradeRequired {
		t.Errorf("an ordinary request: %d %s", res.StatusCode, b)
	}
}

func TestWS4_ServerStops(t *testing.T) {
	ended := make(chan error, 1)
	api, url := server(t, ws.Config{}, func(_ *goflow.Context, c *conn) error {
		c.Send(message{"hello"})
		_, err := c.Receive()
		ended <- err
		return err
	}, nil)
	c := dial(t, url)
	ask(t, c, "", `{"text":"hello"}`)
	api.StopStreams()
	wantClose(t, c, websocket.StatusGoingAway, "the server is stopping")
	if err := <-ended; !errors.Is(err, ws.ErrClosed) {
		t.Errorf("%v", err)
	}
}

func TestWS5_DeadAndBusy(t *testing.T) {
	cfg := ws.Config{PingInterval: 30 * time.Millisecond, SendTimeout: 100 * time.Millisecond}
	ended := make(chan error, 1)
	_, url := server(t, cfg, func(_ *goflow.Context, c *conn) error {
		_, err := c.Receive()
		ended <- err
		return err
	}, nil)
	dial(t, url) // never reads, so it does not answer pings
	select {
	case err := <-ended:
		if !errors.Is(err, ws.ErrClosed) {
			t.Errorf("%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a dead client was not found")
	}

	_, url = server(t, cfg, func(_ *goflow.Context, c *conn) error {
		c.Receive()
		time.Sleep(400 * time.Millisecond) // busy for longer than a ping may take
		return c.Send(message{"done"})
	}, nil)
	c := dial(t, url)
	c.Write(t.Context(), websocket.MessageText, []byte(`{"text":"a"}`))
	c.Write(t.Context(), websocket.MessageText, []byte(`{"text":"b"}`))
	ask(t, c, "", `{"text":"done"}`)
}

func TestWS6_Mistakes(t *testing.T) {
	for want, ep := range map[string]*goflow.Endpoint{
		"incoming messages": ws.Handler(ws.Config{}, z.String(), messageSchema, echo),
		"outgoing messages": ws.Handler(ws.Config{}, messageSchema, z.String(), echo),
		"handler is nil":    ws.Handler[message, message](ws.Config{}, messageSchema, messageSchema, nil),
		"negative":          ws.Handler(ws.Config{MaxMessage: -1}, messageSchema, messageSchema, echo),
	} {
		api := goflow.New()
		api.GET("/", ep)
		if err := api.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}
