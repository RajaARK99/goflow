package goflow_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
)

func quiet() goflow.Option { return goflow.WithLogger(slog.New(slog.DiscardHandler)) }

func newRouter(opts ...goflow.Option) *goflow.Router {
	return goflow.New(append([]goflow.Option{quiet()}, opts...)...)
}

func do(h http.Handler, method, target string, body ...string) *httptest.ResponseRecorder {
	var r io.Reader
	if len(body) > 0 {
		r = strings.NewReader(body[0])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, target, r))
	return w
}

// text returns a handler that writes s.
func text(s string) goflow.HandlerFunc {
	return func(c *goflow.Context) error { return c.Text(http.StatusOK, s) }
}

func finalize(t testing.TB, r *goflow.Router) {
	t.Helper()
	if err := r.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
}

type problem struct {
	Title, Detail, Code string
	Status              int
	Details             any
}

func wantProblem(t testing.TB, w *httptest.ResponseRecorder, status int, code string) problem {
	t.Helper()
	var p problem
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q is not a problem document: %v", w.Body, err)
	}
	if w.Code != status || p.Status != status || p.Code != code {
		t.Fatalf("got status %d, body %s; want %d %s", w.Code, w.Body, status, code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if p.Title != http.StatusText(status) || p.Detail == "" {
		t.Errorf("title %q, detail %q", p.Title, p.Detail)
	}
	return p
}

func wantBody(t testing.TB, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || w.Body.String() != body {
		t.Fatalf("got %d %q, want %d %q", w.Code, w.Body, status, body)
	}
}
