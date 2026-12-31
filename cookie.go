package goflow

import (
	"fmt"
	"net/http"
	"time"
)

// CookieOptions changes the attributes of a cookie. The zero value is right
// for a session: the cookie lasts until the browser closes, scripts cannot
// read it, and it is sent over HTTPS only.
type CookieOptions struct {
	// MaxAge is how long the browser keeps the cookie, in whole seconds.
	MaxAge time.Duration
	Path   string // the default is "/"
	Domain string // the default is this host only
	// Readable lets scripts of the page read the cookie.
	Readable bool
	// Insecure also sends the cookie over plain HTTP. Browsers make an
	// exception for localhost, so development does not need it.
	Insecure bool
	// SameSite is Lax by default. None, for use inside other websites, cannot
	// be combined with Insecure.
	SameSite http.SameSite
}

// Cookie returns the value of a cookie, or "".
func (c *Context) Cookie(name string) string {
	if v, err := c.req.Cookie(name); err == nil {
		return v.Value
	}
	return ""
}

// SetCookie adds a cookie to the response. It returns an error if the name or
// value has characters that a cookie cannot hold, or if the response has been
// started.
func (c *Context) SetCookie(name, value string, opt CookieOptions) error {
	return c.writeCookie(name, value, int(opt.MaxAge/time.Second), opt)
}

// ClearCookie asks the browser to forget a cookie. Path and Domain must be
// those with which it was set.
func (c *Context) ClearCookie(name string, opt CookieOptions) error {
	return c.writeCookie(name, "", -1, opt)
}

func (c *Context) writeCookie(name, value string, maxAge int, opt CookieOptions) error {
	v := &http.Cookie{
		Name: name, Value: value, Path: opt.Path, Domain: opt.Domain, MaxAge: maxAge,
		HttpOnly: !opt.Readable, Secure: !opt.Insecure, SameSite: opt.SameSite,
	}
	if v.Path == "" {
		v.Path = "/"
	}
	if v.SameSite == 0 || v.SameSite == http.SameSiteDefaultMode {
		v.SameSite = http.SameSiteLaxMode
	}
	if err := v.Valid(); err != nil {
		return fmt.Errorf("goflow: cookie %q: %w", name, err)
	}
	if v.SameSite == http.SameSiteNoneMode && !v.Secure {
		return fmt.Errorf("goflow: cookie %q: browsers refuse SameSite=None without Secure", name)
	}
	if c.Committed() {
		return fmt.Errorf("goflow: cookie %q: the response has already been started", name)
	}
	http.SetCookie(c.res, v)
	return nil
}
