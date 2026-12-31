// Package httpapi connects HTTP to the application.
package httpapi

import (
	"context"
	_ "embed"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/adapters/jwt"
	"github.com/RajaARK99/goflow/auth"
	"github.com/RajaARK99/goflow/middleware"

	"example.com/todo-api/internal/config"
	"example.com/todo-api/internal/todo"
)

const (
	requestTimeout    = 10 * time.Second
	readyTimeout      = 2 * time.Second
	maxBodyBytes      = 64 << 10
	requestsPerMinute = 300
)

var (
	errTodoNotFound = goflow.NewError(http.StatusNotFound, "todo_not_found", "Todo not found")
	errNotReady     = goflow.NewError(http.StatusServiceUnavailable, "not_ready", "The service is not ready")
)

//go:embed reference.html
var referencePage []byte

// User is who sends the request.
type User struct{ ID string }

// LogAttr adds the user to the log of failed requests.
func (u User) LogAttr() slog.Attr { return slog.String("user", u.ID) }

type Deps struct {
	Config config.Config
	Log    *slog.Logger
	Todos  todo.Store
	Ready  func(context.Context) error
}

func New(d Deps) *goflow.Router {
	opts := []goflow.Option{
		goflow.WithLogger(d.Log),
		goflow.WithMaxBodyBytes(maxBodyBytes),
		goflow.WithErrorMapper(mapError),
		goflow.WithOpenAPI(goflow.OpenAPIConfig{
			Path: "/openapi.json", Title: "Todo API", Version: "1.0.0",
		}),
	}
	if len(d.Config.CORSOrigins) > 0 {
		opts = append(opts, goflow.WithCORS(goflow.CORSConfig{Origins: d.Config.CORSOrigins}))
	}

	api := goflow.New(opts...)
	api.Use(
		middleware.RequestID(middleware.RequestIDConfig{}),
		middleware.Compress(),
		middleware.Timeout(requestTimeout),
	)

	// For Kubernetes or a load balancer.
	api.GET("/livez", live, goflow.Hidden())
	api.GET("/readyz", ready(d.Ready), goflow.Hidden())

	api.GET("/docs", docs, goflow.Hidden())

	users := jwtauth.Bearer("bearerAuth", jwtauth.Config{
		Key:      d.Config.JWTSecret,
		Issuer:   d.Config.JWTIssuer,
		Audience: d.Config.JWTAudience,
	}, func(_ context.Context, c jwtauth.Claims) (User, error) {
		if c.Subject == "" {
			return User{}, auth.ErrInvalid
		}
		return User{ID: c.Subject}, nil
	})

	v1 := api.Group("/v1")
	v1.Use(middleware.RateLimit(middleware.Limit{Requests: requestsPerMinute, Per: time.Minute}))
	v1.Auth(users)
	todoHandlers{d.Todos, users}.register(v1)
	return api
}

// mapError translates errors of the application. All others become a 500
// whose details are only logged.
func mapError(err error) *goflow.Error {
	if errors.Is(err, todo.ErrNotFound) {
		return errTodoNotFound
	}
	return nil
}

func live(ctx *goflow.Context) error { return ctx.Text(http.StatusOK, "ok") }

func docs(ctx *goflow.Context) error {
	return ctx.Bytes(http.StatusOK, "text/html; charset=utf-8", referencePage)
}

func ready(check func(context.Context) error) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		limit, cancel := context.WithTimeout(ctx.Context(), readyTimeout)
		defer cancel()
		if err := check(limit); err != nil {
			return errNotReady.WithCause(err)
		}
		return ctx.Text(http.StatusOK, "ok")
	}
}
