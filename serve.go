package goflow

import (
	"net/http"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/route"
)

// ServeHTTP implements [http.Handler].
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	t := r.table.Load()
	if t == nil {
		if err := r.Finalize(); err != nil {
			r.logOnce.Do(func() { r.cfg.logger.Error("goflow: router is not usable", "error", err) })
		}
		t = r.table.Load()
	}

	c := &Context{router: r, req: req, base: req.Context(), maxBody: r.cfg.maxBody}
	c.root.ResponseWriter = w
	c.res = &c.root
	defer c.close()

	switch {
	case t.broken:
		c.writeProblem(internalError)
	default:
		c.run(t.match(c))
	}
}

// match selects the handler for a request and records its parameters.
func (t *table) match(c *Context) HandlerFunc {
	path, ok := route.Normalize(c.req.URL)
	if !ok {
		return t.unmatched
	}
	m := t.find(c.req.Method, path, c)
	if m == nil && c.req.Method == http.MethodHead {
		m = t.find(http.MethodGet, path, c)
	}
	if m != nil {
		c.route = m
		c.maxBody = m.maxBody
		return m.handler
	}
	c.more().allow = t.allowed(path)
	return t.unmatched
}

func (t *table) find(method, path string, c *Context) *compiled {
	tree := t.tree(method)
	if tree == nil {
		return nil
	}
	m, vals := tree.Find(path, c.paramBuf[:0])
	c.params = vals
	return m
}

// allowed returns the Allow header for a path that exists under other
// methods, or "" if it does not exist at all.
func (t *table) allowed(path string) string {
	var ms []string
	for _, mt := range t.methods {
		if m, _ := mt.tree.Find(path, nil); m != nil {
			ms = append(ms, mt.method)
		}
	}
	if len(ms) == 0 {
		return ""
	}
	if slices.Contains(ms, http.MethodGet) {
		ms = append(ms, http.MethodHead)
	}
	ms = append(ms, http.MethodOptions)
	slices.Sort(ms)
	return strings.Join(slices.Compact(ms), ", ")
}

// serveUnmatched answers requests that no route handles.
func serveUnmatched(c *Context) error {
	allow := c.more().allow
	if allow == "" {
		return errNotFound
	}
	c.SetHeader("Allow", allow)
	if c.req.Method == http.MethodOptions {
		return c.NoContent()
	}
	return errMethodNotAllowed
}
