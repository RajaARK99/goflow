// Package auth checks who sends a request. A [Scheme] does the check, gives
// the handler the result with its type, and documents itself in OpenAPI:
//
//	var users = auth.Bearer("bearerAuth", func(ctx context.Context, token string) (User, error) {
//		return sessions.User(ctx, token) // auth.ErrInvalid if there is none
//	})
//
//	getAccount := goflow.Procedure().
//		Auth(users).
//		Handler(func(ctx *goflow.Context, in GetAccount) (Account, error) {
//			user := users.Principal(ctx)
//			...
//		})
package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow"
)

var (
	// ErrMissing is the response to a request without credentials.
	ErrMissing = goflow.NewError(http.StatusUnauthorized, "unauthenticated", "Authentication is required.")
	// ErrInvalid is the response to wrong or expired credentials. A verify
	// function returns it, or an error that wraps it with WithCause.
	ErrInvalid = goflow.NewError(http.StatusUnauthorized, "invalid_credentials", "The credentials are not valid.")
)

// Scheme authenticates requests. P is what it knows about the sender, such as
// a user. A Scheme is safe for concurrent use.
//
// The function verify, which every constructor takes, gets the credentials.
// It returns [ErrInvalid] if they are wrong. Any other error is handled like
// one of a handler, so that a failure of the database is not taken for a
// wrong password.
type Scheme[P any] struct {
	key      *goflow.Key[P]
	methods  []method[P]
	optional bool
	err      error // a mistake in the definition
}

// method is one way to send credentials.
type method[P any] struct {
	name      string
	doc       goflow.SecurityScheme
	challenge string // the value of WWW-Authenticate, if there is one
	// read returns the principal. found is false without credentials.
	read func(*goflow.Context) (p P, found bool, err error)
}

func newScheme[P any](m method[P], nilVerify bool) *Scheme[P] {
	s := &Scheme[P]{key: goflow.NewKey[P](m.name), methods: []method[P]{m}}
	switch {
	case m.name == "":
		s.err = errors.New("auth: the scheme has no name")
	case nilVerify:
		s.err = fmt.Errorf("auth: the verify function of %q is nil", m.name)
	}
	return s
}

// Invalid returns a scheme that makes [goflow.Router.Finalize] report err. It
// is for functions that create a scheme from settings.
func Invalid[P any](err error) *Scheme[P] {
	return &Scheme[P]{key: goflow.NewKey[P]("invalid"), err: err}
}

// Bearer accepts a token in the header "Authorization: Bearer ...". The name
// is that of the security scheme in the OpenAPI document.
func Bearer[P any](name string, verify func(ctx context.Context, token string) (P, error)) *Scheme[P] {
	return newScheme(method[P]{
		name: name, challenge: "Bearer",
		doc: goflow.SecurityScheme{Type: "http", Scheme: "bearer"},
		read: func(c *goflow.Context) (p P, found bool, err error) {
			token, found, err := authorization(c, "Bearer")
			if !found || err != nil {
				return p, found, err
			}
			p, err = verify(c.Context(), token)
			return p, true, err
		},
	}, verify == nil)
}

// Basic accepts a name and a password as in RFC 7617. Browsers ask for them
// in a dialog. The password is sent with every request, so use HTTPS, and a
// password hash that is made for the purpose.
func Basic[P any](name string, verify func(ctx context.Context, user, password string) (P, error)) *Scheme[P] {
	return newScheme(method[P]{
		name: name, challenge: `Basic realm="API", charset="UTF-8"`,
		doc: goflow.SecurityScheme{Type: "http", Scheme: "basic"},
		read: func(c *goflow.Context) (p P, found bool, err error) {
			if _, found, err = authorization(c, "Basic"); !found || err != nil {
				return p, found, err
			}
			user, password, ok := c.Request().BasicAuth()
			if !ok {
				return p, true, ErrInvalid
			}
			// Browsers repeat the password by themselves, like a cookie.
			if err := c.CheckCrossOrigin(); err != nil {
				return p, true, err
			}
			p, err = verify(c.Context(), user, password)
			return p, true, err
		},
	}, verify == nil)
}

// HeaderKey accepts a key in a header such as X-API-Key.
func HeaderKey[P any](name, header string, verify func(ctx context.Context, key string) (P, error)) *Scheme[P] {
	s := newScheme(method[P]{
		name: name,
		doc:  goflow.SecurityScheme{Type: "apiKey", In: "header", Name: header},
		read: func(c *goflow.Context) (p P, found bool, err error) {
			switch v := c.Request().Header.Values(header); len(v) {
			case 0:
				return p, false, nil
			case 1:
				p, err = verify(c.Context(), v[0])
				return p, true, err
			}
			return p, true, ErrInvalid
		},
	}, verify == nil)
	if header == "" || strings.EqualFold(header, "Authorization") {
		s.err = fmt.Errorf("auth: %q needs the name of a header other than Authorization", name)
	}
	return s
}

// Cookie accepts a value in a cookie, such as the ID of a session. Browsers
// send cookies with requests that another website causes, so requests that may
// change something are checked with [goflow.Context.CheckCrossOrigin].
func Cookie[P any](name, cookie string, verify func(ctx context.Context, value string) (P, error)) *Scheme[P] {
	s := newScheme(method[P]{
		name: name,
		doc:  goflow.SecurityScheme{Type: "apiKey", In: "cookie", Name: cookie},
		read: func(c *goflow.Context) (p P, found bool, err error) {
			v, err := c.Request().Cookie(cookie)
			if err != nil || v.Value == "" {
				return p, false, nil
			}
			if err := c.CheckCrossOrigin(); err != nil {
				return p, true, err
			}
			p, err = verify(c.Context(), v.Value)
			return p, true, err
		},
	}, verify == nil)
	if (&http.Cookie{Name: cookie}).Valid() != nil {
		s.err = fmt.Errorf("auth: %q needs a valid cookie name, not %q", name, cookie)
	}
	return s
}

// AnyOf accepts the credentials of any of the schemes. The first one that
// finds credentials in the request decides.
func AnyOf[P any](schemes ...*Scheme[P]) *Scheme[P] {
	out := &Scheme[P]{key: goflow.NewKey[P]("any of")}
	names := map[string]bool{}
	for _, s := range schemes {
		if s == nil {
			out.err = errors.New("auth: AnyOf has a scheme that is nil")
			return out
		}
		out.err = errors.Join(out.err, s.err)
		out.optional = out.optional || s.optional
		for _, m := range s.methods {
			if names[m.name] {
				out.err = errors.Join(out.err, fmt.Errorf("auth: AnyOf has two schemes called %q", m.name))
			}
			names[m.name] = true
			out.methods = append(out.methods, m)
		}
	}
	if len(schemes) == 0 {
		out.err = errors.New("auth: AnyOf needs a scheme")
	}
	return out
}

// authorization returns the part of the Authorization header after the name
// of the scheme.
func authorization(c *goflow.Context, scheme string) (value string, found bool, err error) {
	v := c.Request().Header.Values("Authorization")
	if len(v) == 0 {
		return "", false, nil
	}
	name, value, _ := strings.Cut(v[0], " ")
	if !strings.EqualFold(name, scheme) {
		return "", false, nil // possibly for another scheme of AnyOf
	}
	if value = strings.Trim(value, " "); value == "" || len(v) > 1 {
		return "", true, ErrInvalid
	}
	return value, true, nil
}

// Keys returns a verify function for a fixed set of keys. Looking one up
// takes the same time however much of it is right.
func Keys[P any](keys map[string]P) func(context.Context, string) (P, error) {
	hashed := make(map[[sha256.Size]byte]P, len(keys))
	for k, p := range keys {
		if k != "" {
			hashed[sha256.Sum256([]byte(k))] = p
		}
	}
	return func(_ context.Context, key string) (P, error) {
		p, ok := hashed[sha256.Sum256([]byte(key))]
		if !ok {
			return p, ErrInvalid
		}
		return p, nil
	}
}

// Document replaces the description of the scheme in the OpenAPI document,
// for example to describe how clients get a token with OAuth 2.0. It does not
// change the check.
func (s *Scheme[P]) Document(doc goflow.SecurityScheme) *Scheme[P] {
	c := *s
	if len(s.methods) != 1 {
		c.err = errors.Join(s.err, errors.New("auth: call Document before AnyOf"))
		return &c
	}
	c.methods = slices.Clone(s.methods)
	c.methods[0].doc = doc
	return &c
}

// Optional returns the scheme in a form that also accepts requests without
// credentials. Wrong credentials are still refused. Use [Scheme.Lookup] in
// the handler.
func (s *Scheme[P]) Optional() *Scheme[P] {
	c := *s
	c.optional = true
	return &c
}

// Principal returns the sender of the request. It panics if the route does
// not use the scheme, or if there are no credentials and the scheme is
// optional, because a zero value could be taken for somebody.
func (s *Scheme[P]) Principal(c *goflow.Context) P {
	p, ok := s.key.Get(c)
	if !ok {
		panic(fmt.Sprintf("auth: %s has no principal; use Auth on the route, and Lookup if the scheme is optional", s.key))
	}
	return p
}

// Lookup returns the sender of the request, if there is one.
func (s *Scheme[P]) Lookup(c *goflow.Context) (P, bool) { return s.key.Get(c) }

// Authentication implements [goflow.Authenticator].
func (s *Scheme[P]) Authentication() goflow.Authentication {
	a := goflow.Authentication{Schemes: map[string]goflow.SecurityScheme{}, Optional: s.optional, Errors: []*goflow.Error{ErrInvalid}}
	if !s.optional {
		a.Errors = append(a.Errors, ErrMissing)
	}
	for _, m := range s.methods {
		a.Schemes[m.name] = m.doc
	}
	return a
}

// Middleware implements [goflow.Authenticator]. Use it through the Auth
// methods of procedures and groups, which also document the scheme.
func (s *Scheme[P]) Middleware() goflow.Middleware {
	if s.err != nil {
		return goflow.InvalidMiddleware(s.err)
	}
	challenges := map[string]bool{}
	for _, m := range s.methods {
		if m.challenge != "" {
			challenges[m.challenge] = true
		}
	}
	challenge := slices.Sorted(maps.Keys(challenges))
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			for i := range s.methods {
				m := &s.methods[i]
				p, found, err := m.read(c)
				if !found && err == nil {
					continue
				}
				if err != nil {
					if errors.Is(err, ErrInvalid) {
						refuse(c, challenge)
					}
					return err
				}
				s.key.Set(c, p)
				return next(c)
			}
			if s.optional {
				return next(c)
			}
			refuse(c, challenge)
			return ErrMissing
		}
	}
}

func refuse(c *goflow.Context, challenge []string) {
	for _, v := range challenge {
		c.AddHeader("WWW-Authenticate", v)
	}
}
