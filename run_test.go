package goflow

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLC7_RunReportsMistakes(t *testing.T) {
	quiet := WithLogger(slog.New(slog.DiscardHandler))
	ok := func(c *Context) error { return c.NoContent() }

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	// The address is in use, so the first error shows that Run did not listen.
	r := New(quiet)
	r.GET("/a", ok)
	r.GET("/a", ok)
	if err := r.Run(addr); err == nil || !strings.Contains(err.Error(), "invalid router") {
		t.Errorf("invalid router: %v", err)
	}
	r = New(quiet)
	r.GET("/a", ok)
	if _, isNet := errors.AsType[*net.OpError](r.Run(addr)); !isNet {
		t.Error("an address in use was not reported")
	}
}

func TestLC7_RunFinishesRequests(t *testing.T) {
	for name, tt := range map[string]struct {
		grace   time.Duration
		finish  bool // the handler ends in time
		wantErr error
	}{
		"in time":  {time.Minute, true, nil},
		"too late": {50 * time.Millisecond, false, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			r := New(WithLogger(slog.New(slog.DiscardHandler)))
			r.GET("/slow", func(c *Context) error {
				close(started)
				<-release
				return c.Text(200, "done")
			})
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			stopped := make(chan error, 1)
			go func() { stopped <- r.serveUntil(ctx, ln, tt.grace) }()

			body := make(chan string, 1)
			go func() {
				res, err := http.Get("http://" + ln.Addr().String() + "/slow")
				if err != nil {
					body <- "failed"
					return
				}
				defer res.Body.Close()
				b, _ := io.ReadAll(res.Body)
				body <- string(b)
			}()
			<-started
			stop()
			if tt.finish {
				select {
				case err := <-stopped:
					t.Fatalf("stopped during a request: %v", err)
				case <-time.After(50 * time.Millisecond):
				}
				close(release)
			} else {
				defer close(release)
			}
			if err := <-stopped; !errors.Is(err, tt.wantErr) {
				t.Errorf("error %v, want %v", err, tt.wantErr)
			}
			if got := <-body; (got == "done") != tt.finish {
				t.Errorf("response %q", got)
			}
		})
	}
}

func TestLC7_RunReportsAFailedListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	r := New(WithLogger(slog.New(slog.DiscardHandler)))
	if err := r.serveUntil(context.Background(), ln, time.Second); !errors.Is(err, net.ErrClosed) {
		t.Errorf("error %v", err)
	}
}
