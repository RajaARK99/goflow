package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/RajaARK99/goflow"
)

var errNoRows = errors.New("no rows")

// Store is defined by its consumer.
type Store interface {
	User(ctx context.Context, id int64) (User, error)
	Create(ctx context.Context, in CreateUserInput) (User, error)
	Delete(ctx context.Context, id int64) error
}

type Principal struct{ Subject string }

var (
	principalKey = goflow.NewKey[Principal]("principal")

	ErrUserNotFound = goflow.NewError(http.StatusNotFound, "user_not_found", "User not found")
	ErrUnauthorized = goflow.NewError(http.StatusUnauthorized, "unauthorized", "Authentication required")
)

func requireAuth(next goflow.HandlerFunc) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		token, ok := strings.CutPrefix(ctx.Header("Authorization"), "Bearer ")
		if !ok || token == "" {
			return ErrUnauthorized
		}
		// A real application verifies the token here.
		principalKey.Set(ctx, Principal{Subject: token})
		return next(ctx)
	}
}

// authed is a reusable base. Builders are immutable, so extending it is safe.
var authed = goflow.Procedure().
	Use(requireAuth).
	Security("bearerAuth").
	Errors(ErrUnauthorized)

// Input and output schemas: both validated.
func getUser(store Store) *goflow.Endpoint {
	return authed.
		Input(GetUserSchema, goflow.FromHeader("traceId", "X-Trace-Id")).
		Output(UserSchema).
		Errors(ErrUserNotFound).
		Summary("Get a user").
		OperationID("getUser").
		Handler(func(ctx *goflow.Context, in GetUserInput) (User, error) {
			u, err := store.User(ctx.Context(), in.ID)
			if errors.Is(err, errNoRows) {
				return User{}, ErrUserNotFound.WithCause(err)
			}
			if err != nil {
				return User{}, fmt.Errorf("load user %d: %w", in.ID, err)
			}
			return u, nil
		})
}

// Input schema only: the result is encoded without validation.
func createUser(store Store) *goflow.Endpoint {
	return authed.
		Input(CreateUserSchema).
		Status(http.StatusCreated).
		Handler(func(ctx *goflow.Context, in CreateUserInput) (User, error) {
			return store.Create(ctx.Context(), in)
		})
}

// No schemas: raw access to the parameter, no body in either direction.
func deleteUser(store Store) *goflow.Endpoint {
	return authed.Handler(func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) {
		var id int64
		if _, err := fmt.Sscan(ctx.Param("id"), &id); err != nil {
			return goflow.None{}, ErrUserNotFound.WithCause(err)
		}
		return goflow.None{}, store.Delete(ctx.Context(), id)
	})
}
