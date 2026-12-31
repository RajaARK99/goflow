package goflow

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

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
