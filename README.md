# Goflow

**[Website and documentation](https://goflow-go.vercel.app)** · [Quick start](https://goflow-go.vercel.app/docs/quick-start) · [Todo API with PostgreSQL](https://goflow-go.vercel.app/docs/examples/todo-api)

**Build HTTP APIs in Go from structs.** Write a struct and its rules once. Goflow checks the input, calls your typed handler, checks the output, and generates the OpenAPI document.

```go
var CreateTaskSchema = z.For(func(t *CreateTask, r *z.Rules) {
	r.String(&t.Title).Trim().Min(3, "Title is too short").Max(100)
	r.Int(&t.Priority).Min(1).Max(5).Default(3)
	r.String(&t.Note).Max(500)
})
```

- **Typed handlers** on top of `net/http`: a request that breaks a rule never reaches your code.
- **Validation like [Zod v4](https://zod.dev)**, with its rules, error codes, and messages, and your own messages where you want them.
- **OpenAPI 3.2.1** from the same routes and schemas that serve the requests.
- **Mistakes found at startup**: conflicting routes and schemas that do not fit their types are reported together, with their location.
- **No third-party dependencies.**

> **Version 0.x.** Goflow is new and has not been used in production yet. Until 1.0, the API may still change between minor versions. The [changelog](CHANGELOG.md) lists every breaking change.

## Contents

[Install](#install) · [Quick start](#quick-start) · [Routes](#routes) · [Running](#running) · [Middleware](#middleware) · [Authentication](#authentication) · [Procedures](#procedures) · [Forms, files, and cookies](#forms-files-and-cookies) · [Streams and WebSockets](#streams-and-websockets) · [Schemas](#schemas) · [Errors](#errors) · [OpenAPI](#openapi) · [Tracing and metrics](#tracing-and-metrics) · [Testing](#testing) · [Options](#options) · [net/http and zog](#nethttp-and-zog) · [Performance](#performance) · [Limits](#limits) · [Examples](#examples) · [Development](#development)

## Install

Requires Go 1.27 or later.

```sh
go get github.com/RajaARK99/goflow
```

## Quick start

A complete API with two routes ([source](examples/quickstart/main.go)):

```go
package main

import (
	"log"
	"net/http"
	"sync"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

type CreateTask struct {
	Title    string  `json:"title"`
	Priority int     `json:"priority"`
	Note     *string `json:"note"` // a pointer: may be missing
}

type Task struct {
	ID       int64   `json:"id"`
	Title    string  `json:"title"`
	Priority int     `json:"priority"`
	Note     *string `json:"note,omitzero"`
	Done     bool    `json:"done"`
}

type TaskID struct {
	ID int64 `json:"id"`
}

// The fields come from the struct. Only rules have to be written.
var CreateTaskSchema = z.For(func(t *CreateTask, r *z.Rules) {
	r.String(&t.Title).Trim().Min(3, "Title is too short").Max(100)
	r.Int(&t.Priority).Min(1).Max(5).Default(3)
	r.String(&t.Note).Max(500)
})

var ErrTaskNotFound = goflow.NewError(http.StatusNotFound, "task_not_found", "Task not found")

func newAPI() *goflow.Router {
	var (
		mu    sync.Mutex
		tasks []Task
	)

	createTask := goflow.Procedure().
		Summary("Create a task").
		Input(CreateTaskSchema).
		Output(z.For[Task]()).
		Status(http.StatusCreated).
		Handler(func(ctx *goflow.Context, in CreateTask) (Task, error) {
			mu.Lock()
			defer mu.Unlock()
			task := Task{ID: int64(len(tasks) + 1), Title: in.Title, Priority: in.Priority, Note: in.Note}
			tasks = append(tasks, task)
			return task, nil
		})

	getTask := goflow.Procedure().
		Summary("Get a task").
		Input(z.For[TaskID]()). // id comes from the path
		Output(z.For[Task]()).
		Errors(ErrTaskNotFound).
		Handler(func(ctx *goflow.Context, in TaskID) (Task, error) {
			mu.Lock()
			defer mu.Unlock()
			if in.ID < 1 || in.ID > int64(len(tasks)) {
				return Task{}, ErrTaskNotFound
			}
			return tasks[in.ID-1], nil
		})

	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path: "/openapi.json", Title: "Tasks API", Version: "1.0.0",
	}))
	api.POST("/tasks", createTask)
	api.GET("/tasks/:id", getTask)
	return api
}

func main() {
	// Checks all routes and schemas, serves, and stops cleanly on Ctrl+C.
	if err := newAPI().Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
```

Run it and send a request. `priority` was left out, so it gets its default:

```sh
curl -X POST localhost:8080/tasks -H "Content-Type: application/json" -d '{"title":"Write docs"}'
```

```json
{"id":1,"title":"Write docs","priority":3,"done":false}
```

`{"title":"x","priority":9}` breaks two rules. The answer has the status 422 and lists both:

```json
{
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "The request is not valid.",
  "code": "validation_failed",
  "errors": [
    {"code": "too_small", "path": ["title"], "message": "Title is too short", "in": "body", "origin": "string", "minimum": 3, "inclusive": true},
    {"code": "too_big", "path": ["priority"], "message": "Too big: expected number to be <=5", "in": "body", "origin": "number", "maximum": 5, "inclusive": true}
  ]
}
```

The OpenAPI document is at `http://localhost:8080/openapi.json`.

## Routes

```go
api.GET("/health", hello)
api.GET("/users/:id", hello)   // ctx.Param("id")
api.GET("/files/*path", hello) // ctx.Param("path"), the rest of the path
api.POST("/users", hello, goflow.MaxBodyBytes(64<<10))
api.Handle("PURGE", "/cache", hello, goflow.Hidden()) // not in the OpenAPI document
```

- `:name` matches one path segment, and a final `*name` matches the rest.
- Static segments win over parameters, and parameters over wildcards. The order of registration does not matter.
- `GET` routes also answer `HEAD`. `OPTIONS` and 405 responses are automatic.

A plain handler receives a `*goflow.Context` and returns an error:

| Read | Write |
|---|---|
| `ctx.Param("id")`, `ctx.Query("q")`, `ctx.Header("X-Id")` | `ctx.JSON(200, v)`, `ctx.Text(200, "ok")`, `ctx.Bytes(200, "image/png", b)` |
| `ctx.Body()`, `ctx.BindJSON(&v)` (no validation) | `ctx.NoContent()`, `ctx.SetHeader("X-Id", "1")` |
| `ctx.Request()`, `ctx.Context()` | `ctx.Writer()` |

A `Context` is only valid until the handler returns. Pass `ctx.Context()` to databases and goroutines.

## Running

`api.Run(":8080")` does three things:

1. It checks all routes and schemas. If there are mistakes, it returns them all and does not start.
2. It serves requests. Clients that are slow to send a request, and idle connections, are cut off.
3. On Ctrl+C or `SIGTERM` it stops accepting requests, ends streams, gives running requests 10 seconds to finish, and returns nil.

**Use `Run`. You only need `Finalize` for tests or a server of your own**, for example for HTTPS or other time limits. It makes the same checks without starting a server:

```go
if err := api.Finalize(); err != nil {
	return err
}
server := &http.Server{
	Addr:              ":8443",
	Handler:           api,
	ReadHeaderTimeout: 5 * time.Second,
	ReadTimeout:       15 * time.Second,
	WriteTimeout:      30 * time.Second,
}
return server.ListenAndServeTLS("cert.pem", "key.pem")
```

Routes cannot be added after either call.

## Middleware

Middleware wraps a handler. It can stop a request by returning an error, and hand values to the handler with a typed key:

```go
var currentUser = goflow.NewKey[User]("user")

var ErrUnauthorized = goflow.NewError(http.StatusUnauthorized, "unauthorized", "Please sign in")

func verify
```

```go
func requireUser(next goflow.HandlerFunc) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		token := strings.TrimPrefix(ctx.Header("Authorization"), "Bearer ")
		user, ok := verify(token)
		if !ok {
			return ErrUnauthorized // the handler does not run
		}
		currentUser.Set(ctx, user)
		return next(ctx)
	}
}
```

Add it to the whole router, a group, a route (`goflow.With(mw)`), or a procedure (`.Use(mw)`):

```go
api.Use(logRequests) // every request

admin := api.Group("/admin", requireUser) // every route of the group
admin.GET("/me", func(ctx *goflow.Context) error {
	user, _ := currentUser.Get(ctx)
	return ctx.JSON(http.StatusOK, user)
})
```

It runs in the order router, group, route, procedure. All of it runs before the input is read, so requests can be refused early. `Use` also covers routes that were registered before it.

### Ready-made middleware

```go
api := goflow.New(goflow.WithCORS(goflow.CORSConfig{
	Origins:     []string{"https://app.example.com"},
	Credentials: true,
}))
api.Use(
	middleware.RequestID(middleware.RequestIDConfig{}),
	middleware.Compress(),
	middleware.RateLimit(middleware.Limit{Requests: 100, Per: time.Minute}),
	middleware.Timeout(10*time.Second),
)
```

| | What it does | Good to know |
|---|---|---|
| `goflow.WithCORS` | Lets websites on other domains call the API | An option of the router, because it must see every request. The allowed methods come from your routes |
| `middleware.RequestID` | Sends an `X-Request-Id` and adds it to Goflow's log | `RequestIDFrom(ctx)` returns it. IDs from clients are ignored unless `TrustIncoming` is set |
| `middleware.Compress` | Sends text of 1 KB or more with gzip | The header `Cache-Control: no-transform` turns it off for a response |
| `middleware.RateLimit` | Refuses too many requests of one client with 429 | Behind a proxy, set `TrustedProxies`, or all clients share one limit. The count is kept in memory; a `Store` can share it between servers |
| `middleware.Timeout` | Ends the context after a time, which becomes a 503 | Handlers must pass `ctx.Context()` to whatever takes long |

Goflow logs failed requests with a status below 500 at the debug level only. A value stored under a key can add to the log with a method `LogAttr() slog.Attr`.

## Authentication

A scheme from `goflow/auth` checks who sends a request, gives the handler the result with its type, and documents itself:

```go
var users = auth.Bearer("bearerAuth", func(ctx context.Context, token string) (User, error) {
	user, ok := verify(token)
	if !ok {
		return User{}, auth.ErrInvalid
	}
	return user, nil
})
```

```go
var profile = goflow.Procedure().
	Auth(users). // checks the token and documents it
	Handler(func(ctx *goflow.Context, _ goflow.None) (User, error) {
		return users.Principal(ctx), nil
	})
```

| Scheme | Credentials |
|---|---|
| `auth.Bearer` | `Authorization: Bearer <token>` |
| `auth.HeaderKey` | A key in a header such as `X-API-Key`; `auth.Keys` checks a fixed set |
| `auth.Cookie` | A cookie, such as a session ID |
| `auth.Basic` | Name and password |
| `auth.AnyOf(a, b)` | Any of several schemes |

- Return `auth.ErrInvalid` for wrong credentials, which is a 401. Any other error is handled like one of a handler, so a failing database does not look like a wrong password.
- `users.Optional()` also accepts requests without credentials. Use `users.Lookup(ctx)` in the handler.
- `group.Auth(users)` protects a whole group.
- Browsers send cookies even if another website causes the request. With `auth.Cookie` and `auth.Basic`, such requests are refused if they may change something, unless `WithCORS` allows the website. `GET` requests must therefore never change anything.
- Goflow has no roles. [`examples/auth`](examples/auth/main.go) shows routes for administrators, optional login, and how to create a token.

JSON Web Tokens have a module of their own:

```sh
go get github.com/RajaARK99/goflow/adapters/jwt
```

```go
var staff = jwtauth.Bearer("staff", jwtauth.Config{
	JWKSURL:  "https://login.example.com/.well-known/jwks.json",
	Issuer:   "https://login.example.com/",
	Audience: "https://api.example.com",
}, func(ctx context.Context, c jwtauth.Claims) (User, error) {
	return User{ID: c.Subject}, nil
})
```

It fetches the keys of the provider, and remembers a valid token for up to a minute, because checking a signature takes longer than a small request.

## Procedures

A procedure connects an input schema, an output schema, and a typed handler:

```go
type SearchUsers struct {
	TeamID  int64    `json:"teamId"`
	Tags    []string `json:"tags"`
	Page    int      `json:"page"`
	TraceID *string  `json:"traceId"`
}

type UserPage
```

```go
var searchUsers = goflow.Procedure().
	Input(z.For(func(in *SearchUsers, r *z.Rules) {
		r.Int(&in.TeamID).Min(1)
		r.Field(&in.Tags, z.Array(z.String()).Max(10).Optional())
		r.Int(&in.Page).Min(1).Default(1)
	}), goflow.FromHeader("traceId", "X-Trace-Id")).
	Output(z.For[UserPage]()).
	Handler(func(ctx *goflow.Context, in SearchUsers) (UserPage, error) {
		return UserPage{Names: in.Tags}, nil
	})
```

```go
// GET /teams/7/users?tags=go&tags=api&page=2
api.GET("/teams/:teamId/users", searchUsers)
```

Every top-level input field has one source:

| Source | Used for |
|---|---|
| Path | fields named like a parameter of the route |
| Query | other fields of `GET`, `HEAD`, and `DELETE` |
| JSON body | other fields of all other methods |
| Header | fields named with `goflow.FromHeader("field", "Header-Name")` |
| Cookie | fields named with `goflow.FromCookie("field", "cookie")` |
| Form | other fields of the body with `goflow.Multipart()` or `goflow.Form()` |

`FromPath`, `FromQuery`, and `FromBody` override the source. Text from the path, query, and headers is converted to the type of the field.

- Invalid input is answered with 422, and the handler does not run.
- The output is checked before anything is sent. If it breaks its schema, the client gets a generic 500 and the details are logged. Without `Output` there is no check.
- Unknown body fields and query keys are refused.
- `.Status(201)` changes the status of a successful response.

`goflow.None` means that there is no input or no output:

```go
var ping = goflow.Procedure().Handler(
	func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) {
		return goflow.None{}, nil // 204 No Content
	})
```

### Checks, headers, and several responses

```go
Check(func(ctx *goflow.Context, in GetReport) error {
	if !owns(users.Principal(ctx), in.ID) {
		return ErrNotYours
	}
	return nil
}).
Responses(
	goflow.On[Report](http.StatusOK, z.For[Report](), goflow.ToHeader("etag", "ETag")),
	goflow.On[Job](http.StatusAccepted, z.For[Job]()), // not ready yet
).
Handler(func(ctx *goflow.Context, in GetReport) (any, error) {
	report, progress := load(in.ID)
	if progress < 100 {
		return Job{progress}, nil
	}
	return report, nil
})
```

- **`Check`** runs when the input is valid and before the handler. It is the place for questions such as whether this user may see this report.
- **`Responses`** declares several successful responses. The handler returns `any` or another interface, and the type of the value selects the response. Use `goflow.On[goflow.None](204, nil)` for one without a body.
- **`ToHeader`** sends a field of the output as a header instead of in the body. It also works with `Output`.

## Forms, files, and cookies

`goflow.Multipart()` reads the body from a form that can contain files, and `goflow.Form()` from an ordinary HTML form. The schema works as usual:

```go
type UploadAvatar struct {
	UserID int64       `json:"userId"`
	Title  string      `json:"title"`
	Avatar goflow.File `json:"avatar"`
}

var uploadAvatar = goflow.Procedure().
	Input(z.For(func(in *UploadAvatar, r *z.Rules) {
		r.String(&in.Title).Max(100)
		r.Field(&in.Avatar, z.File().Max(5<<20).Types("image/png", "image/jpeg"))
	}), goflow.Multipart()).
	Handler(func(ctx *goflow.Context, in UploadAvatar) (goflow.None, error) {
		path := filepath.Join(avatars, strconv.FormatInt(in.UserID, 10)) // not from in.Avatar.Name
		return goflow.None{}, in.Avatar.SaveTo(path)
	})
```

- `goflow.File` is a file, `*goflow.File` one that may be missing, and `[]goflow.File` several.
- The type of a file is found from its first bytes, not from what the client claims. It cannot be more precise than those bytes: a Word document is an `application/zip`.
- Use `Open` to read a file or send it elsewhere, before the handler returns. Never build a path from `File.Name`.
- A request may have 32 MiB, 100 fields and files, and 1 MiB of text. `goflow.MaxBodyBytes` changes the first. Files over 1 MiB in total are kept on disk until the handler returns; `goflow.WithUploadMemory` changes that.
- For uploads too large to be kept, `ctx.Parts()` gives one part after another.
- Forms of other websites are refused, because browsers send them with the cookies of the user.

Cookies are set with safe attributes: not readable by scripts, only over HTTPS, and not sent with most requests of other websites:

```go
return ctx.SetCookie("sid", sessionID, goflow.CookieOptions{MaxAge: 24 * time.Hour})
```

`Static` serves files, for example from an `embed.FS` or a directory, without listing directories or showing files that start with a dot. `Fallback: "index.html"` suits applications that do their routing in the browser:

```go
api.Static("/", os.DirFS("public"), goflow.StaticOptions{})
```

## Streams and WebSockets

A stream sends values while the handler runs, as server-sent events that browsers read with `EventSource`:

```go
Input(z.For[Watch]()).
Events(z.For[Price]()).
Stream(func(ctx *goflow.Context, in Watch, out *goflow.Stream[Price]) error {
	for price := range subscribe(ctx.Context(), in.Symbol) {
		if err := out.Send(price); err != nil {
			return err
		}
	}
	return nil
})
```

- Every value is checked against the schema.
- The context ends when the client disconnects or the server is asked to stop. A handler that waits for something has to watch it.
- `goflow.JSONLines()` as an option of `Events` sends one JSON value per line instead, for clients that are not browsers.
- `SendEvent` adds an ID and a name. To send one event to many clients, give the same `*goflow.Event` to all of their streams, and it is encoded once. `SendAll` sends several values together.
- An error before the first value is an ordinary error response. Later, it becomes an event called `error`.
- Clients that read too slowly are disconnected after 10 seconds.
- With an `http.Server` of your own, call `server.RegisterOnShutdown(api.StopStreams)`. `Run` does it by itself.

WebSockets also receive, and are a module of their own:

```sh
go get github.com/RajaARK99/goflow/adapters/websocket
```

```go
var echo = ws.Handler(ws.Config{}, AddressSchema, AddressSchema,
	func(ctx *goflow.Context, conn *ws.Conn[Address, Address]) error {
		for {
			message, err := conn.Receive()
			if err != nil {
				return err
			}
			if err := conn.Send(message); err != nil {
				return err
			}
		}
	})
```

```go
api.GET("/echo", echo, goflow.Hidden())
```

- Messages that break the schema give a `*z.Error`. Handle it, or return it to close the connection.
- Other websites cannot connect, unless `WithCORS` allows them to use credentials.
- Browsers cannot send an `Authorization` header here. Use a cookie, or a token in the first message.

[`examples/live`](examples/live) uses both.

## Schemas

The package `goflow/z` describes and checks JSON data.

### From a struct

`z.For` reads the fields from the struct. Only rules have to be written:

```go
type Status string

type Address struct {
	City string `json:"city"`
	Zip  string `json:"zip"`
}

type Item struct {
	SKU   string `json:"sku"`
	Count int    `json:"count"`
}

type CreateOrder struct {
	Email    string            `json:"email"`
	Status   Status            `json:"status"`
	Address  Address           `json:"address"`
	Items    []Item            `json:"items"`
	Labels   map[string]string `json:"labels"`
	Discount *float64          `json:"discount"`
	Gift     bool              `json:"gift"`
	ShipAt   time.Time         `json:"shipAt"`
}
```

```go
var AddressSchema = z.For(func(a *Address, r *z.Rules) {
	r.String(&a.Zip).Regex(`^[0-9]{5}$`, "Enter a 5-digit zip code")
})

var ItemSchema = z.For(func(i *Item, r *z.Rules) {
	r.String(&i.SKU).Nonempty()
	r.Int(&i.Count).Min(1).Max(100)
})

var CreateOrderSchema = z.For(func(o *CreateOrder, r *z.Rules) {
	r.Field(&o.Email, z.Email("Enter a valid email address"))
	r.Field(&o.Status, z.Enum([]Status{"draft", "paid"}).Default("draft"))
	r.Field(&o.Address, AddressSchema)
	r.Field(&o.Items, z.Array(ItemSchema).Min(1, "Add at least one item"))
	r.Number(&o.Discount).Min(0).Max(0.5).Nullable()
	// Labels, Gift, and ShipAt need no line.
})
```

- `r.String`, `r.Int`, `r.Number`, and `r.Bool` start the rules of a basic field.
- `r.Field` gives a field any other schema: a format, an enum, a list, or another struct.
- A field that is a struct, or a list or map of structs, always needs a line, so that its rules are not forgotten. If it has no rules, use `z.For[Address]()`.
- The compiler finds misspelled fields and rules of the wrong kind. Other mistakes are reported at startup.

Without a line, the type decides:

| Go type | Accepts |
|---|---|
| `string`, `bool`, `float64` | text, `true` or `false`, a number |
| integers | whole numbers in the range of the type, at most ±(2⁵³−1), which JavaScript can represent |
| `time.Time` | a date and time with `Z` or an offset |
| `[]string`, `map[string]int`, … | a list or an object of such values |
| `any` | anything |

### Rules in struct tags

Simple rules can also be in a tag with the key `z`:

```go
type NewAccount struct {
	Name  string `json:"name" z:"trim, min=2 'Name is too short', max=100"`
	Email string `json:"email" z:"email 'Enter a valid email address'"`
	Role  string `json:"role" z:"enum=admin|member, default=member"`
}

var NewAccountSchema = z.For[NewAccount]()
```

- The rules have the names of the methods below, beginning with a lower-case letter. A message in single quotes can follow.
- Formats, `enum=a|b`, and `literal=a` come first. So does a message about the type, which stands alone: `z:"'Name must be text', min=2"`.
- A value with a comma or quote needs single quotes: `regex='^[a-z]{2,3}$'`.
- A field has its rules either in the tag or in the function. Unknown rules are reported at startup.
- Tags cannot describe other structs or rules of your own. Use the function for them.

### Rules

| Schema | Rules |
|---|---|
| `z.String()` | `Min`, `Max`, `Length`, `Nonempty`, `Regex`, `StartsWith`, `EndsWith`, `Includes`, `Trim`, `ToLowerCase`, `ToUpperCase` |
| `z.Email()`, `z.URL()`, `z.UUID()`, `z.IPv4()`, `z.IPv6()`, `z.Base64()`, `z.ISODate()`, `z.ISOTime()`, `z.ISODateTime()`, `z.ISODateTimeOffset()` | those of `z.String()` |
| `z.Int()`, `z.Int32()`, `z.Int64()`, `z.Number()` | `Min`, `Max`, `Gt`, `Lt`, `Positive`, `Negative`, `Nonnegative`, `Nonpositive`, `MultipleOf` |
| `z.Bool()`, `z.Enum(values)`, `z.Literal(value)`, `z.Any()` | – |
| `z.File()` | `Min`, `Max`, `Types` |
| `z.Array(item)` | `Min`, `Max`, `Length`, `Nonempty` |
| `z.Record(key, value)` | – |
| objects | `Strip`, `Loose`, `Strict`, `Extend`, `Pick`, `Omit`, `Partial` |
| `z.DiscriminatedUnion`, `z.Union`, `z.Tuple`, `z.Transform` | see [below](#values-of-several-types) |
| `z.Lazy(fn)` | for schemas that contain themselves, see [`examples/advanced`](examples/advanced/main.go) |

All except `Enum`, `Literal`, `Transform`, and `Lazy` accept your own rules with `Refine`. All have `Optional`, `Nullable`, `Nullish`, `Describe`, and `Meta`.

Objects refuse unknown fields. `Strip` ignores them, and `Loose` keeps them where the Go type is a map.

### Missing, null, and default values

| Field | May be missing | May be `null` |
|---|---|---|
| `T` | no | no |
| `*T` or `z.Opt[T]` | yes | no |
| `*T` or `z.Opt[T]` with `.Nullable()` | yes | yes |
| with `.Default(v)` | yes, and `v` is used | only with `.Nullable()` |

In an **output**, Go writes an empty pointer as `null`. Add `omitzero` to the `json` tag to leave it out, or `.Nullable()` to allow it. A field that has neither is reported at startup.

For `PATCH`, `z.Opt` tells a missing value from `null`:

```go
type UpdateUser struct {
	Name z.Opt[string] `json:"name,omitzero"`
	Note z.Opt[string] `json:"note,omitzero"`
}

var UpdateUserSchema = z.For(func(u *UpdateUser, r *z.Rules) {
	r.String(&u.Name).Min(2)
	r.String(&u.Note).Nullable()
})
```

```go
switch {
case !in.Note.Set:
	return "leave the note unchanged"
case in.Note.Null:
	return "delete the note"
default:
	return "set the note to " + in.Note.Value
}
```

### Values of several types

A payment is made by card or from a bank account. In Go, that is an interface:

```go
type Payment interface{ isPayment() }

type Card struct {
	Type   string `json:"type" z:"literal=card"`
	Number string `json:"number"`
}

type Bank struct {
	Type string `json:"type" z:"literal=bank"`
	IBAN string `json:"iban"`
}

func (Card) isPayment() {}
func (Bank) isPayment() {}
```

```go
var PaymentSchema = z.DiscriminatedUnion[Payment]("type", []z.VariantDef{
	z.Variant[Card](z.For[Card]()),
	z.Variant[Bank](z.For[Bank]()),
})
```

The handler gets a `Payment` that holds a `Card` or a `Bank`:

```go
switch p := p.(type) {
case Card:
	return "card " + p.Number
case Bank:
	return "bank account " + p.IBAN
}
```

- The field `type` belongs to the structs. In an output, fill it in; if it is missing, the log says so.
- `z.Union` does without such a field and tries the variants in order.

`z.Transform` stores a value in another type. It works for input only:

```go
var PurchaseSchema = z.For(func(p *Purchase, r *z.Rules) {
	r.Field(&p.Pay, PaymentSchema)
	r.Field(&p.Wait, z.Transform(z.String(), time.ParseDuration, "Enter a duration such as 1h30m"))
})
```

`z.Tuple([]z.Schema{z.Number(), z.Number()})` is a list with a fixed length, for types such as `[2]float64`.

### Messages and rules about several fields

Constructors and rules take a message, and `Error` takes text or a function. `Refine` adds a rule of your own:

```go
type Signup struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Confirm  string `json:"confirm"`
}

var SignupSchema = z.For(func(s *Signup, r *z.Rules) {
	r.String(&s.Name, "Name must be text").Min(2, "Name is too short")
	r.String(&s.Password).Min(8).Error(func(iss z.Issue) string {
		return fmt.Sprintf("Use at least %v characters", iss.Minimum)
	})
}).Refine(func(s Signup) bool {
	return s.Password == s.Confirm
}, "Passwords do not match").Path("confirm")
```

`Refine` runs when all fields have the right type. `SuperRefine` can report several problems at once. To translate the built-in messages, use `goflow.WithMessages`.

### Without a struct, and without Goflow

`z.Object` builds the same kind of schema by hand:

```go
var AddressByHand = z.Object(
	z.Field("city", z.String()),
	z.Field("zip", z.String().Regex(`^[0-9]{5}$`, "Enter a 5-digit zip code")),
)
```

`z` also works on its own:

```go
signups, err := z.Compile[Signup](SignupSchema) // once, at startup
if err != nil {
	return Signup{}, err
}
signup, err := signups.Parse(data)
if invalid, ok := errors.AsType[*z.Error](err); ok {
	fmt.Println(invalid.Pretty())
}
```

`go doc github.com/RajaARK99/goflow/z` lists the differences from Zod.

## Errors

Declare errors that clients may see, and return them:

```go
var ErrAccountNotFound = goflow.NewError(http.StatusNotFound, "account_not_found", "Account not found")
```

```go
Handler(func(ctx *goflow.Context, in Account) (Account, error) {
	account, err := store.Find(ctx.Context(), in.ID)
	if errors.Is(err, errNoRows) {
		return Account{}, ErrAccountNotFound.WithCause(err) // the cause is only logged
	}
	return account, err // any other error is a generic 500
})
```

They are sent in the format of [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457):

```json
{"title":"Not Found","status":404,"detail":"Account not found","code":"account_not_found"}
```

- Any other error, and a panic, becomes a generic 500. The details are only logged.
- `WithDetails(v)` adds data for the client, and `WithCause(err)` adds a cause for the log.
- `WithErrorMapper` translates the errors of your application in one place.

## OpenAPI

```go
api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
	Path:    "/openapi.json",
	Title:   "Users API",
	Version: "1.0.0",
}))
```

```go
signup := goflow.Procedure().
	Summary("Create an account").
	Tags("accounts").
	OperationID("signup").
	Input(SignupSchema.Meta(z.Meta{ID: "Signup"})). // an ID makes it a shared component
	Handler(func(ctx *goflow.Context, in Signup) (goflow.None, error) {
		return goflow.None{}, nil
	})
```

- `Auth` documents itself. `Security` only documents, for authentication that happens elsewhere, such as in a gateway.
- What the document cannot express, such as a `Refine` rule, is listed by `api.Diagnostics()`. `Strict: true` makes it an error.
- `goflow.Hidden()` leaves a route out.
- `SpecVersion: "3.1"` writes an OpenAPI 3.1 document for tools that do not support 3.2.
- To show the document in Scalar or Swagger UI, copy a page from [`examples/docsui`](examples/docsui).

Other tools can generate clients from the document. This one makes types for TypeScript, and works with both versions:

```sh
npx openapi-typescript http://localhost:8080/openapi.json -o api.ts
```

## Tracing and metrics

The module `adapters/otel` reports every request to [OpenTelemetry](https://opentelemetry.io), as a span and in the metric `http.server.request.duration`:

```sh
go get github.com/RajaARK99/goflow/adapters/otel
```

```go
api.Use(otelgoflow.Middleware(otelgoflow.Config{})) // before other middleware
```

Pass `ctx.Context()` to databases and HTTP clients, so that their spans belong to the request. The ID of the trace is added to Goflow's log. Set up the OpenTelemetry SDK as usual; without it, nothing is reported.

## Testing

A router is an `http.Handler`, so an API can be tested without a network. In a test, call `Finalize` instead of `Run`. It finds conflicting routes and schemas that do not fit their types, without starting a server:

```go
func TestCreateTask(t *testing.T) {
	api := newAPI()
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/tasks", strings.NewReader(`{"title":"Write docs"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}
}
```

## Options

| Option of `goflow.New` | Purpose |
|---|---|
| `WithCORS(cfg)` | Allows websites on other domains |
| `WithOpenAPI(cfg)` | Generates the OpenAPI document |
| `WithLogger(l)` | Sets the `*slog.Logger`; the default is `slog.Default()` |
| `WithMaxBodyBytes(n)` | Limits request bodies; the default is 1 MiB |
| `WithBodyTimeout(d)` | Limits the time for a request body; the default is 30 seconds, and more for large bodies that keep arriving |
| `WithUploadMemory(n)` | Limits the memory for files; the default is 1 MiB |
| `WithMessages(fn)` | Translates validation messages per request |
| `WithErrorMapper(fn)` | Turns application errors into client errors |
| `WithErrorHandler(fn)` | Replaces the format of error responses |
| `WithErrorHook(fn)` | Observes every failed request, for metrics |

| Option of a route | Purpose |
|---|---|
| `With(mw...)` | Adds middleware |
| `MaxBodyBytes(n)` | Changes the body limit |
| `Hidden()` | Leaves the route out of the OpenAPI document |

## net/http and zog

```go
api.Use(goflow.WrapHTTP(securityHeaders))                 // net/http middleware
api.GET("/reports/:id", goflow.FromHTTP(existingHandler)) // r.PathValue("id") works

mux := http.NewServeMux()
mux.Handle("/v1/", http.StripPrefix("/v1", api)) // a router is an http.Handler
```

Schemas written with [zog](https://github.com/Oudwins/zog) can be used through a separate module:

```sh
go get github.com/RajaARK99/goflow/adapters/zog
```

```go
var signup = goflow.Procedure().
	InputExternal(zogadapter.Struct[SignupInput](signupSchema)).
	Handler(func(ctx *goflow.Context, in SignupInput) (SignupOutput, error) {
		return SignupOutput{Accepted: true}, nil
	})
```

zog's own rules apply: fields are optional unless `Required`, unknown fields are ignored unless the schema is `Strict`, and values are converted. Other libraries can be connected by implementing `goflow.ExternalSchema`.

## Performance

Requests per second over real connections, with 1 KB of JSON in and out. All of them check the input, and Goflow also checks the output:

| Connections | Goflow | `net/http` | chi | Echo | bunrouter | Fiber |
|---|---|---|---|---|---|---|
| 1 | 4,223 | 4,298 | 4,257 | 3,938 | 3,441 | 4,999 |
| 64 | 29,905 | 18,648 | 19,066 | 21,622 | 20,271 | 32,457 |
| 256 | 36,952 | 22,645 | 22,946 | 22,586 | 26,409 | 34,449 |

- The lead with many connections comes from Goflow's own JSON code. The others use `encoding/json` here, and would come closer with a faster library.
- Checking and decoding 1 KB of JSON takes half as long as `json.Unmarshal` alone. As a router, Goflow is as fast as `http.ServeMux` or faster, and 1.9 to 4.1 times as fast as chi. Echo and bunrouter are faster routers.

It was measured on a laptop, so trust the large differences and not the small ones. [benchmarks/README.md](benchmarks/README.md) has all results and their limits.

## Limits

- Sessions, password storage, HTML templates, and client generation are left to other packages.
- It does not build with `GOEXPERIMENT=nojsonv2`.

## Examples

Start one with `go run ./<name>` in the directory [`examples`](examples).

| Example | Shows |
|---|---|
| [`quickstart`](examples/quickstart) | The program above, with a test |
| [`todo`](examples/todo) | A complete project: PostgreSQL, login, tests, and Docker |
| [`users`](examples/users) | A complete API: bearer tokens, errors, OpenAPI, and tests |
| [`auth`](examples/auth) | Login with JSON Web Tokens, optional login, and routes for administrators |
| [`messages`](examples/messages) | Custom messages and a rule about two fields |
| [`advanced`](examples/advanced) | Dates, nullable fields, and recursive schemas |
| [`interop`](examples/interop) | Existing `net/http` handlers and middleware |
| [`live`](examples/live) | Messages to all browsers with server-sent events and a WebSocket |
| [`docsui`](examples/docsui) | An API reference with Scalar or Swagger UI |
| [`zogapp`](examples/zogapp) | A schema of zog |

The [specification](docs/goflow-specification.md) explains the design and the reasons behind it.

## Development

```sh
scripts/check.sh   # format, vet, tests, and static analysis of all modules
```

[CONTRIBUTING.md](CONTRIBUTING.md) explains the structure of the code and its rules.

[MIT](LICENSE)
