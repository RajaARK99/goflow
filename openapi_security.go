package goflow

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/RajaARK99/goflow/internal/ordered"
)

// SecurityScheme documents a way to authenticate.
type SecurityScheme struct {
	Type         string      // "http", "apiKey", "oauth2", "openIdConnect", or "mutualTLS"
	Scheme       string      // for "http", such as "bearer"
	BearerFormat string      // for "http" with "bearer", such as "JWT"
	In           string      // for "apiKey": "header", "query", or "cookie"
	Name         string      // for "apiKey"
	OpenIDURL    string      // for "openIdConnect"
	Flows        *OAuthFlows // for "oauth2"
	Description  string
}

// OAuthFlows describes how clients get an OAuth 2.0 token. The implicit and
// password flows are left out, because OAuth 2.1 removes them.
type OAuthFlows struct {
	AuthorizationCode   *OAuthFlow
	ClientCredentials   *OAuthFlow
	DeviceAuthorization *OAuthFlow
}

// OAuthFlow describes one flow of [OAuthFlows].
type OAuthFlow struct {
	AuthorizationURL       string // for AuthorizationCode
	DeviceAuthorizationURL string // for DeviceAuthorization
	TokenURL               string
	RefreshURL             string            // optional
	Scopes                 map[string]string // descriptions by name
}

func (g *generator) securitySchemes() *ordered.Object {
	out := new(ordered.Object)
	for _, name := range slices.Sorted(maps.Keys(g.schemes)) {
		s := g.schemes[name]
		fail := func(format string, args ...any) {
			g.errs = append(g.errs, fmt.Errorf("OpenAPI security scheme %q: %w", name, fmt.Errorf(format, args...)))
		}
		o := object1("type", s.Type)
		switch s.Type {
		case "http":
			if s.Scheme == "" {
				fail("Scheme is required")
			}
			o.Set("scheme", s.Scheme)
			setText(o, "bearerFormat", s.BearerFormat)
		case "apiKey":
			if s.Name == "" || !slices.Contains([]string{"header", "query", "cookie"}, s.In) {
				fail(`Name is required, and In must be "header", "query", or "cookie"`)
			}
			o.Set("name", s.Name)
			o.Set("in", s.In)
		case "openIdConnect":
			if s.OpenIDURL == "" {
				fail("OpenIDURL is required")
			}
			o.Set("openIdConnectUrl", s.OpenIDURL)
		case "mutualTLS":
		case "oauth2":
			described := s.Flows
			if described != nil && described.DeviceAuthorization != nil && g.old {
				c := *described
				c.DeviceAuthorization = nil
				described = &c
				g.diagnostics = append(g.diagnostics, Diagnostic{Code: "needs_openapi_3_2", Route: "all",
					Message: fmt.Sprintf("the device authorization flow of %q is left out, because OpenAPI 3.1 does not have it", name)})
			}
			flows := oauthFlows(described, fail)
			if flows.Len() == 0 && s.Flows == described {
				fail("Flows is required")
			}
			o.Set("flows", flows)
		default:
			fail("unknown type %q", s.Type)
		}
		setText(o, "description", s.Description)
		out.Set(name, o)
	}
	return out
}

func oauthFlows(flows *OAuthFlows, fail func(string, ...any)) *ordered.Object {
	out := new(ordered.Object)
	if flows == nil {
		return out
	}
	for _, f := range []struct {
		name, urlName string
		flow          *OAuthFlow
		url           func(*OAuthFlow) string
	}{
		{"authorizationCode", "authorizationUrl", flows.AuthorizationCode, func(f *OAuthFlow) string { return f.AuthorizationURL }},
		{"clientCredentials", "", flows.ClientCredentials, nil},
		{"deviceAuthorization", "deviceAuthorizationUrl", flows.DeviceAuthorization, func(f *OAuthFlow) string { return f.DeviceAuthorizationURL }},
	} {
		if f.flow == nil {
			continue
		}
		o := new(ordered.Object)
		if f.url != nil {
			if f.url(f.flow) == "" {
				fail("the flow %s needs an %s", f.name, f.urlName)
			}
			o.Set(f.urlName, f.url(f.flow))
		}
		if f.flow.TokenURL == "" {
			fail("the flow %s needs a TokenURL", f.name)
		}
		o.Set("tokenUrl", f.flow.TokenURL)
		setText(o, "refreshUrl", f.flow.RefreshURL)
		scopes := new(ordered.Object)
		for _, name := range slices.Sorted(maps.Keys(f.flow.Scopes)) {
			scopes.Set(name, f.flow.Scopes[name])
		}
		o.Set("scopes", scopes)
		out.Set(f.name, o)
	}
	return out
}

// security returns requirements of which any one is enough.
func (g *generator) security(names []string) ([]any, error) {
	out := []any{}
	for _, name := range names {
		if _, ok := g.schemes[name]; !ok {
			return nil, fmt.Errorf("there is no security scheme %q", name)
		}
		out = append(out, object1(name, []string{}))
	}
	return out, nil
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
