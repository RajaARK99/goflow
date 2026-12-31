package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/RajaARK99/goflow"
)

func newAPI(store Store, logger *slog.Logger) *goflow.Router {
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
	return api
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

func main() {
	// Conflicts and schema/type mismatches surface here, before listening.
	if err := newAPI(newMemoryStore(), slog.Default()).Run(":8080"); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
