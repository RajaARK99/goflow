package goflow_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

func TestHTTP5_CoreHasNoDependencies(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "require") || strings.Contains(string(b), "replace") {
		t.Errorf("go.mod has requirements:\n%s", b)
	}
}

func TestDOC1_CoreHasNoWebAssets(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if _, err := os.Stat(filepath.Join(path, "go.mod")); path != "." && err == nil || strings.HasPrefix(d.Name(), ".") && path != "." {
				return filepath.SkipDir // another module, or not part of the source
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".html", ".css", ".js":
			t.Errorf("%s is a web asset", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The rows of section 15 of the specification that have no test elsewhere.
func TestEdgeCases(t *testing.T) {
	var evs []goflow.ErrorEvent
	r := newRouter(goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) { evs = append(evs, ev) }))
	late := func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			c.SetHeader("X-Early", "1")
			err := next(c)
			c.SetHeader("X-Late", "1")
			return err
		}
	}
	deferred := false
	after := func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			defer func() { deferred = true }()
			if err := next(c); err == nil {
				panic("after next")
			}
			return nil
		}
	}
	r.GET("/u/:id", text("ok"), goflow.With(late))
	r.GET("/silent", func(*goflow.Context) error { return nil }, goflow.With(after))
	r.GET("/map", goflow.Procedure().Output(z.Object(z.Field("a", z.Int()))).
		Handler(func(*goflow.Context, goflow.None) (map[string]any, error) {
			return map[string]any{"a": 1, "secret": 2}, nil
		}))
	type nested struct {
		Users []struct {
			Email string `json:"email"`
		} `json:"users"`
	}
	r.POST("/nested", goflow.Procedure().Input(z.Object(z.Field("users", z.Array(z.Object(z.Field("email", z.Email())))))).
		Handler(func(*goflow.Context, nested) (goflow.None, error) { return goflow.None{}, nil }))
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/u/1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("X-Early") != "1" || resp.Header.Get("X-Late") != "" {
		t.Errorf("headers %v", resp.Header)
	}

	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.URL.Opaque = "/u/%zz" // sent as it is
	if resp, err = http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("/u/%%zz: status %d", resp.StatusCode)
	}

	wantProblem(t, do(r, "GET", "/silent"), 500, "internal")
	if !deferred {
		t.Error("a deferred function of the middleware did not run")
	}
	evs = nil
	w := do(r, "GET", "/map")
	wantProblem(t, w, 500, "internal")
	if strings.Contains(w.Body.String(), "secret") || len(evs) != 1 || !strings.Contains(evs[0].Err.Error(), "secret") {
		t.Errorf("extra key: %s, events %v", w.Body, evs)
	}
	if got := issueList(t, send(r, "POST", "/nested", `{"users":[{"email":"a@b.co"},{"email":"x"}]}`)); got != "body [users 1 email] invalid_format" {
		t.Error(got)
	}
	if got := issueList(t, send(r, "POST", "/nested", `{"users":[{"email":"a@b.co","zz":1}]}`)); got != "body [users 0] unrecognized_keys" {
		t.Error(got)
	}
	deep := func(n int) string { return `{"users":` + strings.Repeat("[", n) + strings.Repeat("]", n) + `}` }
	if got := issueList(t, send(r, "POST", "/nested", deep(5000))); got != "body [users 0] invalid_type" {
		t.Error(got)
	}
	wantProblem(t, send(r, "POST", "/nested", deep(20000)), 400, "malformed_json")
}
