package goflow

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/route"
)

// RouteInfo describes a registered route.
type RouteInfo struct {
	Method  string
	Pattern string
}

// Diagnostic is a finding that does not prevent the router from serving.
type Diagnostic struct {
	Code    string
	Route   string
	Message string
}

// table is the compiled router. It is never modified once published.
type table struct {
	methods   []methodTree
	info      []RouteInfo
	unmatched HandlerFunc // chain for 404, 405, and automatic OPTIONS
	broken    bool
	document  *apiDocument // nil without WithOpenAPI
}

type methodTree struct {
	method string
	tree   *route.Tree[compiled]
}

type compiled struct {
	pattern string
	names   []string
	maxBody int64
	handler HandlerFunc
	label   string // for error messages
}

func (t *table) tree(method string) *route.Tree[compiled] {
	for i := range t.methods {
		if t.methods[i].method == method {
			return t.methods[i].tree
		}
	}
	return nil
}

// Finalize compiles and checks the router, and freezes it. All problems are
// reported in one error. Later calls return the same result.
//
// [Router.Run] calls it. Call it yourself in tests and before serving in any
// other way, so that a mistake stops the program at startup. Otherwise the
// first request finalizes the router, and a mistake turns every response into
// a 500.
func (r *Router) Finalize() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.table.Load() == nil {
		t, err := r.compile()
		if err != nil {
			r.err = fmt.Errorf("goflow: invalid router:\n%w", err)
			t = &table{broken: true}
		}
		r.table.Store(t)
		for _, d := range r.diagnostics {
			r.cfg.logger.Info("goflow: "+d.Message, "code", d.Code, "route", d.Route)
		}
	}
	return r.err
}

// Routes lists the routes ordered by pattern and method. It finalizes the
// router; an invalid router has no routes.
func (r *Router) Routes() []RouteInfo {
	_ = r.Finalize() // reported to whoever calls Finalize or serves
	return slices.Clone(r.table.Load().info)
}

// Diagnostics lists the non-fatal findings. It finalizes the router.
func (r *Router) Diagnostics() []Diagnostic {
	_ = r.Finalize()
	return slices.Clone(r.diagnostics)
}

func (r *Router) compile() (*table, error) {
	errs := slices.Clone(r.cfg.registerErrs)
	t := new(table)
	shapes := make(map[string]*shapeOwner)
	names := make(map[string]string) // shape up to a parameter => its name

	var ops []*operation
	doc := new(apiDocument)
	routes := r.routes
	if cfg := r.cfg.openAPI; cfg != nil && cfg.Path != "" {
		routes = append(slices.Clip(routes), &registration{
			group: &r.RouteGroup, method: http.MethodGet, path: cfg.Path, handler: doc.serve,
			cfg: routeConfig{hidden: true}, at: "WithOpenAPI",
		})
	}

	for _, reg := range routes {
		full, err := reg.fullPath()
		label := fmt.Sprintf("%s %s (%s)", reg.method, full, reg.at)
		fail := func(err error) { errs = append(errs, fmt.Errorf("%s: %w", label, err)) }
		for _, err := range reg.cfg.errs {
			fail(err)
		}
		if err != nil {
			fail(err)
			continue
		}
		if err := checkMethod(reg.method); err != nil {
			fail(err)
			continue
		}
		p, err := route.Parse(full)
		if err != nil {
			fail(err)
			continue
		}
		if reg.proc != nil {
			if reg.handler, err = reg.proc.handler(reg.method, p.Names); err != nil {
				fail(err)
				continue
			}
		}
		if reg.handler == nil {
			fail(errors.New("handler is nil"))
			continue
		}

		// OpenAPI treats patterns that differ only in parameter names as the
		// same path, so the names must agree across methods.
		if o := shapes[p.Shape()]; o == nil {
			shapes[p.Shape()] = &shapeOwner{full, label}
		} else if o.pattern != full {
			fail(fmt.Errorf("conflicts with %s: the patterns differ only in parameter names", o.label))
			continue
		}
		r.compareNames(names, p, reg.method+" "+full)

		h, err := reg.chain()
		if err != nil {
			fail(err)
			continue
		}
		maxBody := cmp.Or(reg.cfg.maxBody, r.cfg.maxBody)
		if reg.proc != nil && reg.proc.def.form == formMultipart && reg.cfg.maxBody == 0 {
			maxBody = max(maxBody, defaultMaxUpload)
		}
		c := &compiled{pattern: full, names: p.Names, handler: h, label: label, maxBody: maxBody}
		tree := t.tree(reg.method)
		if tree == nil {
			tree = new(route.Tree[compiled])
			t.methods = append(t.methods, methodTree{reg.method, tree})
		}
		if prev, err := tree.Insert(p, c); err != nil {
			fail(fmt.Errorf("%w: already registered as %s", err, prev.label))
			continue
		}
		t.info = append(t.info, RouteInfo{Method: reg.method, Pattern: full})
		if !reg.cfg.hidden {
			ops = append(ops, &operation{reg: reg, pattern: full, params: p.Names, wildcard: strings.Contains(p.Shape(), "*"), label: label})
		}
	}

	var err error
	if t.unmatched, err = compose(r.mw, serveUnmatched); err != nil {
		errs = append(errs, fmt.Errorf("router middleware: %w", err))
	}
	if r.cfg.openAPI != nil {
		made, diagnostics, err := generate(r.cfg.openAPI, ops)
		if err != nil {
			errs = append(errs, err)
		} else {
			*doc = *made
			t.document = doc
			r.diagnostics = append(r.diagnostics, diagnostics...)
			if r.cfg.handleError != nil {
				r.diagnostics = append(r.diagnostics, Diagnostic{
					Code: "custom_error_handler", Route: "all",
					Message: "the documented error responses may not match those of the custom error handler",
				})
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	slices.SortFunc(t.info, func(a, b RouteInfo) int {
		return cmp.Or(cmp.Compare(a.Pattern, b.Pattern), cmp.Compare(a.Method, b.Method))
	})
	return t, nil
}

type shapeOwner struct{ pattern, label string }

// compareNames reports different names for one path position, as in
// "/u/:id" and "/u/:user/posts".
func (r *Router) compareNames(names map[string]string, p route.Pattern, label string) {
	i := 0
	for pos, c := range p.Shape() {
		if c != ':' {
			continue
		}
		at := p.Shape()[:pos]
		name := p.Names[i]
		i++
		if first, ok := names[at]; !ok {
			names[at] = name
		} else if first != name {
			r.diagnostics = append(r.diagnostics, Diagnostic{
				Code:    "parameter_name_mismatch",
				Route:   label,
				Message: fmt.Sprintf("parameter %q is called %q in another route", name, first),
			})
		}
	}
}

func (reg *registration) fullPath() (string, error) {
	prefix := ""
	for g := reg.group; g != nil; g = g.parent {
		prefix = g.prefix + prefix
	}
	if prefix != "" && (reg.path == "" || reg.path == "/") {
		return prefix, nil
	}
	if !strings.HasPrefix(reg.path, "/") {
		return prefix + reg.path, fmt.Errorf("path %q must start with a slash", reg.path)
	}
	return prefix + reg.path, nil
}

// chain wraps the handler in route, group, and router middleware.
func (reg *registration) chain() (HandlerFunc, error) {
	h, err := compose(reg.cfg.mw, reg.handler)
	for g := reg.group; g != nil && err == nil; g = g.parent {
		h, err = compose(g.mw, h)
	}
	return h, err
}

func compose(mw []Middleware, h HandlerFunc) (HandlerFunc, error) {
	for _, m := range slices.Backward(mw) {
		if m == nil {
			return nil, errors.New("middleware is nil")
		}
		var err error
		if h, err = m.apply(h); err != nil {
			return nil, err
		}
		if h == nil {
			return nil, errors.New("middleware returned a nil handler")
		}
	}
	return h, nil
}

// checkMethod accepts any HTTP token except the methods that cannot be
// served as ordinary routes.
func checkMethod(m string) error {
	if m == http.MethodConnect || m == http.MethodTrace {
		return fmt.Errorf("method %s is not supported", m)
	}
	for _, c := range []byte(m) {
		alnum := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
		if !alnum && !strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			return fmt.Errorf("invalid method %q", m)
		}
	}
	if m == "" {
		return errors.New("method is empty")
	}
	return nil
}
