package otelgoflow_test

import (
	"fmt"

	"github.com/RajaARK99/goflow"
	otelgoflow "github.com/RajaARK99/goflow/adapters/otel"
)

func ExampleMiddleware() {
	api := goflow.New()
	api.Use(otelgoflow.Middleware(otelgoflow.Config{})) // before other middleware
	api.GET("/", func(ctx *goflow.Context) error {
		// Pass ctx.Context() on, so that other spans belong to the request.
		return ctx.NoContent()
	})
	fmt.Println(api.Finalize())
	// Output: <nil>
}
