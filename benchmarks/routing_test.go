package benchmarks

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/go-chi/chi/v5"
	"github.com/labstack/echo/v5"
	"github.com/uptrace/bunrouter"
)

// discard is a response writer that costs next to nothing.
type discard struct{ h http.Header }

func (d discard) Header() http.Header         { return d.h }
func (d discard) Write(b []byte) (int, error) { return len(b), nil }
func (d discard) WriteHeader(int)             {}

var sink string

// contestants build a router with a handler that reads the parameters of the
// route and sends a status.
var contestants = []struct {
	name  string
	build func(patterns []string) http.Handler
}{
	{"goflow", func(patterns []string) http.Handler {
		r := goflow.New()
		for _, p := range patterns {
			names := paramNames(p)
			r.GET(p, func(c *goflow.Context) error {
				for _, n := range names {
					sink = c.Param(n)
				}
				c.Writer().WriteHeader(200)
				return nil
			})
		}
		if err := r.Finalize(); err != nil {
			panic(err)
		}
		return r
	}},
	{"echo", func(patterns []string) http.Handler {
		e := echo.New()
		for _, p := range patterns {
			names := paramNames(p)
			e.GET(p, func(c *echo.Context) error {
				for _, n := range names {
					sink = c.Param(n)
				}
				c.Response().WriteHeader(200)
				return nil
			})
		}
		return e
	}},
	{"bunrouter", func(patterns []string) http.Handler {
		r := bunrouter.New()
		for _, p := range patterns {
			names := paramNames(p)
			r.GET(p, func(w http.ResponseWriter, req bunrouter.Request) error {
				for _, n := range names {
					sink = req.Param(n)
				}
				w.WriteHeader(200)
				return nil
			})
		}
		return r
	}},
	{"chi", func(patterns []string) http.Handler {
		r := chi.NewRouter()
		for _, p := range patterns {
			names := paramNames(p)
			r.Get(braces(p), func(w http.ResponseWriter, req *http.Request) {
				for _, n := range names {
					sink = chi.URLParam(req, n)
				}
				w.WriteHeader(200)
			})
		}
		return r
	}},
	{"servemux", func(patterns []string) http.Handler {
		m := http.NewServeMux()
		for _, p := range patterns {
			names := paramNames(p)
			m.HandleFunc("GET "+braces(p), func(w http.ResponseWriter, req *http.Request) {
				for _, n := range names {
					sink = req.PathValue(n)
				}
				w.WriteHeader(200)
			})
		}
		return m
	}},
}

// braces turns ":name" into "{name}".
func braces(pattern string) string {
	segs := strings.Split(pattern, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return strings.Join(segs, "/")
}

func paramNames(pattern string) (names []string) {
	for s := range strings.SplitSeq(pattern, "/") {
		if strings.HasPrefix(s, ":") {
			names = append(names, s[1:])
		}
	}
	return names
}

func staticRoutes(n int) (ps []string) {
	for i := range n {
		ps = append(ps, fmt.Sprintf("/api/v1/section%d/resource%d", i%20, i))
	}
	return ps
}

// serve sends the requests in turn.
func serve(b *testing.B, h http.Handler, paths ...string) {
	b.Helper()
	reqs := make([]*http.Request, len(paths))
	for i, p := range paths {
		reqs[i] = httptest.NewRequest("GET", p, nil)
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, reqs[i]); w.Code != 200 {
			b.Fatalf("GET %s: status %d", p, w.Code)
		}
	}
	w := discard{http.Header{}}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		h.ServeHTTP(w, reqs[i])
		if i++; i == len(reqs) {
			i = 0
		}
	}
}

func BenchmarkRouting(b *testing.B) {
	for _, c := range contestants {
		for _, n := range []int{1, 50, 500} {
			ps := staticRoutes(n)
			b.Run(fmt.Sprintf("static-%d/router=%s", n, c.name), func(b *testing.B) { serve(b, c.build(ps), ps[n/2]) })
		}
		b.Run("param-1/router="+c.name, func(b *testing.B) {
			serve(b, c.build([]string{"/users/:id", "/users/me", "/posts/:id"}), "/users/12345")
		})
		b.Run("param-5/router="+c.name, func(b *testing.B) {
			serve(b, c.build([]string{"/:a/:b/:c/:d/:e"}), "/one/two/three/four/five")
		})
		b.Run("github/router="+c.name, func(b *testing.B) {
			var paths []string
			for _, p := range githubRoutes {
				segs := strings.Split(p, "/")
				for i, s := range segs {
					if strings.HasPrefix(s, ":") {
						segs[i] = "value" + s[1:]
					}
				}
				paths = append(paths, strings.Join(segs, "/"))
			}
			serve(b, c.build(githubRoutes), paths...)
		})
	}
}

func BenchmarkMiddleware(b *testing.B) {
	hits := 0
	for _, depth := range []int{0, 1, 5, 10} {
		b.Run(fmt.Sprintf("native-%d/router=goflow", depth), func(b *testing.B) {
			r := goflow.New()
			for range depth {
				r.Use(func(next goflow.HandlerFunc) goflow.HandlerFunc {
					return func(c *goflow.Context) error { hits++; return next(c) }
				})
			}
			r.GET("/", func(c *goflow.Context) error { c.Writer().WriteHeader(200); return nil })
			serve(b, r, "/")
		})
		b.Run(fmt.Sprintf("native-%d/router=bunrouter", depth), func(b *testing.B) {
			var g []bunrouter.MiddlewareFunc
			for range depth {
				g = append(g, func(next bunrouter.HandlerFunc) bunrouter.HandlerFunc {
					return func(w http.ResponseWriter, req bunrouter.Request) error { hits++; return next(w, req) }
				})
			}
			r := bunrouter.New(bunrouter.Use(g...))
			r.GET("/", func(w http.ResponseWriter, _ bunrouter.Request) error { w.WriteHeader(200); return nil })
			serve(b, r, "/")
		})
		b.Run(fmt.Sprintf("native-%d/router=chi", depth), func(b *testing.B) {
			r := chi.NewRouter()
			for range depth {
				r.Use(func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; next.ServeHTTP(w, r) })
				})
			}
			r.Get("/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
			serve(b, r, "/")
		})
	}
	for _, depth := range []int{1, 5} {
		b.Run(fmt.Sprintf("wrapped-%d/router=goflow", depth), func(b *testing.B) {
			r := goflow.New()
			for range depth {
				r.Use(goflow.WrapHTTP(func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; next.ServeHTTP(w, r) })
				}))
			}
			r.GET("/", func(c *goflow.Context) error { c.Writer().WriteHeader(200); return nil })
			serve(b, r, "/")
		})
	}
}

// githubRoutes has the shape of a part of the GitHub API.
var githubRoutes = strings.Fields(`
/authorizations /authorizations/:id /applications/:client_id/tokens/:token /events /networks/:owner/:repo/events
/orgs/:org/events /users/:user/received_events /users/:user/received_events/public /users/:user/events
/users/:user/events/public /users/:user/events/orgs/:org /feeds /notifications /repos/:owner/:repo/notifications
/notifications/threads/:id /notifications/threads/:id/subscription /repos/:owner/:repo/stargazers /users/:user/starred
/user/starred /user/starred/:owner/:repo /repos/:owner/:repo/subscribers /users/:user/subscriptions /user/subscriptions
/repos/:owner/:repo/subscription /users/:user/gists /gists /gists/:id /gists/:id/star /repos/:owner/:repo/git/blobs/:sha
/repos/:owner/:repo/git/commits/:sha /repos/:owner/:repo/git/refs /repos/:owner/:repo/git/tags/:sha
/repos/:owner/:repo/git/trees/:sha /issues /user/issues /orgs/:org/issues /repos/:owner/:repo/issues
/repos/:owner/:repo/issues/:number /repos/:owner/:repo/assignees /repos/:owner/:repo/assignees/:assignee
/repos/:owner/:repo/issues/:number/comments /repos/:owner/:repo/issues/:number/events /repos/:owner/:repo/labels
/repos/:owner/:repo/labels/:name /repos/:owner/:repo/issues/:number/labels /repos/:owner/:repo/milestones
/repos/:owner/:repo/milestones/:number /emojis /gitignore/templates /gitignore/templates/:name /meta /rate_limit
/users/:user/orgs /user/orgs /orgs/:org /orgs/:org/members /orgs/:org/members/:user /orgs/:org/teams /teams/:id
/teams/:id/members /teams/:id/members/:user /teams/:id/repos /teams/:id/repos/:owner/:repo /user/teams
/repos/:owner/:repo/pulls /repos/:owner/:repo/pulls/:number /repos/:owner/:repo/pulls/:number/commits
/repos/:owner/:repo/pulls/:number/files /repos/:owner/:repo/pulls/:number/merge /repos/:owner/:repo/pulls/:number/comments
/user/repos /users/:user/repos /orgs/:org/repos /repositories /repos/:owner/:repo /repos/:owner/:repo/contributors
/repos/:owner/:repo/languages /repos/:owner/:repo/teams /repos/:owner/:repo/tags /repos/:owner/:repo/branches
/repos/:owner/:repo/branches/:branch /repos/:owner/:repo/collaborators /repos/:owner/:repo/collaborators/:user
/repos/:owner/:repo/comments /repos/:owner/:repo/commits/:sha/comments /repos/:owner/:repo/commits
/repos/:owner/:repo/commits/:sha /repos/:owner/:repo/readme /repos/:owner/:repo/keys /repos/:owner/:repo/keys/:id
/repos/:owner/:repo/downloads /repos/:owner/:repo/forks /repos/:owner/:repo/hooks /repos/:owner/:repo/hooks/:id
/repos/:owner/:repo/releases /repos/:owner/:repo/releases/:id /repos/:owner/:repo/stats/contributors
/repos/:owner/:repo/stats/commit_activity /repos/:owner/:repo/statuses/:ref /search/repositories /search/code
/search/issues /search/users /users/:user /user /users /user/emails /users/:user/followers /user/followers
/users/:user/following /user/following /user/following/:user /users/:user/keys /user/keys /user/keys/:id
`)
