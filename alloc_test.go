package goflow_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/RajaARK99/goflow"
)

type nullWriter struct{ h http.Header }

func (w nullWriter) Header() http.Header         { return w.h }
func (w nullWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w nullWriter) WriteHeader(int)             {}

// The specification allows one allocation per request: the Context.
func TestDispatchAllocatesOnlyTheContext(t *testing.T) {
	ok := func(c *goflow.Context) error { c.Writer().WriteHeader(200); return nil }
	pass := func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { return next(c) }
	}
	r := newRouter()
	r.Use(pass, pass, pass)
	r.GET("/static/path", ok)
	r.GET("/:a/:b/:c/:d/:e", ok)
	finalize(t, r)
	w := nullWriter{http.Header{}}
	for _, path := range []string{"/static/path", "/1/2/3/4/5"} {
		req := httptest.NewRequest("GET", path, nil)
		if n := testing.AllocsPerRun(200, func() { r.ServeHTTP(w, req) }); n > 1 {
			t.Errorf("%s: %v allocations", path, n)
		}
	}
}
