// Package middleware has ready-made middleware for goflow. Wrong settings are
// reported by [goflow.Router.Finalize].
package middleware

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/RajaARK99/goflow"
)

// Timeout gives a request a deadline. It only ends the context, so handlers
// have to pass [goflow.Context.Context] to whatever takes long. If they return
// its error, the client gets a 503.
func Timeout(d time.Duration) goflow.Middleware {
	if d <= 0 {
		return goflow.InvalidMiddleware(errors.New("Timeout: the duration must be positive"))
	}
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			ctx, cancel := context.WithTimeout(c.Context(), d)
			defer cancel()
			c.SetContext(ctx)
			return next(c)
		}
	}
}

// RequestIDConfig configures [RequestID].
type RequestIDConfig struct {
	// TrustIncoming uses the X-Request-Id of the request, if it has at most
	// 128 letters, digits, and the characters "-", "_", and ".". Set it only
	// behind a proxy that sets or removes the header.
	TrustIncoming bool
}

const requestIDHeader = "X-Request-Id"

type requestID struct {
	id     string
	header [1]string
}

func (r *requestID) LogAttr() slog.Attr { return slog.String("request_id", r.id) }

var requestIDKey = goflow.NewKey[*requestID]("request ID")

// RequestID gives every request an ID, which is a UUID of version 7. It is
// sent as X-Request-Id and added to what Goflow logs about the request.
func RequestID(cfg RequestIDConfig) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			r := new(requestID)
			if cfg.TrustIncoming {
				if id := c.Header(requestIDHeader); validID(id) {
					r.id = id
				}
			}
			if r.id == "" {
				r.id = uuid.NewV7().String()
			}
			r.header[0] = r.id
			c.Writer().Header()[requestIDHeader] = r.header[:]
			requestIDKey.Set(c, r)
			return next(c)
		}
	}
}

// RequestIDFrom returns the ID of the request, or "" without [RequestID].
func RequestIDFrom(c *goflow.Context) string {
	if r, ok := requestIDKey.Get(c); ok {
		return r.id
	}
	return ""
}

func validID(id string) bool {
	return id != "" && len(id) <= maxRequestID && strings.IndexFunc(id, func(r rune) bool {
		return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '-' || r == '_' || r == '.')
	}) < 0
}
