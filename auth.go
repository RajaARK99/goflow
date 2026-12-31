package goflow

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
)

// Authenticator checks who sends a request, and documents how. The package
// goflow/auth has implementations.
type Authenticator interface {
	// Middleware refuses requests without valid credentials.
	Middleware() Middleware
	// Authentication describes the check for the OpenAPI document.
	Authentication() Authentication
}

// Authentication describes an [Authenticator].
type Authentication struct {
	// Schemes are the accepted ways to authenticate, by name. Any one of them
	// is enough.
	Schemes map[string]SecurityScheme
	// Optional means that a request without credentials is accepted.
	Optional bool
	// Errors are the errors that the middleware returns.
	Errors []*Error
}

// Auth requires authentication and documents it. It runs in the order of
// [ProcedureBuilder.Use], and before the input is read. If it is called
// twice, or also for the group, all checks must pass.
func (b ProcedureBuilder) Auth(a Authenticator) ProcedureBuilder {
	if a == nil {
		return b.problem("the authenticator is nil")
	}
	b.auth = append(slices.Clip(b.auth), a.Authentication())
	return b.Use(a.Middleware())
}

// Auth requires authentication for every route of the group and its
// subgroups, and documents it. It runs in the order of [RouteGroup.Use]. On
// the router itself it also applies to unmatched requests.
func (g *RouteGroup) Auth(a Authenticator) {
	if a == nil {
		g.Use(InvalidMiddleware(errors.New("the authenticator is nil")))
		return
	}
	g.router.change("Auth", func() {
		g.auth = append(g.auth, a.Authentication())
		g.mw = append(g.mw, a.Middleware())
	})
}

// auth lists the checks of a route, from the outside to the inside.
func (reg *registration) auth() []Authentication {
	var out []Authentication
	for g := reg.group; g != nil; g = g.parent {
		out = append(slices.Clone(g.auth), out...)
	}
	if reg.proc != nil {
		out = append(out, reg.proc.def.auth...)
	}
	return out
}

// authSchemes adds the schemes of all operations to those of the
// configuration.
func (g *generator) authSchemes(ops []*operation) {
	g.schemes = maps.Clone(g.cfg.SecuritySchemes)
	if g.schemes == nil {
		g.schemes = map[string]SecurityScheme{}
	}
	for _, op := range ops {
		for _, a := range op.reg.auth() {
			for _, name := range slices.Sorted(maps.Keys(a.Schemes)) {
				if known, ok := g.schemes[name]; ok && !reflect.DeepEqual(known, a.Schemes[name]) {
					g.errs = append(g.errs, fmt.Errorf("%s: OpenAPI: there are two different security schemes called %q", op.label, name))
				}
				g.schemes[name] = a.Schemes[name]
			}
		}
	}
}

// authSecurity returns the alternatives that satisfy all checks.
func authSecurity(checks []Authentication) []any {
	alternatives := []map[string]bool{{}}
	for _, a := range checks {
		var next []map[string]bool
		add := func(m map[string]bool) {
			if !slices.ContainsFunc(next, func(o map[string]bool) bool { return maps.Equal(o, m) }) {
				next = append(next, m)
			}
		}
		for _, alt := range alternatives {
			for _, name := range slices.Sorted(maps.Keys(a.Schemes)) {
				m := maps.Clone(alt)
				m[name] = true
				add(m)
			}
			if a.Optional {
				add(alt)
			}
		}
		alternatives = next
	}
	out := []any{}
	for _, alt := range alternatives {
		o := new(ordered.Object)
		for _, name := range slices.Sorted(maps.Keys(alt)) {
			o.Set(name, []string{})
		}
		out = append(out, o)
	}
	return out
}

var errCrossOrigin = NewError(http.StatusForbidden, "cross_origin", "Requests from other websites are not allowed.")

var crossOrigin = http.NewCrossOriginProtection()

// CheckCrossOrigin returns an error with status 403 if a browser sends the
// request on behalf of another website, unless [WithCORS] allows that website
// to use credentials. GET, HEAD, and OPTIONS requests always pass, so they
// must not change anything.
//
// It is needed where a browser adds credentials by itself, as it does with
// cookies. Package goflow/auth calls it for them.
func (c *Context) CheckCrossOrigin() error {
	err := crossOrigin.Check(c.req)
	if err == nil {
		return nil
	}
	if cors := c.router.cfg.cors; cors != nil && cors.creds {
		if origin := c.req.Header.Values("Origin"); len(origin) == 1 && cors.allows(origin[0]) {
			return nil
		}
	}
	return errCrossOrigin.WithCause(err)
}

// CheckOrigin returns an error with status 403 if a browser sends the request
// from another website, unless [WithCORS] allows that website to use
// credentials. Unlike [Context.CheckCrossOrigin] it also covers GET requests.
// WebSocket connections need it, because browsers open them from any website,
// with cookies and without asking.
func (c *Context) CheckOrigin() error {
	origin := c.req.Header.Values("Origin")
	if len(origin) == 0 {
		return nil // not a browser
	}
	if len(origin) == 1 {
		if u, err := url.Parse(origin[0]); err == nil && u.Host != "" && strings.EqualFold(u.Host, c.req.Host) {
			return nil
		}
		if cors := c.router.cfg.cors; cors != nil && cors.creds && cors.allows(origin[0]) {
			return nil
		}
	}
	return errCrossOrigin.WithCause(fmt.Errorf("origin %q", origin))
}
