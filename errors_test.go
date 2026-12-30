package goflow_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
)

// serve runs one handler and collects the hook events.
func serve(h goflow.HandlerFunc, opts ...goflow.Option) (*httptest.ResponseRecorder, []goflow.ErrorEvent) {
	var evs []goflow.ErrorEvent
	r := newRouter(append(opts, goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) { evs = append(evs, ev) }))...)
	r.POST("/", h)
	return do(r, "POST", "/", "x"), evs
}

func TestER2_ApplicationErrors(t *testing.T) {
	taken := goflow.NewError(409, "email_taken", "Email is taken")
	cause := errors.New("unique violation")
	for name, err := range map[string]error{
		"direct":  taken,
		"wrapped": fmt.Errorf("create: %w", taken),
		"joined":  errors.Join(errors.New("other"), taken),
		"cause":   taken.WithCause(cause),
	} {
		w, evs := serve(func(*goflow.Context) error { return err })
		if p := wantProblem(t, w, 409, "email_taken"); p.Detail != "Email is taken" {
			t.Errorf("%s: detail %q", name, p.Detail)
		}
		if strings.Contains(w.Body.String(), "unique") {
			t.Errorf("%s: cause leaked", name)
		}
		if len(evs) != 1 || evs[0].Err != err || evs[0].Public.Code != "email_taken" {
			t.Errorf("%s: events %+v", name, evs)
		}
	}
	with := taken.WithCause(cause).WithDetails(map[string]int{"n": 1})
	if !errors.Is(with, taken) || !errors.Is(with, cause) || taken.Details != nil || errors.Unwrap(taken) != nil {
		t.Error("copies must match their sentinel and leave it unchanged")
	}
	w, _ := serve(func(*goflow.Context) error { return with })
	if p := wantProblem(t, w, 409, "email_taken"); fmt.Sprint(p.Details) != "map[n:1]" {
		t.Errorf("details %v", p.Details)
	}
}

func TestER3_UnknownErrorsAreSafe(t *testing.T) {
	var typedNil *goflow.Error
	for name, err := range map[string]error{
		"plain":       errors.New("dsn=secret"),
		"typed nil":   typedNil,
		"bad status":  goflow.NewError(200, "secret", "secret"),
		"no code":     goflow.NewError(400, "", "secret"),
		"bad details": goflow.NewError(400, "x", "secret").WithDetails(math.NaN()),
	} {
		w, evs := serve(func(*goflow.Context) error { return err })
		if p := wantProblem(t, w, 500, "internal"); p.Detail != "An internal error occurred." {
			t.Errorf("%s: detail %q", name, p.Detail)
		}
		if strings.Contains(w.Body.String(), "secret") || len(evs) == 0 {
			t.Errorf("%s: body %s, events %v", name, w.Body, evs)
		}
	}
}

func TestER4_Mapper(t *testing.T) {
	m := goflow.WithErrorMapper(func(err error) *goflow.Error {
		if errors.Is(err, sql.ErrNoRows) {
			return goflow.NewError(404, "missing", "Missing")
		}
		return nil
	})
	w, _ := serve(func(*goflow.Context) error { return fmt.Errorf("q: %w", sql.ErrNoRows) }, m)
	wantProblem(t, w, 404, "missing")
	w, _ = serve(func(*goflow.Context) error { return errors.New("x") }, m)
	wantProblem(t, w, 500, "internal")
}

func TestER5_Panics(t *testing.T) {
	w, evs := serve(func(*goflow.Context) error { panic("secret") })
	wantProblem(t, w, 500, "internal")
	if len(evs) != 1 || evs[0].Panic != "secret" || !strings.Contains(string(evs[0].Stack), "errors_test.go") || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("events %+v", evs)
	}
	cause := errors.New("cause")
	if _, evs = serve(func(*goflow.Context) error { panic(cause) }); !errors.Is(evs[0].Err, cause) {
		t.Error("panic error is not wrapped")
	}

	mustAbort := func(h goflow.HandlerFunc) {
		t.Helper()
		defer func() {
			if v := recover(); v != http.ErrAbortHandler {
				t.Errorf("panic value %v, want http.ErrAbortHandler", v)
			}
		}()
		serve(h)
	}
	mustAbort(func(*goflow.Context) error { panic(http.ErrAbortHandler) })
	mustAbort(func(c *goflow.Context) error { c.Text(200, "partial"); panic("late") })

	w, _ = serve(func(*goflow.Context) error { panic("in std middleware") })
	wantProblem(t, w, 500, "internal")
}

func TestER5_PanicInsideWrapHTTP(t *testing.T) {
	r := newRouter()
	r.Use(goflow.WrapHTTP(func(h http.Handler) http.Handler { return h }))
	r.GET("/", func(*goflow.Context) error { panic("x") })
	wantProblem(t, do(r, "GET", "/"), 500, "internal")
}

func TestER5_PanicsInCallbacks(t *testing.T) {
	fail := func(*goflow.Context) error { return errors.New("x") }
	for name, opt := range map[string]goflow.Option{
		"mapper":  goflow.WithErrorMapper(func(error) *goflow.Error { panic("mapper") }),
		"handler": goflow.WithErrorHandler(func(*goflow.Context, *goflow.Error) { panic("handler") }),
		"hook":    goflow.WithErrorHook(func(*goflow.Context, goflow.ErrorEvent) { panic("hook") }),
	} {
		r := newRouter(opt)
		r.GET("/", fail)
		t.Run(name, func(t *testing.T) { wantProblem(t, do(r, "GET", "/"), 500, "internal") })
	}
}

func TestER6_ErrorAfterCommit(t *testing.T) {
	w, evs := serve(func(c *goflow.Context) error { c.Text(200, "sent"); return errors.New("late") })
	wantBody(t, w, 200, "sent")
	if len(evs) != 1 || !evs[0].Committed {
		t.Errorf("events %+v", evs)
	}
}

func TestER7_CancellationAndDeadline(t *testing.T) {
	var evs int
	r := newRouter(goflow.WithErrorHook(func(*goflow.Context, goflow.ErrorEvent) { evs++ }))
	r.GET("/gone", func(c *goflow.Context) error { return errors.New("write failed") })
	r.GET("/slow", func(c *goflow.Context) error { <-c.Context().Done(); return fmt.Errorf("q: %w", c.Context().Err()) },
		goflow.With(deadline(time.Millisecond)))
	r.GET("/own", func(c *goflow.Context) error { return context.DeadlineExceeded }, goflow.With(deadline(time.Hour)))
	r.GET("/own-cancel", func(c *goflow.Context) error { return context.Canceled }, goflow.With(deadline(time.Hour)))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/gone", nil).WithContext(ctx))
	if w.Body.Len() != 0 || evs != 1 {
		t.Errorf("wrote %q to a closed connection, %d events", w.Body, evs)
	}
	wantProblem(t, do(r, "GET", "/slow"), 503, "timeout")
	wantProblem(t, do(r, "GET", "/own"), 500, "internal")
	wantProblem(t, do(r, "GET", "/own-cancel"), 500, "internal")
}

func deadline(d time.Duration) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			ctx, cancel := context.WithTimeout(c.Context(), d)
			defer cancel()
			c.SetContext(ctx)
			return next(c)
		}
	}
}

func TestER8_HookRunsOnce(t *testing.T) {
	var evs int
	r := newRouter(goflow.WithErrorHook(func(*goflow.Context, goflow.ErrorEvent) { evs++ }))
	std := goflow.WrapHTTP(func(h http.Handler) http.Handler { return h })
	r.Use(std, std)
	r.GET("/", func(*goflow.Context) error { return errors.New("x") })
	for _, c := range [][2]string{{"GET", "/"}, {"GET", "/none"}, {"POST", "/"}} {
		evs = 0
		if do(r, c[0], c[1]); evs != 1 {
			t.Errorf("%v: hook ran %d times", c, evs)
		}
	}
}

func TestCustomErrorHandler(t *testing.T) {
	h := goflow.WithErrorHandler(func(c *goflow.Context, e *goflow.Error) {
		if errors.Unwrap(e) != nil {
			t.Error("cause reached the error handler")
		}
		if e.Code != "quiet" {
			c.Text(e.Status, "custom "+e.Code)
		}
	})
	w, _ := serve(func(*goflow.Context) error { return errors.New("x") }, h)
	wantBody(t, w, 500, "custom internal")
	w, _ = serve(func(*goflow.Context) error { return goflow.NewError(400, "quiet", "Q") }, h)
	wantProblem(t, w, 400, "quiet")
}

func TestBodyAndBindJSON(t *testing.T) {
	type in struct {
		Age  int   `json:"age"`
		Tags []int `json:"tags"`
	}
	r := newRouter(goflow.WithMaxBodyBytes(40))
	bind := func(c *goflow.Context) error {
		var v in
		if err := c.BindJSON(&v); err != nil {
			return err
		}
		if b, err := c.Body(); err != nil || len(b) == 0 {
			t.Errorf("body is not cached: %q %v", b, err)
		}
		return c.JSON(200, v)
	}
	r.POST("/", bind)
	r.POST("/big", bind, goflow.MaxBodyBytes(100))
	pad := func(n int) string { return `{"age":1}` + strings.Repeat(" ", n-9) }

	wantBody(t, do(r, "POST", "/", `{"age":20,"AGE":5,"x":1}`), 200, `{"age":20,"tags":[]}`)
	wantBody(t, do(r, "POST", "/", pad(40)), 200, `{"age":1,"tags":[]}`)
	wantProblem(t, do(r, "POST", "/", pad(41)), 413, "body_too_large")
	wantBody(t, do(r, "POST", "/big", pad(100)), 200, `{"age":1,"tags":[]}`)
	wantProblem(t, do(r, "POST", "/big", pad(101)), 413, "body_too_large")
	wantProblem(t, do(r, "POST", "/", ""), 400, "body_required")
	for _, b := range []string{`{"age":`, `{} {}`, `{"age":1,"age":2}`, " ", "{\"a\":\"\xff\"}"} {
		wantProblem(t, do(r, "POST", "/", b), 400, "malformed_json")
	}
	wantProblem(t, do(r, "POST", "/", `{"age":"x"}`), 422, "validation_failed")
}

func TestResponseHelpers(t *testing.T) {
	r := newRouter()
	r.GET("/json", func(c *goflow.Context) error { return c.JSON(200, map[string]any{"b": "<a>", "a": []int(nil)}) })
	r.GET("/nan", func(c *goflow.Context) error { return c.JSON(200, math.NaN()) })
	r.GET("/status", func(c *goflow.Context) error { return c.Text(9999, "x") })
	r.GET("/bytes", func(c *goflow.Context) error {
		c.AddHeader("Vary", "A")
		c.AddHeader("Vary", "B")
		return c.Bytes(200, "image/png", []byte{1, 2})
	})
	w := do(r, "GET", "/json")
	wantBody(t, w, 200, `{"a":[],"b":"\u003ca\u003e"}`)
	if w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Content-Length") != "28" {
		t.Errorf("headers %v", w.Header())
	}
	wantProblem(t, do(r, "GET", "/nan"), 500, "internal")
	wantProblem(t, do(r, "GET", "/status"), 500, "internal")
	w = do(r, "GET", "/bytes")
	wantBody(t, w, 200, "\x01\x02")
	if len(w.Header()["Vary"]) != 2 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("headers %v", w.Header())
	}
}

func TestInformationalStatusDoesNotCommit(t *testing.T) {
	r := newRouter()
	r.GET("/", func(c *goflow.Context) error {
		c.Writer().WriteHeader(http.StatusEarlyHints)
		if c.Committed() {
			t.Error("103 committed the response")
		}
		return c.Text(200, "ok")
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("status %d", resp.StatusCode)
	}
}

func TestER8_OuterErrorAfterWrappedSuccess(t *testing.T) {
	var evs []goflow.ErrorEvent
	r := newRouter(goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) { evs = append(evs, ev) }))
	late := errors.New("commit failed")
	r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { return errors.Join(next(c), late) }
	}, goflow.WrapHTTP(func(h http.Handler) http.Handler { return h }))
	r.GET("/", text("ok"))
	wantBody(t, do(r, "GET", "/"), 200, "ok")
	if len(evs) != 1 || !errors.Is(evs[0].Err, late) || !evs[0].Committed {
		t.Errorf("events %+v", evs)
	}
}

// A pooled buffer must not carry one response into the next.
func TestResponsesDoNotMix(t *testing.T) {
	r := newRouter()
	r.GET("/ok", func(c *goflow.Context) error { return c.JSON(200, 1) })
	r.GET("/nan", func(c *goflow.Context) error { return c.JSON(200, []any{"partial", math.NaN()}) })
	for range 20 {
		wantProblem(t, do(r, "GET", "/none"), 404, "not_found")
		wantBody(t, do(r, "GET", "/ok"), 200, "1")
		wantProblem(t, do(r, "GET", "/nan"), 500, "internal")
	}
}
