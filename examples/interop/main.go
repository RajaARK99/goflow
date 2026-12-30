package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/RajaARK99/goflow"
)

// securityHeaders is ordinary net/http middleware.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// deadline limits the time a request may spend in the handler.
func deadline(d time.Duration) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(ctx *goflow.Context) error {
			c, cancel := context.WithTimeout(ctx.Context(), d)
			defer cancel()
			ctx.SetContext(c)
			return next(ctx)
		}
	}
}

func main() {
	api := goflow.New()
	api.Use(goflow.WrapHTTP(securityHeaders)) // inside Goflow
	api.Use(deadline(10 * time.Second))

	// An existing handler becomes a route; path parameters are also
	// available to it through r.PathValue.
	legacy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("report " + r.PathValue("id")))
	})
	api.GET("/reports/:id", goflow.FromHTTP(legacy))

	if err := api.Finalize(); err != nil {
		log.Fatal(err)
	}

	// The router is an http.Handler, so it can sit next to other handlers
	// and inside any standard middleware.
	mux := http.NewServeMux()
	mux.Handle("/v1/", http.StripPrefix("/v1", api))
	mux.Handle("/", http.FileServer(http.Dir("public")))
	log.Fatal(http.ListenAndServe(":8080", securityHeaders(mux)))
}
