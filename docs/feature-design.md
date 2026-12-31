# Design: remaining features for v0.1.0

Status: **approved on 2026-12-31.** All stages are built, and the text describes them as built.

## 1. Rules for every feature

1. **Who does not use a feature does not pay for it.** A plain route keeps its one allocation of 144 bytes. State of new features goes into the part of `Context` that is only created when needed.
2. **The core has no third-party dependencies.** Whatever needs one is a separate module.
3. **Mistakes are found at startup.** Today a middleware can only report "nil". A new function `goflow.InvalidMiddleware(err)` lets it give `Finalize` a real message, for example for unsafe CORS settings.
4. **Safe by default.** Every size, time, and count has a limit.
5. **The OpenAPI document stays true.** What it cannot express is a diagnostic, as today.

### Where the code goes

| Place | Contents |
|---|---|
| `goflow` | CORS, forms and files, streams, cookies, output headers, several success responses, checks on typed input, security schemes |
| `goflow/z` | Unions, tuples, transforms, files, struct tags |
| `goflow/middleware` (new) | Request ID, compression, rate limit, timeout |
| `goflow/auth` (new) | Bearer tokens, API keys, basic authentication |
| `adapters/jwt` (new module) | JSON Web Tokens, with `golang-jwt/jwt` |
| `adapters/otel` (new module) | Tracing and metrics, with OpenTelemetry |
| `adapters/websocket` (new module) | WebSockets, with `coder/websocket` |

Packages that a program does not import are not part of it.

## 2. Middleware

### CORS

```go
api := goflow.New(goflow.WithCORS(goflow.CORSConfig{
	Origins:     []string{"https://app.example.com"},
	Credentials: true,
	MaxAge:      time.Hour,
}))
```

- Allowed methods come from the routes, so they cannot be forgotten.
- `"*"` together with `Credentials` is an error at startup. The origin is compared exactly, never by prefix or suffix. Patterns such as `https://*.example.com` match one whole label.
- `Vary: Origin` is always sent, so that a cache does not serve one site's answer to another.
- It is an option of the router instead of middleware, so it cannot be put in the wrong place: preflight requests match no route, and group middleware would never see them.

### Request ID

`middleware.RequestID(cfg)` creates a UUIDv7, sends it as `X-Request-Id`, and adds it to Goflow's error log. `middleware.RequestIDFrom(ctx)` returns it. An ID sent by the client is only used with `TrustIncoming`, and only if it has at most 128 letters, digits, `-`, `_`, or `.`; otherwise a client could write into the logs.

### Compression

`middleware.Compress()` uses gzip for text formats from 1 KB on. It leaves images, archives, and already encoded responses alone, sends `Vary: Accept-Encoding`, and flushes streams. A response that contains a secret next to text chosen by the client should not be compressed (the BREACH attack); a route can opt out.

### Rate limit

```go
api.Use(middleware.RateLimit(middleware.Limit{Requests: 100, Per: time.Minute, }))
```

- An exceeded limit gives 429 with `Retry-After`. Pass `middleware.ErrRateLimited` to `.Errors` to document it.
- The default key is the address of the connection. Behind a proxy that is the proxy, so `TrustedProxies` must list it before `X-Forwarded-For` counts. Otherwise a client could invent addresses.
- The default store is the memory of one process. `Store` is an interface for a shared store such as Redis, with a timeout and an explicit choice of what happens if the store is down. No Redis module in v0.1.0.

### Timeout

`middleware.Timeout(d)` sets a deadline on the context. It does not run the handler in another goroutine, so a handler has to pass `ctx.Context()` on.

## 3. Authentication

Today `Security` is only documentation, and the check is a separate middleware. Forgetting one of them is easy. A scheme now does both:

```go
var users = auth.Bearer("bearerAuth", func(ctx context.Context, token string) (User, error) {
	return sessions.User(ctx, token)
})

getUser := goflow.Procedure().
	Auth(users). // checks the token and documents it
	Handler(func(ctx *goflow.Context, in GetUser) (Account, error) {
		user := users.Principal(ctx) // typed
		...
	})
```

- `auth.HeaderKey`, `auth.Cookie`, and `auth.Basic` work the same way, and `auth.AnyOf` accepts any of several. A key in the query string is not supported, because addresses end up in logs. A group accepts a scheme with `group.Auth(users)`.
- `users.Optional()` also accepts requests without credentials. Wrong ones are still refused.
- Roles are left to the application, in middleware or a check on the input.
- Cookies and Basic are sent by browsers on their own, so requests that may change something are refused if they come from another website, unless `WithCORS` allows it.
- Fixed keys are compared in constant time.
- `adapters/jwt` checks JSON Web Tokens: a fixed list of algorithms bound to the type of the key, `exp`, `nbf`, `iss`, and `aud`, at most 8 KB per token, and keys from a JWKS address. **The library `golang-jwt/jwt` does the cryptographic part.** Writing that ourselves would be a risk without a benefit.
- OAuth 2.0 flows can be described in OpenAPI. Goflow checks the tokens, but is not a login server. Sessions and password storage are not included.

## 4. Schemas

### Unions

Go has no union type; an interface comes closest:

```go
type Payment interface{ isPayment() }

var PaymentSchema = z.DiscriminatedUnion[Payment]("type", []z.VariantDef{
	z.Variant[Card](z.For[Card]()),
	z.Variant[Bank](z.For[Bank]()),
})
```

- The handler receives a `Payment` that contains a `Card` or a `Bank`, and uses a type switch.
- The discriminator is an ordinary field of every variant, a `Literal` or `Enum` as in Zod.
- `z.Union` without a discriminator tries the variants in order.
- `Compile` checks that every variant implements the interface.
- OpenAPI: `oneOf` with a `discriminator`, or `anyOf`.
- Messages follow Zod: `invalid_union`, and an unknown discriminator lists the allowed values.

**How it works.** The check writes a cleaned copy of the JSON, which is decoded afterwards. It remembers at which position of the copy each union starts and which variant it chose, so the decoder does not have to find out again.

### Transforms

`z.Transform(z.String(), parseMoney, "Enter an amount")` stores the result of a function `func(string) (Money, error)`. It works for input only, because the way back is unknown; using it for output is an error at startup. OpenAPI describes what clients send. This also covers `coerce`.

### Tuples

`z.Tuple(z.Number(), z.Number())` for fixed positions, stored in an array such as `[2]float64` or in `[]any`. Mixed types in a struct are not supported, because `encoding/json` cannot write a struct as a list.

### Struct tags

```go
Name string `json:"name" z:"trim, min=2 'Name is too short', max=100"`
```

`z.For` reads them. They are parsed once at startup and become ordinary rules. A field with both a tag and a line in the function is an error, so there is only one place to look. Unknown rules are errors too. Rules that need code stay in the function.

## 5. Forms, files, and cookies

```go
type UploadAvatar struct {
	UserID int64       `json:"userId"`
	Title  string      `json:"title"`
	Avatar goflow.File `json:"avatar"`
}

upload := goflow.Procedure().
	Input(z.For(func(in *UploadAvatar, r *z.Rules) {
		r.Field(&in.Avatar, z.File().Max(5<<20).Types("image/png", "image/jpeg"))
	}), goflow.Multipart())
```

- `goflow.Multipart()` reads the fields from `multipart/form-data`, and `goflow.Form()` from an ordinary HTML form. Everything else about schemas stays the same.
- The type of a file is detected from its first bytes. The type and name that the client claims are not trusted; `File.Name` never contains a path.
- Files over 1 MB in one request go to temporary files, which are removed after the handler. Limits: size per file, 32 MB per request, 100 parts, 1 MB of text.
- Very large files: `ctx.Parts()` gives the parts one after another without storing them.
- **Cross-site requests.** Procedures only accept JSON today, which stops other websites from sending requests with a user's cookies. Forms do not have this protection. Procedures with a form therefore always use `http.CrossOriginProtection` of the standard library.
- Cookies: `goflow.FromCookie("session", "sid")` as an input source, and `ctx.SetCookie(name, value, options)`, which sets `HttpOnly`, `Secure`, and `SameSite=Lax` unless told otherwise.
- Static files: `api.Static("/assets", fsys, options)`, without directory listings and hidden files, with an optional fallback page for single-page applications.

## 6. Streams

```go
watch := goflow.Procedure().
	Input(WatchSchema).
	Events(PriceSchema).
	Stream(func(ctx *goflow.Context, in Watch, out *goflow.Stream[Price]) error {
		for price := range prices.Subscribe(ctx.Context()) {
			if err := out.Send(price); err != nil {
				return err // the client has gone
			}
		}
		return nil
	})
```

- Server-sent events by default, or one JSON value per line with `goflow.JSONLines()`. Each value is checked against the schema.
- A comment every 15 seconds keeps the connection open through proxies.
- Before the first event an error is a normal error response. Afterwards it is an event called `error`.
- `Last-Event-ID` is available for continuing after a break.
- **Clean stop.** Streams do not end by themselves, so today `Run` would wait 10 seconds and then report an error. `Run` will cancel the context of streams as soon as it is asked to stop. An `http.Server` of your own gets the same with `server.RegisterOnShutdown(api.StopStreams)`.
- OpenAPI 3.2 describes the type of the events with `itemSchema`.

**WebSockets** (`adapters/websocket`): typed messages in both directions with the same schemas, checks of the origin, limits for size and time, and ping. OpenAPI cannot describe the messages, which is reported as a diagnostic.

## 7. Procedures and OpenAPI

| Feature | Design |
|---|---|
| Check on typed input | `.Check(func(ctx *goflow.Context, in UpdateUser) error)` runs after validation and before the handler, for example for "may this user change this record?". `Finalize` compares the type with that of the handler |
| Output headers | `.Output(UserSchema, goflow.ToHeader("etag", "ETag"))`, the counterpart of `FromHeader` |
| Several success responses | `.Responses(goflow.On[User](200, UserSchema), goflow.On[Job](202, JobSchema))`. The handler returns an interface or `any`, and the Go type of the value selects the response. An unknown type is a 500 |
| Tracing and metrics | `otelgoflow.Middleware(cfg)`: one span per request and the standard HTTP metrics. Labels use the route pattern, never the path, because every new value costs memory in the metrics system |
| OpenAPI 3.1 | `OpenAPIConfig.SpecVersion: "3.1"`, because many tools do not read 3.2 yet |
| Slow request bodies | `goflow.WithBodyTimeout(d)`, 30 seconds by default, closes the gap that `Run` has today. A large body may take longer if it arrives with 16 KB per second |

**Client code.** I advise against a generator of our own. TypeScript generators for OpenAPI already exist, and a second one would be a project as large as Goflow. OpenAPI 3.1 output makes them usable. `openapi-typescript` 7.13 was tried with documents of both versions: the client compiles, and wrong types do not.

## 8. Performance risks and how they are avoided

Measured on 2026-12-31 on the development laptop (8 threads, Windows, Go 1.27.5) with short runs of throwaway code. The numbers show the order of magnitude and are not a benchmark report. For comparison: a whole Goflow request with 1 KB in and out takes about 36 µs.

| Risk | Measured | Solution |
|---|---|---|
| **A new gzip compressor per response** | 1.08 MB of memory and 124 µs for 1 KB | Reuse compressors: 8 µs and almost no memory |
| **Compressing small or large responses** | 200 B: 5 µs to save 43 %. 100 KB: 234 µs at level 1, 428 µs at level 5, for 14.9 % and 13.7 % of the size | Nothing below 1 KB. Level 1 by default |
| **Memory held by reused compressors** | About 1 MB each | The pool is emptied by the garbage collector; the number working at once is limited to twice the processors, and further responses are sent uncompressed |
| **Checking a signed token on every request** | HS256 0.75 µs; RS256 29 µs; EdDSA 50 µs; ES256 78 µs | Remember checked tokens by their SHA-256 hash, for at most one minute and never past `exp`, at most 10,000. It can be switched off. Built: 0.3 µs instead of 100 µs for ES256 |
| **Fetching JWKS keys during requests** | Not measured; a network round trip | Refresh in the background, one fetch at a time, and a limit for unknown key names |
| **One lock for all rate limits** | 132 ns with 8 threads | 64 separate parts: 27 ns |
| **Memory of the rate limiter** under many addresses | – | Expired entries are removed little by little; a fixed maximum of keys; IPv6 counts per /64 network |
| **Finding the type of a union** | 11 values: 4.5 µs with a fixed type, 13.0 µs if the decoder looks for the type again | Remember the variant of each position |
| **Unions without a discriminator** | Cost grows with the number of variants, and more if they are nested | Skip variants whose JSON type cannot match, try each variant once per value, at most 64 variants, and a limit on what is read more than once: 16 times the data plus 256 KB, where each attempt counts as at least 64 bytes |
| **Uploads held in memory** | 10 MB file: 33.6 MB of memory with the usual 32 MB setting, 4.2 MB with 1 MB, 6 KB when streamed | 1 MB in memory, then temporary files; `ctx.Parts()` for streaming |
| **Slower uploads because of temporary files** | 20 ms instead of 9 ms for 10 MB | Accepted, because memory is what fails first. The limit can be raised |
| **Sending every event separately** | 11 µs per event over a local connection | `SendAll` writes several events at once |
| **Slow readers of a stream** | A deadline per event costs about 1 µs | Every event has 10 seconds to be written; then the stream ends |
| **One event for many clients** | Encoding once per client | One `goflow.Event` for all streams: it is checked and encoded once |
| **Request IDs** | 146 ns for the ID alone | Only with the middleware |
| **Check for cross-site requests** | 34 ns | Only for procedures with a form |
| **Tracing** | 1.5 µs per request, and 3.6 µs if it is recorded | Sampling is decided by OpenTelemetry. The attributes of metrics are kept for each route and status |
| **Transforms and struct tags** | Not measured | Tags cost nothing per request. A transform costs its function and one encoding, only for fields that use it |

### Budgets, checked by tests

| Case | Limit |
|---|---|
| Plain route, with no new feature in use | 1 allocation, as today |
| CORS on a request without an `Origin` header | 0 additional allocations |
| Request ID | 3 additional allocations |
| Rate limit, known key | 1 additional allocation |
| 1 KB of JSON through a schema without new features | Not slower than now, beyond the noise |
| Upload of 100 MB | Less than 8 MB of memory in use |

## 9. Order of work

Each stage is one pull request with tests, documentation, and an example. Fuzz tests are added for the tag parser, unions, and forms.

| Stage | Contents | Why here |
|---|---|---|
| 1 | CORS, request ID, timeout, rate limit, compression, `InvalidMiddleware` | Independent, needed by most APIs |
| 2 | `auth`, `.Auth`, `adapters/jwt`, OAuth 2.0 in OpenAPI | Uses stage 1 |
| 3 | Unions, tuples, transforms, struct tags | Changes the core of `z`, so it needs the most tests |
| 4 | Forms, files, cookies, static files, body timeout | Uses `z.File` |
| 5 | Checks on input, output headers, several responses, OpenAPI 3.1 | Uses unions |
| 6 | Streams and clean stop, `adapters/websocket` | Uses compression and `Run` |
| 7 | `adapters/otel`, benchmarks of everything, all fuzz tests for 10 minutes, README and specification | Checks the whole |

Then v0.1.0-rc.1 is published, and v0.1.0 after it has been used in a real project.

**The cost of this plan:** the first version comes later and has more public API at once, and after the release every change to that API breaks someone. That is why a release candidate comes first.

## 10. Not included

Sessions, password storage, a login server, HTML templates, a Redis module, zstd and Brotli (not in Go's standard library), HTTP/3, GraphQL, gRPC, and a client generator.

## 11. Decisions to approve

| # | Question | Recommendation |
|---|---|---|
| D1 | Use `golang-jwt/jwt` in a separate module, instead of our own code? | Yes |
| D2 | OpenAPI 3.1 output instead of a client generator? | Yes |
| D3 | WebSockets and OpenTelemetry as separate modules? | Yes, so the core stays free of dependencies |
| D4 | Rate limits in memory only, with an interface for shared stores? | Yes |
| D5 | Should `.Auth` replace the pair of middleware and `Security`? | Yes. `Security` stays for authentication outside Goflow, such as in a gateway |
| D6 | Default limits: 32 MB per request with files, 1 MB in memory, 30 s for a body? | Yes; all can be changed |
