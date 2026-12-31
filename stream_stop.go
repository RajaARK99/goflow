package goflow

import (
	"context"
	"sync"
	"time"
)

// StreamContext returns a context for work that has no end of its own, such
// as a connection that stays open. Unlike [Context.Context], it also ends when
// the server is asked to stop. Call done when the work has ended; [Router.Run]
// waits for that. Procedures with [ProcedureBuilder.Stream] already use it.
func (c *Context) StreamContext() (ctx context.Context, done context.CancelFunc) {
	r := c.router
	ctx, cancel := context.WithCancel(c.Context())
	unlink := context.AfterFunc(r.stopping, cancel)
	r.streams.Add(1)
	return ctx, sync.OnceFunc(func() {
		unlink()
		cancel()
		r.streams.Add(-1)
	})
}

// StopStreams ends the contexts of all streams, which would otherwise keep a
// server from stopping. [Router.Run] does it. For a server of your own, use
//
//	server.RegisterOnShutdown(api.StopStreams)
func (r *Router) StopStreams() { r.stopStreams() }

// waitForStreams waits until the work of all StreamContexts has ended.
func (r *Router) waitForStreams(ctx context.Context) error {
	for r.streams.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return nil
}
