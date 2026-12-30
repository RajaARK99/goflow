package goflow_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/RajaARK99/goflow"
)

var _ http.Handler = (*goflow.Router)(nil)

func TestLC1_FinalizeReportsAllProblemsWithLocations(t *testing.T) {
	r := newRouter(goflow.WithMaxBodyBytes(0))
	r.GET("/a", text("1"))
	r.GET("/a", text("2"))
	r.GET("/b//c", text("3"))
	r.Handle("BAD METHOD", "/c", text("4"))
	r.GET("/d", goflow.HandlerFunc(nil))
	r.GET("/e", text("5"), goflow.With(nil))
	r.GET("/f", text("6"), goflow.MaxBodyBytes(-1))
	r.Group("bad").GET("/x", text("7"))
	r.Group("/bad/").GET("/y", text("8"))
	err := r.Finalize()
	if err == nil {
		t.Fatal("Finalize succeeded")
	}
	for _, want := range []string{"GET /a", "/b//c", "BAD METHOD", "GET /d", "GET /e", "GET /f", `"bad"`, `"/bad/"`, "router_test.go:", "body limit"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
}

func TestLC1_EmptyRouter(t *testing.T) {
	r := newRouter()
	finalize(t, r)
	wantProblem(t, do(r, "GET", "/"), 404, "not_found")
}

func TestLC2_FinalizeIsIdempotent(t *testing.T) {
	var built int
	r := newRouter()
	r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc { built++; return next })
	r.GET("/", text("x"))
	finalize(t, r)
	n := built
	finalize(t, r)
	if built != n {
		t.Error("second Finalize compiled again")
	}
	bad := newRouter()
	bad.GET("x", text(""))
	if e1, e2 := bad.Finalize(), bad.Finalize(); e1 == nil || e1 != e2 {
		t.Errorf("errors differ: %v, %v", e1, e2)
	}
}

func TestLC3_FirstRequestFinalizesOnce(t *testing.T) {
	var built atomic.Int32
	r := newRouter()
	r.GET("/", text("ok"), goflow.With(func(next goflow.HandlerFunc) goflow.HandlerFunc { built.Add(1); return next }))
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if w := do(r, "GET", "/"); w.Code != 200 {
				t.Errorf("status %d", w.Code)
			}
		})
	}
	wg.Wait()
	if built.Load() != 1 {
		t.Errorf("compiled %d times", built.Load())
	}
}

func TestLC4_FailedFinalizationIsLoggedOnce(t *testing.T) {
	var log bytes.Buffer
	r := goflow.New(goflow.WithLogger(slog.New(slog.NewTextHandler(&log, nil))))
	r.GET("bad", text(""))
	for range 3 {
		w := do(r, "GET", "/")
		wantProblem(t, w, 500, "internal")
		if strings.Contains(w.Body.String(), "bad") {
			t.Error("configuration leaked to the client")
		}
	}
	if n := strings.Count(log.String(), "bad"); n == 0 || strings.Count(log.String(), "\n") != 1 {
		t.Errorf("log = %q", log.String())
	}
}

func TestLC5_LateChangesPanic(t *testing.T) {
	r := newRouter()
	g := r.Group("/g")
	r.GET("/", text("ok"))
	finalize(t, r)
	for name, f := range map[string]func(){
		"GET":   func() { r.GET("/late", text("")) },
		"Group": func() { r.Group("/late") },
		"Use":   func() { g.Use(goflow.WrapHTTP(func(h http.Handler) http.Handler { return h })) },
	} {
		func() {
			defer func() {
				err, _ := recover().(error)
				if !errors.Is(err, goflow.ErrFinalized) {
					t.Errorf("%s: panic value %v", name, err)
				}
			}()
			f()
		}()
	}
	wantBody(t, do(r, "GET", "/"), 200, "ok")
}

func TestRT1_Methods(t *testing.T) {
	r := newRouter()
	r.GET("/", text("GET"))
	r.POST("/", text("POST"))
	r.PUT("/", text("PUT"))
	r.PATCH("/", text("PATCH"))
	r.DELETE("/", text("DELETE"))
	r.OPTIONS("/", text("OPTIONS"))
	r.HEAD("/", func(c *goflow.Context) error { c.SetHeader("X-Head", "explicit"); return c.NoContent() })
	r.Handle("QUERY", "/", text("QUERY"))
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "QUERY"} {
		wantBody(t, do(r, m, "/"), 200, m)
	}
	if w := do(r, "HEAD", "/"); w.Header().Get("X-Head") != "explicit" {
		t.Error("explicit HEAD route did not win")
	}
	for _, m := range []string{"CONNECT", "TRACE", "", "get it"} {
		r := newRouter()
		r.Handle(m, "/", text(""))
		if r.Finalize() == nil {
			t.Errorf("method %q accepted", m)
		}
	}
}

func TestRT3_PrecedenceIgnoresOrder(t *testing.T) {
	routes := []string{"/users/me", "/users/:id", "/users/*rest"}
	for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		r := newRouter()
		for _, i := range order {
			r.GET(routes[i], text(routes[i]))
		}
		wantBody(t, do(r, "GET", "/users/me"), 200, routes[0])
		wantBody(t, do(r, "GET", "/users/7"), 200, routes[1])
		wantBody(t, do(r, "GET", "/users/7/x"), 200, routes[2])
	}
}

func TestRT5_Conflicts(t *testing.T) {
	tests := []struct{ m1, p1, m2, p2 string }{
		{"GET", "/a", "GET", "/a"},
		{"GET", "/u/:id", "GET", "/u/:name"},
		{"GET", "/u/:id", "DELETE", "/u/:name"},
	}
	for _, tt := range tests {
		r := newRouter()
		r.Handle(tt.m1, tt.p1, text(""))
		r.Handle(tt.m2, tt.p2, text(""))
		err := r.Finalize()
		if err == nil || !strings.Contains(err.Error(), tt.m1+" "+tt.p1) || !strings.Contains(err.Error(), tt.m2+" "+tt.p2) {
			t.Errorf("%v: error = %v", tt, err)
		}
	}
	r := newRouter()
	r.GET("/u/:id", text(""))
	r.GET("/u/:user/posts", text(""))
	finalize(t, r)
	if d := r.Diagnostics(); len(d) != 1 || d[0].Code != "parameter_name_mismatch" {
		t.Errorf("diagnostics = %+v", d)
	}
}

func TestRT6_ParameterDecoding(t *testing.T) {
	r := newRouter()
	r.GET("/users/:id", func(c *goflow.Context) error { return c.Text(200, c.Param("id")) })
	r.GET("/files/*path", func(c *goflow.Context) error { return c.Text(200, c.Param("path")+"|"+c.Param("nope")) })
	for target, want := range map[string]string{
		"/users/a%2Fb": "a/b", "/users/100%25": "100%", "/%75sers/1": "1", "/users/%2541": "%41", "/files/a/b%2Fc": "a/b/c|",
	} {
		wantBody(t, do(r, "GET", target), 200, want)
	}
	r2 := newRouter()
	r2.GET("/:a/:b/:c/:d/:e/:f/:g/:h/:i/:j", func(c *goflow.Context) error { return c.Text(200, c.Param("a")+c.Param("j")) })
	wantBody(t, do(r2, "GET", "/1/2/3/4/5/6/7/8/9/z"), 200, "1z")
}

func TestRT7_StrictPaths(t *testing.T) {
	r := newRouter()
	r.GET("/users", text(""))
	r.GET("/files/*path", text(""))
	for _, p := range []string{"/users/", "/Users", "//users", "/x/../users", "/x/%2e%2e/users", "/files/", "/files/a//b", "/files/..%2Fx"} {
		w := do(r, "GET", p)
		wantProblem(t, w, 404, "not_found")
	}
}

func TestRT8_RT9_NotFoundAndMethodNotAllowed(t *testing.T) {
	r := newRouter()
	r.GET("/a", text(""))
	r.POST("/a", text(""))
	wantProblem(t, do(r, "GET", "/zzz"), 404, "not_found")
	wantProblem(t, do(r, "POST", "/zzz"), 404, "not_found")
	w := do(r, "DELETE", "/a")
	wantProblem(t, w, 405, "method_not_allowed")
	if got := w.Header().Get("Allow"); got != "GET, HEAD, OPTIONS, POST" {
		t.Errorf("Allow = %q", got)
	}
}

func TestRT10_Head(t *testing.T) {
	r := newRouter()
	r.GET("/json", func(c *goflow.Context) error {
		c.SetHeader("X-A", "1")
		return c.JSON(201, []string{strings.Repeat("x", 5000)})
	})
	r.GET("/raw", func(c *goflow.Context) error { _, err := c.Writer().Write([]byte("hello")); return err })
	srv := httptest.NewServer(r)
	defer srv.Close()
	for _, path := range []string{"/json", "/raw", "/missing"} {
		get, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		get.Body.Close()
		head, err := http.Head(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		b.ReadFrom(head.Body)
		head.Body.Close()
		get.Header.Del("Date")
		head.Header.Del("Date")
		if head.StatusCode != get.StatusCode || b.Len() != 0 {
			t.Errorf("%s: HEAD %d with %d bytes, GET %d", path, head.StatusCode, b.Len(), get.StatusCode)
		}
		for k, v := range get.Header {
			if !slices.Equal(head.Header[k], v) {
				t.Errorf("%s: header %s: HEAD %q, GET %q", path, k, head.Header[k], v)
			}
		}
	}
	if w := do(r, "HEAD", "/json"); w.Body.Len() != 0 {
		t.Error("a recorder sees a body")
	}
}

func TestRT11_Options(t *testing.T) {
	r := newRouter()
	r.GET("/a", text(""))
	w := do(r, "OPTIONS", "/a")
	wantBody(t, w, 204, "")
	if got := w.Header().Get("Allow"); got != "GET, HEAD, OPTIONS" {
		t.Errorf("Allow = %q", got)
	}
	wantProblem(t, do(r, "OPTIONS", "/zzz"), 404, "not_found")
}

func TestRT12_GroupPrefixes(t *testing.T) {
	r := newRouter()
	r.Group("/api").Group("/v1").GET("/x", text("x"))
	users := r.Group("/users")
	users.POST("/", text("root"))
	users.GET("", text("empty"))
	users.GET("/:id", func(c *goflow.Context) error { return c.Text(200, c.RoutePattern()) })
	r.Group("/t/:tenant").Group("").GET("/x/", func(c *goflow.Context) error { return c.Text(200, c.Param("tenant")) })
	wantBody(t, do(r, "GET", "/api/v1/x"), 200, "x")
	wantBody(t, do(r, "POST", "/users"), 200, "root")
	wantBody(t, do(r, "GET", "/users"), 200, "empty")
	wantBody(t, do(r, "GET", "/users/1"), 200, "/users/:id")
	wantBody(t, do(r, "GET", "/t/acme/x/"), 200, "acme")
	wantProblem(t, do(r, "POST", "/users/"), 404, "not_found")

	var got []string
	for _, ri := range r.Routes() {
		got = append(got, ri.Method+" "+ri.Pattern)
	}
	want := []string{"GET /api/v1/x", "GET /t/:tenant/x/", "GET /users", "POST /users", "GET /users/:id"}
	if !slices.Equal(got, want) {
		t.Errorf("Routes = %q, want %q", got, want)
	}
}

func TestRT13_QueryAndHeaders(t *testing.T) {
	r := newRouter()
	r.GET("/", func(c *goflow.Context) error {
		return c.JSON(200, []any{c.Query("a"), c.Query("none"), c.QueryValues()["a"], c.Header("x-trace")})
	})
	req := httptest.NewRequest("GET", "/?a=1&a=2", nil)
	req.Header.Set("X-Trace", "t")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	wantBody(t, w, 200, `["1","",["1","2"],"t"]`)
}
