package goflow

import (
	"errors"
	"slices"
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
