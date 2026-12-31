# Changelog

This project follows [Semantic Versioning](https://semver.org). Until 1.0.0, a minor version may contain breaking changes, which are listed here.

## 0.2.0 - 2026-12-31

No exported name changed, so programs written for 0.1.0 build as they are.

### Changed

- **Faster JSON.** Valid input is checked and stored in one pass, and output is checked while it is written. Before, both took two passes. Results, errors, and messages are the same. With 1 KB of JSON in and out, a request takes less than half the work of 0.1.0.
- A `Refine` or `SuperRefine` function may be called twice for invalid input, so it should not change anything. Before, this only happened inside unions.

## 0.1.0 - 2026-12-31

The first release. It needs Go 1.27 or later. The API is that of the release candidate 0.1.0-rc.1.

### Added

- **Router** on `net/http`: `:name` parameters and `*name` wildcards, groups, and middleware for routers, groups, routes, and procedures. The order of registration does not matter. `Finalize` reports all mistakes at once, with their location.
- **`Run`** checks the router, serves it, and stops cleanly on Ctrl+C or `SIGTERM`.
- **Procedures** with typed input and output. Input is collected from the path, query, headers, and JSON body. Output is checked if a schema is declared, can have several responses, and can be sent as headers. Checks see the typed input before the handler.
- **Schema library `z`**, modelled on Zod v4, with its rules, error codes, and messages. Custom messages can be set per rule, per schema, and per request. It works without the framework.
- **Schemas from structs**: `z.For` takes the fields from a Go struct, so that only rules have to be written, in a function or in struct tags.
- **Unions**, discriminated unions, tuples, and transforms, which store a value in another type.
- **OpenAPI 3.2.1** or 3.1.1 documents, generated from the routes and schemas.
- **Errors** in the form of RFC 9457, with stable codes. Unknown errors and panics are logged and answered with a generic 500.
- **Middleware**: CORS, request IDs, compression, rate limits, and timeouts.
- **Authentication** with bearer tokens, API keys, cookies, and Basic, which documents itself in OpenAPI. The module `adapters/jwt` checks JSON Web Tokens.
- **Forms and files** as typed input, cookies as input and output, and static files.
- **Streams** of typed values as server-sent events or JSON lines, which end cleanly with the server. The module `adapters/websocket` adds WebSockets with typed messages.
- **Tracing and metrics** with OpenTelemetry, in the module `adapters/otel`.
- **Adapters** for `net/http` handlers and middleware, and for schemas of other libraries. The module `adapters/zog` connects [zog](https://github.com/Oudwins/zog) 0.24.

### Known limits

- No sessions, password storage, login server, HTML templates, or client generator.
- It does not build with `GOEXPERIMENT=nojsonv2`.
