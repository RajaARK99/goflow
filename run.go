package goflow

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	headerTimeout = 5 * time.Second
	idleTimeout   = 60 * time.Second
	stopTimeout   = 10 * time.Second
)

// Run finalizes the router and serves it on addr, such as ":8080", until the
// program is asked to stop:
//
//	if err := api.Run(":8080"); err != nil {
//		log.Fatal(err)
//	}
//
// If the router has mistakes, Run returns them and does not start to listen.
//
// On an interrupt (Ctrl+C) or SIGTERM it accepts no new requests, gives those
// that are running 10 seconds to finish, ends streams, and returns nil. A second signal
// stops the program at once.
//
// A client has 5 seconds to send the header of a request, and an idle
// connection is closed after 60 seconds. [WithBodyTimeout] limits the time for
// the body. There is no limit for responses, because it would also end long
// downloads and streams. For other limits or HTTPS, call [Router.Finalize] and use an [http.Server].
func (r *Router) Run(addr string) error {
	if err := r.Finalize(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cmp.Or(addr, ":http"))
	if err != nil {
		return fmt.Errorf("goflow: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // the next signal has its usual effect
	return r.serveUntil(ctx, ln, stopTimeout)
}

// serveUntil serves until ctx is done, and then waits for running requests.
func (r *Router) serveUntil(ctx context.Context, ln net.Listener, grace time.Duration) error {
	log := r.cfg.logger
	srv := &http.Server{
		Handler:           r,
		ReadHeaderTimeout: headerTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
	}
	srv.RegisterOnShutdown(r.StopStreams)
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	log.Info("goflow: listening", "address", ln.Addr().String())

	select {
	case err := <-failed:
		return fmt.Errorf("goflow: %w", err)
	case <-ctx.Done():
	}
	log.Info("goflow: stopping")
	limit, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := cmp.Or(srv.Shutdown(limit), r.waitForStreams(limit)); err != nil {
		_ = srv.Close()
		return fmt.Errorf("goflow: requests were still running after %v: %w", grace, err)
	}
	return nil
}
