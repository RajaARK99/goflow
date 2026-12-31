package middleware_test

import (
	"fmt"
	"net/http/httptest"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/middleware"
)

func ExampleRateLimit() {
	api := goflow.New()
	api.Use(
		middleware.RequestID(middleware.RequestIDConfig{}),
		middleware.Compress(),
		middleware.RateLimit(middleware.Limit{Requests: 1, Per: time.Minute}),
		middleware.Timeout(10*time.Second),
	)
	api.GET("/", func(ctx *goflow.Context) error { return ctx.NoContent() })

	for range 2 {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		fmt.Println(w.Code)
	}
	// Output:
	// 204
	// 429
}
