# Goflow

A schema-driven HTTP API framework for Go, built on `net/http` with no third-party dependencies.

> **Early development.** The router, middleware, and error handling work. Schemas, typed procedures, and OpenAPI generation are specified but not built yet. See the [specification](docs/goflow-specification.md).

Requires Go 1.27 or later.

```go
package main

import (
	"log"
	"net/http"

	"github.com/RajaARK99/goflow"
)

func main() {
	api := goflow.New()

	users := api.Group("/users")
	users.GET("/:id", func(ctx *goflow.Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"id": ctx.Param("id")})
	})

	// Conflicting routes and other mistakes are reported here.
	if err := api.Finalize(); err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe(":8080", api))
}
```

- `:name` matches one path segment, and a final `*name` matches the rest. Static segments win over parameters, and parameters over wildcards, in any registration order.
- Handlers return errors. A `goflow.Error` becomes an [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) response; any other error becomes a generic 500 and is only logged.
- `FromHTTP` and `WrapHTTP` connect existing `net/http` handlers and middleware.

## Development

```sh
go vet ./...
go test ./...          # add -race where a C compiler is available
```

[MIT](LICENSE)
