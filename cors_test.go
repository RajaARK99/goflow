package goflow_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
)

func corsRequest(h http.Handler, method, target, origin, ask string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if ask != "" {
		r.Header.Set("Access-Control-Request-Method", ask)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCORS1_Origins(t *testing.T) {
	r := newRouter(goflow.WithCORS(goflow.CORSConfig{
		Origins: []string{"https://app.example.com", "https://*.preview.dev:8443"}, Credentials: true, Expose: []string{"ETag"},
	}))
	r.GET("/a", text("a"))
	finalize(t, r)
	for origin, allowed := range map[string]bool{
		"https://app.example.com":          true,
		"https://x-1.preview.dev:8443":     true,
		"":                                 false,
		"null":                             false,
		"http://app.example.com":           false,
		"https://app.example.com:444":      false,
		"https://app.example.com.evil.org": false,
		"https://evilapp.example.com":      false,
		"https://preview.dev:8443":         false,
		"https://.preview.dev:8443":        false,
		"https://a.b.preview.dev:8443":     false,
		"https://evil/.preview.dev:8443":   false,
		"https://x.preview.dev":            false,
	} {
		for target, status := range map[string]int{"/a": 200, "/missing": 404} { // errors have the headers too
			w := corsRequest(r, "GET", target, origin, "")
			want, creds := "", ""
			if allowed {
				want, creds = origin, "true"
			}
			h := w.Header()
			if w.Code != status || h.Get("Access-Control-Allow-Origin") != want || h.Get("Access-Control-Allow-Credentials") != creds ||
				h.Get("Vary") != "Origin" || (h.Get("Access-Control-Expose-Headers") == "ETag") != allowed {
				t.Errorf("%s from %q: %d %v", target, origin, w.Code, h)
			}
		}
	}
}

func TestCORS2_Preflight(t *testing.T) {
	ran := false
	r := newRouter(goflow.WithCORS(goflow.CORSConfig{Origins: []string{"https://a.b"}, MaxAge: time.Hour}))
	r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { ran = true; return next(c) }
	})
	r.GET("/a/:id", text("a"))
	r.PATCH("/a/:id", text("a"))
	finalize(t, r)

	w := corsRequest(r, "OPTIONS", "/a/1", "https://a.b", "PATCH")
	h := w.Header()
	if w.Code != 204 || ran || h.Get("Access-Control-Allow-Methods") != "GET, HEAD, OPTIONS, PATCH" ||
		h.Get("Access-Control-Allow-Headers") != "Authorization, Content-Type" || h.Get("Access-Control-Max-Age") != "3600" {
		t.Errorf("%d %v, middleware ran: %v", w.Code, h, ran)
	}
	// Everything else is an ordinary request.
	for _, tt := range []struct {
		target, origin, ask string
		status              int
	}{{"/a/1", "https://a.b", "", 204}, {"/a/1", "https://x.y", "PATCH", 204}, {"/a/1", "", "PATCH", 204}, {"/missing", "https://a.b", "GET", 404}} {
		w := corsRequest(r, "OPTIONS", tt.target, tt.origin, tt.ask)
		if w.Code != tt.status || w.Header().Get("Access-Control-Allow-Methods") != "" || !ran {
			t.Errorf("%+v: %d %v", tt, w.Code, w.Header())
		}
	}
}

func TestCORS3_AnyOrigin(t *testing.T) {
	r := newRouter(goflow.WithCORS(goflow.CORSConfig{Origins: []string{"*"}}))
	r.GET("/a", text("a"))
	h := corsRequest(r, "GET", "/a", "https://x.y", "").Header()
	if h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Vary") != "" || h.Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("%v", h)
	}
}

func TestCORS4_Mistakes(t *testing.T) {
	for want, cfg := range map[string]goflow.CORSConfig{
		"no origins":          {},
		"every website":       {Origins: []string{"*"}, Credentials: true},
		"already includes":    {Origins: []string{"*", "https://a.b"}},
		`"a.b"`:               {Origins: []string{"a.b"}},
		`"https://a.b/"`:      {Origins: []string{"https://a.b/"}},
		`"https://A.b"`:       {Origins: []string{"https://A.b"}},
		`"https://"`:          {Origins: []string{"https://"}},
		`"https://a.*.b"`:     {Origins: []string{"https://a.*.b"}},
		`"null"`:              {Origins: []string{"null"}},
		"invalid header name": {Origins: []string{"https://a.b"}, Headers: []string{"a b"}},
		"MaxAge is negative":  {Origins: []string{"https://a.b"}, MaxAge: -1},
	} {
		if err := newRouter(goflow.WithCORS(cfg)).Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}

func TestInvalidMiddleware(t *testing.T) {
	r := newRouter()
	r.GET("/a", text("a"), goflow.With(goflow.InvalidMiddleware(http.ErrNotSupported)))
	if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), "GET /a") || !strings.Contains(err.Error(), http.ErrNotSupported.Error()) {
		t.Errorf("error %v", err)
	}
	r = newRouter()
	r.GET("/a", text("a"), goflow.With(func(goflow.HandlerFunc) goflow.HandlerFunc { panic("a bug") }))
	defer func() {
		if recover() != "a bug" {
			t.Error("another panic was swallowed")
		}
	}()
	r.Finalize()
}

func TestCORSAllocatesNothingWithoutAnOrigin(t *testing.T) {
	r := newRouter(goflow.WithCORS(goflow.CORSConfig{Origins: []string{"https://a.b"}}))
	r.GET("/a", func(c *goflow.Context) error { c.Writer().WriteHeader(200); return nil })
	finalize(t, r)
	w, req := nullWriter{http.Header{}}, httptest.NewRequest("GET", "/a", nil)
	if n := testing.AllocsPerRun(200, func() { r.ServeHTTP(w, req) }); n > 1 {
		t.Errorf("%v allocations", n)
	}
}
