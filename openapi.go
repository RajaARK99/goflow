package goflow

import (
	"errors"
	"net/http"
	"slices"
	"strings"
)

// openAPIVersions are the values of SpecVersion with the version that is
// written.
var openAPIVersions = map[string]string{"": "3.2.1", "3.2": "3.2.1", "3.1": "3.1.1"}

// OpenAPIConfig describes the generated OpenAPI document.
type OpenAPIConfig struct {
	// Path is the route that serves the document, such as "/openapi.json". If
	// it is empty, the document is only available from [Router.OpenAPI]. It
	// describes the whole API, so decide who may read it.
	Path string

	Title       string // required
	Version     string // of the API; required
	Description string
	Servers     []string // base URLs

	// SecuritySchemes are the ways to authenticate, by name. Those of an
	// [Authenticator] are added by themselves. The schemes given here are
	// only documentation.
	SecuritySchemes map[string]SecurityScheme
	// Security names the schemes of operations that do not declare their own.
	// Any one of them is enough.
	Security []string

	// SpecVersion is the version of the OpenAPI Specification: "3.2", which is
	// the default, or "3.1" for tools that do not support 3.2 yet. What only
	// 3.2 can express is left out then, and reported as a [Diagnostic].
	SpecVersion string

	// Strict turns everything that the document cannot express exactly into
	// an error of Finalize. Otherwise it is a [Diagnostic].
	Strict bool
}

// WithOpenAPI generates an OpenAPI document from the routes, procedures, and
// schemas of the router.
func WithOpenAPI(cfg OpenAPIConfig) Option { return func(c *config) { c.openAPI = &cfg } }

// Hidden leaves a route out of the OpenAPI document.
func Hidden() RouteOption { return func(c *routeConfig) { c.hidden = true } }

// OpenAPI returns the generated document. It finalizes the router.
func (r *Router) OpenAPI() ([]byte, error) {
	if err := r.Finalize(); err != nil {
		return nil, err
	}
	if r.cfg.openAPI == nil {
		return nil, errors.New("goflow: OpenAPI is not configured; use WithOpenAPI")
	}
	return slices.Clone(r.table.Load().document.body), nil
}

// apiDocument is the finished document. The route that serves it is compiled
// before the document exists, so it refers to this.
type apiDocument struct {
	body []byte
	etag string
}

func (d *apiDocument) serve(c *Context) error {
	c.SetHeader("ETag", d.etag)
	c.SetHeader("Cache-Control", "no-cache") // reuse only after asking
	for _, tag := range strings.Split(strings.Join(c.req.Header.Values("If-None-Match"), ","), ",") {
		if tag = strings.TrimSpace(tag); tag == "*" || strings.TrimPrefix(tag, "W/") == d.etag {
			c.res.WriteHeader(http.StatusNotModified)
			return nil
		}
	}
	return c.Bytes(http.StatusOK, "application/json", d.body)
}
