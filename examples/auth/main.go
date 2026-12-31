// Command auth shows logging in: a token for name and password, a route for
// everybody that knows who is logged in, and routes for administrators.
//
// Goflow checks tokens. Creating one, as login does, is up to the
// application, or to a service such as Auth0 or Keycloak.
package main

import (
	"context"
	"crypto/rand"
	"log"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/adapters/jwt"
	"github.com/RajaARK99/goflow/auth"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

const issuer, audience = "https://api.example.com", "https://api.example.com"

type User struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type Login struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type Token struct {
	Token string `json:"token"`
}

type Greeting struct {
	Text string `json:"text"`
}

var ErrForbidden = goflow.NewError(http.StatusForbidden, "forbidden", "Only administrators may do this.")

func newAPI(secret []byte, checkPassword func(name, password string) (User, bool)) *goflow.Router {
	users := jwtauth.Bearer("bearerAuth", jwtauth.Config{Key: secret, Issuer: issuer, Audience: audience},
		func(ctx context.Context, c jwtauth.Claims) (User, error) {
			var own struct {
				Role string `json:"role"`
			}
			if err := c.Decode(&own); err != nil {
				return User{}, auth.ErrInvalid.WithCause(err)
			}
			return User{Name: c.Subject, Role: own.Role}, nil
		})

	login := goflow.Procedure().
		Input(z.For[Login]()).
		Output(z.For[Token]()).
		Errors(auth.ErrInvalid, middleware.ErrRateLimited).
		Handler(func(ctx *goflow.Context, in Login) (Token, error) {
			user, ok := checkPassword(in.Name, in.Password)
			if !ok {
				return Token{}, auth.ErrInvalid
			}
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"iss": issuer, "aud": audience, "sub": user.Name, "role": user.Role,
				"exp": time.Now().Add(15 * time.Minute).Unix(),
			}).SignedString(secret)
			return Token{token}, err
		})

	// Logging in is optional here. A wrong or expired token is still refused.
	hello := goflow.Procedure().
		Auth(users.Optional()).
		Output(z.For[Greeting]()).
		Handler(func(ctx *goflow.Context, _ goflow.None) (Greeting, error) {
			if user, ok := users.Lookup(ctx); ok {
				return Greeting{"Hello, " + user.Name}, nil
			}
			return Greeting{"Hello, whoever you are"}, nil
		})

	adminsOnly := func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(ctx *goflow.Context) error {
			if users.Principal(ctx).Role != "admin" {
				return ErrForbidden
			}
			return next(ctx)
		}
	}
	whoami := goflow.Procedure().
		Output(z.For[User]()).
		Errors(ErrForbidden).
		Handler(func(ctx *goflow.Context, _ goflow.None) (User, error) {
			return users.Principal(ctx), nil
		})

	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{Path: "/openapi.json", Title: "Login", Version: "1.0.0"}))
	// Few attempts per client make it hard to guess passwords.
	api.POST("/login", login, goflow.With(middleware.RateLimit(middleware.Limit{Requests: 5, Per: time.Minute})))
	api.GET("/hello", hello)

	admin := api.Group("/admin")
	admin.Auth(users)
	admin.Use(adminsOnly)
	admin.GET("/me", whoami)
	return api
}

func main() {
	secret := make([]byte, 32) // a real application reads it from its settings
	rand.Read(secret)
	// A real application compares password hashes, for example with bcrypt.
	api := newAPI(secret, func(name, password string) (User, bool) {
		return User{Name: name, Role: "admin"}, name == "ada" && password == "example"
	})
	if err := api.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
