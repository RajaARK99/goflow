package goflow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// ErrFinalized is wrapped by the panic raised when a router is changed after
// it was finalized.
var ErrFinalized = errors.New("goflow: router is finalized")

// Router dispatches requests to handlers. Create one with [New].
type Router struct {
	RouteGroup

	cfg     config
	table   atomic.Pointer[table] // set once, by Finalize
	logOnce sync.Once

	stopping    context.Context // ends with StopStreams
	stopStreams context.CancelFunc
	streams     atomic.Int64 // open StreamContexts

	mu          sync.Mutex // guards everything below, and the route groups
	routes      []*registration
	err         error
	diagnostics []Diagnostic
}

// RouteGroup registers routes under a shared prefix and middleware.
type RouteGroup struct {
	router *Router
	parent *RouteGroup
	prefix string
	mw     []Middleware
	auth   []Authentication
}

type registration struct {
	group   *RouteGroup
	method  string
	path    string
	handler HandlerFunc
	proc    *Endpoint // instead of handler
	cfg     routeConfig
	at      string // file:line of the registration
}

type routeConfig struct {
	mw      []Middleware
	maxBody int64
	hidden  bool
	errs    []error
}

// RouteTarget is what can be attached to a route.
type RouteTarget interface {
	func(*Context) error | HandlerFunc | *Endpoint
}

// RouteOption configures one route.
type RouteOption func(*routeConfig)

// With adds middleware to one route, inside the middleware of its groups.
func With(mw ...Middleware) RouteOption {
	return func(c *routeConfig) { c.mw = append(c.mw, mw...) }
}

// MaxBodyBytes overrides the router's body limit for one route.
func MaxBodyBytes(n int64) RouteOption {
	return func(c *routeConfig) {
		if n <= 0 {
			c.errs = append(c.errs, errBodyLimit)
			return
		}
		c.maxBody = n
	}
}

// New creates a router. Invalid options are reported by [Router.Finalize].
func New(opts ...Option) *Router {
	r := &Router{cfg: config{maxBody: defaultMaxBody, uploadMemory: defaultUploadMemory, bodyTimeout: defaultBodyTimeout, logger: slog.Default()}}
	r.RouteGroup.router = r
	r.stopping, r.stopStreams = context.WithCancel(context.Background())
	for _, opt := range opts {
		opt(&r.cfg)
	}
	return r
}

// change runs f if the router can still be modified, and panics otherwise.
func (r *Router) change(what string, f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.table.Load() != nil {
		panic(fmt.Errorf("%s: %w", what, ErrFinalized))
	}
	f()
}

// Group creates a group below g. The prefix must start with a slash and must
// not end with one; it may be empty for a group that only adds middleware.
func (g *RouteGroup) Group(prefix string, mw ...Middleware) *RouteGroup {
	at := caller()
	child := &RouteGroup{router: g.router, parent: g, prefix: prefix, mw: slices.Clone(mw)}
	g.router.change("Group "+prefix, func() {
		if prefix != "" && (!strings.HasPrefix(prefix, "/") || strings.HasSuffix(prefix, "/")) {
			g.router.cfg.registerErrs = append(g.router.cfg.registerErrs,
				fmt.Errorf("group prefix %q (%s) must start with a slash and not end with one", prefix, at))
		}
	})
	return child
}

// Use adds middleware to the group. It applies to every route of the group
// and its subgroups, including those registered before the call. On the
// router itself it also applies to unmatched requests.
func (g *RouteGroup) Use(mw ...Middleware) {
	g.router.change("Use", func() { g.mw = append(g.mw, mw...) })
}

// Handle registers a route for any method except CONNECT and TRACE. Mistakes
// are reported by [Router.Finalize].
//
// In a pattern, ":name" matches one non-empty segment and a final "*name"
// matches the rest of the path. Inside a group with a prefix, the path "/"
// means the prefix itself.
func (g *RouteGroup) Handle[T RouteTarget](method, path string, target T, opts ...RouteOption) {
	reg := &registration{group: g, method: method, path: path, at: caller()}
	switch h := any(target).(type) {
	case func(*Context) error:
		reg.handler = h
	case HandlerFunc:
		reg.handler = h
	case *Endpoint:
		reg.proc = h
	}
	for _, opt := range opts {
		opt(&reg.cfg)
	}
	g.router.change(method+" "+path, func() { g.router.routes = append(g.router.routes, reg) })
}

// GET registers a GET route. It also answers HEAD unless a HEAD route matches.
func (g *RouteGroup) GET[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodGet, path, target, opts...)
}

// POST registers a POST route.
func (g *RouteGroup) POST[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodPost, path, target, opts...)
}

// PUT registers a PUT route.
func (g *RouteGroup) PUT[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodPut, path, target, opts...)
}

// PATCH registers a PATCH route.
func (g *RouteGroup) PATCH[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodPatch, path, target, opts...)
}

// DELETE registers a DELETE route.
func (g *RouteGroup) DELETE[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodDelete, path, target, opts...)
}

// HEAD registers a HEAD route, which replaces the implied one of a GET route.
func (g *RouteGroup) HEAD[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodHead, path, target, opts...)
}

// OPTIONS registers an OPTIONS route, which replaces the automatic response.
func (g *RouteGroup) OPTIONS[T RouteTarget](path string, target T, opts ...RouteOption) {
	g.Handle(http.MethodOptions, path, target, opts...)
}

// caller returns the location of the first frame outside the registration
// methods.
func caller() string {
	var pcs [callerDepth]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	for {
		f, more := frames.Next()
		if !strings.Contains(f.Function, "goflow.(*RouteGroup).") && !strings.Contains(f.Function, "goflow.(*Router).") {
			return fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
		}
		if !more {
			return "unknown location"
		}
	}
}
