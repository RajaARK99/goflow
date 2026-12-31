package goflow

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow/z"
)

func streamServer(t *testing.T, fn func(*Context, None, *Stream[string]) error) *httptest.Server {
	r := New(WithLogger(slog.New(slog.DiscardHandler)))
	r.GET("/", Procedure().Events(z.String()).Stream(fn))
	if err := r.Finalize(); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(r)
	t.Cleanup(s.Close)
	return s
}

func TestSTREAM4_Heartbeat(t *testing.T) {
	old := heartbeat
	heartbeat = 20 * time.Millisecond
	defer func() { heartbeat = old }()
	release := make(chan bool)
	s := streamServer(t, func(_ *Context, _ None, out *Stream[string]) error {
		out.Open()
		<-release
		return out.Send("x")
	})
	res, err := http.Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	r := bufio.NewReader(res.Body)
	for range 3 {
		line, _ := r.ReadString('\n')
		blank, err := r.ReadString('\n')
		if line != ":\n" || blank != "\n" || err != nil {
			t.Fatalf("%q %q %v", line, blank, err)
		}
	}
	close(release)
	if rest, err := io.ReadAll(r); !strings.HasSuffix(string(rest), "data: \"x\"\n\n") || err != nil {
		t.Errorf("%q %v", rest, err)
	}
}

func TestSTREAM5_SlowReader(t *testing.T) {
	old := eventTimeout
	eventTimeout = 100 * time.Millisecond
	defer func() { eventTimeout = old }()
	ended := make(chan error, 1)
	s := streamServer(t, func(_ *Context, _ None, out *Stream[string]) error {
		big := strings.Repeat("x", 1<<20)
		for {
			if err := out.Send(big); err != nil {
				ended <- err
				return err
			}
		}
	})
	conn, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n") // and never read
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end")
	}
}

func TestSTREAM6_StopsWithTheServer(t *testing.T) {
	r := New(WithLogger(slog.New(slog.DiscardHandler)))
	cleaned := false
	r.GET("/", Procedure().Events(z.String()).Stream(func(c *Context, _ None, out *Stream[string]) error {
		out.Send("hello")
		<-c.Context().Done()
		time.Sleep(50 * time.Millisecond)
		cleaned = true
		return c.Context().Err()
	}))
	if err := r.Finalize(); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- r.serveUntil(ctx, ln, 5*time.Second) }()
	res, err := http.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	br := bufio.NewReader(res.Body)
	br.ReadString('\n')
	start := time.Now()
	stop()
	if err := <-stopped; err != nil || !cleaned || time.Since(start) > 3*time.Second {
		t.Errorf("%v after %v, cleaned %v", err, time.Since(start), cleaned)
	}
	if _, err := io.ReadAll(br); err != nil {
		t.Errorf("the stream was cut: %v", err)
	}
}
