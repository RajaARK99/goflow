package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/RajaARK99/goflow"
)

func newAPI(store Store, logger *slog.Logger) (*goflow.Router, error) {
	api := goflow.New(
		goflow.WithLogger(logger),
		goflow.WithOpenAPI(goflow.OpenAPIConfig{
			Path:    "/openapi.json",
			Title:   "Users API",
			Version: "1.0.0",
			SecuritySchemes: map[string]goflow.SecurityScheme{
				"bearerAuth": {Type: "http", Scheme: "bearer"},
			},
		}),
	)
	api.Use(accessLog(logger))

	api.GET("/health", func(ctx *goflow.Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}, goflow.Hidden())

	users := api.Group("/users")
	users.GET("/:id", getUser(store))
	users.POST("/", createUser(store), goflow.MaxBodyBytes(64<<10))
	users.DELETE("/:id", deleteUser(store))

	// Conflicts and schema/type mismatches surface here, before listening.
	if err := api.Finalize(); err != nil {
		return nil, err
	}
	return api, nil
}

func accessLog(logger *slog.Logger) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(ctx *goflow.Context) error {
			start := time.Now()
			err := next(ctx)
			logger.InfoContext(ctx.Context(), "request",
				"method", ctx.Request().Method,
				"route", ctx.RoutePattern(),
				"elapsed", time.Since(start),
				"failed", err != nil)
			return err
		}
	}
}

func run(ctx context.Context, store Store) error {
	api, err := newAPI(store, slog.Default())
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           api,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, newMemoryStore()); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
