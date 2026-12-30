package goflow_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
)

func recorder(log *[]string, name string) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			*log = append(*log, name+">")
			err := next(c)
			*log = append(*log, "<"+name)
			return err
		}
	}
}

func TestMW1_MW2_OrderAndLateUse(t *testing.T) {
	var log []string
	r := newRouter()
	g := r.Group("/g", recorder(&log, "group1"))
	s := g.Group("/s", recorder(&log, "sub"))
	s.GET("/x", func(c *goflow.Context) error { log = append(log, "handler"); return c.NoContent() },
		goflow.With(recorder(&log, "route1"), recorder(&log, "route2")))
	g.Use(recorder(&log, "group2"))
	r.Use(recorder(&log, "global"))
	do(r, "GET", "/g/s/x")
	want := "global> group1> group2> sub> route1> route2> handler <route2 <route1 <sub <group2 <group1 <global"
	if got := strings.Join(log, " "); got != want {
		t.Errorf("order\n got %s\nwant %s", got, want)
	}
}

func TestMW3_ShortCircuit(t *testing.T) {
	stop := func(f goflow.HandlerFunc) goflow.Middleware {
		return func(goflow.HandlerFunc) goflow.HandlerFunc { return f }
	}
	r := newRouter()
	never := func(*goflow.Context) error { t.Error("handler ran"); return nil }
	r.GET("/write", never, goflow.With(stop(func(c *goflow.Context) error { return c.Text(403, "no") })))
	r.GET("/error", never, goflow.With(stop(func(*goflow.Context) error { return goflow.NewError(401, "unauthorized", "Sign in") })))
	r.GET("/silent", never, goflow.With(stop(func(*goflow.Context) error { return nil })))
	wantBody(t, do(r, "GET", "/write"), 403, "no")
	wantProblem(t, do(r, "GET", "/error"), 401, "unauthorized")
	wantBody(t, do(r, "GET", "/silent"), 204, "")
}

func TestMW4_ErrorsPassThroughEveryLayer(t *testing.T) {
	boom := errors.New("boom")
	var seen error
	r := newRouter()
	r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { seen = next(c); return seen }
	})
	r.GET("/keep", func(*goflow.Context) error { return boom })
	r.GET("/handled", func(*goflow.Context) error { return boom }, goflow.With(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			if next(c) != nil {
				return c.Text(200, "fallback")
			}
			return nil
		}
	}))
	wantProblem(t, do(r, "GET", "/keep"), 500, "internal")
	if seen != boom {
		t.Errorf("outer layer saw %v", seen)
	}
	wantBody(t, do(r, "GET", "/handled"), 200, "fallback")
	if seen != nil {
		t.Errorf("outer layer saw %v", seen)
	}
}

func TestMW5_GlobalMiddlewareSeesUnmatched(t *testing.T) {
	var log []string
	r := newRouter()
	r.Use(recorder(&log, "global"))
	r.Group("/g", recorder(&log, "group")).GET("/x", text(""))
	for _, c := range [][2]string{{"GET", "/none"}, {"POST", "/g/x"}, {"OPTIONS", "/g/x"}} {
		log = nil
		do(r, c[0], c[1])
		if got := strings.Join(log, " "); got != "global> <global" {
			t.Errorf("%v: %s", c, got)
		}
	}
}

func TestMW6_ComposedOnce(t *testing.T) {
	var built int
	r := newRouter()
	r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc { built++; return next })
	r.GET("/", text(""))
	finalize(t, r)
	n := built
	for range 1000 {
		do(r, "GET", "/")
	}
	if built != n {
		t.Errorf("constructor ran %d more times", built-n)
	}
}

func TestCTX1_TypedValues(t *testing.T) {
	a, b := goflow.NewKey[int]("k"), goflow.NewKey[string]("k")
	r := newRouter()
	r.GET("/", func(c *goflow.Context) error {
		if _, ok := a.Get(c); ok {
			t.Error("value before Set")
		}
		a.Set(c, 1)
		a.Set(c, 2)
		b.Set(c, "x")
		n, ok := a.Get(c)
		s, _ := b.Get(c)
		if n != 2 || !ok || s != "x" {
			t.Errorf("got %v %v %v", n, ok, s)
		}
		return nil
	})
	do(r, "GET", "/")
}

func TestCTX2_ContextReplacementAndDisconnect(t *testing.T) {
	type k struct{}
	r := newRouter()
	r.GET("/set", func(c *goflow.Context) error {
		if c.Context().Value(k{}) != "v" || c.Request().Context() != c.Context() {
			t.Error("inner layer does not see the new context")
		}
		return nil
	}, goflow.With(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			c.SetContext(context.WithValue(c.Context(), k{}, "v"))
			return next(c)
		}
	}))
	do(r, "GET", "/set")

	started, done := make(chan struct{}), make(chan struct{})
	r2 := newRouter()
	r2.GET("/wait", func(c *goflow.Context) error {
		close(started)
		<-c.Context().Done()
		close(done)
		return c.Context().Err()
	})
	srv := httptest.NewServer(r2)
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/wait", nil)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler context was not cancelled")
	}
}

func TestCTX3_Isolation(t *testing.T) {
	key := goflow.NewKey[string]("id")
	r := newRouter()
	r.GET("/:id", func(c *goflow.Context) error {
		v, _ := key.Get(c)
		return c.Text(200, v+c.Param("id"))
	}, goflow.With(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { key.Set(c, c.Query("v")); return next(c) }
	}))
	finalize(t, r)
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() {
			for i := range 500 {
				id := fmt.Sprintf("%d-%d", g, i)
				if w := do(r, "GET", "/"+id+"?v="+id); w.Body.String() != id+id {
					t.Errorf("got %q for %s", w.Body, id)
				}
			}
		})
	}
	wg.Wait()
}

func TestContextRejectsUseAfterRequest(t *testing.T) {
	var kept *goflow.Context
	r := newRouter()
	r.GET("/:id", func(c *goflow.Context) error { kept = c; return nil })
	do(r, "GET", "/7")
	if kept.Param("id") != "7" {
		t.Error("parameters are lost after the request")
	}
	if kept.Text(200, "late") == nil {
		t.Error("late write succeeded")
	}
}

func TestSecondResponseIsRejected(t *testing.T) {
	r := newRouter()
	r.GET("/", func(c *goflow.Context) error {
		if c.Committed() || c.Status() != 0 {
			t.Error("committed too early")
		}
		c.Text(202, "first")
		if !c.Committed() || c.Status() != 202 {
			t.Errorf("committed %v, status %d", c.Committed(), c.Status())
		}
		if c.JSON(200, "second") == nil {
			t.Error("second response accepted")
		}
		return nil
	})
	wantBody(t, do(r, "GET", "/"), 202, "first")
}

func TestHTTP2_FromHTTP(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.PathValue("id"), r.Method) })
	r := newRouter()
	r.GET("/r/:id", goflow.FromHTTP(h))
	r.GET("/empty", goflow.FromHTTP(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	wantBody(t, do(r, "GET", "/r/a%2Fb"), 200, "a/bGET")
	wantBody(t, do(r, "GET", "/empty"), 200, "")
}

func TestHTTP3_WrapHTTP(t *testing.T) {
	type k struct{}
	mw := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Std", "1")
			if r.URL.Query().Has("stop") {
				w.WriteHeader(418)
				return
			}
			next.ServeHTTP(upper{w}, r.WithContext(context.WithValue(r.Context(), k{}, "new")))
		})
	}
	var after error
	r := newRouter()
	r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { after = next(c); return after }
	}, goflow.WrapHTTP(mw), goflow.WrapHTTP(mw))
	var ran int
	r.GET("/:id", func(c *goflow.Context) error {
		ran++
		if c.Context().Value(k{}) != "new" || c.Param("id") != "abc" {
			t.Error("replaced request is not visible")
		}
		return c.Text(200, "body")
	})
	fail := errors.New("inner failure")
	r.POST("/:id", func(*goflow.Context) error { return fail })
	w := do(r, "GET", "/abc")
	wantBody(t, w, 200, "BODY")
	if w.Header().Get("X-Std") != "1" {
		t.Error("header lost")
	}
	wantBody(t, do(r, "GET", "/abc?stop"), 418, "")
	if ran != 1 {
		t.Errorf("handler ran %d times", ran)
	}
	// The error envelope passes through the standard middleware too.
	if w := do(r, "POST", "/abc"); w.Code != 500 || !strings.Contains(w.Body.String(), `"CODE":"INTERNAL"`) {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if after != fail {
		t.Errorf("outer middleware saw %v", after)
	}
}

type upper struct{ http.ResponseWriter }

func (u upper) Write(b []byte) (int, error) {
	return u.ResponseWriter.Write([]byte(strings.ToUpper(string(b))))
}

func TestHTTP1_HTTP4_ServerAndFlush(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		r := newRouter()
		r.GET("/", func(c *goflow.Context) error {
			io.WriteString(c.Writer(), "part")
			return http.NewResponseController(c.Writer()).Flush()
		})
		r.GET("/flush-first", func(c *goflow.Context) error {
			err := http.NewResponseController(c.Writer()).Flush()
			if !c.Committed() {
				t.Error("flush did not commit")
			}
			return err
		})
		srv := httptest.NewUnstartedServer(r)
		srv.EnableHTTP2 = h2
		srv.StartTLS()
		for path, want := range map[string]string{"/": "part", "/flush-first": ""} {
			resp, err := srv.Client().Get(srv.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(b) != want || resp.StatusCode != 200 || (resp.ProtoMajor == 2) != h2 {
				t.Errorf("%s: %s %d %q", path, resp.Proto, resp.StatusCode, b)
			}
		}
		srv.Close()
	}
}
