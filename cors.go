package goflow

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/RajaARK99/goflow/internal/route"
)

// CORSConfig says which websites may call the API from a browser.
type CORSConfig struct {
	// Origins are the allowed websites, such as "https://app.example.com".
	// "https://*.example.com" allows every name directly below example.com.
	// "*" allows all websites, and cannot be combined with Credentials.
	Origins []string
	// Headers are the request headers that a website may set. The default is
	// Authorization and Content-Type.
	Headers []string
	// Expose lists the response headers that scripts may read, in addition
	// to the few that are always readable.
	Expose []string
	// Credentials allows cookies and HTTP authentication.
	Credentials bool
	// MaxAge is how long a browser may remember the answer to a preflight
	// request. Without it, browsers choose a few seconds.
	MaxAge time.Duration
}

// WithCORS lets browsers call the API from other websites. It applies to all
// routes and to error responses. The allowed methods are those of the routes,
// and preflight requests are answered before any middleware runs.
//
// CORS relaxes a protection of browsers. It does not keep anyone else from
// calling the API.
func WithCORS(cfg CORSConfig) Option {
	return func(c *config) {
		made, err := newCORS(cfg)
		if err != nil {
			c.registerErrs = append(c.registerErrs, fmt.Errorf("WithCORS: %w", err))
			return
		}
		c.cors = made
	}
}

type cors struct {
	any     bool
	exact   map[string]bool
	below   []wildcardOrigin
	headers string
	expose  string
	maxAge  string
	creds   bool
}

// wildcardOrigin matches "https://" + one label + ".example.com".
type wildcardOrigin struct{ prefix, suffix string }

func newCORS(cfg CORSConfig) (*cors, error) {
	c := &cors{exact: map[string]bool{}, creds: cfg.Credentials}
	var errs []error
	if len(cfg.Origins) == 0 {
		errs = append(errs, errors.New("no origins are allowed"))
	}
	for _, o := range cfg.Origins {
		if o == "*" {
			c.any = true
			continue
		}
		scheme, host, ok := strings.Cut(o, "://")
		host, wild := strings.CutPrefix(host, "*.")
		u, err := url.Parse(scheme + "://" + host)
		if !ok || err != nil || u.Host != host || u.Hostname() == "" || strings.Contains(host, "*") || o != strings.ToLower(o) {
			errs = append(errs, fmt.Errorf("origin %q must look like https://example.com, in lower case and without a path", o))
			continue
		}
		if wild {
			c.below = append(c.below, wildcardOrigin{scheme + "://", "." + host})
		} else {
			c.exact[o] = true
		}
	}
	if c.any && cfg.Credentials {
		errs = append(errs, errors.New(`the origin "*" cannot be combined with Credentials, because every website could then act as the user`))
	}
	if c.any && len(cfg.Origins) > 1 {
		errs = append(errs, errors.New(`the origin "*" already includes all others`))
	}
	headers := cfg.Headers
	if headers == nil {
		headers = []string{"Authorization", "Content-Type"}
	}
	for _, h := range slices.Concat(headers, cfg.Expose) {
		if checkMethod(h) != nil { // the same characters are allowed
			errs = append(errs, fmt.Errorf("invalid header name %q", h))
		}
	}
	if cfg.MaxAge < 0 {
		errs = append(errs, errors.New("MaxAge is negative"))
	}
	c.headers, c.expose = strings.Join(headers, ", "), strings.Join(cfg.Expose, ", ")
	if s := int64(cfg.MaxAge / time.Second); s > 0 {
		c.maxAge = strconv.FormatInt(s, 10)
	}
	return c, errors.Join(errs...)
}

func (c *cors) allows(origin string) bool {
	if c.any || c.exact[origin] {
		return true
	}
	return slices.ContainsFunc(c.below, func(w wildcardOrigin) bool {
		label, ok := strings.CutPrefix(origin, w.prefix)
		if ok {
			label, ok = strings.CutSuffix(label, w.suffix)
		}
		return ok && label != "" && !strings.ContainsAny(label, ".:/@")
	})
}

// Shared by all responses. Their capacity is 1, so appending copies them.
var (
	varyOrigin = []string{"Origin"}
	anyOrigin  = []string{"*"}
	yes        = []string{"true"}
)

// respond sets the headers of a response, and answers the request if it is a
// preflight request for an existing path.
func (c *cors) respond(w http.ResponseWriter, r *http.Request, t *table) (done bool) {
	h := w.Header()
	if !c.any {
		h["Vary"] = varyOrigin // also without an Origin, for caches
	}
	origin := r.Header["Origin"]
	if len(origin) != 1 || !c.allows(origin[0]) {
		return false
	}
	if c.any {
		h["Access-Control-Allow-Origin"] = anyOrigin
	} else {
		h["Access-Control-Allow-Origin"] = slices.Clip(origin)
	}
	if c.creds {
		h["Access-Control-Allow-Credentials"] = yes
	}
	if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") == "" {
		if c.expose != "" {
			h.Set("Access-Control-Expose-Headers", c.expose)
		}
		return false
	}
	path, _, ok := route.Normalize(r.URL)
	if !ok {
		return false
	}
	methods := t.allowed(path)
	if methods == "" {
		return false
	}
	h.Set("Access-Control-Allow-Methods", methods)
	h.Set("Access-Control-Allow-Headers", c.headers)
	if c.maxAge != "" {
		h.Set("Access-Control-Max-Age", c.maxAge)
	}
	w.WriteHeader(http.StatusNoContent)
	return true
}
