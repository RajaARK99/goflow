package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
)

func ExampleBearer() {
	users := auth.Bearer("bearerAuth", func(_ context.Context, token string) (string, error) {
		if token != "secret" {
			return "", auth.ErrInvalid
		}
		return "Ada", nil
	})

	api := goflow.New()
	api.GET("/me", goflow.Procedure().
		Auth(users). // checks the token and documents it
		Handler(func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) {
			return goflow.None{}, ctx.Text(http.StatusOK, users.Principal(ctx))
		}))

	r := httptest.NewRequest("GET", "/me", nil)
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	fmt.Println(w.Code, w.Body)
	// Output: 200 Ada
}

func ExampleScheme_Optional() {
	users := auth.HeaderKey("key", "X-API-Key", auth.Keys(map[string]string{"secret": "Ada"}))

	api := goflow.New()
	api.GET("/hello", goflow.Procedure().
		Auth(users.Optional()).
		Handler(func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) {
			name, ok := users.Lookup(ctx)
			if !ok {
				name = "stranger"
			}
			return goflow.None{}, ctx.Text(http.StatusOK, "Hello, "+name)
		}))

	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/hello", nil))
	fmt.Println(w.Body)
	// Output: Hello, stranger
}
