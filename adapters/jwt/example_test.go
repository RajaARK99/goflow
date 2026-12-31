package jwtauth_test

import (
	"context"
	"fmt"

	"github.com/RajaARK99/goflow"
	jwtauth "github.com/RajaARK99/goflow/adapters/jwt"
)

type user struct{ ID string }

func ExampleBearer() {
	users := jwtauth.Bearer("bearerAuth", jwtauth.Config{
		JWKSURL:  "https://login.example.com/.well-known/jwks.json",
		Issuer:   "https://login.example.com/",
		Audience: "https://api.example.com",
	}, func(_ context.Context, c jwtauth.Claims) (user, error) {
		return user{ID: c.Subject}, nil
	})

	api := goflow.New()
	private := api.Group("/private")
	private.Auth(users)
	private.GET("/me", func(ctx *goflow.Context) error {
		return ctx.JSON(200, users.Principal(ctx))
	})
	fmt.Println(api.Finalize())
	// Output: <nil>
}
