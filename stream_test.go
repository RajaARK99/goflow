package goflow_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

type price struct {
	N int `json:"n"`
}

var priceSchema = z.For(func(p *price, r *z.Rules) { r.Int(&p.N).Min(1) })

type watch struct {
	What string `json:"what"`
}

func streamRouter(t *testing.T, fn func(*goflow.Context, watch, *goflow.Stream[price]) error, opts ...goflow.StreamOption) *goflow.Router {
	r := newRouter()
	r.GET("/:what", goflow.Procedure().Input(z.For[watch]()).
		Check(func(_ *goflow.Context, in watch) error {
			if in.What == "secret" {
				return goflow.NewError(403, "forbidden", "No")
			}
			return nil
		}).
		Events(priceSchema, opts...).Stream(fn))
	finalize(t, r)
	return r
}

func TestSTREAM1_Events(t *testing.T) {
	taken := goflow.NewError(409, "gone", "Gone")
	shared := &goflow.Event[price]{ID: "7", Name: "tick", Data: price{9}}
	fn := func(c *goflow.Context, in watch, out *goflow.Stream[price]) error {
		c.SetHeader("X-Extra", "1")
		switch in.What {
		case "early":
			return taken
		case "early-invalid":
			return out.Send(price{0})
		case "empty":
			return nil
		case "late":
			out.Send(price{1})
			return taken
		case "late-internal":
			out.Send(price{1})
			return errors.New("secret text")
		case "late-invalid":
			out.Send(price{1})
			return out.Send(price{0})
		case "id":
			return out.Send(price{len(out.LastEventID())})
		case "bad-id":
			return out.SendEvent(&goflow.Event[price]{ID: "a\nb", Data: price{1}})
		}
		if err := out.Send(price{1}); err != nil {
			return err
		}
		if err := out.SendAll(price{2}, price{3}); err != nil {
			return err
		}
		return out.SendEvent(shared)
	}
	r := streamRouter(t, fn)
	w := do(r, "GET", "/all")
	wantBody(t, w, 200, "data: {\"n\":1}\n\ndata: {\"n\":2}\n\ndata: {\"n\":3}\n\nid: 7\nevent: tick\ndata: {\"n\":9}\n\n")
	if h := w.Header(); h.Get("Content-Type") != "text/event-stream" || h.Get("Cache-Control") != "no-cache" || h.Get("X-Extra") != "1" || !w.Flushed {
		t.Errorf("%v", w.Header())
	}
	wantProblem(t, do(r, "GET", "/secret"), 403, "forbidden")
	wantProblem(t, do(r, "GET", "/early"), 409, "gone")
	wantProblem(t, do(r, "GET", "/early-invalid"), 500, "internal")
	wantProblem(t, do(r, "GET", "/bad-id"), 500, "internal")
	wantBody(t, do(r, "GET", "/empty"), 200, "")
	wantBody(t, do(r, "GET", "/late"), 200, "data: {\"n\":1}\n\nevent: error\ndata: {\"title\":\"Conflict\",\"status\":409,\"detail\":\"Gone\",\"code\":\"gone\"}\n\n")
	for _, target := range []string{"/late-internal", "/late-invalid"} {
		if w := do(r, "GET", target); strings.Contains(w.Body.String(), "secret text") || !strings.Contains(w.Body.String(), `"code":"internal"`) {
			t.Errorf("%s: %s", target, w.Body)
		}
	}
	wantBody(t, send(r, "GET", "/id", "", "Last-Event-ID", "abc"), 200, "data: {\"n\":3}\n\n")
	wantBody(t, do(r, "HEAD", "/all"), 200, "")
}

func TestSTREAM2_JSONLines(t *testing.T) {
	r := streamRouter(t, func(_ *goflow.Context, in watch, out *goflow.Stream[price]) error {
		out.SendAll(price{1}, price{2})
		out.SendEvent(&goflow.Event[price]{ID: "ignored", Data: price{3}})
		if in.What == "bad" {
			return errors.New("broken")
		}
		return nil
	}, goflow.JSONLines())
	w := do(r, "GET", "/a")
	if wantBody(t, w, 200, "{\"n\":1}\n{\"n\":2}\n{\"n\":3}\n"); w.Header().Get("Content-Type") != "application/jsonl" {
		t.Errorf("%v", w.Header())
	}
	s := httptest.NewServer(r)
	defer s.Close()
	res, err := http.Get(s.URL + "/bad")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(res.Body); err == nil {
		t.Errorf("a broken stream looks complete: %q", b)
	}
}

func TestSTREAM3_ClientDisconnects(t *testing.T) {
	var failures atomic.Int32
	ended := make(chan error, 1)
	r := goflow.New(goflow.WithLogger(slog.New(slog.DiscardHandler)), goflow.WithErrorHook(func(*goflow.Context, goflow.ErrorEvent) { failures.Add(1) }))
	r.Use(middleware.Compress(), middleware.RequestID(middleware.RequestIDConfig{}))
	r.GET("/", goflow.Procedure().Events(priceSchema).Stream(func(c *goflow.Context, _ goflow.None, out *goflow.Stream[price]) error {
		for i := 1; ; i++ {
			if err := out.Send(price{i}); err != nil {
				ended <- err
				return fmt.Errorf("wrapped: %w", err)
			}
			select {
			case <-c.Context().Done():
				ended <- c.Context().Err()
				return c.Context().Err()
			case <-time.After(time.Millisecond):
			}
		}
	}))
	s := httptest.NewServer(r)
	defer s.Close()
	for range 5 {
		ctx, cancel := context.WithCancel(t.Context())
		req, _ := http.NewRequestWithContext(ctx, "GET", s.URL, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if b := make([]byte, 14); true {
			if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != "data: {\"n\":1}\n" {
				t.Errorf("%q %v", b, err)
			}
		}
		cancel()
		res.Body.Close()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("the handler goes on without a client")
		}
	}
	s.Close()
	if n := failures.Load(); n != 0 {
		t.Errorf("%d failures were reported", n)
	}
}

func TestSTREAM7_SharedAndConcurrent(t *testing.T) {
	encoded := atomic.Int32{}
	schema := z.For(func(p *price, r *z.Rules) {
		r.Int(&p.N).Refine(func(int64) bool { encoded.Add(1); return true })
	})
	ev := &goflow.Event[price]{Data: price{5}}
	r := newRouter()
	r.GET("/", goflow.Procedure().Events(schema).Stream(func(_ *goflow.Context, _ goflow.None, out *goflow.Stream[price]) error {
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() { out.SendEvent(ev) })
		}
		wg.Wait()
		return nil
	}))
	for range 3 {
		if w := do(r, "GET", "/"); strings.Count(w.Body.String(), "data: {\"n\":5}\n\n") != 20 {
			t.Errorf("%s", w.Body)
		}
	}
	if n := encoded.Load(); n > 20 { // goroutines of the first request may race
		t.Errorf("the event was checked %d times", n)
	}
	var late *goflow.Stream[price]
	r = newRouter()
	r.GET("/", goflow.Procedure().Events(priceSchema).Stream(func(_ *goflow.Context, _ goflow.None, out *goflow.Stream[price]) error { late = out; return nil }))
	do(r, "GET", "/")
	if err := late.Send(price{1}); !errors.Is(err, goflow.ErrStreamClosed) {
		t.Errorf("%v", err)
	}
}

func TestSTREAM8_MistakesAndDocument(t *testing.T) {
	p := goflow.Procedure
	fn := func(*goflow.Context, goflow.None, *goflow.Stream[price]) error { return nil }
	for want, ep := range map[string]*goflow.Endpoint{
		"needs a schema":       p().Stream(fn),
		"is nil":               p().Events(nil).Stream(fn),
		"called twice":         p().Events(priceSchema).Events(priceSchema).Stream(fn),
		"instead of Output":    p().Events(priceSchema).Status(201).Stream(fn),
		"finished with Stream": p().Events(priceSchema).Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }),
		"handler is nil":       p().Events(priceSchema).Stream((func(*goflow.Context, goflow.None, *goflow.Stream[price]) error)(nil)),
		"events: z":            p().Events(z.String()).Stream(fn),
	} {
		r := newRouter()
		r.GET("/", ep)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
	for version, want := range map[string]string{
		"3.2": `"200":{"description":"OK","content":{"text/event-stream":{"itemSchema":{"type":"object","properties":{"data":{"type":"string","contentMediaType":"application/json","contentSchema":{"$ref":"#/components/schemas/Price"}},"event":{"type":"string"},"id":{"type":"string"}},"required":["data"]}}}}`,
		"3.1": `"200":{"description":"OK","content":{"text/event-stream":{"schema":{"type":"string"}}}}`,
	} {
		r := newRouter(apiConfig(func(c *goflow.OpenAPIConfig) { c.SpecVersion = version }))
		r.GET("/", p().Events(priceSchema.Meta(z.Meta{ID: "Price"})).Stream(fn))
		if b, err := r.OpenAPI(); err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%v %s", err, b)
		}
	}
}

type opaque struct{ http.ResponseWriter }

func TestSTREAM9_HiddenWriter(t *testing.T) {
	var got error
	r := newRouter(goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) { got = ev.Err }))
	r.Use(goflow.WrapHTTP(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(opaque{w}, r) })
	}))
	r.GET("/", goflow.Procedure().Events(priceSchema).Stream(func(_ *goflow.Context, _ goflow.None, out *goflow.Stream[price]) error { return out.Send(price{1}) }))
	if do(r, "GET", "/"); got == nil || !strings.Contains(got.Error(), "Unwrap") {
		t.Errorf("%v", got)
	}
}
