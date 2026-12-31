package middleware_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/middleware"
)

func router(t testing.TB, h goflow.HandlerFunc, mw ...goflow.Middleware) *goflow.Router {
	t.Helper()
	r := goflow.New(goflow.WithLogger(slog.New(slog.DiscardHandler)))
	r.Use(mw...)
	r.GET("/a", h)
	if err := r.Finalize(); err != nil {
		t.Fatal(err)
	}
	return r
}

func get(h http.Handler, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/a", nil)
	for i := 0; i < len(header); i += 2 {
		if header[i] == "RemoteAddr" {
			r.RemoteAddr = header[i+1]
			continue
		}
		r.Header.Add(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func ok(c *goflow.Context) error { return c.Text(200, "ok") }

func TestMistakes(t *testing.T) {
	for want, mw := range map[string]goflow.Middleware{
		"Timeout: the duration":   middleware.Timeout(0),
		"Requests and Per":        middleware.RateLimit(middleware.Limit{Requests: 1}),
		"per nanosecond":          middleware.RateLimit(middleware.Limit{Requests: 10, Per: 1}),
		`"x" is not an address`:   middleware.RateLimit(middleware.Limit{Requests: 1, Per: 1, TrustedProxies: []string{"x"}}),
		"no effect together with": middleware.RateLimit(middleware.Limit{Requests: 1, Per: 1, TrustedProxies: []string{"::1"}, Key: middleware.RequestIDFrom}),
	} {
		r := goflow.New()
		r.Use(mw)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}

func TestTimeout(t *testing.T) {
	r := router(t, func(c *goflow.Context) error { <-c.Context().Done(); return c.Context().Err() }, middleware.Timeout(time.Millisecond))
	if w := get(r); w.Code != 503 || !strings.Contains(w.Body.String(), `"timeout"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := get(router(t, ok, middleware.Timeout(time.Minute))); w.Code != 200 {
		t.Errorf("%d", w.Code)
	}
}

func TestRequestID(t *testing.T) {
	var log bytes.Buffer
	seen := ""
	r := goflow.New(goflow.WithLogger(slog.New(slog.NewTextHandler(&log, nil))))
	r.Use(middleware.RequestID(middleware.RequestIDConfig{}))
	r.GET("/a", func(c *goflow.Context) error { seen = middleware.RequestIDFrom(c); return errors.New("broken") })
	w := get(r, "X-Request-Id", "from-client")
	id := w.Header().Get("X-Request-Id")
	if len(id) != 36 || id != seen || !strings.Contains(log.String(), "request_id="+id) {
		t.Errorf("header %q, handler %q, log %s", id, seen, &log)
	}
	if other := get(r).Header().Get("X-Request-Id"); other == id {
		t.Error("two requests have the same ID")
	}

	r = router(t, ok, middleware.RequestID(middleware.RequestIDConfig{TrustIncoming: true}))
	for in, kept := range map[string]bool{"from-proxy_1.2": true, "": false, "a b": false, "a\nb": false, "é": false, strings.Repeat("a", 129): false} {
		if got := get(r, "X-Request-Id", in).Header().Get("X-Request-Id"); (got == in) != kept || got == "" {
			t.Errorf("%q became %q", in, got)
		}
	}
	router(t, func(c *goflow.Context) error {
		if id := middleware.RequestIDFrom(c); id != "" {
			t.Errorf("ID %q without the middleware", id)
		}
		return nil
	})
}

func TestRateLimit(t *testing.T) {
	r := router(t, ok, middleware.RateLimit(middleware.Limit{Requests: 2, Per: time.Hour}))
	for i, want := range []int{200, 200, 429, 429} {
		w := get(r, "RemoteAddr", "1.2.3.4:1000")
		if w.Code != want {
			t.Fatalf("request %d: %d", i, w.Code)
		}
		if retry := w.Header().Get("Retry-After"); want == 429 && retry != "1800" {
			t.Errorf("Retry-After %q", retry)
		}
	}
	if w := get(r, "RemoteAddr", "1.2.3.5:1000", "X-Forwarded-For", "1.2.3.4"); w.Code != 200 {
		t.Errorf("another client: %d", w.Code)
	}

	r = router(t, ok, middleware.RateLimit(middleware.Limit{Requests: 1, Per: time.Hour, Key: func(*goflow.Context) string { return "" }}))
	if get(r); get(r).Code != 200 {
		t.Error("the empty key was limited")
	}
}

func TestClientAddress(t *testing.T) {
	var keys []string
	store := storeFunc(func(_ context.Context, key string) (time.Duration, error) { keys = append(keys, key); return 0, nil })
	r := router(t, ok, middleware.RateLimit(middleware.Limit{Requests: 1, Per: time.Second, Store: store, TrustedProxies: []string{"10.0.0.0/8", "::1"}}))
	for _, tt := range []struct{ remote, forwarded, want string }{
		{"1.2.3.4:1", "", "1.2.3.4"},
		{"1.2.3.4:1", "9.9.9.9", "1.2.3.4"}, // not from a proxy
		{"[::ffff:1.2.3.4]:1", "", "1.2.3.4"},
		{"10.0.0.1:1", "9.9.9.9", "9.9.9.9"},
		{"10.0.0.1:1", "6.6.6.6, 9.9.9.9, 10.0.0.2", "9.9.9.9"}, // the first was invented
		{"10.0.0.1:1", "", "10.0.0.1"},
		{"10.0.0.1:1", "6.6.6.6, nonsense", "10.0.0.1"},
		{"[::1]:1", "2001:db8:1:2:3::4", "2001:db8:1:2::"},
		{"[2001:db8:1:2:9::1]:1", "", "2001:db8:1:2::"},
		{"@", "", "@"},
	} {
		keys = nil
		if get(r, "RemoteAddr", tt.remote, "X-Forwarded-For", tt.forwarded); len(keys) != 1 || keys[0] != tt.want {
			t.Errorf("%+v: %q", tt, keys)
		}
	}
}

type storeFunc func(context.Context, string) (time.Duration, error)

func (f storeFunc) Take(ctx context.Context, key string, _ int, _ time.Duration) (time.Duration, error) {
	return f(ctx, key)
}

func TestStoreFailure(t *testing.T) {
	reported := 0
	limit := middleware.Limit{Requests: 1, Per: time.Second, OnError: func(*goflow.Context, error) { reported++ },
		Store: storeFunc(func(ctx context.Context, _ string) (time.Duration, error) { <-ctx.Done(); return time.Hour, ctx.Err() })}
	if w := get(router(t, ok, middleware.RateLimit(limit))); w.Code != 200 {
		t.Errorf("open: %d", w.Code)
	}
	limit.Refuse = true
	if w := get(router(t, ok, middleware.RateLimit(limit))); w.Code != 503 || !strings.Contains(w.Body.String(), "limiter_unavailable") {
		t.Errorf("closed: %d %s", w.Code, w.Body)
	}
	if reported != 2 {
		t.Errorf("%d failures were reported", reported)
	}
}

func TestMemoryStoreConcurrently(t *testing.T) {
	var s middleware.MemoryStore
	var mu sync.Mutex
	var wg sync.WaitGroup
	allowed := map[string]int{}
	for range 8 {
		wg.Go(func() {
			for i := range 1000 {
				key := fmt.Sprint(i % 10)
				if wait, _ := s.Take(t.Context(), key, 50, time.Hour); wait == 0 {
					mu.Lock()
					allowed[key]++
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	for key, n := range allowed {
		if n != 50 {
			t.Errorf("%s: %d requests were allowed", key, n)
		}
	}
}

var big = strings.Repeat(`{"name":"Ada"},`, 200)

func TestCompress(t *testing.T) {
	respond := func(contentType, body string, header ...string) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			for i := 0; i < len(header); i += 2 {
				c.SetHeader(header[i], header[i+1])
			}
			return c.Bytes(200, contentType, []byte(body))
		}
	}
	for name, tt := range map[string]struct {
		accept string
		h      goflow.HandlerFunc
		zipped bool
	}{
		"json":            {"br, gzip", respond("application/json", big), true},
		"any":             {"*", respond("text/html; charset=utf-8", big), true},
		"weight":          {"gzip;q=0.5", respond("application/problem+json", big), true},
		"refused":         {"gzip;q=0, *", respond("application/json", big), false},
		"not asked":       {"", respond("application/json", big), false},
		"small":           {"gzip", respond("application/json", "{}"), false},
		"image":           {"gzip", respond("image/png", big), false},
		"events":          {"gzip", respond("text/event-stream", big), false},
		"already encoded": {"gzip", respond("application/json", big, "Content-Encoding", "br"), false},
		"no-transform":    {"gzip", respond("application/json", big, "Cache-Control", "private, no-transform"), false},
		"part":            {"gzip", respond("text/plain", big, "Content-Range", "bytes 0-1/2"), false},
		"net/http": {"gzip", goflow.FromHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for i := 0; i < len(big); i += 100 {
				io.WriteString(w, big[i:min(i+100, len(big))])
			}
		})), true},
	} {
		w := get(router(t, tt.h, middleware.Compress()), "Accept-Encoding", tt.accept)
		body := w.Body.String()
		if zipped := w.Header().Get("Content-Encoding") == "gzip"; zipped != tt.zipped {
			t.Errorf("%s: zipped %v, %v", name, zipped, w.Header())
		} else if zipped {
			if w.Header().Get("Content-Length") != "" || w.Body.Len() > len(big)/2 {
				t.Errorf("%s: %d bytes, %v", name, w.Body.Len(), w.Header())
			}
			zr, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(zr)
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			body = string(b)
		}
		if body != big && body != "{}" || !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") || w.Header().Get("Content-Type") == "" {
			t.Errorf("%s: body of %d bytes, %v", name, len(body), w.Header())
		}
	}
}

func TestCompressDetails(t *testing.T) {
	h := func(c *goflow.Context) error {
		c.SetHeader("ETag", `"1"`)
		c.SetHeader("Vary", "Accept-Encoding, Origin")
		return c.Bytes(201, "application/json", []byte(big))
	}
	w := get(router(t, h, middleware.Compress()), "Accept-Encoding", "gzip")
	if w.Code != 201 || w.Header().Get("ETag") != `W/"1"` || len(w.Header().Values("Vary")) != 1 {
		t.Errorf("%d %v", w.Code, w.Header())
	}

	// Errors are compressed too, and an empty response stays empty.
	long := goflow.NewError(409, "long", big)
	w = get(router(t, func(*goflow.Context) error { return long }, middleware.Compress()), "Accept-Encoding", "gzip")
	if w.Code != 409 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("error: %d %v", w.Code, w.Header())
	}
	w = get(router(t, (*goflow.Context).NoContent, middleware.Compress()), "Accept-Encoding", "gzip")
	if w.Code != 204 || w.Body.Len() != 0 || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("empty: %d %v", w.Code, w.Header())
	}
}

func TestCompressStreams(t *testing.T) {
	next := make(chan bool)
	s := httptest.NewServer(router(t, func(c *goflow.Context) error {
		c.SetHeader("Content-Type", "text/plain")
		io.WriteString(c.Writer(), "first")
		if err := http.NewResponseController(c.Writer()).Flush(); err != nil {
			t.Error(err)
		}
		<-next
		io.WriteString(c.Writer(), "second")
		return nil
	}, middleware.Compress()))
	defer s.Close()
	res, err := http.Get(s.URL + "/a") // the client asks for gzip and decodes it
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 5)
	if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != "first" || !res.Uncompressed {
		t.Errorf("%q, %v, compressed %v", b, err, res.Uncompressed)
	}
	next <- true
	if rest, err := io.ReadAll(res.Body); err != nil || string(rest) != "second" {
		t.Errorf("%q, %v", rest, err)
	}
}

func TestCompressAfterPanic(t *testing.T) {
	s := httptest.NewServer(router(t, func(c *goflow.Context) error {
		c.Bytes(200, "text/plain", []byte(big))
		panic("broken")
	}, middleware.Compress()))
	defer s.Close()
	for range 100 { // more than there are slots
		res, err := http.Get(s.URL + "/a")
		if err != nil {
			continue
		}
		if _, err := io.ReadAll(res.Body); err == nil {
			t.Fatal("the client took a broken response for a complete one")
		}
		if !res.Uncompressed {
			t.Fatal("a slot was not given back")
		}
		res.Body.Close()
	}
}

type nullWriter struct{ h http.Header }

func (w nullWriter) Header() http.Header         { return w.h }
func (w nullWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w nullWriter) WriteHeader(int)             {}

func TestBudgets(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates more")
	}
	quick := func(c *goflow.Context) error { c.Writer().WriteHeader(200); return nil }
	for name, tt := range map[string]struct {
		mw  goflow.Middleware
		max float64 // with the one of the Context
	}{
		"request ID": {middleware.RequestID(middleware.RequestIDConfig{}), 4},
		"rate limit": {middleware.RateLimit(middleware.Limit{Requests: 1e6, Per: time.Second}), 2},
	} {
		r := router(t, quick, tt.mw)
		w, req := nullWriter{http.Header{}}, httptest.NewRequest("GET", "/a", nil)
		if n := testing.AllocsPerRun(200, func() { r.ServeHTTP(w, req) }); n > tt.max {
			t.Errorf("%s: %v allocations", name, n)
		}
	}
}
