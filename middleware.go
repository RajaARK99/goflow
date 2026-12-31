package goflow

import (
	"context"
	"net/http"
)

// HandlerFunc handles a request. A returned error goes to the error pipeline.
// A handler that returns nil without responding produces 204 No Content.
type HandlerFunc func(ctx *Context) error

// Middleware wraps a handler. It is called once per route when the router is
// finalized; the function it returns runs for every request.
type Middleware func(next HandlerFunc) HandlerFunc

// InvalidMiddleware is for functions that create middleware from settings. It
// makes [Router.Finalize] report err, so that wrong settings are found at
// startup.
func InvalidMiddleware(err error) Middleware {
	return func(HandlerFunc) HandlerFunc { panic(invalidMiddleware{err}) }
}

type invalidMiddleware struct{ err error }

// apply calls m, and returns the error of [InvalidMiddleware].
func (m Middleware) apply(next HandlerFunc) (h HandlerFunc, err error) {
	defer func() {
		if v := recover(); v != nil {
			invalid, ok := v.(invalidMiddleware)
			if !ok {
				panic(v)
			}
			err = invalid.err
		}
	}()
	return m(next), nil
}

// FromHTTP turns an [http.Handler] into a route handler. Path parameters are
// available through [http.Request.PathValue].
func FromHTTP(h http.Handler) HandlerFunc {
	if h == nil {
		return nil // reported by Finalize
	}
	return func(c *Context) error {
		r := c.req
		if c.route != nil && len(c.route.names) > 0 {
			r = r.WithContext(r.Context()) // the caller's request must not change
			for i, name := range c.route.names {
				r.SetPathValue(name, c.param(i))
			}
		}
		h.ServeHTTP(c.res, r)
		c.implicit = true
		return nil
	}
}

// WrapHTTP turns standard net/http middleware into [Middleware].
//
// If the handlers inside it fail, the error response is written inside the
// middleware, so that compression or logging sees the real response; outer
// middleware still receives the error. Do not pass [http.TimeoutHandler],
// which runs its handler in another goroutine: wrap the whole router in it.
func WrapHTTP(mw func(http.Handler) http.Handler) Middleware {
	if mw == nil {
		return nil // reported by Finalize
	}
	return func(next HandlerFunc) HandlerFunc {
		h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, ok := r.Context().Value(bridgeKey{}).(*bridge)
			if !ok {
				panic("goflow: middleware passed to WrapHTTP discarded the request context")
			}
			b.serve(next, w, r)
		}))
		if h == nil {
			return nil // reported by Finalize
		}
		return func(c *Context) error {
			b := &bridge{c: c}
			h.ServeHTTP(c.res, c.req.WithContext(context.WithValue(c.req.Context(), bridgeKey{}, b)))
			if !b.called {
				c.implicit = true
			}
			return b.err
		}
	}
}

type bridgeKey struct{}

// bridge carries a Context through standard middleware.
type bridge struct {
	c      *Context
	called bool
	err    error
}

func (b *bridge) serve(next HandlerFunc, w http.ResponseWriter, r *http.Request) {
	c := b.c
	b.called = true
	res, req := c.res, c.req
	c.res, c.req = &response{ResponseWriter: w}, r
	defer func() { c.res, c.req = res, req }()
	b.err = next(c)
	c.finish(b.err)
	c.implicit = true // whatever mw does with that response is final
}
