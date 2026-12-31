package goflow_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/RajaARK99/goflow"
)

func TestSTATIC1(t *testing.T) {
	files := fstest.MapFS{
		"index.html": {Data: []byte("<p>home")}, "app.js": {Data: []byte("js()")}, "docs/index.html": {Data: []byte("docs")}, "empty/x.txt": {Data: []byte("x")},
		".env": {Data: []byte("SECRET")}, ".git/config": {Data: []byte("SECRET")}, ".well-known/a.txt": {Data: []byte("known")}, "a/.b/c": {Data: []byte("SECRET")},
	}
	r := newRouter(apiConfig())
	r.Static("/s", files, goflow.StaticOptions{MaxAge: time.Hour})
	r.Static("/", files, goflow.StaticOptions{Fallback: "index.html"})
	r.GET("/api/x", text("api"))
	finalize(t, r)
	for target, want := range map[string]string{
		"/s/app.js": "200 js()", "/s/": "200 <p>home", "/s/docs/": "200 docs", "/s/docs": "308 ", "/s": "308 ", "/s/.well-known/a.txt": "200 known", "/": "200 <p>home",
		"/app.js": "200 js()", "/users/7": "200 <p>home", "/missing.js": "404", "/api/x": "200 api", "/api/y": "200 <p>home",
		"/s/users/7": "404", "/s/empty": "404", "/s/empty/": "404", "/s/.env": "404", "/s/.git/config": "404", "/s/a/.b/c": "404",
		"/.env": "404", "/.git/config": "404", "/s/%2e%2e/x": "404", "/s/..%2f..%2fx": "404", "/s/a%5C..%5Cx": "404", "/s/app.js/x": "404", "/s/%00": "404",
	} {
		w := do(r, "GET", target)
		if got := fmt.Sprint(w.Code, " ", w.Body); !strings.HasPrefix(got, want) || strings.Contains(got, "SECRET") {
			t.Errorf("%s: %s, want %s", target, got, want)
		}
	}
	if got := do(r, "GET", "/s/docs").Header().Get("Location"); got != "./docs/" {
		t.Errorf("Location %q", got)
	}
	w := do(r, "GET", "/s/app.js")
	h := w.Header()
	if h.Get("Cache-Control") != "public, max-age=3600" || h.Get("ETag") == "" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Type"), "text/javascript") {
		t.Errorf("%v", h)
	}
	if w := send(r, "GET", "/s/app.js", "", "If-None-Match", h.Get("ETag")); w.Code != 304 {
		t.Errorf("%d", w.Code)
	}
	if w := send(r, "GET", "/s/app.js", "", "Range", "bytes=0-1"); w.Code != 206 || w.Body.String() != "js" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if got := do(r, "GET", "/s/").Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("HTML: %s", got)
	}
	if b, _ := r.OpenAPI(); strings.Contains(string(b), "{path}") {
		t.Error("static routes are documented")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("disk"), 0o600)
	r = newRouter()
	r.Group("/g").Static("/d", os.DirFS(dir), goflow.StaticOptions{})
	wantBody(t, do(r, "GET", "/g/d/a.txt"), 200, "disk")

	for want, add := range map[string]func(*goflow.Router){
		"file system is nil": func(r *goflow.Router) { r.Static("/a", nil, goflow.StaticOptions{}) },
		"the fallback":       func(r *goflow.Router) { r.Static("/a", files, goflow.StaticOptions{Fallback: "zz"}) },
	} {
		r := newRouter()
		add(r)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}
