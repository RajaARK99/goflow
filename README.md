# Goflow

A schema-driven HTTP API framework for Go, built on `net/http` with no third-party dependencies.

> **Version 0.x.** The API may still change between minor versions. The [changelog](CHANGELOG.md) lists every breaking change.

```sh
go get github.com/RajaARK99/goflow
```

Requires Go 1.27 or later. The [examples](examples) are complete programs, and the [specification](docs/goflow-specification.md) explains the design.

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

## Procedures

A procedure connects schemas and a typed handler to a route:

```go
type GetUser struct {
	ID     int64 `json:"id"`
	Expand bool  `json:"expand"`
}

getUser := goflow.Procedure().
	Input(z.For(func(in *GetUser, r *z.Rules) {
		r.Int(&in.ID).Min(1)              // from the path, because the route has :id
		r.Bool(&in.Expand).Default(false) // from the query, because it is a GET
	})).
	Output(UserSchema). // optional; checked before anything is sent
	Handler(func(ctx *goflow.Context, in GetUser) (User, error) {
		return store.User(ctx.Context(), in.ID)
	})

api.GET("/users/:id", getUser)
```

- For `POST`, `PUT`, and `PATCH`, other fields come from the JSON body. `FromQuery`, `FromHeader`, `FromPath`, and `FromBody` override the source of a field.
- Invalid input is answered with 422 and a list of issues, and the handler does not run.
- `goflow.None` stands for no input or no output.
- `Finalize` checks that schemas, Go types, and route parameters fit together.

## Schemas

The package `goflow/z` follows [Zod v4](https://zod.dev): the same rules, error codes, and messages. It also works without the framework.

```go
type CreateUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   *int   `json:"age"` // a pointer: may be missing
	City  string `json:"city"`
}

var CreateUserSchema = z.For(func(u *CreateUser, r *z.Rules) {
	r.String(&u.Name, "Name must be text").Min(2, "Name is too short")
	r.Field(&u.Email, z.Email("Enter a valid email address"))
	r.Int(&u.Age).Min(18)
	// City needs no line: it is required text because of its type.
})

users, err := z.Compile[CreateUser](CreateUserSchema) // once, at startup
user, err := users.Parse(body)
```

- `r.Field` gives a field any schema: a format, an enum, a list, or another struct. A nested struct always needs one, so that its rules are not forgotten.
- The compiler finds misspelled fields. Other mistakes are reported by `Compile`, or by `Finalize` for procedures.
- `z.Object(z.Field("name", z.String()), ...)` builds the same schema without a struct.

Unknown keys are rejected, unlike `z.object`; `Strip` and `Loose` change that. The package documentation lists all differences from Zod.

## OpenAPI

An OpenAPI 3.2.1 document is generated from the same routes and schemas that serve requests:

```go
api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
	Path:    "/openapi.json",
	Title:   "Users API",
	Version: "1.0.0",
	SecuritySchemes: map[string]goflow.SecurityScheme{
		"bearerAuth": {Type: "http", Scheme: "bearer"},
	},
}))

createUser := goflow.Procedure().
	Summary("Create a user").
	Tags("users").
	Security("bearerAuth").
	Errors(ErrEmailTaken).
	Input(CreateUserSchema.Meta(z.Meta{ID: "CreateUser"})). // an ID makes it a shared component
	Handler(...)
```

- Anything the document cannot express, such as a custom rule, is listed by `api.Diagnostics()`. `Strict: true` makes it an error.
- `goflow.Hidden()` leaves a route out.
- To show the document in Scalar or Swagger UI, add one of the pages in [section 13 of the specification](docs/goflow-specification.md#13-scalar-and-swagger-integration) to your application.

### Schemas of zog

Schemas written with [zog](https://github.com/Oudwins/zog) can be used as they are, through the separate module `adapters/zog`:

```go
goflow.Procedure().InputExternal(zogadapter.Struct[Signup](signupSchema))
```

```sh
go get github.com/RajaARK99/goflow/adapters/zog
```

zog's own rules apply: fields are optional unless `Required`, unknown fields are ignored unless the schema is `Strict`, and values are converted. Other libraries can be connected by implementing `goflow.ExternalSchema`.

## Performance

On a laptop, checking and decoding 1 KB of JSON took about 1.5 times as long as `json.Unmarshal` alone. Routing was as fast as `http.ServeMux` or faster, and 1.8 to 3.5 times as fast as chi; bunrouter was faster than Goflow. [benchmarks/README.md](benchmarks/README.md) has all results and their limits.

## Development

```sh
go vet ./...
go test ./...          # add -race where a C compiler is available
(cd conformance && go test ./...)   # compares with independent validators
(cd adapters/zog && go test ./...)
(cd examples && go test ./...)
```

[MIT](LICENSE)
