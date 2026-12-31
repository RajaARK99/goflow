# Goflow Technical Specification

| | |
|---|---|
| **Project** | Goflow, Go package `goflow` |
| **Status** | Specification, approved. Steps 0 to 8 of [Section 18.2](#182-order) are implemented, with the zog adapter in addition. Step 9 is complete with the release 0.1.0 |
| **Research and access date** | 2026-12-30 |
| **Verified against** | Go 1.27.5, OpenAPI 3.2.1, Fiber v3.8.0, bunrouter v1.0.23, zog v0.24.0, Zod v4.6.7, oRPC v1.17.4 / v2 beta |
| **Module path** | `github.com/RajaARK99/goflow` |
| **Owner approvals** | Q1–Q7 approved on 2026-12-31 ([Section 20.3](#203-owner-approvals)); Zod alignment and delivery in [Section 20.4](#204-zod-alignment-and-delivery) |

**How to read this document**

- **Verified** marks behaviour observed in a listed source or in a local probe. Everything else about Goflow is a **proposal**.
- APIs outside the implemented steps are **illustrative**. The Go declarations and examples were type-checked against stub declarations with Go 1.27.5; that proves they are consistent and compile, not that they work.
- "Must" is a requirement on the implementation. Requirement IDs (`RT-3`) are stable and are referenced by the test plan.
- *Finalise* means the one-time compile step that freezes the route table (`Router.Finalize`).

## Contents

1. [Executive Summary](#1-executive-summary)
2. [Goals and Non-Goals](#2-goals-and-non-goals)
3. [Reference Research and Findings](#3-reference-research-and-findings)
4. [Design Principles](#4-design-principles)
5. [Public API Proposal and Go Examples](#5-public-api-proposal-and-go-examples)
6. [Functional Requirements and Acceptance Criteria](#6-functional-requirements-and-acceptance-criteria)
7. [Custom Public Schema Library](#7-custom-public-schema-library)
8. [Optional Zog Adapter](#8-optional-zog-adapter)
9. [Routing Architecture and Lifecycle](#9-routing-architecture-and-lifecycle)
10. [Middleware and Context](#10-middleware-and-context)
11. [Error Handling](#11-error-handling)
12. [OpenAPI Generation](#12-openapi-generation)
13. [Scalar and Swagger Integration](#13-scalar-and-swagger-integration)
14. [Performance and Benchmark Plan](#14-performance-and-benchmark-plan)
15. [Edge Cases](#15-edge-cases)
16. [Internal Architecture](#16-internal-architecture)
17. [Proposed Package Structure](#17-proposed-package-structure)
18. [MVP Scope and Implementation Order](#18-mvp-scope-and-implementation-order)
19. [Future Enhancements](#19-future-enhancements)
20. [Confirmed Decisions and Remaining Questions](#20-confirmed-decisions-and-remaining-questions)
21. [Test and Acceptance Plan](#21-test-and-acceptance-plan)
22. [References](#22-references)

---

## 1. Executive Summary

Goflow is a server-side Go API framework on `net/http`. A developer declares a *procedure* (optional input schema, optional output schema, middleware, typed handler), attaches it to a route, and gets decoding, validation, error responses, and an OpenAPI document from that one declaration. The core module has no third-party dependencies.

The main recommendations:

1. **Require Go 1.27.** It is the first release with generic methods, which is what lets `Procedure().Input(s).Handler(typedFunc)` infer its types and stay one fluent chain. It is also the first release where `encoding/json/jsontext`, which the validator needs, is generally available. Approved ([Q1](#203-owner-approvals)).
2. **Schemas are ordinary values, bound to Go types by the handler signature.** `Handler(func(*Context, UserInput) (UserOutput, error))` is checked by the compiler. Agreement between schema and struct is checked by reflection once, at finalisation, and startup fails on a mismatch. No code generation.
3. **One validator, working on JSON tokens.** Input is validated before it is decoded, and output after it is encoded but before any byte is sent. The same compiled schema serves both directions and OpenAPI.
4. **Do not rely on `encoding/json` v1 defaults for strictness.** Verified: `{"age":20,"AGE":5}` decodes to `Age == 5`, and `DisallowUnknownFields` accepts `AGE`. Validating one member and decoding another is a validation bypass. [Section 7.6](#76-decoding-pipeline-and-json-profile) closes it while staying inside the standard library.
5. **Routes compile to an immutable per-method radix tree.** Precedence is static, then parameter, then wildcard, independent of registration order. The only synchronisation on the request path is one atomic pointer load.
6. **OpenAPI 3.2.1** is the latest stable version. Constraints that JSON Schema cannot express appear as an `x-goflow-refinements` extension and as a diagnostic. They are never dropped silently.
7. **Errors use RFC 9457 problem details**, with a stable `code` member and structured validation issues.
8. **zog, JSON Web Tokens, WebSockets, and OpenTelemetry are separate modules**, so the core keeps its zero dependencies.

No performance claim is made anywhere in this document. [Section 14](#14-performance-and-benchmark-plan) defines how to measure.

---

## 2. Goals and Non-Goals

### 2.1 Goals

| ID | Goal |
|---|---|
| G1 | An oRPC-inspired, chainable procedure API that is idiomatic Go |
| G2 | Handler input and output typed at compile time |
| G3 | Validation follows from declaring a schema; nothing else has to be switched on |
| G4 | `*Router` is a plain `http.Handler`; existing handlers and middleware plug in |
| G5 | OpenAPI generated from the same registry that serves traffic |
| G6 | Configuration mistakes fail at startup, not on a request |
| G7 | Measured, reproducible performance with low per-request allocation |
| G8 | Zero mandatory third-party dependencies in the core module |

### 2.2 Non-goals for the MVP

> Static files, uploads, WebSockets, streams, and more were added before the first release. [`feature-design.md`](feature-design.md) describes them and the decisions behind them.

- Client SDK generation, or any client code.
- TypeScript-style `z.infer`. Goflow does not derive Go types from runtime schema values.
- Dynamic route registration.
- Replacing every feature of a general web framework: templates and sessions are out.
- Codecs other than JSON for procedures. Raw handlers may write anything.
- Bundled documentation UI assets.
- fasthttp support.

---

## 3. Reference Research and Findings

Exact pages, source files, and commits are listed in [Section 22](#22-references). This section records what was verified, and separately what Goflow takes from it.

### 3.1 oRPC

The repository's main branch documents the v2 beta (`2.0.0-beta.55`); the latest stable release is v1.17.4. The findings come from the v2 documentation and may differ from v1.

| Verified behaviour | Lesson for Goflow |
|---|---|
| `.handler` is the only required step. `.input`, `.output`, `.use`, `.errors`, and `.meta` are optional. | Same shape: `Procedure()…Handler(fn)`. |
| "Each modification to a builder creates a completely new instance", so a base procedure can be extended safely. | `ProcedureBuilder` is an immutable value. |
| Middleware calls `next`, can add context, and can run between input schemas, where it also sees raw unvalidated fields. The docs carry a danger notice about this. | Goflow procedure middleware runs before decoding and never sees half-validated input. |
| `.input` may be called several times and results are merged. | Not adopted. A second `.Input` is a definition error. Use `ObjectSchema.Extend`. |
| OpenAPI "compact" mode merges path parameters with the query or the body depending on the method; "detailed" mode separates `params`, `query`, `headers`, and `body`. | Goflow has one flat input struct. Each field has exactly one source, so nothing is merged and collisions are impossible ([Section 7.5](#75-input-sources)). |
| `ORPCError` has `code`, `message`, `data`. `message` and `data` go to the client. Unknown errors become `INTERNAL_SERVER_ERROR`. Input validation failure is `BAD_REQUEST` (400). | Same split between public and internal data. Goflow uses 422 for schema failures ([Section 11.3](#113-status-and-code-table)). |
| The generator emits 3.2, 3.1, or 3.0 and defaults to `3.2.0`. | Targeting 3.2 has precedent. |

**Limits of the comparison.** oRPC middleware types accumulate context through TypeScript inference. Go cannot express that. Goflow uses typed context keys instead ([Section 10.4](#104-request-scoped-values)).

### 3.2 Fiber

| Verified behaviour | Lesson for Goflow |
|---|---|
| Routes match in **registration order**, first match wins; docs advise placing fixed paths before parameterised ones. | Not adopted. Order dependence makes correctness depend on file layout. |
| Groups are "virtual": prefixes are flattened and handlers run in declaration order. | Adopt flattening. Middleware is resolved at finalisation. |
| By default routing ignores case and a trailing slash (`CaseSensitive` and `StrictRouting` change that). | Goflow is case-sensitive and strict. One URL, one route. |
| A path that exists for another method gives 405 with `Allow`. | Adopt. RFC 9110 requires `Allow` on 405. |
| An encoded slash never splits a segment. | Adopt. |
| Built on fasthttp. Values from `fiber.Ctx` are "**not** immutable by default and **will** be reused across requests". | Goflow does not pool its context ([Section 10.3](#103-context-lifetime-and-concurrency)). |
| Routes are bucketed per method by a hash of the first three path characters, then scanned. | Not adopted: scan order is what makes registration order matter. |

**Limits.** Fiber does not serve through `net/http`, so benchmark comparisons with it measure two HTTP stacks as well as two routers. [Section 14.3](#143-baselines) handles this.

### 3.3 bunrouter

| Verified behaviour | Lesson for Goflow |
|---|---|
| Priority is static, then named (`:id`), then wildcard (`*path`), and "does not depend on routes definition order". | Adopt. |
| Radix tree with shared prefixes and a first-byte index table. A node stores handlers per method. Lookup backtracks when a more specific branch has no handler. | Adopt the technique; keep one tree per method. |
| Parameter names are stored per route, not per node, so routes may name the same position differently. | Partly adopt. OpenAPI forbids two templates that differ only in names, so Goflow rejects that case ([Section 9.4](#94-conflicts)). |
| `Handle` takes a mutex, but `lookup` reads the tree without one. Registration after serving is unsynchronised and not prevented. | Freeze the table and reject late registration. |
| Matching uses `URL.RawPath` when set. | Adopt, with explicit segment decoding ([Section 9.5](#95-path-normalisation-and-decoding)). |
| Missing or extra trailing slashes and unclean paths redirect with 301. | Not adopted. A 301 lets clients change `POST` to `GET`. |
| Duplicate routes panic at registration. | Goflow collects all errors and returns them together from `Finalize`. |
| Middleware is `func(next HandlerFunc) HandlerFunc`, and `Use` returns a new group. | Adopt the function type. |

### 3.4 zog and ZSS

MIT licence. zog's main branch (commit `2434a9a`) is ahead of the latest release and changes the API. The table says which is meant; **the adapter design targets the release, v0.24.0**.

| Verified behaviour | Consequence |
|---|---|
| v0.24.0: `z.Struct(z.Shape{…})` returns a non-generic `*StructSchema` whose destination is checked at run time. | The adapter takes the Go type as a type argument. |
| Main branch, unreleased: a generic `StructSchema[T]` built from generated shapes, and `DynamicStructSchema` for the old form. | A coming zog release will break the adapter's signature. Pin the version. |
| `ZogSchema` has unexported methods. | Goflow can hold and call zog schemas but cannot implement or walk one. |
| `Parse(data, &dest)` coerces and fills a Go value. `Validate(&value)` checks an existing one and treats zero values as missing for required fields. | Input uses `Parse`; output uses `Validate`, with a documented zero-value caveat. |
| Fields are optional by default per zog's design notes. | Opposite of Goflow, where fields are required by default. |
| `Strict()` rejects unknown keys, and only while parsing. | The adapter cannot make a zog schema strict by itself. |
| ZSS is an intermediate representation. Its documentation marks it **experimental** and "subject to breaking changes"; only version `0.0.1` exists. | Goflow must not adopt ZSS as its own format. |
| ZSS converts to JSON Schema draft 2020-12 through `pkgs/zss/jsonschema`. | The adapter can produce OpenAPI schemas from it. |
| Probe: `z.Int()` converts to `"type":"number"`; `(?i)` stays in an emitted `pattern`; a custom `TestFunc` is **silently absent** from the output. | Lossy mappings that must be reported ([Section 8.4](#84-unsupported-and-lossy-mappings)). |
| The module file of v0.24.0 lists three direct requirements: `jsonschema-go`, `testify`, and `golang.org/x/exp`. | Must stay out of the core dependency graph. |

**Lesson from ZSS.** A schema should have an inspectable description separate from its executor. Goflow does this with one internal definition tree that feeds the validator, the binder, and OpenAPI.

### 3.5 Zod

| Verified behaviour | Lesson for Goflow |
|---|---|
| Immutable schemas composed by chaining; `.extend`, `.pick`, `.omit`, `.partial`. | Adopt `Extend`, `Pick`, and `Omit`. `Partial` is later. |
| `z.object` is separate from `z.strictObject` and `z.looseObject`. | Goflow objects are strict by default; `Strip()` and `Loose()` opt out. |
| Optional, nullable, and nullish are distinct. | Adopt the distinction ([Section 7.4](#74-optional-nullable-and-default)). |
| All checks run and accumulate; refinements are skipped once a non-continuable issue (such as a wrong type) has occurred. `path` places an issue on a field. | Adopt all three. |
| `toJSONSchema` **throws** by default on unrepresentable types, and supports input and output variants. | Report rather than omit. Goflow reports by default and offers a strict mode. |

**Limits.** Zod's default email pattern uses lookahead. Verified: Go's RE2 engine rejects `(?!`. Goflow needs its own pattern.

### 3.6 OpenAPI

The OpenAPI Initiative's publications page lists **v3.2.1** (released 2026-09-10) as the newest version, and `spec.openapis.org/oas/latest.html` serves it. Relevant rules, all verified in the text:

- Patch versions do not change the feature set.
- "Templated paths with the same hierarchy but different templated names MUST NOT exist as they are identical."
- A path parameter value must not contain an unescaped `/`. A Goflow wildcard route is therefore not fully representable.
- `operationId` must be unique and is case-sensitive.
- Schema Objects use JSON Schema draft 2020-12. There is no `nullable` keyword; null is a type.
- JSON Schema treats `1` and `1.0` as the same integer.
- `format` is an annotation and is not validated by default.
- 3.2 adds a `query` operation field and `additionalOperations` for other methods.

### 3.7 Scalar and Swagger UI

- Scalar's documentation and parser list OpenAPI 3.2, 3.1, 3.0, and Swagger 2.0. A page needs one script and `Scalar.createApiReference(selector, { url })`.
- Swagger UI's compatibility table lists 3.2.0 from v5.32.0. Its source accepts any `3.2.x` version string, so `3.2.1` is recognised even though the table does not mention it.
- Both load the document from the browser, so CORS applies when origins differ. Scalar's example routes requests through `proxy.scalar.com`; that sends API traffic to a third party.

### 3.8 Go language and standard library

| Verified fact | Effect |
|---|---|
| Go 1.27 "now supports generic methods". Interface methods still cannot declare type parameters. | `Handler[I, O]` can be a method. No public interface may rely on a generic method. |
| `encoding/json/v2` and `encoding/json/jsontext` are generally available in 1.27, and `encoding/json` is implemented on top of v2. | The validator can use a standard-library tokenizer. |
| Building with `GOEXPERIMENT=nojsonv2` removes both packages (probed). | Goflow does not build with that opt-out. Document it. |
| v1 matches member names case-insensitively, accepts duplicate names, and encodes nil slices as `null`. | See the JSON profile in [Section 7.6](#76-decoding-pipeline-and-json-profile). |
| `ServeMux` supports methods, `{name}` and `{name...}`, most-specific-wins precedence, and segment-by-segment decoding. `GET` patterns also match `HEAD`. It panics on conflicts and redirects unclean paths. | Its precedence and decoding are good models. [Section 9.2](#92-alternatives-considered) explains why it is not reused. |
| Go supports each major release until there are two newer ones. | After Go 1.28 ships, 1.27 will be the oldest supported release. |
| "Except for reading the body, handlers should not modify the provided Request." | Goflow replaces the request through `WithContext`; it does not mutate it. |

---

## 4. Design Principles

1. **Fail at startup.** Conflicts, bad patterns, and schema/type mismatches are finalisation errors, reported together.
2. **Compile once.** Middleware chains, schemas, and OpenAPI are built during finalisation. Requests only read them.
3. **One source of truth.** The registry that serves requests also generates the documentation.
4. **Strict by default, explicit to relax.** Unknown fields, path case, and trailing slashes.
5. **The compiler checks what it can; finalisation checks the rest.** No gap is left for request time.
6. **Public errors are designed, internal errors are logged.** An unrecognised error never reaches a client.
7. **Standard library first.** `http.Handler`, `context.Context`, `log/slog`, `encoding/json`.
8. **Small public surface.** Everything replaceable lives in `internal/`.
9. **Correctness before benchmark numbers.** Where they conflict, record the cost and keep the behaviour.

| Convenience | Cost | Position |
|---|---|---|
| One validator for both directions | Input is scanned, then decoded; output is encoded, then scanned | Accepted. The simplest design that cannot disagree with the wire format. |
| Untyped schema values | Schema/struct mismatch appears at startup, not at compile time | Accepted. Avoids code generation and repeated type parameters. |
| No context pooling | At least one allocation per request | Accepted. Reuse bugs are worse. Revisit only with evidence. |

---
## 5. Public API Proposal and Go Examples

> Everything in this section is a proposal. The declarations omit bodies.

### 5.1 How types flow

```text
 .Input(schema)      describes the wire format; validates it
        │
        ▼
 .Handler(func(ctx *Context, in UserInput) (UserOutput, error))
        │            └── I and O inferred by the compiler
        ▼
 Finalize()          checks schema fields against UserInput / UserOutput
```

| Mistake | Caught by |
|---|---|
| Handler reads a field that does not exist | Compiler |
| Handler returns the wrong type | Compiler |
| A value that is not a handler or endpoint is passed to `GET` | Compiler (`RouteTarget` constraint) |
| Schema declares `age`, struct has no `age` | `Finalize` |
| Schema says string, struct field is `int` | `Finalize` |
| Route has `:id`, input schema has no `id` | `Finalize` |

Generics are used in four places only: `ProcedureBuilder.Handler`, route registration, context keys, and object refinements. After finalisation, the generic code is one closure per endpoint; the router itself is not generic.

### 5.2 Router and groups

<!-- api -->
```go
// HandlerFunc is a raw handler. A returned error goes to the error pipeline.
type HandlerFunc func(ctx *Context) error

// Middleware wraps a handler. It is applied once, during Finalize.
type Middleware func(next HandlerFunc) HandlerFunc

// RouteTarget is what can be attached to a route.
type RouteTarget interface {
	func(*Context) error | HandlerFunc | *Endpoint
}

// New creates a Router. Invalid options are reported by Finalize.
func New(opts ...Option) *Router

// Finalize compiles, validates, and freezes the router. It is idempotent.
func (r *Router) Finalize() error

// Run finalizes the router and serves it until an interrupt or SIGTERM.
func (r *Router) Run(addr string) error

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request)

// OpenAPI returns the generated document. It finalises the router if needed.
func (r *Router) OpenAPI() ([]byte, error)

// Routes lists compiled routes in a stable order.
func (r *Router) Routes() []RouteInfo

// Diagnostics lists non-fatal findings from Finalize.
func (r *Router) Diagnostics() []Diagnostic

func (g *RouteGroup) Group(prefix string, mw ...Middleware) *RouteGroup
func (g *RouteGroup) Use(mw ...Middleware)

func (g *RouteGroup) Handle[T RouteTarget](method, path string, target T, opts ...RouteOption)
func (g *RouteGroup) GET[T RouteTarget](path string, target T, opts ...RouteOption)
func (g *RouteGroup) POST[T RouteTarget](path string, target T, opts ...RouteOption)
func (g *RouteGroup) PUT[T RouteTarget](path string, target T, opts ...RouteOption)
func (g *RouteGroup) PATCH[T RouteTarget](path string, target T, opts ...RouteOption)
func (g *RouteGroup) DELETE[T RouteTarget](path string, target T, opts ...RouteOption)
func (g *RouteGroup) HEAD[T RouteTarget](path string, target T, opts ...RouteOption)
func (g *RouteGroup) OPTIONS[T RouteTarget](path string, target T, opts ...RouteOption)

// Route options.
func With(mw ...Middleware) RouteOption
func MaxBodyBytes(n int64) RouteOption
func Hidden() RouteOption

// Adapters for net/http.
func FromHTTP(h http.Handler) HandlerFunc
func WrapHTTP(mw func(http.Handler) http.Handler) Middleware
```

`Router` embeds `RouteGroup`, so all registration methods are available on it. The group type is called `RouteGroup` because an embedded field named `Group` would hide the `Group` method.

### 5.3 Router options

<!-- api -->
```go
func WithOpenAPI(cfg OpenAPIConfig) Option
func WithMaxBodyBytes(n int64) Option
func WithLogger(l *slog.Logger) Option
func WithErrorMapper(fn func(err error) *Error) Option
func WithErrorHandler(fn func(ctx *Context, e *Error)) Option
func WithErrorHook(fn func(ctx *Context, ev ErrorEvent)) Option
func WithMessages(fn func(ctx *Context, iss z.Issue) string) Option
```

| Option | Default |
|---|---|
| Body limit | 1 MiB; 0 or a negative value is a configuration error |
| Logger | `slog.Default()` |
| JSON | Standard library with the profile in [Section 7.6](#76-decoding-pipeline-and-json-profile); not replaceable |
| OpenAPI endpoint | Not served until a path is configured |

### 5.4 Procedures

<!-- api -->
```go
// None marks "no input" or "no output" in a procedure handler.
type None struct{}

// Procedure starts a definition. ProcedureBuilder is an immutable value:
// every method returns a modified copy.
func Procedure() ProcedureBuilder

func (b ProcedureBuilder) Use(mw ...Middleware) ProcedureBuilder
func (b ProcedureBuilder) Input(s z.Schema, opts ...InputOption) ProcedureBuilder
func (b ProcedureBuilder) Output(s z.Schema, opts ...OutputOption) ProcedureBuilder
func (b ProcedureBuilder) Status(code int) ProcedureBuilder
func (b ProcedureBuilder) Errors(errs ...*Error) ProcedureBuilder
func (b ProcedureBuilder) Summary(s string) ProcedureBuilder
func (b ProcedureBuilder) Description(s string) ProcedureBuilder
func (b ProcedureBuilder) Tags(tags ...string) ProcedureBuilder
func (b ProcedureBuilder) OperationID(id string) ProcedureBuilder
func (b ProcedureBuilder) Deprecated() ProcedureBuilder
func (b ProcedureBuilder) Security(schemes ...string) ProcedureBuilder

// Handler ends the chain. I and O are inferred from fn.
func (b ProcedureBuilder) Handler[I, O any](fn func(ctx *Context, in I) (O, error)) *Endpoint

// DocumentOnly publishes an output schema without validating against it.
func DocumentOnly() OutputOption

// Sources of top-level input fields, where the default is not wanted.
func FromPath(fields ...string) InputOption
func FromQuery(fields ...string) InputOption
func FromBody(fields ...string) InputOption
func FromHeader(field, header string) InputOption
```

An `*Endpoint` is immutable and may be registered on several routes.

**Behaviour matrix**

| Input schema | `I` | What happens before the handler |
|---|---|---|
| Declared | struct or other bindable type | Collect sources, validate, decode |
| None | `None` | Body is not read; nothing is decoded |
| None | any other type | Body is decoded with the codec; **no schema validation**. Malformed JSON and an empty body are still a 400. Unknown members are ignored. Path and query values are read through `ctx`. |
| Declared | `None` | Finalisation error |

| Output schema | `O` | What happens after the handler |
|---|---|---|
| Declared | any bindable type | Encode to a buffer, validate the buffer, then send |
| Declared with `DocumentOnly()` | any bindable type | Encode and send; schema appears in OpenAPI only |
| None | `None` | 204 with no body |
| None | any other type | Encode and send; no validation |
| Declared | `None` | Finalisation error |

The default success status is 200, or 204 when `O` is `None`. `Status` accepts 200–299. A status of 204 or 205 with a non-`None` output is a finalisation error.

`DocumentOnly` exists for one case: an endpoint whose contract must be published but whose measured validation cost is unacceptable. Presence of `.Output(schema)` alone always means "validate".

### 5.5 Context

<!-- api -->
```go
func (c *Context) Request() *http.Request
func (c *Context) Writer() http.ResponseWriter
func (c *Context) Context() context.Context
func (c *Context) SetContext(ctx context.Context)

func (c *Context) Param(name string) string
func (c *Context) Query(name string) string
func (c *Context) QueryValues() url.Values
func (c *Context) Header(name string) string
func (c *Context) RoutePattern() string

// Body reads the remaining body, bounded by the body limit, and caches it.
func (c *Context) Body() ([]byte, error)

// BindJSON decodes the body without schema validation.
func (c *Context) BindJSON(dst any) error

func (c *Context) SetHeader(name, value string)
func (c *Context) AddHeader(name, value string)
func (c *Context) JSON(status int, v any) error
func (c *Context) Text(status int, s string) error
func (c *Context) Bytes(status int, contentType string, b []byte) error
func (c *Context) NoContent() error

// Committed reports whether the status line has been sent.
func (c *Context) Committed() bool

// Status returns the committed status, or 0.
func (c *Context) Status() int

// Key is a typed key for request-scoped values.
func NewKey[T any](name string) *Key[T]
func (k *Key[T]) Set(c *Context, v T)
func (k *Key[T]) Get(c *Context) (v T, ok bool)
```

### 5.6 Schemas

**Implemented** in the package `github.com/RajaARK99/goflow/z`. The package documentation (`go doc -all ./z`) is the reference; this is an overview.

| Group | API |
|---|---|
| Text | `String`, `Email`, `UUID`, `URL`, `ISODate`, `ISOTime`, `ISODateTime`, `ISODateTimeOffset`, `IPv4`, `IPv6`, `Base64` |
| Text rules | `Min`, `Max`, `Length`, `Nonempty`, `Regex`, `StartsWith`, `EndsWith`, `Includes`, `Trim`, `ToLowerCase`, `ToUpperCase` |
| Numbers | `Int`, `Int32`, `Int64`, `Number` with `Min`, `Max`, `Gt`, `Lt`, `Positive`, `Negative`, `Nonnegative`, `Nonpositive`, `MultipleOf` |
| Other values | `Bool`, `Enum`, `Literal`, `Any` |
| From a struct | `For` with `Rules.String`, `Int`, `Number`, `Bool`, and `Field` |
| Containers | `Object`, `Array`, `Record`, `Tuple`, `Lazy` |
| Several types | `DiscriminatedUnion`, `Union`, `Variant`, `Transform` |
| Objects | `Strip`, `Loose`, `Strict`, `Extend`, `Pick`, `Omit`, `Partial` |
| All schemas | `Optional`, `Nullable`, `Nullish`, `Error`, `Describe`, `Meta` |
| Custom rules | `Refine`, and on objects and arrays `SuperRefine`; `Path` on objects |
| Use | `Compile[T]`, then `Parse`, `Validate`, and `Encode`; `WithMessages`; `Error.Pretty`, `Error.Flatten`; `ToJSONSchema` |
| Go types | `Opt[T]` distinguishes absent from null |

Constructors and rules take an optional message:

<!-- example: messages/main.go -->
```go
package main

import (
	"fmt"

	"github.com/RajaARK99/goflow/z"
)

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
}).Refine(func(s Signup) bool { return s.Password == s.Confirm }, "Passwords do not match").Path("confirm")

func main() {
	signups, err := z.Compile[Signup](SignupSchema)
	if err != nil {
		panic(err)
	}
	_, err = signups.Parse([]byte(`{"name":"A","password":"secret","confirm":"x"}`))
	fmt.Println(err)
}
```

### 5.7 Errors

<!-- api -->
```go
// Error is a client-safe error. Everything except the cause may be sent.
type Error struct {
	Status  int
	Code    string
	Message string
	Details any
	Issues  []z.Issue
	cause   error
}

func NewError(status int, code, message string) *Error
func (e *Error) Error() string
func (e *Error) Unwrap() error

// Is matches errors with the same Code, so copies match their sentinel.
func (e *Error) Is(target error) bool

// WithCause and WithDetails return copies; package-level sentinels are safe.
func (e *Error) WithCause(err error) *Error
func (e *Error) WithDetails(v any) *Error

// ErrorEvent is passed to the error hook. It is for servers, not clients.
type ErrorEvent struct {
	Err       error
	Public    *Error
	Panic     any
	Stack     []byte
	Committed bool
}

// ErrFinalized is the panic value cause when a route is added too late.
var ErrFinalized = errors.New("goflow: router is finalized")
```

### 5.8 OpenAPI configuration

<!-- api -->
```go
type OpenAPIConfig struct {
	Path            string // for example "/openapi.json"; empty means not served
	Title           string
	Version         string
	Description     string
	Servers         []string
	SecuritySchemes map[string]SecurityScheme
	Security        []string // default requirement for every operation
	Strict          bool     // turn generation limitations into Finalize errors
}

type SecurityScheme struct {
	Type         string // "http", "apiKey", "oauth2", "openIdConnect", "mutualTLS"
	Scheme       string
	BearerFormat string
	In           string
	Name         string
	OpenIDURL    string
	Description  string
}

type RouteInfo struct {
	Method      string
	Pattern     string
	OperationID string
}

type Diagnostic struct {
	Code    string
	Route   string
	Message string
}
```

OAuth 2.0 flow objects are not modelled in the MVP. `Type: "oauth2"` is a finalisation error that says so; `openIdConnect` and `http` bearer cover most cases.

### 5.9 Example: a complete service

**Schemas and types**

<!-- example: users/schemas.go -->
```go
package main

import "github.com/RajaARK99/goflow/z"

type Role string

type CreateUserInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   *int   `json:"age,omitempty"`
	Role  Role   `json:"role"`
}

type GetUserInput struct {
	ID      int64  `json:"id"`
	Expand  bool   `json:"expand"`
	TraceID string `json:"traceId"`
}

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   *int   `json:"age,omitempty"`
	Role  Role   `json:"role"`
}

var (
	RoleSchema = z.Enum([]Role{"admin", "member"}).Meta(z.Meta{ID: "Role"})

	CreateUserSchema = z.For(func(u *CreateUserInput, r *z.Rules) {
		r.String(&u.Name).Trim().Min(2).Max(100)
		r.Field(&u.Email, z.Email("Enter a valid email address"))
		r.Int(&u.Age).Min(18).Max(150)
		r.Field(&u.Role, RoleSchema.Default("member"))
	}).Meta(z.Meta{ID: "CreateUser"})

	// id comes from the path because the route declares :id. expand comes
	// from the query because the method is GET. traceId is assigned to a
	// header where the schema is used.
	GetUserSchema = z.For(func(in *GetUserInput, r *z.Rules) {
		r.Int(&in.ID).Min(1)
		r.Bool(&in.Expand).Default(false)
		r.String(&in.TraceID).Default("")
	})

	// The other fields need no line: their types say enough.
	UserSchema = z.For(func(u *User, r *z.Rules) {
		r.Field(&u.Email, z.Email())
		r.Field(&u.Role, RoleSchema)
	}).Meta(z.Meta{ID: "User"})
)
```

**Procedures**

<!-- example: users/procedures.go -->
```go
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
)

var errNoRows = errors.New("no rows")

// Store is defined by its consumer.
type Store interface {
	User(ctx context.Context, id int64) (User, error)
	Create(ctx context.Context, in CreateUserInput) (User, error)
	Delete(ctx context.Context, id int64) error
}

type Principal struct{ Subject string }

var ErrUserNotFound = goflow.NewError(http.StatusNotFound, "user_not_found", "User not found")

// callers checks the token and documents it. A handler gets the result with
// callers.Principal(ctx).
var callers = auth.Bearer("bearerAuth", func(ctx context.Context, token string) (Principal, error) {
	// A real application verifies the token here, and returns
	// auth.ErrInvalid if it is wrong.
	return Principal{Subject: token}, nil
})

// authed is a reusable base. Builders are immutable, so extending it is safe.
var authed = goflow.Procedure().Auth(callers)

// Input and output schemas: both validated.
func getUser(store Store) *goflow.Endpoint {
	return authed.
		Input(GetUserSchema, goflow.FromHeader("traceId", "X-Trace-Id")).
		Output(UserSchema).
		Errors(ErrUserNotFound).
		Summary("Get a user").
		OperationID("getUser").
		Handler(func(ctx *goflow.Context, in GetUserInput) (User, error) {
			u, err := store.User(ctx.Context(), in.ID)
			if errors.Is(err, errNoRows) {
				return User{}, ErrUserNotFound.WithCause(err)
			}
			if err != nil {
				return User{}, fmt.Errorf("load user %d: %w", in.ID, err)
			}
			return u, nil
		})
}

// Input schema only: the result is encoded without validation.
func createUser(store Store) *goflow.Endpoint {
	return authed.
		Input(CreateUserSchema).
		Status(http.StatusCreated).
		Handler(func(ctx *goflow.Context, in CreateUserInput) (User, error) {
			return store.Create(ctx.Context(), in)
		})
}

// No schemas: raw access to the parameter, no body in either direction.
func deleteUser(store Store) *goflow.Endpoint {
	return authed.Handler(func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) {
		var id int64
		if _, err := fmt.Sscan(ctx.Param("id"), &id); err != nil {
			return goflow.None{}, ErrUserNotFound.WithCause(err)
		}
		return goflow.None{}, store.Delete(ctx.Context(), id)
	})
}
```

**Wiring**

<!-- example: users/main.go -->
```go
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/RajaARK99/goflow"
)

func newAPI(store Store, logger *slog.Logger) *goflow.Router {
	api := goflow.New(
		goflow.WithLogger(logger),
		goflow.WithOpenAPI(goflow.OpenAPIConfig{
			Path:    "/openapi.json",
			Title:   "Users API",
			Version: "1.0.0",
		}),
	)
	api.Use(accessLog(logger))

	api.GET("/health", func(ctx *goflow.Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}, goflow.Hidden())

	users := api.Group("/users")
	users.GET("/:id", getUser(store))
	users.POST("/", createUser(store), goflow.MaxBodyBytes(64<<10))
	users.DELETE("/:id", deleteUser(store))
	return api
}

func accessLog(logger *slog.Logger) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(ctx *goflow.Context) error {
			start := time.Now()
			err := next(ctx)
			logger.InfoContext(ctx.Context(), "request",
				"method", ctx.Request().Method,
				"route", ctx.RoutePattern(),
				"elapsed", time.Since(start),
				"failed", err != nil)
			return err
		}
	}
}

func main() {
	// Conflicts and schema/type mismatches surface here, before listening.
	if err := newAPI(newMemoryStore(), slog.Default()).Run(":8080"); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
```

### 5.10 Example: using Goflow with existing `net/http` code

<!-- example: interop/main.go -->
```go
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
```

### 5.11 Example: composition, refinement, and recursion

<!-- example: advanced/main.go -->
```go
package main

import (
	"fmt"
	"time"

	"github.com/RajaARK99/goflow/z"
)

type Booking struct {
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
	Note     *string   `json:"note"`
}

type Category struct {
	Name     string     `json:"name"`
	Children []Category `json:"children"`
}

var BookingSchema = z.Object(
	z.Field("startsAt", z.ISODateTimeOffset()),
	z.Field("endsAt", z.ISODateTimeOffset()),
	z.Field("note", z.String().Max(500).Nullable()),
).Refine(func(b Booking) bool { return b.EndsAt.After(b.StartsAt) }, "must be after startsAt").Path("endsAt")

// Lazy breaks the initialization cycle of a recursive schema.
var CategorySchema *z.ObjectSchema

func init() {
	CategorySchema = z.Object(
		z.Field("name", z.String().Min(1)),
		z.Field("children", z.Array(z.Lazy(func() z.Schema { return CategorySchema })).Max(50)),
	).Meta(z.Meta{ID: "Category"})
}

func main() {
	bookings, err := z.Compile[Booking](BookingSchema)
	if err != nil {
		panic(err)
	}
	b, err := bookings.Parse([]byte(`{"startsAt":"2027-01-01T10:00:00Z","endsAt":"2027-01-01T11:00:00Z","note":null}`))
	fmt.Println(b.EndsAt, err)

	if _, err := z.Compile[Category](CategorySchema); err != nil {
		panic(err)
	}
}
```

---
## 6. Functional Requirements and Acceptance Criteria

Every criterion is written so that one automated test can decide it. All requirements are MVP unless marked otherwise. "Issue" means an entry in the `errors` array of the error response.

### 6.1 `net/http` integration

| ID | Requirement | Acceptance criteria |
|---|---|---|
| HTTP-1 | `*Router` implements `http.Handler` | `var _ http.Handler = (*Router)(nil)` compiles. The same router serves through `httptest.Server` over HTTP/1.1 and HTTP/2 |
| HTTP-2 | Existing handlers can be routes | `FromHTTP(h)` on `/r/:id` calls `h` with the server's writer semantics, and `r.PathValue("id")` returns the decoded value |
| HTTP-3 | Standard middleware works inside Goflow | With `WrapHTTP(m)`: headers set by `m` before `next` reach the client; a request replaced by `m` is what `ctx.Request()` returns; if `m` does not call `next`, the handler does not run |
| HTTP-4 | `http.ResponseController` works | `http.NewResponseController(ctx.Writer()).Flush()` succeeds against `httptest.Server` |
| HTTP-5 | The core module has no dependencies | `go list -m all` in the core module prints exactly one line |

### 6.2 Lifecycle

| ID | Requirement | Acceptance criteria |
|---|---|---|
| LC-1 | `Finalize` reports all problems at once | A router with a duplicate route, an invalid pattern, and a schema/type mismatch returns one error whose text names all three, with their routes |
| LC-2 | `Finalize` is idempotent | A second call returns the same result, and the route table pointer is unchanged |
| LC-3 | Serving finalises automatically | A router passed to `httptest.Server` without `Finalize` serves its first request correctly. 100 concurrent first requests trigger exactly one compilation, with no race reported |
| LC-4 | Failed finalisation is not hidden | When automatic finalisation fails, every request gets a 500 envelope with code `internal`, and the cause is logged once |
| LC-5 | Late changes are rejected | After finalisation, `GET`, `Group`, and `Use` each panic with an error matching `errors.Is(err, ErrFinalized)`, and existing routes keep working |
| CORS-1 to CORS-4 | `WithCORS` | Only listed origins get headers, also on errors, and look-alikes do not. A preflight request is answered with the methods of the routes before middleware runs. Unsafe or malformed settings are reported by `Finalize`. A request without an `Origin` costs no allocation |
| AUTH-1 to AUTH-8 | Package `auth` | Missing and wrong credentials are 401 and tell apart; an error of the verify function is not a 401. Optional schemes accept only missing credentials. Cookies and Basic refuse requests from other websites that may change something. Groups, procedures, and alternatives are documented as they are checked |
| JWT-1 to JWT-6 | Module `adapters/jwt` | Algorithms are bound to the type of the key. Changed, expired, unsigned, and confused tokens are refused. A remembered token is never used after its end or for more than a minute. The keys of a provider are fetched once at a time and at most every 10 seconds |
| FORM-1 to FORM-7 | Forms and files | Fields and files are checked like other input. The type of a file comes from its contents and its name has no path. All limits, forms of other websites, and broken forms are refused, and no file stays on disk. A file of 100 MB needs less than 8 MB of memory |
| BODY-1 | `WithBodyTimeout` | A body that stops arriving gives 408. The time of the handler does not count, and the connection stays usable |
| COOKIE-1 | Cookies | `SetCookie` is safe by default and refuses values that browsers refuse. `FromCookie` checks input |
| STATIC-1 | `Static` | Files are served with caching headers. Paths outside the directory, dotfiles, and lists of files are 404 |
| CHECK-1 | `Check` | Runs after validation and before the handler, in order. A wrong input type is reported by `Finalize` |
| OUTH-1 | `ToHeader` | The field is in the header and not in the body. Absent and null fields give no header, and line breaks a 500 |
| RESP-1 | `Responses` | The type of the value selects status and schema. Other types are a 500, and mistakes in the list are reported by `Finalize` |
| STREAM-1 to STREAM-8 | Streams | Values are checked and sent at once. Errors before the first value are responses, later ones an event. Disconnected and slow clients end the handler without a reported failure. A stopping server ends streams, waits for their cleanup, and does not cut them. One event is encoded once for all clients |
| WS-1 to WS-6 | Module `adapters/websocket` | Messages are checked in both directions. Every end has the right close code, also when the server stops. Other websites are refused. Dead clients are found, and busy handlers are not taken for them |
| OTEL-1, OTEL-2 | Module `adapters/otel` | Every request gives one span and one count, with the final status also for errors and panics. Routes and methods in them come from a fixed set. The query is not recorded |
| LC-6 | No locks on the request path | A test-only build shows that dispatch performs one atomic load and no mutex operation; review confirms it |
| LC-7 | `Run` | An invalid router or an address in use is returned as an error, and nothing is served. When asked to stop, it finishes running requests and returns nil, or an error if they take longer than the limit |

### 6.3 Routing

| ID | Requirement | Acceptance criteria |
|---|---|---|
| RT-1 | Methods | Each helper registers its method. `Handle("QUERY", …)` works. `Handle("CONNECT", …)`, `Handle("TRACE", …)`, and an invalid token are finalisation errors |
| RT-2 | Static, parameter, and wildcard segments | `/a/b`, `/a/:x`, and `/a/*rest` match as defined in [Section 9.3](#93-pattern-syntax) |
| RT-3 | Precedence does not depend on order | With `/users/me`, `/users/:id`, and `/users/*rest` in all 6 registration orders, `/users/me`, `/users/7`, and `/users/7/x` select the same routes every time |
| RT-4 | Backtracking | With `/a/b/c` and `/a/:x/d`, `GET /a/b/d` matches the second with `x == "b"` |
| RT-5 | Conflicts fail finalisation | Duplicate method and pattern, and patterns that differ only in parameter names, each produce an error naming both registrations |
| RT-6 | Parameter decoding | `/u/a%2Fb` gives `Param("id") == "a/b"`. `/u/100%25` gives `"100%"`. `/%75sers/1` matches `/users/:id` |
| RT-7 | Strict paths | With `/users` registered: `/users/`, `/Users`, `//users`, and `/x/../users` are 404, and no response is a redirect |
| RT-8 | Not found | An unknown path returns 404, code `not_found`, in the envelope |
| RT-9 | Method not allowed | A known path with another method returns 405, code `method_not_allowed`, and `Allow` listing the registered methods, implied `HEAD`, and `OPTIONS`, sorted |
| RT-10 | HEAD | `HEAD` on a `GET` route returns the same status and headers as `GET` with an empty body. An explicit `HEAD` route wins |
| RT-11 | OPTIONS | `OPTIONS` on a known path returns 204 and `Allow`. An explicit `OPTIONS` route wins. An unknown path is 404 |
| RT-12 | Group prefixes | `Group("/api").Group("/v1").GET("/x")` serves `/api/v1/x`. `Group("/users").POST("/")` serves `/users`, not `/users/` |
| RT-13 | Query and header access | `Query` returns the first value or `""`; `QueryValues` returns all; `Header` is case-insensitive |

### 6.4 Procedures

| ID | Requirement | Acceptance criteria |
|---|---|---|
| PR-1 | Builder immutability | Deriving two endpoints from one base with different middleware leaves the base and each other unchanged |
| PR-2 | Type inference | The examples in [Section 5.9](#59-example-a-complete-service) compile without explicit type arguments |
| PR-3 | Type mismatch at compile time | A `testdata` package that returns the wrong output type or passes a string to `GET` fails to compile |
| PR-4 | Repeated `.Input` or `.Output` | Finalisation error naming the route |
| PR-5 | No input | With `None`, a request body is not read (checked with a body that fails the test when read) |
| PR-6 | Input without a schema | Unknown members are ignored, no constraint is applied, and malformed JSON returns 400 |
| PR-7 | Success status | 200 by default, 201 with `Status(201)`, 204 with no body for `None` |
| PR-8 | One endpoint on several routes | An endpoint whose `id` is `FromPath()` works on both `/a/:id` and `/b/:id`; on `/c`, finalisation fails because the route has no `id` |

### 6.5 Input validation

| ID | Requirement | Acceptance criteria |
|---|---|---|
| IN-1 | The handler never sees invalid input | For each invalid case in [Section 15.3](#153-input-and-schema-validation), a counter in the handler stays at zero |
| IN-2 | Malformed JSON | `{"a":`, `{} {}`, duplicate names, and invalid UTF-8 return 400 `malformed_json` |
| IN-3 | Unknown fields | An undeclared member returns 422 with issue `unrecognized_keys` and the path of its object, at the root, in a nested object, and inside an array element. With `Loose` or `Strip` on that object, it is accepted |
| IN-4 | No case-folding bypass | `{"age":20,"AGE":5}` returns 422 by default. With `Loose` or `Strip`, the handler receives `20` |
| IN-5 | All issues reported | A body with a short name, a bad email, and a missing field yields exactly three issues, in the specified order |
| IN-6 | Paths | A failure in the second element's `email` has path `["users", 1, "email"]` |
| IN-7 | Sources | Path, query, header, and body values land in the right struct fields. A body member named after a path field is `unrecognized_keys` |
| IN-8 | Defaults | An absent field with a default reaches the handler with the default. An explicit `null` does not |
| IN-9 | Body limit | Limit+1 bytes returns 413 `body_too_large`, with and without `Content-Length`. Exactly the limit is accepted |
| IN-10 | Content type | A non-empty body needs `application/json` or a `+json` type, with UTF-8 or no charset; otherwise 415 `unsupported_media_type`. A missing header with a non-empty body is 415 |
| IN-11 | Empty body | If any body field is required: 400 `body_required`. If none is: treated as `{}` |

### 6.6 Output validation

| ID | Requirement | Acceptance criteria |
|---|---|---|
| OUT-1 | Not declared, not run | An endpoint without `.Output` returns a value that would violate its obvious schema unchanged. An instrumented validator records zero calls |
| OUT-2 | Declared, runs before sending | A valid value is sent. An invalid value returns 500, and the client receives none of the invalid body |
| OUT-3 | Failures are safe | The 500 body contains code `internal` and none of: field names, issue codes, or values. The error hook receives an error whose issues have pointers |
| OUT-4 | Handler errors skip validation | A handler returning `ErrUserNotFound` yields 404, and the validator is not called |
| OUT-5 | No global switch | No router option turns output validation on; `.Output(schema)` alone is enough |
| OUT-6 | `DocumentOnly` | The schema is in OpenAPI and the validator is not called |
| OUT-7 | Nil slices | `[]User(nil)` with an `Array` output schema returns `[]` with 200 |

### 6.7 Middleware and context

| ID | Requirement | Acceptance criteria |
|---|---|---|
| MW-1 | Order | One recorder at each level logs `global> group> subgroup> route> procedure> handler <procedure <route <subgroup <group <global` |
| MW-2 | Order of `Use` and routes | `Use` after a route in the same group still applies to that route |
| MW-3 | Short circuit | Middleware that returns without calling `next` stops all inner layers, whether it wrote a response or returned an error |
| MW-4 | Error propagation | An error returned by the handler is visible to every outer layer. A layer can replace it or return nil after writing |
| MW-5 | Global middleware sees unmatched requests | It runs for 404, 405, and automatic `OPTIONS`; group middleware does not |
| MW-6 | Composed once | A counter in the middleware *constructor* does not change while serving 1,000 requests |
| CTX-1 | Typed values | A value set in middleware is returned by `Get` with its type. Two keys with the same name do not collide |
| CTX-2 | Cancellation | When the client disconnects, `ctx.Context().Done()` closes. After `SetContext`, inner layers see the new context |
| CTX-3 | Isolation | 10,000 parallel requests each read back only the value they stored, with `-race` clean |
| CTX-4 | Input validated after middleware | With auth middleware and an invalid body, an unauthenticated request gets 401, not 422 |

### 6.8 Errors

| ID | Requirement | Acceptance criteria |
|---|---|---|
| ER-1 | One envelope | Every framework error response has type `application/problem+json` and the members in [Section 11.2](#112-response-envelope) |
| ER-2 | Application errors | `NewError(409, "email_taken", "…")` returned directly, or wrapped with `%w`, yields 409 and that code |
| ER-3 | Unknown errors | `errors.New("dsn=secret")` yields 500 `internal`, and "secret" appears in the hook but not in the response |
| ER-4 | Error mapper | A mapper turning `sql.ErrNoRows` into 404 is applied to wrapped errors. Returning nil falls through to 500 |
| ER-5 | Panics | A panicking handler yields 500, the hook gets the value and stack, and the server serves the next request. `http.ErrAbortHandler` is re-panicked |
| ER-6 | Error after commit | The body already sent is unchanged, no second status is written, and the hook reports `Committed == true` |
| ER-7 | Cancellation | If the client is gone, nothing is written. If the request deadline expired, the response is 503 `timeout` |
| ER-8 | Handled once | Each failed request triggers the error hook exactly once |

### 6.9 OpenAPI and documentation

| ID | Requirement | Acceptance criteria |
|---|---|---|
| OA-1 | Valid document | The output for the example service passes the official 3.2 `schema-base` JSON Schema, and `openapi` is `3.2.1` |
| OA-2 | Same registry | Every non-hidden route is in the document, and nothing else is |
| OA-3 | Parameters and bodies | Path, query, and header fields become Parameter Objects. Body fields become the request body, without the other sources |
| OA-4 | Components | A schema with a `Meta` ID used three times appears once and is referenced three times |
| OA-5 | Name collisions | Two different schemas with one name fail finalisation; identical ones do not |
| OA-6 | Recursion | `Category` generates a self-`$ref` and generation terminates |
| OA-7 | Unrepresentable rules | A refinement appears in `x-goflow-refinements` and in `Diagnostics()`. With `Strict: true`, finalisation fails |
| OA-8 | Optional and nullable | The four combinations in [Section 7.4](#74-optional-nullable-and-default) generate the listed output |
| OA-9 | Deterministic | Two processes generate byte-identical documents |
| OA-10 | Endpoint | Served only when `Path` is set, with `application/json`, an `ETag`, and 304 for a matching `If-None-Match` |
| OA-12 | OpenAPI 3.1 | With `SpecVersion: "3.1"` the document is valid under the official 3.1 schema. What only 3.2 has is left out and reported |
| OA-11 | Runtime and document agree | For a table of values, a JSON Schema 2020-12 validator (test-only module) and Goflow give the same verdict, except for the documented exceptions |
| DOC-1 | UI is optional | Without `WithOpenAPI`, everything else works. The core module contains no HTML, CSS, or JavaScript |

### 6.10 Schema library

| ID | Requirement | Acceptance criteria |
|---|---|---|
| SC-1 | Constraints | For every constraint in [Section 7.2](#72-capabilities): the boundary value passes and the adjacent invalid value fails with the listed code |
| SC-2 | Unicode length | `String().Max(1)` accepts `"é"`, `"世"`, and `"😀"`, and rejects `"ab"` |
| SC-3 | Binding | Each rule in [Section 7.3](#73-binding-rules) has one accepted and one rejected case |
| SC-4 | Immutability | Deriving a schema with any method leaves the original's behaviour unchanged |
| SC-5 | Definition errors | Each problem in [Section 7.9](#79-definition-errors) is returned by `Finalize`, and none panics |
| SC-6 | Refinements | They are skipped when a part of the value has the wrong type. `Path("endsAt")` yields a path ending in `endsAt` |
| SC-7 | Standalone use | `Compile[T]` works without a router |
| SC-9 | Conformance with Zod | Every case in `z/testdata/zod.json`, generated with Zod 4.6.7, gives the same value or the same issues and messages |
| SC-10 | Messages | The precedence is rule, schema, `WithMessages`, default text |
| SC-8 | Robustness | A fuzz test with arbitrary bytes finds no panic, and every accepted input also decodes without error |
| SC-11 | Schemas from structs: types | For every row of the type table in [Section 7.11](#711-schemas-from-structs), `For` and the equivalent `Object` give the same JSON Schema, values, and issues; for ranges without a constructor, both limits hold |
| SC-12 | Schemas from structs: equality | The same schema written with `For` and with `Object` gives the same values, issues, messages, HTTP responses, and OpenAPI document |
| SC-13 | Schemas from structs: mistakes | Each mistake in [Section 7.11](#711-schemas-from-structs) is found by the compiler or reported by `Compile` |
| UNI-1 to UNI-6 | Unions and tuples | Values have the Go type of their variant at any depth, also in lists, maps, and `Opt`. Issues are those of Zod. Input made to be expensive is refused in bounded time with a bounded answer |
| TRA-1, TRA-2 | Transforms | The result of the function is stored in the field, also for text from the query. Its error is not sent. Use for output is a mistake |
| TAG-1, TAG-2 | Struct tags | A tag gives the same schema as the methods. Every mistake names the field and the rule |
| EXT-1 | External boundary | A fake `ExternalSchema` in core tests validates input and output, supplies OpenAPI, and has its limitations reported |

---
## 7. Custom Public Schema Library

### 7.1 Alternatives for connecting schemas to Go types

| Approach | Type safety | Developer experience | Runtime cost | Tooling |
|---|---|---|---|---|
| **A. Schema values + typed handler (recommended)** | Handler types at compile time; schema/struct agreement at startup | One schema value, one struct; matches the requested style | Reflection once per binding | None |
| B. Generic schema wrapper, `Object[User](…)` | Also ties schema to one type at compile time, but field names and kinds are still strings checked at startup | Type repeated at every nesting level; one schema cannot serve two types | Same as A | None |
| **E. Rules on a struct, `z.For` (added for 0.1.0)** | Field names and basic kinds at compile time; the rest at startup | Only fields with rules are written twice | Same as A | None |
| C. Struct tags | Field names cannot drift | Rules in strings; poor for refinements, reuse, and differing input/output rules | Parse once | None |
| D. Code generation (as the generated shapes on zog's main branch) | Best: field names and types checked by the compiler | Generated files to commit and refresh | Lowest potential | Generator to build, version, and support |

**A came first, and E was added on top of it.** E produces the values of A, so both are supported; [Section 7.11](#711-schemas-from-structs) describes it. The extra guarantee of B is small, because the errors developers actually make (a misspelled field, a wrong kind) still surface only at startup. D and, for field names and basic kinds, E move those to compile time. The cost of D is not justified for the MVP, and it can be added later without changing the API, since a generator would emit the same schema values.

The remaining gap in A is covered by a one-line test that calls `Finalize`, which every project should have.

### 7.2 Capabilities

Rules, issue codes, and default messages are those of Zod v4, and [SC-9](#610-schema-library) checks them against the real library. The differences are listed in [Section 20.4](#204-zod-alignment-and-delivery).

| Schema | Accepts | Issue codes |
|---|---|---|
| `String` and formats | JSON string | `too_small`, `too_big`, `invalid_format` |
| `Int` | Whole numbers from -(2^53-1) to 2^53-1, which JavaScript represents exactly. `1.0` is a whole number | `too_small`, `too_big`, `not_multiple_of` |
| `Int32`, `Int64` | Whole numbers in the range of the Go type | the same |
| `Number` | Numbers that fit `float64` | the same |
| `Bool` | `true`, `false` | – |
| `Enum`, `Literal` | The listed values | `invalid_value` |
| `Array` | JSON array | `too_small`, `too_big` |
| `Object` | JSON object | `unrecognized_keys` |
| `Record` | JSON object with arbitrary keys | `invalid_key`, `unrecognized_keys` |
| `Any` | Any value | – |
| `Tuple` | JSON array with a fixed length | `too_small`, `too_big` |
| `Union`, `DiscriminatedUnion` | What one of the variants accepts | `invalid_union` |
| `Transform` | What its input schema accepts and its function does not refuse | `custom` |
| any with `Refine` | – | `custom` |

- A wrong JSON type, `null` where it is not allowed, and an absent required field are all `invalid_type`, as in Zod (`invalid_value` for enums). Message functions can test `Issue.Missing`.
- Text length is counted in Unicode code points, as in Zod and JSON Schema.
- An array that is longer than its maximum reports only its size.
- `Regex` uses RE2 and is not anchored.

### 7.3 Binding rules

Binding runs once per (schema, Go type) pair during finalisation and reports every mismatch.

| Schema | Allowed Go types |
|---|---|
| `String` | `string` and named string types; `[]byte` is not allowed |
| `ISODateTime`, `ISODateTimeOffset` | also `time.Time` |
| `Int` | Signed and unsigned integers. If the type is narrower than `int64`, or unsigned, `Min` and `Max` must fit it, otherwise finalisation fails |
| `Number` | `float64`; `float32` is not allowed because it changes values |
| `Bool` | `bool` and named types |
| `Array` | slices, and arrays when `Min == Max == len` |
| `Object` | structs, `map[string]V` when all fields bind to `V` |
| `Record` | `map[K]V` with a string key type |
| `Enum` | a type that holds every listed value |
| any | `any`, `json.RawMessage`; `*T` and `z.Opt[T]` where `T` is allowed |

For structs:

- Names follow the `encoding/json` rules, including embedded structs and `json:"-"`.
- **Both directions must match exactly.** Every schema field needs a struct field, and every JSON-visible struct field needs a schema field. For output this catches a leaked field at startup; for input it catches a field that would always be zero. Use `json:"-"` for deliberate exceptions.
- A nullable field must bind to a type that can be nil, or to `z.Opt`.
- An optional field without a default may bind to a non-pointer type, and absence is then the zero value. Use a pointer when the difference matters.
- On output, a required field must not be tagged `omitempty` or `omitzero`, because it could disappear. An optional field that is a pointer or `z.Opt` needs one of them unless it is nullable, because Go writes a missing value as `null` otherwise. `z.ForOutput` turns these checks on.
- Types with their own `MarshalJSON`, `UnmarshalJSON`, or text methods are opaque. They bind to any schema. If such a type refuses text that the schema accepted, that is a `custom` issue. `time.Time` is the exception above.

### 7.4 Optional, nullable, and default

Fields are required and non-null unless stated otherwise.

| Declaration | Absent | `null` | OpenAPI |
|---|---|---|---|
| `String()` | `invalid_type` | `invalid_type` | in `required` |
| `.Optional()` | accepted | `invalid_type` | not in `required` |
| `.Nullable()` | `invalid_type` | accepted as nil | in `required`, type includes `"null"` |
| `.Nullish()` | accepted | accepted as nil | not in `required`, type includes `"null"` |
| `.Default(v)` | replaced by `v` | `invalid_type` | not in `required`, has `default` |

- Defaults apply to **input only**. On output, a field with a default may be absent, and nothing is inserted.
- A default must satisfy its own schema, including refinements. `Compile` checks this. Zod does not.
- `Default` together with `Optional` is a definition error, because the default already covers absence.
- An empty string is a present value, not a missing one.
- A Go pointer cannot distinguish "absent" from "null". `z.Opt[T]` can, which `PATCH` needs.

### 7.5 Input sources

An input schema for an endpoint is an `Object` when any value comes from outside the body. Each **top-level** field has exactly one source, resolved per route at finalisation:

1. An explicit `FromPath`, `FromQuery`, `FromHeader`, or `FromBody` option of `.Input`. Sources are not part of the schema, because `z` does not know about HTTP.
2. Otherwise, path, if the route has a parameter with that name.
3. Otherwise, query for `GET`, `HEAD`, and `DELETE`; body for every other method.

Rules:

- When an input schema is declared, every route parameter must be claimed by a field, and every path field must exist in the route. Without one, use `ctx.Param`.
- A path field cannot be optional or have a default.
- Path, query, and header fields must be scalars, or (query only) arrays of scalars. Repeated keys fill an array: `?tag=a&tag=b`.
- A repeated key for a scalar field is an `invalid_type` issue ("expected number, received array"). The first value is not picked silently.
- A body member whose name belongs to a path, query, or header field is reported as `unrecognized_keys`. A client cannot use the body to override the path.
- Text is converted by the schema kind: `Int` and `Number` use JSON number syntax, so `01` and `+1` are refused and `1.0` is the integer 1. `Bool` accepts only `true` and `false`. Otherwise the issue is `invalid_type`.
- `?name=` is an empty string for `String`, and `invalid_type` for other kinds.
- When the route has at least one query-sourced field, or the default source is query, undeclared query keys are `unrecognized_keys`. `Loose` or `Strip` on the root object relaxes this. For body methods without query fields, the query string is ignored.
- Undeclared headers are never an error. `Accept`, `Content-Type`, and `Authorization` cannot be input fields.
- If no field comes from the body, the body is not read.
- A malformed query string, as reported by `url.ParseQuery`, is `malformed_query` (400).
- Non-object root input schemas (for example an `Array`) are allowed only when the whole input is the body.

### 7.6 Decoding pipeline and JSON profile

```text
 body ──limit──▶ bytes ─┐
 path / query / headers ┼─▶ validate + build canonical JSON ─▶ codec.Decode ─▶ object refinements ─▶ handler
 defaults ──────────────┘        (one pass over tokens)            into I
```

1. **Read** the body, bounded by the limit. Exceeding it is 413. Reading stops at the limit.
2. **Walk** the text alongside the compiled schema, collecting issues. The walk writes a *canonical* document: only declared names, defaults inserted, and text sources converted to JSON values. Extra members of a `Loose` object are kept, but only a map or `any` receives them. It is always written to a pooled buffer, which measured cheaper than tracking whether a copy is needed.
3. **Stop** if there are issues. The handler does not run.
4. **Decode** the canonical bytes into a new `I`.
5. **Refine** objects. A root refinement whose type is `I` reuses the decoded value; a nested one decodes its own slice of the canonical bytes.

Because decoding only ever sees names that were validated, the validator and the decoder cannot disagree about which member counts.

**Why this is necessary (verified with Go 1.27.5):**

| Input to ``struct{ Age int `json:"age"` }`` | v1 behaviour |
|---|---|
| `{"age":20,"AGE":5}` | `Age == 5`, no error |
| `{"age":20,"age":5}` | `Age == 5`, no error |
| `{"AGE":5}` with `DisallowUnknownFields` | `Age == 5`, no error |

**The JSON profile.** The default codec uses the standard library with v1 semantics (`json.DefaultOptionsV1()`) and these overrides:

| Setting | Profile | Reason |
|---|---|---|
| Member names | Case-sensitive | Closes the bypass above, including for unvalidated input |
| Duplicate names | Rejected as `malformed_json` | Same reason |
| Nil slices and maps on output | `[]` and `{}`, not `null` | A nil slice would otherwise fail a declared `Array` output schema with a 500 |

A probe confirmed that all three can be set through standard-library options. This departs from bare `encoding/json` defaults, so it needed owner approval, which was given ([Q3](#203-owner-approvals)).

A replaceable codec was planned and dropped: `z` decodes and encodes what it checks, so another codec could disagree with the check.

**Limits.** At most 100 issues are collected, then the walk stops. Nesting deeper than 128 levels is `malformed_json`. Within an object, issues are in the order of the schema's fields, whatever the order of the input; then come unknown keys, then refinements. This is Zod's order.

### 7.7 Output validation

Applies only when `.Output(schema)` is declared.

1. The handler returns without an error.
2. The value is encoded into a pooled buffer.
3. The buffer is walked with the compiled output schema. Object refinements of type `O` receive the handler's value.
4. On success, the status and the buffer are written. On failure, nothing has been written, so a clean 500 can be sent.

Validation runs on the encoded form rather than on the Go value. This way it covers custom marshalers and `omitempty`, needs no second validator, and checks exactly what the client will receive. Nothing reaches the client before validation succeeds. The brief says "before serialising the response"; the owner approved this reading ([Q6](#203-owner-approvals)).

**Cost.** One token scan proportional to the response size, plus refinements. Encoding to a buffer happens either way. Avoid the scan by omitting `.Output(...)`, or keep the documentation with `DocumentOnly()`.

### 7.8 Refinements

- As in Zod, a rule that fails does not stop the following rules, so refinements also run when, for example, a minimum length was missed. They do not run if the value or any part of it has the wrong type, because it could not be decoded.
- `Refine` returns a boolean and has one message. `SuperRefine` can report several issues with their own paths.
- The message is sent to clients.
- Refinements take no context and must not perform I/O. Checks that need a database belong in the handler.
- They must be safe for concurrent use. A panic in one is not recovered by `z`; the router handles it like any handler panic.
- They cannot be expressed in OpenAPI. See [Section 12.6](#126-constraints-that-cannot-be-represented).

### 7.9 Definition errors

Builder methods never panic. Problems are stored in the schema and returned by `Compile`, all together and with the schema path. They include: a minimum above the maximum, a negative length, an invalid pattern, an empty or duplicate enum, a duplicate field name, a nil schema (such as a package variable that is not initialized yet), an unknown name in `Pick` or `Omit`, changing the fields of an object that has refinements, and a `Lazy` schema that never reaches another schema.

### 7.10 Concurrency

Schemas are immutable: every builder method returns a copy. Compiled validators are read-only and safe for concurrent use. Compilation is cached per (schema, type, direction) for the lifetime of the router.

### 7.11 Schemas from structs

`z.For` reads the fields of a struct, so that only rules have to be written:

```go
var CreateUserSchema = z.For(func(u *CreateUser, r *z.Rules) {
	r.String(&u.Name).Min(2, "Name is too short")
	r.Int(&u.Age).Min(18, "You must be 18 or older")
	r.Field(&u.Email, z.Email("Enter a valid email address"))
	r.Field(&u.Address, AddressSchema)
})

var AddressSchema = z.For[Address]() // no rules beyond the types
```

The result is an ordinary `*z.ObjectSchema` with the fields in the order of the struct. All methods of objects work, and procedures, OpenAPI, and `Compile` do not distinguish it from one made with `Object`.

| Go type | Schema without a rule |
|---|---|
| `string` and types based on it | `String()` |
| `bool`, `float64` | `Bool()`, `Number()` |
| `int`, `int64` | `Int()` |
| `int8` to `int32`, `uint8` to `uint32` | whole number in the range of the type |
| `uint`, `uint64` | whole number from 0 to the largest safe integer |
| `time.Time` | `ISODateTimeOffset()` |
| `[]E`, `map[string]E` | `Array` or `Record` of the schema of `E` |
| `any`, `jsontext.Value` | `Any()` |
| a struct, or a list or map of structs | error: give it a schema with `r.Field` |
| a list or map of pointers or `z.Opt` | error, because the type does not say whether `null` is allowed inside: give it a schema with `r.Field` |
| anything else, such as `float32`, `[]byte`, or a type with its own JSON form | error: give it a schema with `r.Field`, or change the type if no schema fits it |

Names come from the `json` tag. Fields tagged `json:"-"` and unexported fields are skipped. Embedded structs are flattened as `encoding/json` does.

| Field | May be missing | May be null |
|---|---|---|
| `T` | no | no |
| `*T` or `z.Opt[T]` | yes | no |
| `*T` or `z.Opt[T]` with `.Nullable()` | yes | yes |
| any of these with `.Default(v)` | yes, `v` is used | as above |

A field that must be present but may be null needs `Extend` with a `z.Field`.

**Decisions**

- A nested struct needs a line. Otherwise its types would be checked, but the rules of a schema that exists for it would silently not apply.
- Only the four basic kinds have methods of their own. Formats, enums, and containers use `r.Field` with the existing constructors.
- An optional type of one's own, such as `*Role`, also uses `r.Field`, because a type constraint cannot describe it.
- `For` calls the function once with an empty struct and recognises fields by their address, with reflection and without `unsafe`. Rules for an embedded struct can therefore be shared as a function: `baseRules(&u.Base, r)`.

**Mistakes**

| Mistake | Found by |
|---|---|
| Misspelled field, or `r.Int` on text | Compiler |
| A pointer that is not a field of this struct | `Compile` |
| Two sets of rules for a field | `Compile` |
| A chain that continues from an earlier step, which would lose the rules after it | `Compile` |
| A schema that does not fit the type of the field | `Compile` |

---

## 8. Optional Zog Adapter

### 8.1 Position

**Implemented.** The core has the boundary, `ExternalSchema`. The adapter is the module `github.com/RajaARK99/goflow/adapters/zog`, package `zogadapter`, with its own `go.mod`. A user who never imports it never downloads zog.

The adapter's `go.mod` names the version of the core that it needs. Its `replace` directive only has an effect inside this repository. `RELEASING.md` describes the order of a release.

### 8.2 The boundary

<!-- api -->
```go
// ExternalSchema connects a schema of another library to procedures. It must
// be safe for concurrent use. Data that does not satisfy the schema is
// reported as a *z.Error. Any other error is an internal failure.
type ExternalSchema interface {
	// Bind is called while the router is finalized. It reports whether values
	// that the schema accepts can be stored in a t.
	Bind(t reflect.Type) error
	// DecodeJSON checks valid JSON and stores the result in dst.
	DecodeJSON(data []byte, dst any) error
	// CheckJSON checks the JSON form of a result.
	CheckJSON(data []byte) error
	// JSONSchema returns the schema in draft 2020-12, and describes what that
	// cannot express.
	JSONSchema() (schema json.RawMessage, limitations []string, err error)
}

func (b ProcedureBuilder) InputExternal(s ExternalSchema, opts ...InputOption) ProcedureBuilder
func (b ProcedureBuilder) OutputExternal(s ExternalSchema, opts ...OutputOption) ProcedureBuilder
```

Goflow cannot see the fields of an external schema. Therefore:

- An external schema is the whole input or output, not a field of a Goflow object.
- Path parameters are always input. For `GET`, `HEAD`, and `DELETE`, so is every query key; for other methods, the JSON body and the query keys named by `FromQuery`.
- Values from outside the body are passed as JSON text, and as an array if a query key is repeated. The library converts them.
- The body and the query cannot replace a path parameter or a header; an attempt is reported as `unrecognized_keys`.
- Whether other unknown fields are refused is up to the library.
- Duplicate names and malformed JSON are refused before the library sees the data.
- In OpenAPI, definitions of the external schema become components named after the operation, such as `createUserInput.Address`.

### 8.3 Using zog schemas

<!-- example: zogapp/main.go zog -->
```go
package main

import (
	"log"

	z "github.com/Oudwins/zog"

	"github.com/RajaARK99/goflow"
	zogadapter "github.com/RajaARK99/goflow/adapters/zog"
)

type SignupInput struct {
	Email string `json:"email"`
	Age   int    `json:"age"`
}

type SignupOutput struct {
	Accepted bool `json:"accepted"`
}

var signupSchema = z.Struct(z.Shape{
	"Email": z.String().Email().Required(),
	"Age":   z.Int().GTE(18).Required(),
}).Strict()

var signup = goflow.Procedure().
	InputExternal(zogadapter.Struct[SignupInput](signupSchema)).
	Handler(func(ctx *goflow.Context, in SignupInput) (SignupOutput, error) {
		return SignupOutput{Accepted: true}, nil
	})

func main() {
	api := goflow.New()
	api.POST("/signup", signup)
	if err := api.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
```

The adapter has one constructor for zog v0.24.0:

<!-- zogapi -->
```go
// Struct adapts a zog struct schema. T is the Go model: Bind checks it
// against the handler type, and it supplies names and types for JSON Schema.
func Struct[T any](s *z.StructSchema) goflow.ExternalSchema
```

zog's main branch splits this type into `StructSchema[T]` and `DynamicStructSchema`. When that is released, a new adapter version changes the parameter type and adds a second constructor.

- **Validation is reused, not translated.** Input and output both go through zog's own `Parse`. Output is parsed in its encoded form, because `Validate` cannot tell zero values from missing ones and may change the value.
- **OpenAPI is translated** through `EXPERIMENTAL_TO_ZSS[T]` and zog's ZSS-to-JSON-Schema converter.
- **Issues are mapped**: zog's path is kept, its code is prefixed (`zog.min`), and its message becomes `message`. They are sorted by path, because zog reports them in random order.
- **Two defects of zog v0.24.0 are worked around.** It ignores `json` tags below the first level, so the adapter names nested values itself. Its JSON reader turns numbers into `float64`, so the adapter reads whole numbers exactly.

### 8.4 Unsupported and lossy mappings

| zog behaviour | Effect | Handling |
|---|---|---|
| Not strict unless `.Strict()`, at every level | Unknown fields are ignored, unlike in Goflow | Limitation reported for each object |
| Converts input: `"20"` and even `20.7` become `20` | Accepts more than the document says | Limitation reported |
| `z.Int()` converts to `type: number` | Imprecise documentation | Corrected to `integer` from the Go type |
| Custom tests and some built-in ones (`prefix`, `suffix`, `contained`, …) are left out of the conversion | Documentation too permissive | Limitation reported |
| Transforms and preprocessors | Output differs from input | Limitation reported |
| Pattern flags such as `(?i)` | Not valid ECMA-262 | `x-goflow-pattern` instead ([Section 12.6](#126-constraints-that-cannot-be-represented)) |
| ZSS is experimental, and the adapter uses the package `pkgs/internals` | A zog release can break the adapter | The version is pinned; tests cover both |

### 8.5 Licensing and copying

zog is MIT-licensed, which permits dependency and redistribution with the notice. No zog code is copied or forked; there is no reason to. The custom library must be written independently.

### 8.6 Architecture comparison

| | Custom library in core (**chosen**) | Optional zog adapter (**chosen as an extra**) | zog mandatory in core (comparison only) |
|---|---|---|---|
| Dependencies | None | Only for users of the adapter | zog and its requirements for everyone |
| Developer experience | One consistent API; strict by default | Familiar to zog users; two sets of defaults to remember | One API, but zog's defaults (optional, lenient) contradict confirmed decisions |
| Type safety | Handler at compile time, schema at startup | Handler at compile time; zog checks the destination at run time | As zog |
| Runtime cost | One token walk, then decode. To be measured | zog's `Parse` works on a `map[string]any`; its docs call `Parse` slower than `Validate` | As the adapter |
| OpenAPI | Exact and under Goflow's control | Depends on experimental ZSS; lossy | Same risk, for every user |
| Extensibility | Full | Limited to zog's exported surface | Limited |
| Maintenance | Goflow maintains a validator: the largest ongoing cost of this choice | Track zog releases in one small module | zog's breaking changes (two in its last two minor releases) become Goflow's |

---
## 9. Routing Architecture and Lifecycle

### 9.1 Lifecycle

```text
 New ──▶ register routes, groups, middleware ──▶ Finalize ──▶ serve (read-only)
              mutable, guarded by a mutex          │
                                                   ├─ 1 resolve groups: prefixes and middleware
                                                   ├─ 2 parse patterns, detect conflicts
                                                   ├─ 3 resolve input sources, compile and bind schemas
                                                   ├─ 4 compose middleware chains
                                                   ├─ 5 build one tree per method
                                                   ├─ 6 generate OpenAPI
                                                   └─ 7 publish the table with one atomic store
```

- `Finalize` collects errors from all steps it can reach and joins them with `errors.Join`.
- `ServeHTTP` loads the table through an `atomic.Pointer`. If it is nil, the slow path takes the registration mutex and calls `Finalize`.
- `Run` calls `Finalize`, returns its error without listening, and otherwise serves until an interrupt or `SIGTERM`. Running requests then have 10 seconds to finish. It limits the time for request headers (5 s) and idle connections (60 s), but not for responses, because that would also end long downloads and streams. `WithBodyTimeout` limits the time for bodies.
- `http.ListenAndServe(":8080", api)` also works without an explicit call. **Code that does not use `Run` should still call `Finalize`**, because otherwise a configuration error shows up as 500 responses rather than a failed start.
- After a successful `Finalize`, registration methods panic with an error wrapping `ErrFinalized`. A panic is appropriate: it is a programming error, and these methods return nothing.
- After a failed `Finalize` the router is also frozen. The error is permanent.
- The published table is never modified. All of its slices and maps are private to it.

### 9.2 Alternatives considered

| Option | For | Against |
|---|---|---|
| **Own radix tree per method (recommended)** | `:id` syntax as requested; full control of 404/405, decoding, and conflicts; parameters stored without a map | Code to write and fuzz |
| Wrap `http.ServeMux` | No router to maintain; proven precedence | `{id}` syntax needs translation; it redirects unclean paths; 404 and 405 are plain text and need interception; conflicts panic one at a time |
| Hash map for static routes in front of the tree | Possibly faster for static paths | A second lookup structure. Add only if a benchmark shows a benefit |
| First-match list (Fiber's model) | Simple | Order-dependent; linear |
| bunrouter as a dependency | Exists today | Violates the zero-dependency decision |

If the owner prefers less code over syntax and envelope control, `ServeMux` is a credible fallback behind the same internal interface.

### 9.3 Pattern syntax

| Segment | Meaning | Example |
|---|---|---|
| literal | Exact, case-sensitive match | `/users` |
| `:name` | Exactly one non-empty segment | `/users/:id` |
| `*name` | One or more remaining segments; last segment only | `/files/*path` |

- A pattern starts with `/`. Empty segments, `.`, and `..` are errors.
- Names match `[A-Za-z_][A-Za-z0-9_]*` and are unique within a pattern.
- A parameter is a whole segment. `/:id.json` and `/:a-:b` are errors in the MVP.
- `*name` does not match an empty remainder: `/files/*path` matches neither `/files` nor `/files/`.
- `?`, `#`, `{`, `}`, and `%` are errors in literals. Non-ASCII literals are written decoded.
- There is no regular-expression or type constraint on parameters. The input schema does that job, and its failures are 422 rather than 404.

**Group composition.** The full pattern is the concatenation of prefixes and the route path. A prefix must start with `/` and must not end with `/`; `""` is allowed for a group that only adds middleware. The path `"/"` or `""` inside a group with a non-empty prefix means the prefix itself. Parameters are allowed in prefixes. A route path that ends with `/` is otherwise literal: `/a` and `/a/` are different routes, and both may exist.

### 9.4 Conflicts

| Situation | Result |
|---|---|
| Same method, same pattern | Error |
| Same shape, different names, any methods: `GET /u/:id` and `DELETE /u/:name` | Error; OpenAPI treats them as identical paths |
| Different names below a shared position: `/u/:id` and `/u/:user/posts` | Allowed; names are stored per route. A `parameter_name_mismatch` diagnostic is emitted |
| `/a/:x` and `/a/b` | Allowed; static wins |
| `/a/:x/c` and `/a/b/:y` | Allowed. `/a/b/c` matches `/a/b/:y`, because the comparison is made segment by segment from the left |

`ServeMux` rejects the last case as ambiguous. Goflow resolves it with the leftmost-segment rule, which is deterministic and does not depend on order.

### 9.5 Path normalisation and decoding

`net/http` keeps the client's spelling in `URL.RawPath` only when it differs from the default encoding (verified).

1. If `RawPath` is empty and `Path` contains no `%`, match `Path` directly. This is the common case and does not allocate.
2. Otherwise take `URL.EscapedPath()`, split it at `/`, decode each segment once, and re-encode only `%` and `/`. Match that form.
3. Decode a parameter value again only if it still contains `%`.

An encoded slash therefore never splits a segment, `/%75sers` equals `/users`, and nothing is decoded twice.

**Rejected as 404:** empty segments (`//`), and segments equal to `.` or `..` after decoding. They are not cleaned or redirected. This way a wildcard value never contains a dot segment, although a handler that maps it to files should still use `os.Root`. Invalid escapes never reach Goflow; `net/http` answers 400.

### 9.6 Matching

Each method has its own tree of nodes. A node has a literal prefix, children indexed by first byte, an optional parameter child, and an optional wildcard route.

At each node, try in order: the literal child, the parameter child, the wildcard. If a branch fails, return to the next alternative. Parameter values are recorded as string slices of the path in an array inside the `Context` sized for 8 parameters; routes with more use a heap slice.

**Worst case.** Each tree node is reached by one path from the root, so a lookup visits every node at most once, even with full backtracking. The route set is fixed by the developer, so a client cannot grow this bound. Fuzz tests compare the tree against a naive reference matcher.

### 9.7 Method dispatch

1. Look up the request method's tree. If it matches, run that route.
2. For `HEAD`, try the `GET` tree.
3. Otherwise check the other trees. If none matches, 404.
4. If some match and the method is `OPTIONS`: 204 with `Allow`. Otherwise 405 with `Allow`.

Step 3 costs more than a hit, but it happens only on failing requests. `net/http` discards the body of a `HEAD` response; Goflow also skips writing it, so recorders in tests behave the same. `OPTIONS *` is handled by `http.Server` and does not reach the router by default.

---

## 10. Middleware and Context

### 10.1 Order

```text
request ─▶ global ─▶ group (outer to inner) ─▶ route ─▶ procedure ─▶ decode + validate ─▶ handler
response ◀─ global ◀─ group (inner to outer) ◀─ route ◀─ procedure ◀─ validate + write  ◀──┘
```

- Within a level, middleware runs in the order it was passed, first is outermost.
- `Use` applies to every route of the group, including those registered before the call. Fiber applies handlers in declaration order, and bunrouter's groups copy their middleware at creation. Both make it possible to register a route above its auth middleware by accident; Goflow removes that failure mode.
- Procedure middleware runs **before** decoding, so authentication and limits apply before a body is read. Middleware that needs decoded input is not in the MVP; put that logic in the handler.
- For unmatched requests, global middleware wraps the 404, 405, or `OPTIONS` response.

### 10.2 Rules

| Topic | Rule |
|---|---|
| Short circuit | Do not call `next`. Either write a response and return nil, or return an error |
| Returning nil without writing | The response is 204, and a `no_response` warning is logged |
| Errors | `next` returns the inner error. A layer may return it, replace it, or handle it by writing a response and returning nil |
| Error rendering | Happens once, outside all Goflow middleware. A layer that needs the final status for logging can call `errors.As` for `*Error`, or read `ctx.Status()` if already committed |
| Response headers | Set them before calling `next`. A procedure commits its response in the innermost layer, so headers set afterwards have no effect |
| Direct writes | Allowed through `ctx.Writer()` or the helpers. A second helper call after commit returns an error and writes nothing |
| Calling `next` twice | Not supported. The second response cannot be written and produces an error |
| Panics | Unwind through all layers, so `defer` works. Recovered at the router boundary |
| Goroutines | Must not use `*Context` after the handler returns |

**`WrapHTTP`.** The standard middleware sees ordinary `http.Handler` semantics. Three points need documenting:

- The `*Context` travels through a request-context value, which costs allocations that native middleware does not have.
- If the inner layers return an error with nothing written, the bridge renders it **inside** the standard middleware, so that compression or access logging sees the real response. The error is still returned outward, marked as handled, so it is neither rendered nor reported twice.
- `http.TimeoutHandler` runs its inner handler in another goroutine and may return first. It must wrap the whole router, not be passed to `WrapHTTP`.

### 10.3 Context lifetime and concurrency

- One `Context` is allocated per request. It is **not pooled**: reuse turns a retained pointer into another user's data, a hazard Fiber documents for its own context. Scratch buffers inside the framework are pooled, since they never escape.
- It is valid until the handler returns. Later reads of parameters return correct values, but writing a response is an error.
- It is not safe for concurrent use. To start work in a goroutine, copy the values and pass `ctx.Context()`. Use `context.WithoutCancel` for work that must outlive the request.
- `Context` deliberately does **not** implement `context.Context`. Passing the framework object to a database driver would extend its lifetime invisibly.

**Relationship to `http.Request.Context()`.** `ctx.Context()` is `ctx.Request().Context()`. `SetContext` replaces the request with `r.WithContext(c)`. There is one context, so cancellation, deadlines, and standard-library values always agree.

### 10.4 Request-scoped values

`Key[T]` gives typed access without assertions. Keys are compared by pointer identity; the name is for debugging. Values live in a small slice on the `Context`, so `Set` normally costs no more than boxing the value.

These values are visible to Goflow code only. A value that code without access to `*Context` needs, such as a trace ID for a database driver, belongs in `SetContext(context.WithValue(...))`.

An authenticated identity is an ordinary typed value; see `principalKey` in [Section 5.9](#59-example-a-complete-service). Goflow defines no user type.

### 10.5 Response writer

`ctx.Writer()` returns a thin wrapper that records the status and whether the response is committed. It implements `Unwrap`, so `http.ResponseController` reaches optional features. It does not itself claim `http.Flusher` or `http.Hijacker`. Informational 1xx statuses do not count as committed.

`JSON` encodes to a buffer first, so an encoding failure still yields a clean 500. Write errors are returned, but normally mean the client has gone.

---

## 11. Error Handling

### 11.1 Pipeline

```text
error or panic ─▶ resolve to *Error ─▶ error hook + log ─▶ committed? ──no──▶ error handler writes the envelope
                                                             └──yes─▶ stop; connection state is left alone
```

**Resolution**, first match wins:

1. Cancellation or timeout, as defined in [Section 11.4](#114-special-cases).
2. The configured mapper returns a non-nil `*Error`.
3. `errors.As` finds a `*Error` in the chain.
4. Anything else becomes 500 `internal`, with the original as the cause.

An `*Error` with a status outside 400–599 or an empty code is a programming mistake: it resolves to 500 `internal`.

### 11.2 Response envelope

Goflow uses RFC 9457 `application/problem+json`. It is a published standard, its own example uses the same 422 shape, and extension members are allowed.

| Member | Content |
|---|---|
| `type` | Omitted, which RFC 9457 defines as `about:blank`. A custom error handler may set it |
| `title` | The standard text of the status |
| `status` | The HTTP status |
| `detail` | `Error.Message` |
| `code` | Stable machine-readable code (extension) |
| `details` | `Error.Details`, if set (extension) |
| `errors` | Validation issues, if any (extension) |

**Validation failure**, 422:

```json
{
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "The request is not valid.",
  "code": "validation_failed",
  "errors": [
    {"in": "body", "code": "too_small", "path": ["name"], "message": "Name is too short", "origin": "string", "minimum": 2, "inclusive": true},
    {"in": "body", "code": "invalid_type", "path": ["email"], "message": "Invalid input: expected string, received undefined", "expected": "string"},
    {"in": "body", "code": "unrecognized_keys", "path": [], "message": "Unrecognized key: \"nickname\"", "keys": ["nickname"]}
  ]
}
```

**Application error**, 404:

```json
{"title": "Not Found", "status": 404, "detail": "User not found", "code": "user_not_found"}
```

**Unknown error, panic, or output validation failure**, 500:

```json
{"title": "Internal Server Error", "status": 500, "detail": "An internal error occurred.", "code": "internal"}
```

An issue has the form that Zod gives it, plus `in`, which is `body`, `path`, `query`, or `header`. For non-body sources the path is the parameter name as the client sends it. An issue about the input as a whole has no `in` if no field comes from the body. Received values are never echoed, because they may be secrets.

`title` comes from `http.StatusText`, which returns "Unprocessable Entity" for 422, although RFC 9110 renamed it "Unprocessable Content". Clients must use `code`.

### 11.3 Status and code table

These codes are part of the compatibility promise. New ones may be added; existing ones do not change meaning.

| Situation | Status | Code |
|---|---|---|
| Invalid JSON, duplicate names, trailing data, too deep | 400 | `malformed_json` |
| Unparseable query string | 400 | `malformed_query` |
| Empty body where one is required | 400 | `body_required` |
| Body could not be read | 400 | `body_read_failed` |
| No route | 404 | `not_found` |
| Method not registered | 405 | `method_not_allowed` |
| Body over the limit | 413 | `body_too_large` |
| Not JSON | 415 | `unsupported_media_type` |
| Schema validation failed | 422 | `validation_failed` |
| Decoding into an unvalidated Go type failed on a value | 422 | `validation_failed`, issue `invalid_type` |
| Unknown error, panic, output contract violation, encoding failure | 500 | `internal` |
| Request deadline exceeded | 503 | `timeout` |

422 follows RFC 9110: the content type is understood and the syntax is correct, but the content cannot be processed. The split tells a client whether its serialiser or its data is wrong.

### 11.4 Special cases

| Case | Behaviour |
|---|---|
| Client disconnected: the context `http.Server` originally supplied is cancelled. The router keeps that context, because middleware may replace it and cancel its own | Nothing is written. Logged at debug level. The hook runs |
| Request deadline exceeded: the error matches `context.DeadlineExceeded` and so does `ctx.Context().Err()` | 503 `timeout` if uncommitted, the status `http.TimeoutHandler` also uses |
| A deadline of the handler's own downstream call expired, request still live | Not special: 500 unless mapped |
| Error after commit | Nothing more is written. Logged with `committed=true`. The client may see a complete-looking 200; this is inherent to HTTP. Procedures avoid it because they buffer; raw handlers can panic with `http.ErrAbortHandler` to break the connection |
| Panic before commit | 500, with the stack to the hook and log |
| Panic after commit | As "error after commit", then re-panic `http.ErrAbortHandler` so the client sees a broken response rather than a truncated valid one |
| `http.ErrAbortHandler` | Re-panicked untouched |
| Panic in the hook, mapper, or error handler | Recovered; a minimal static 500 is written if possible |
| Panic in a goroutine started by the application | Cannot be recovered by any framework. Document it |

### 11.5 Logging

Each error is handled once. The router logs it through `slog`: 5xx at error level, 4xx at debug, with stable messages and attributes `code`, `status`, `method`, `route`, `error`, and for output failures `issues`. The route **pattern** is logged, not the raw path. Request bodies and header values are never logged by the framework.

`WithErrorHook` runs in addition and is meant for metrics and error trackers. It cannot change the response. `WithErrorHandler` replaces the writing step only; it receives an already resolved public `*Error`, so a custom envelope cannot leak the cause by accident. If a custom envelope is used, the generated `Problem` component no longer describes it; this produces a diagnostic.

---

## 12. OpenAPI Generation

### 12.1 Version

**OpenAPI 3.2.1**, verified on 2026-12-30 as the latest release on the OpenAPI Initiative's publications page and GitHub. The document has `"openapi": "3.2.1"`. `jsonSchemaDialect` is omitted, since the default is correct.

The version is a constant in the generator. Moving to a later 3.x release is a minor version of Goflow.

### 12.2 Mapping

| Goflow | OpenAPI |
|---|---|
| `/users/:id` | `/users/{id}` |
| `/files/*path` | `/files/{path}`, with `x-goflow-wildcard: true` and a diagnostic, because a template value cannot contain `/` |
| Standard methods, `QUERY` | Fixed fields, `query` |
| Other methods | `additionalOperations` |
| Implied `HEAD` and `OPTIONS` | Not listed |
| Path field | Parameter `in: path`, `required: true` |
| Query field | Parameter `in: query`; arrays use `style: form`, `explode: true` |
| Header field | Parameter `in: header`, with the header's name |
| Body fields | `requestBody` with `application/json`; `required` is true unless every body field may be absent |
| `.Output(schema)` | Response at the success status |
| No output schema | Response with a description and an empty media type schema; `missing_output_schema` diagnostic |
| `None` output | 204 without content |
| Schema with a `Meta` ID | `components.schemas` and `$ref` |

`Accept`, `Content-Type`, and `Authorization` are not allowed as header fields: OpenAPI ignores header parameters with those names.

**Schema keywords**

| Goflow | JSON Schema 2020-12 |
|---|---|
| `String` `Min`/`Max`/`Regex` | `minLength`/`maxLength`/`pattern`; several patterns become `allOf` |
| `StartsWith`/`EndsWith`/`Includes` | `pattern` with the text escaped |
| `Enum`, `Literal` | `enum`, `const` |
| `Record` | `additionalProperties`, `propertyNames` |
| `Int`, `Int64` | `type: integer`, `format: int64`; `Int` also has its limits |
| `Int32` | `type: integer`, `format: int32` |
| `Number` | `type: number`, `format: double` |
| `Min`/`Max` on numbers | `minimum`/`maximum` |
| `Gt`/`Lt` | `exclusiveMinimum`/`exclusiveMaximum` |
| `MultipleOf` | `multipleOf` |
| `Array` `Min`/`Max` | `minItems`/`maxItems` |
| Strict object | `additionalProperties: false` |
| `Loose`, `Strip` | keyword omitted |
| `Default`, `Meta` | `default`, `title`, `description`, `examples`, `deprecated` |

### 12.3 Names, references, and collisions

- Only schemas with a `Meta` ID become components. Others are inlined. Goflow does not invent names from Go types, because a refactoring would then change the public document.
- `Optional`, `Nullable`, and `Default` describe a **use** of a schema. Applied after `Meta`, they do not change the component; they appear beside the `$ref`, which JSON Schema 2020-12 allows. So `RoleSchema.Default("member")` still refers to `Role`.
- Adding a **rule** after `Meta` makes a different schema with the same name, which is a collision. Give it a new name.
- Two structurally identical schemas may share a name. Two different ones are a finalisation error listing both routes.
- `Extend`, `Pick`, `Omit`, and `Partial` clear the ID.
- When a named input object also has path, query, or header fields, its body part gets the name plus `Body`.
- `Problem` and `Issue` are reserved for error responses.
- Names must match `^[a-zA-Z0-9._-]+$`, as OpenAPI requires.

### 12.4 Optional, nullable, enum, and recursion

- Optional affects `required` only.
- Nullable adds `"null"` to `type`. For an enum, `null` is also added to `enum`; otherwise null would be rejected. For a reference: `{"anyOf": [{"$ref": "…"}, {"type": "null"}]}`.
- `Lazy` always emits a `$ref`, so its target must have an ID.

### 12.5 Operations, errors, and security

- **`operationId`**: explicit, or derived from method and path (`GET /users/:id` becomes `getUsersById`). A duplicate is a finalisation error. The document recommends explicit IDs, because derived ones change with the path.
- **Tags** are emitted in first-use order.
- **Standard errors** are added only where they can happen: 400, 413, and 415 with a JSON body; 422 with an input schema; 400 for query input; 500 always, through `default`. All reference `Problem`.
- **`.Errors(...)`** adds application errors, grouped by status, with their codes as an enum. A returned `*Error` that was not declared still works. In the MVP this is documentation, not a runtime check.
- **Security** is documentation only and enforces nothing. `Security("a", "b")` means either scheme is enough. Without a `Security` call, the operation inherits the global default; `Security()` with no arguments marks the operation public. An undeclared scheme name is a finalisation error.
- **Raw handlers** appear with their path parameters, a `default` response without a schema, and a `missing_metadata` diagnostic. `Hidden()` leaves a route out.

### 12.6 Constraints that cannot be represented

| Rule | In the document | Diagnostic |
|---|---|---|
| `Refine`, `SuperRefine` | `x-goflow-refinements` with the messages, or `true` where there is none | `unrepresentable_refinement` |
| `Trim`, `ToLowerCase`, `ToUpperCase` | `x-goflow-transforms` | `transform` |
| `Regex` using RE2-only syntax (`(?i)`, `\A`, `\z`, `(?P<n>…)`, `\Q…\E`, `[[:alpha:]]`) | `x-goflow-pattern` instead of `pattern` | `unrepresentable_pattern` |
| Wildcard path values | `x-goflow-wildcard` | `wildcard_path` |
| Exact behaviour of `Email`, `URL`, and the ISO formats | `format`, which is an annotation | None; documented exception |
| External schema limitations | `x-goflow-limitations` | `external_limitation` |

Diagnostics are available from `Diagnostics()` and logged once at finalisation. `Strict: true` turns them into errors, for teams that publish the document as a contract.

### 12.7 Output

Generated once during finalisation, marshalled deterministically (paths and components sorted, properties in declaration order), and cached with a strong `ETag`. The endpoint is a normal `GET` route: global middleware applies, it is hidden from the document, and it conflicts with other routes like any other. To protect or relocate it, leave `Path` empty and serve the bytes from `OpenAPI()`.

If generation fails, finalisation fails. A router never serves a broken document.

**Excerpt for `POST /users`**

```json
{
  "openapi": "3.2.1",
  "info": {"title": "Users API", "version": "1.0.0"},
  "paths": {
    "/users": {
      "post": {
        "operationId": "postUsers",
        "security": [{"bearerAuth": []}],
        "requestBody": {
          "required": true,
          "content": {"application/json": {"schema": {"$ref": "#/components/schemas/CreateUser"}}}
        },
        "responses": {
          "201": {"description": "Created", "content": {"application/json": {}}},
          "401": {"description": "Authentication required", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem", "properties": {"code": {"enum": ["unauthorized"]}}}}}},
          "422": {"description": "Unprocessable Entity", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem", "properties": {"code": {"enum": ["validation_failed"]}}}}}},
          "default": {"description": "Error", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem"}}}}
        }
      }
    }
  },
  "components": {
    "schemas": {
      "CreateUser": {
        "type": "object",
        "additionalProperties": false,
        "required": ["name", "email"],
        "properties": {
          "name": {
            "type": "string", "minLength": 2, "maxLength": 100,
            "x-goflow-transforms": ["trim"]
          },
          "email": {"type": "string", "format": "email"},
          "age": {"type": "integer", "format": "int64", "minimum": 18, "maximum": 150},
          "role": {"$ref": "#/components/schemas/Role", "default": "member"}
        }
      },
      "Role": {"type": "string", "enum": ["admin", "member"]}
    }
  }
}
```

The excerpt omits the 400, 413, and 415 responses, `securitySchemes`, and the `Problem` and `Issue` components.

---

## 13. Scalar and Swagger Integration

Goflow serves the JSON document and nothing else. A documentation page is a static file the application owns, or a hosted service.

### 13.1 Scalar

```html
<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>API Reference</title>
  </head>
  <body>
    <div id="app"></div>
    <script
      src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.89.0/dist/browser/standalone.js"
      integrity="sha384-xe2T/vWpnA8/GyHv6E94/qAF/Ajwj9UzVI2Q5fRon0voFzu5RRIIc+3+XDsFp5zB"
      crossorigin="anonymous"></script>
    <script>
      Scalar.createApiReference('#app', { url: '/openapi.json' })
    </script>
  </body>
</html>
```

Scalar's own example sets `proxyUrl: 'https://proxy.scalar.com'` to avoid CORS problems. That routes try-it requests, including credentials, through a third party. Omit it, or run your own proxy.

### 13.2 Swagger UI

```html
<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>API Reference</title>
    <link
      rel="stylesheet"
      href="https://unpkg.com/swagger-ui-dist@5.36.0/swagger-ui.css"
      integrity="sha384-z/AtSaOHGn5MJ5auAHXUypohywlIWLBZo1jeGmhdpVIbCnFhxAH92cwdV41oyINc"
      crossorigin="anonymous" />
  </head>
  <body>
    <div id="swagger-ui"></div>
    <script
      src="https://unpkg.com/swagger-ui-dist@5.36.0/swagger-ui-bundle.js"
      integrity="sha384-fUpRgC19yPykTqzdrUbdAg8NTiu16NEKf9U12J+IJWCg8/1mEI8f2+PEIz60Wyd+"
      crossorigin="anonymous"></script>
    <script>
      window.ui = SwaggerUIBundle({ url: '/openapi.json', dom_id: '#swagger-ui' })
    </script>
  </body>
</html>
```

Use v5.32.0 or later, the first listed with OpenAPI 3.2 support. The versions and hashes above were current on 2026-12-30 and were computed from the served files; update both together. Both pages were checked in a browser on 2026-12-31.

### 13.3 Serving the page from the application

<!-- example: docsui/main.go -->
```go
package main

import (
	_ "embed"
	"log"
	"net/http"

	"github.com/RajaARK99/goflow"
)

//go:embed reference.html
var referencePage []byte // the application's own copy of 13.1 or 13.2

func main() {
	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path:    "/openapi.json",
		Title:   "Users API",
		Version: "1.0.0",
	}))
	api.GET("/docs", func(ctx *goflow.Context) error {
		return ctx.Bytes(http.StatusOK, "text/html; charset=utf-8", referencePage)
	}, goflow.Hidden())

	if err := api.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
```

### 13.4 Origins, CORS, and exposure

| Setup | What is needed |
|---|---|
| Page and API on one origin (recommended) | Nothing |
| Page elsewhere, reading only the document | `Access-Control-Allow-Origin` on `/openapi.json` |
| Page elsewhere, with try-it requests | CORS on every endpoint, including preflight for `Authorization` and `Content-Type: application/json` |

`WithCORS` provides them. It also answers preflight `OPTIONS` requests. With a Content Security Policy, allow the CDN origin and the inline script.

The document describes the whole API surface. It is not served unless `Path` is set; whether it is public is the application's decision.

---
## 14. Performance and Benchmark Plan

> No benchmark has been run, and no result is claimed. The targets are approved as **initial goals** ([Q5](#203-owner-approvals)), to be revisited after step 3 of the implementation.

### 14.1 Hot path rules

- One atomic load to reach the route table. No mutex, no map write.
- Middleware chains, validators, and binding plans are built during finalisation.
- No reflection in routing or validation. The standard JSON decoder uses reflection internally; that is accepted.
- Buffers come from a pool and are dropped above 64 KiB, so one large request does not pin memory.
- Issues are allocated only when validation fails.
- Query strings are parsed on first use.

### 14.2 Targets

Allocation targets are stable across machines and suit CI. Time targets are mostly **ratios measured in the same run**, since absolute numbers depend on hardware. The owner approved these values on 2026-12-31, after the first measurements; [Section 14.6](#146-first-results) has the original ones.

| Benchmark | Initial target |
|---|---|
| Static route, 1 and 500 routes; one and five parameters | ≤ 1 alloc/op; at most 250 ns more than bunrouter |
| Same routes against `ServeMux` | ≤ 1.25× `ServeMux` |
| Each extra native middleware | 0 allocs/op |
| `WrapHTTP` middleware | ≤ 4 allocs/op per layer |
| Valid 1 KB input: validate and decode | ≤ 2.0× `json.Unmarshal` alone; ≤ 3 extra allocs/op |
| Valid 1 KB output with `.Output` | ≤ 2.75× the same endpoint without it; ≤ 1 extra alloc/op |
| Endpoint without `.Output` | Within noise of an equivalent raw handler using `ctx.JSON` |
| End to end, 1 KB in and out, both schemas | Against a hand-written `net/http` handler with `encoding/json` over loopback: ≤ 1.25× the median latency with one connection, and ≥ 80% of the throughput with 64 and 256 |

If a target is missed, first check it against the correctness rules in this document. The rule wins, and the target is renegotiated with data.

### 14.3 Baselines

| Baseline | Used for |
|---|---|
| Minimal `http.HandlerFunc` | Lower bound for framework overhead |
| `http.ServeMux` | Static and parameterised routing |
| bunrouter v1.0.23, chi v5.5.0 | Routing and middleware |
| Fiber v3.8.0 | End to end over loopback TCP |

Fiber runs on fasthttp, not `net/http`. An in-process comparison through `httptest` would measure an adapter. Compare it only over real connections with the same load generator, and state that the result includes the HTTP server. Fiber parameters are not safe to keep by default; publish results for its default mode and with `Immutable` enabled.

Each baseline must do equivalent work. A routing benchmark that skips parameter decoding, or a JSON benchmark that skips unknown-field rejection, must say so next to the number.

### 14.4 Matrix

| Dimension | Values |
|---|---|
| Route count | 1, 50, 500; plus a GitHub-API-shaped set |
| Payload | 100 B, 1 KB, 10 KB, 100 KB |
| Input | valid; first field invalid; 100 unknown fields |
| Middleware depth | 0, 1, 5, 10 |
| `-cpu` | 1, 4, number of cores |
| Connections (end to end) | 1, 64, 256 |

### 14.5 Methodology

1. Benchmarks live in a separate `benchmarks/` module, so competitors never enter the core `go.mod`.
2. Use `b.Loop()` and `b.ReportAllocs()`. The response writer is a reusable stub, not a recorder.
3. Warm up by finalising and serving one request before measuring.
4. Run `go test -run='^$' -bench=. -benchmem -count=10 -benchtime=1s` and compare with `benchstat`. Report the change only when `p < 0.05`.
5. Run variants one after another, never in parallel, on an otherwise idle machine with fixed CPU frequency where possible.
6. Compare results only within one Go version. Go 1.27 changed small-object allocation, so earlier baselines are not comparable.
7. End-to-end runs use a separate load-generator process, 30 s after 10 s of warm-up, five repetitions, reporting throughput with p50, p95, and p99.
8. Publish with every result: Go version and `GOEXPERIMENT`, OS and kernel, CPU model and core count, memory, `GOMAXPROCS`, `GOGC`, dependency versions, commit, command line, and raw output.

### 14.6 First results

Measured on 2026-12-31 on a laptop, in a Linux container. The full report, with raw data and its limits, is [`benchmarks/README.md`](../benchmarks/README.md).

| Target | Result |
|---|---|
| All allocation targets | Met |
| Input validation | Met: 1.75× `json.Unmarshal` |
| Endpoint without an output schema | Met |
| Routing against bunrouter | Missed: 1.6× to 7.7× |
| Routing against `ServeMux` | Partly missed: 0.74× to 1.18× |
| Checked output | Missed: 2.5× |
| Median latency end to end | 1.10× with one connection; missed with 64 (1.56×) and 256 (1.94×) |

**Checked against the design, as Section 14.2 asks.** The routing target cannot be met without pooling the `Context`, which Section 10.3 rejects: the smallest possible request takes about 130 ns, a large part of it for allocation, and 22 ns in bunrouter, which allocates nothing. The output target conflicts with checking exactly what is sent, since reading JSON takes longer than writing it.

The owner then approved the values that are now in Section 14.2:

| Target | Original | Now |
|---|---|---|
| Routing against bunrouter | At most 1.5× | At most 250 ns more |
| Routing against `ServeMux` | At most 1.0× | At most 1.25× |
| Checked output | At most 1.75× | At most 2.75× |
| End to end | At most 1.25× the median latency | The same with one connection; at least 80% of the throughput under load |

The last run, with all features of 0.1.0-rc.1 in the code, met all of them: 67 to 119 ns more than bunrouter, 0.58× to 0.96× `ServeMux`, 1.31× `json.Unmarshal` for input, 1.93× for checked output, and over real connections 0.99× the median latency and 94% to 106% of the throughput of a handler written by hand.

**CI.** Allocation targets are enforced with `testing.AllocsPerRun`. Time is reported but does not fail the build, because shared runners are too noisy.

---

## 15. Edge Cases

Each row is a required test. The last column gives the governing requirement.

### 15.1 Routing

| Case | Expected | Req. |
|---|---|---|
| Duplicate route | `Finalize` error naming both | RT-5 |
| `GET /u/:id` and `GET /u/:name` | `Finalize` error | RT-5 |
| `GET /u/:id` and `DELETE /u/:name` | `Finalize` error (identical OpenAPI paths) | RT-5 |
| `/users/me` and `/users/:id` | Static wins in any order | RT-3 |
| `/a/:x/c` and `/a/b/:y`, request `/a/b/c` | `/a/b/:y` | RT-3 |
| Unmatched path | 404 envelope | RT-8 |
| `POST` on a `GET` route | 405, `Allow: GET, HEAD, OPTIONS` | RT-9 |
| `/users/` when only `/users` exists | 404, no redirect | RT-7 |
| `/u/a%2Fb` | One segment, value `a/b` | RT-6 |
| `/u/%2e%2e` | 404 | RT-7 |
| `/u/%zz` | 400 from `net/http` | – |
| `/files/*path`, request `/files/` | 404 | RT-2 |
| `/files/*path`, request `/files/a//b` | 404 | RT-7 |
| `/u//posts` for `/u/:id/posts` | 404; a parameter is never empty | RT-7 |
| `HEAD` on a `GET` route | Same headers, no body | RT-10 |
| `OPTIONS` on a known path | 204 with `Allow` | RT-11 |
| Pattern without `/`, with `//`, with a repeated name, or with a non-final wildcard | `Finalize` error | LC-1 |
| Router with no routes | Finalises; everything is 404 | LC-1 |

### 15.2 Middleware

| Case | Expected | Req. |
|---|---|---|
| Writes 403, returns nil, no `next` | 403 sent, inner layers skipped | MW-3 |
| Returns an error without `next` | Error envelope | MW-3 |
| Neither writes nor calls `next`, returns nil | 204 and a warning | MW-3 |
| Panics before or after `next` | 500 if uncommitted; outer `defer`s run | ER-5 |
| Four levels with two middleware each | Exact enter and unwind order | MW-1 |
| Calls `SetContext` with a deadline | Inner layers see the deadline | CTX-2 |
| Inner layer already wrote, outer returns an error | First response stands; hook sees `Committed` | ER-6 |
| Sets a header after `next` returned | Not sent | MW-4 |
| Nil middleware | `Finalize` error | LC-1 |

### 15.3 Input and schema validation

| Case | Expected | Req. |
|---|---|---|
| No body, required fields | 400 `body_required` | IN-11 |
| No body, all fields optional or defaulted | Handler runs | IN-11 |
| Whitespace-only body | 400 `malformed_json` | IN-2 |
| `{"a":`, `{} x` | 400 `malformed_json` | IN-2 |
| Body `null` or `[]` for an object schema | 422 `invalid_type`, path `[]` | IN-5 |
| Unknown root, nested, and array-element fields | 422 `unrecognized_keys` with path | IN-3 |
| `AGE` for `age` | 422 `unrecognized_keys` and `invalid_type` | IN-4 |
| Missing required field | 422 `invalid_type`, "received undefined" | IN-5 |
| `"18"` for an `Int` body field | 422 `invalid_type`; bodies are not coerced | IN-5 |
| `?limit=18` for an `Int` query field | Accepted as 18 | IN-7 |
| `?limit=1&limit=2` for an `Int` | 422 `invalid_type` | IN-7 |
| `9223372036854775808` for `Int64` | 422 `too_big` | SC-1 |
| `1.0` for `Int` | Accepted as 1, as in Zod | SC-9 |
| Optional field `null` | 422 `invalid_type` | IN-8 |
| Nullable field absent | 422 `invalid_type` | IN-8 |
| Default outside its own constraints | `Finalize` error | SC-5 |
| Refinement on a value of the wrong type | Not called | SC-6 |
| Limit exceeded, with chunked encoding | 413 | IN-9 |
| `text/plain`, or a form post | 415 | IN-10 |
| 1,000 invalid fields | 100 issues, then stop | IN-5 |
| Nesting deeper than 128 levels inside a schema, or 10,000 elsewhere | 400 `malformed_json`, bounded stack | IN-2 |

Requiring a JSON content type also means a cross-site HTML form cannot reach a JSON procedure without a CORS preflight.

### 15.4 Output validation

| Case | Expected | Req. |
|---|---|---|
| No output schema | Not validated, encoded normally | OUT-1 |
| Schema declared, valid | Sent with the success status | OUT-2 |
| Schema declared, invalid | Safe 500, details to hook and log | OUT-3 |
| Handler returns an error and a value | Error path; the value is ignored | OUT-4 |
| Handler wrote to `ctx.Writer()` and then returned a value | The first response stands. The value is not written. Reported as an error with `Committed` | ER-6 |
| Value cannot be encoded, such as `NaN` | 500 `internal` | OUT-3 |
| Extra JSON-visible struct field | `Finalize` error | SC-3 |
| Extra key in a `map[string]any` output | 500, `unrecognized_keys` in the hook | OUT-3 |

### 15.5 Errors and OpenAPI

| Case | Expected | Req. |
|---|---|---|
| Wrapped `*Error` | Its status and code | ER-2 |
| `errors.Join` of an `*Error` and others | The first `*Error` found | ER-2 |
| Typed nil `*Error` returned as `error` | 500 `internal`; no nil dereference | ER-3 |
| Client disconnect during the handler | Nothing written | ER-7 |
| Deadline from middleware | 503 `timeout` | ER-7 |
| Recursive schema, named | Self-reference | OA-6 |
| Recursive schema, unnamed | `Finalize` error | OA-6 |
| Same name, different schemas | `Finalize` error | OA-5 |
| Refinement, default mode and strict mode | Extension and diagnostic; error | OA-7 |
| Nullable enum | `null` in both `type` and `enum` | OA-8 |
| Duplicate `operationId` | `Finalize` error | OA-1 |
| Raw handler without metadata | Minimal operation and diagnostic | OA-2 |
| OpenAPI path equal to an existing route | `Finalize` error | RT-5 |

---

## 16. Internal Architecture

### 16.1 Components

```text
                      ┌──────────────── package goflow (public) ───────────────┐
  application ──────▶ │ Router/RouteGroup   ProcedureBuilder   Schema types    │
                      │ Context   Error   options                              │
                      └───────┬───────────────────┬──────────────────┬─────────┘
                 registration │                   │ definitions      │
                              ▼                   ▼                  ▼
                       ┌────────────────── finaliser ────────────────────┐
                       │ groups → patterns → sources → bind → chains     │
                       └───┬──────────────┬───────────────┬──────────────┘
                           ▼              ▼               ▼
                    internal/route          z          internal/openapi
                      radix trees    compiled walkers    document bytes
                           └──────── immutable table ─────┘
                                         ▲ atomic load
                                    ServeHTTP
```

| Component | Responsibility | Must not |
|---|---|---|
| Registry | Record registrations with their source location, in order | Validate or compile |
| Finaliser | Run the steps of [Section 9.1](#91-lifecycle), collect errors and diagnostics | Run after the freeze |
| Router core | Match method and path, extract parameters | Know about schemas or JSON |
| Groups | Hold prefix and middleware; flattened by the finaliser | Exist at request time |
| Endpoint | Hold definition, types, and a type-erased invoker | Contain route-specific data |
| Middleware chain | One composed `HandlerFunc` per route | Be rebuilt per request |
| Context | Per-request state and response helpers | Be pooled or shared |
| Schema definitions | Immutable description tree | Hold compiled state |
| Validator | Walk tokens, report issues, write canonical JSON | Know about HTTP |
| Binder | Compare definitions with Go types | Run at request time |
| Codec | Encode and decode Go values | Validate |
| Error system | Resolve, report, and render | Expose causes |
| OpenAPI generator | Turn registry and definitions into bytes | Read handler code or Go types beyond binding |
| Documentation endpoint | Serve cached bytes | Render HTML |

### 16.2 Crossing from generic to non-generic code

`Handler[I, O]` captures `fn` in a closure with a non-generic signature and records `reflect.Type` for `I` and `O`. In outline: the closure receives the context and canonical input bytes, declares `var in I`, decodes, runs root refinements, calls `fn`, and passes the result to the encoder. Router, chain, and generator only see that closure and the two types.

### 16.3 Concurrency

| Data | Written | Read | Protection |
|---|---|---|---|
| Registry | Before the freeze | By the finaliser | Mutex |
| Route table, validators, document | During finalisation | By all requests | Immutable; atomic publication |
| Context | By its request | By its request | Single-goroutine rule |
| Buffer pool | Requests | Requests | `sync.Pool`; a buffer is returned only after the write completes |

Decoded values must not alias a pooled buffer. The standard decoder copies strings; `json.RawMessage` fields are where a mistake could happen, so both need a dedicated test.

### 16.4 Public API and compatibility

- Public: everything in [Section 5](#5-public-api-proposal-and-go-examples). Everything else is under `internal/`.
- Semantic versioning. During `v0.x`, breaking changes are allowed in minor releases and listed in the changelog. `v1.0.0` requires all acceptance criteria to pass and one release cycle without breaking changes.
- `Schema` is sealed so that methods can be added. `ExternalSchema` is implemented by users; extend it only through optional interfaces.
- Error codes, issue codes, and `x-goflow-*` names are public API. Messages are not.
- CI runs an API-diff check from the first tagged release.
- The `go` directive is raised only to a version that is still supported, in a minor release.

### 16.5 Security properties

Body limit on by default; bounded nesting and issue count; no client-controlled regular-expression cost, since RE2 is linear-time; no received values in errors; strict field handling; one decoding of paths. Timeouts belong to `http.Server`, and the examples set them.

---

## 17. Proposed Package Structure

The repository is [github.com/RajaARK99/goflow](https://github.com/RajaARK99/goflow). When inspected, it was **empty**: no files, no `go.mod`, and no commits. There are no conventions to follow, so this is a proposal for a new library.

The module path is case-sensitive: `go.mod` and every import must spell `RajaARK99` exactly so. The repository was private on 2026-12-31. While it is, users need read access and `GOPRIVATE=github.com/RajaARK99/*`.

```text
goflow/
├── go.mod                    # module github.com/RajaARK99/goflow, go 1.27, no requirements
├── LICENSE                   # MIT
├── README.md
├── CHANGELOG.md
├── doc.go
├── router.go                 # Router, RouteGroup, RouteOption
├── options.go
├── finalize.go
├── run.go                    # Router.Run
├── procedure.go              # ProcedureBuilder, Endpoint, None
├── middleware.go             # Middleware, FromHTTP, WrapHTTP
├── context.go                # Context, Key
├── response.go               # response writer wrapper
├── errors.go                 # Error, Issue, resolution, envelope
├── codec.go                  # JSON encoding and decoding
├── z/                        # schema library, usable on its own
├── stream.go                 # server-sent events, JSON lines
├── form.go, body.go          # forms, files, limits of bodies
├── cookie.go, static.go
├── cors.go                   # WithCORS
├── auth/                     # bearer tokens, basic, API keys, cookies
├── middleware/               # request ID, compression, rate limit, timeout
├── external.go               # ExternalSchema boundary
├── output.go                 # Check, ToHeader, Responses
├── openapi.go                # OpenAPIConfig, endpoint
├── *_test.go                 # beside the code they test
├── example_test.go
├── internal/
│   ├── route/                # pattern parser, tree, reference matcher for tests
│   ├── jsonx/                # JSON settings shared by goflow and z
│   └── openapi/              # document model and generator
├── adapters/
│   ├── jwt/                  # separate module
│   ├── otel/                 # separate module
│   ├── websocket/            # separate module
│   └── zog/                  # separate module
├── benchmarks/               # separate module; bunrouter and Fiber live here
├── conformance/              # separate module; JSON Schema validator for OA-1 and OA-11
├── examples/                 # separate module; programs from this specification
└── docs/
    └── goflow-specification.md
```

- The framework is one package and the schema library another. `z` does not import `goflow`. There is no `pkg/` directory; for a library it adds nothing.
- Dependencies point one way: `goflow` → `z`, `route`, `openapi`. `z` and `route` do not know about HTTP handlers.
- Nested modules keep test and adapter dependencies out of the core `go.mod`. A `go.work` file for local development is not committed.
- Nested modules are tagged with their path, for example `adapters/zog/v0.1.0`.

---

## 18. MVP Scope and Implementation Order

### 18.1 Scope

| # | MVP item | Form in the first release |
|---|---|---|
| 1 | `net/http` integration | Implemented |
| 2 | Static registration and finalisation | Implemented |
| 3 | Static and parameterised routes | Implemented, with wildcards |
| 4 | Path and query access | Implemented |
| 5 | Route groups | Implemented |
| 6 | Global, group, and route middleware | Implemented, with procedure level |
| 7 | Framework context | Implemented |
| 8 | Chainable procedures | Implemented |
| 9 | Custom public schema library | Implemented |
| 10 | Input validation when declared | Implemented |
| 11 | Output validation only when declared | Implemented |
| 12 | Strict unknown-field rejection | Implemented |
| 13 | Application and validation errors | Implemented |
| 14 | Panic recovery | Implemented |
| 15 | OpenAPI generation | Implemented |
| 16 | Configurable OpenAPI endpoint | Implemented |
| 17 | Scalar and Swagger | **Guidance only**: the pages in [Section 13](#13-scalar-and-swagger-integration) |
| 18 | zog adapter | Implemented as a separate module, earlier than planned |
| 19 | Tests | Implemented |
| 20 | Benchmark suite | Implemented; results published with full disclosure |

### 18.2 Order

| Step | Delivers | Needs | Done when |
|---|---|---|---|
| 0 | Repository, licence, module path, CI | Q1, Q2 | CI runs vet, race tests, and lint on an empty package |
| 1 | `internal/route` | 0 | RT-2 to RT-7 on the package; fuzzed against the reference matcher |
| 2 | Context, response writer, errors, recovery | 0 | ER-1 to ER-3, ER-5 to ER-8, CTX-1 to CTX-3 |
| 3 | Router, groups, middleware, finalisation, adapters | 1, 2 | HTTP-*, LC-*, MW-*, RT-* |
| 4 | Schema definitions, validator, binder, `Compile` | 0, Q3 | SC-* |
| 5 | Procedures: input | 3, 4, Q4, Q7 | PR-*, IN-*, CTX-4 |
| 6 | Procedures: output | 5, Q6 | OUT-* |
| 7 | OpenAPI and endpoint | 5, 6 | OA-*, DOC-1 |
| 8 | `External` boundary | 5, 6, 7 | EXT-1 |
| 9 | Benchmarks, conformance, examples, documentation | 7, Q5 | Every criterion in Section 6 |

Steps 1, 2, and 4 are independent and can proceed in parallel. Step 3 alone is a usable router, which makes it a good first pre-release. Allocation tests start in step 1, not step 9.

---

## 19. Future Enhancements

**None of these is in the MVP.** "Extension point" says whether the MVP must already contain something for it.

| Enhancement | User value | Depends on | Architectural impact | Priority | MVP extension point |
|---|---|---|---|---|---|
| Client generation | Typed clients | Stable OpenAPI | External tool reading the document | High | No; the document is enough |
| Tri-state optional type | PATCH semantics | Binder | Additive type | Medium | No |
| Advanced hooks | Lifecycle customisation | Context | Before-write hook would affect buffering | Low | No |
| Advanced caching | Lower load | Middleware, `ETag` | Additive | Low | No |
| Webhooks | Outgoing event documentation | OpenAPI `webhooks` | Generator only | Low | No |
| More schema adapters | Choice | `ExternalSchema` | Separate modules | Low | Yes: `ExternalSchema` |
| Dynamic registration | Plugins, multi-tenancy | Immutable table | Build a new table and swap the pointer; OpenAPI regenerates | Low | Yes, incidentally: atomic publication |

---

## 20. Confirmed Decisions and Remaining Questions

### 20.1 Confirmed by the owner

| Area | Decision | Where applied |
|---|---|---|
| Name | Goflow, package `goflow` | Throughout |
| Core dependencies | None mandatory | HTTP-5 |
| Schema library | Public, framework-owned | Section 7 |
| zog | Optional, separately installable | Section 8 |
| Client | Server-side only | Section 2.2 |
| Scalar and Swagger | Optional, externally hosted | Section 13 |
| Unknown object fields | Rejected by default; explicit opt-in | IN-3 |
| Route registration | Static; finalised; immutable | Section 9.1 |
| Input validation | When an input schema is declared | IN-1 |
| Output validation | Only when `.Output(...)` is declared | OUT-1, OUT-2 |
| OpenAPI | Latest stable, verified: 3.2.1 | Section 12.1 |
| JSON | Standard library by default | Section 7.6 |

Research found no contradiction that would overturn a confirmed decision. It found one hazard, in the v1 JSON defaults; see Q3, now approved.

### 20.2 Decisions made in this specification

These follow from the brief and the research. They stand unless the owner objects.

| Decision | Main reason |
|---|---|
| Schema values bound to types by reflection at startup | Simplest option that keeps handlers typed |
| Own radix tree | Syntax, envelope, and conflict control |
| Static > parameter > wildcard, leftmost segment first | Order independence |
| Strict trailing slash, no redirects | One URL per route; safe for non-GET |
| `Use` applies to all routes in the group | No ordering accidents around auth |
| Validation after procedure middleware | Authenticate before reading bodies |
| Context not pooled | No cross-request leaks |
| Both binding directions must match exactly | Leaked and dead fields fail at startup |
| No automatic component names | Go refactoring does not change the API document |
| OpenAPI endpoint off until a path is set | Exposure is a deliberate choice |

### 20.3 Owner approvals

The owner approved every recommendation below on 2026-12-31. They now have the same standing as the decisions in Section 20.1. The last column records what a reversal would mean.

| # | Question | Approved answer | Consequence of reversing it |
|---|---|---|---|
| Q1 | Require **Go 1.27** as the minimum? | **Yes.** Needed for the chainable typed `.Handler`, for `GET` accepting two target types safely, and for `jsontext` | On Go 1.26, `Handler`, the route methods, and `Refine` become package functions, such as `goflow.Handle(proc, fn)`, and a JSON tokenizer must be written |
| Q2 | What are the module path, repository, and licence? | Module and repository `github.com/RajaARK99/goflow`; **MIT** licence. The recommendation offered MIT or Apache-2.0; MIT was picked because every reference project in Section 22 with a recorded licence uses it | The licence is easy to change until others contribute. A new module path breaks every import |
| Q3 | Accept the **JSON profile**: case-sensitive names, duplicates rejected, nil slices as `[]`? | **Yes.** The first two close a verified validation bypass | Bare v1 defaults: unvalidated input keeps the hazard, and nil slices fail declared array outputs |
| Q4 | Use **RFC 9457** with 422 for validation failures? | **Yes** | A custom envelope, or 400 as in oRPC. Contained in one file, but it must be fixed before the first release |
| Q5 | Accept the **benchmark targets** in Section 14.2? | **Yes**, as initial goals, revisited after step 3 | Set others; no design impact |
| Q6 | Is validating the **encoded buffer before anything is sent** an acceptable reading of "validate before serialising the response"? | **Yes.** The client never sees invalid output, and there is one validator | A second, reflection-based validator for Go values, which would miss custom marshalers |
| Q7 | Should strictness extend to **undeclared query parameters**? | **Yes**, for consistency with the confirmed rule | Ignore them by default. Consider this if clients or proxies append tracking parameters |

### 20.4 Zod alignment and delivery

The owner asked for a schema library "exactly like Zod v4", with custom error messages, and approved the following in two rounds on 2026-12-31. The library is implemented, and Sections 5 to 15 describe it.

| Area | Decision |
|---|---|
| Meaning of "exactly" | Method names, rules, error codes, and message behaviour follow Zod v4 wherever Go allows it. Every difference is listed here. The Go struct is still written by hand |
| Unknown fields | A plain object rejects them, like `z.strictObject`. Separate options drop or allow them |
| Custom messages | Text goes directly into each rule: `z.String("Name must be text").Min(2, "Name is too short")`. `.Error(fn)` takes a function that receives the issue |
| Message precedence | Rule, then schema, then the application-wide setting, then the default text |
| Package | `github.com/RajaARK99/goflow/z`, usable without the framework |
| Object syntax | An ordered list: `z.Object(z.Field("name", z.String()))`. Before 0.1.0 the owner also approved `z.For`, which reads the fields from the struct |
| First release | Text and formats, numbers, booleans, enums, literals, objects, arrays, records, optional, nullable, default, refinements, recursion. Unions, tuples, and transforms were added before 0.1.0 |
| Changing values | Only changes that keep the type: `Trim`, `ToLowerCase`, `ToUpperCase` |
| Issue format | That of Zod plus `in` |
| Absent or null | `z.Opt[T]` |
| Conversion of text | Path, query, and header values are converted automatically; JSON bodies are strict; there is no `z.coerce` |
| Languages | The message function of the application receives the request. Only English is built in |
| `1.0` as an integer | Accepted |
| Audience | A public library under MIT, starting at `v0.x`. The repository stays private until the first usable release |
| Build order | Setup and router first, then the schema library |
| Delivery | One branch and pull request per stage. The checks run locally before each pull request; CI starts only by hand |

**Known differences from Zod**

| Zod v4 | Goflow | Reason |
|---|---|---|
| `z.infer` | None | Go cannot derive a type from a value |
| `error` accepts text or a function in one parameter | Text parameter and `.Error(fn)` | Go has no type-checked equivalent |
| `z.object` drops unknown keys | Rejects them | Confirmed decision |
| Object shape is a map | Ordered fields | Go maps have no order |
| `transform` is a method | A function, `z.Transform`, for input only | The types of input and result are part of it |
| A union lists its variants | Each variant also names its Go type | Go cannot derive one |
| `pipe`, `coerce`, asynchronous refinements | Not available | `Transform` covers the first two; the last need I/O |
| A default is not checked | It must satisfy its schema | Mistakes appear at startup |
| `z.int64()` is a BigInt | `Int64` reads a JSON number | JSON has one number type |
| Email and other formats report their `pattern` | Only `Regex` does | The patterns are long and of no use to clients |
| `z.url()` follows browsers and accepts `http:x` | `http` and `https` need a host; white space inside is refused | `net/url` is the parser that Go code will use |
| Case changes follow JavaScript (`ß` becomes `SS`) | They follow Go (`ß` stays) | Standard library |
| `treeifyError`, `formatError` | `Pretty` and `Flatten` only | Can be added |
| All issues are reported | At most 100 | Protects the server |

**How the library was compared with Zod.** 276 cases generated with Zod 4.6.7 are part of the tests. A further 68,000 random values for 17 rules were compared once; the only differences were unusual URLs and special letters, as listed above.

**First measurements.** For 1 KB of valid input, `Parse` took about twice as long as `encoding/json` alone and made one allocation more, on a laptop with noticeable variation. This is close to the goals of [Section 14.2](#142-targets) but is not a benchmark report as Section 14.5 defines it.

**Notes from implementation**

- `z.ToJSONSchema` converts one schema, like `z.toJSONSchema`. `z.JSONSchemas` converts several with shared definitions, and the OpenAPI generator is built on it.
- Error responses reference `Problem` and list the possible `code` values beside the reference.
- `Describe` or a different title on a schema with an ID appears beside the reference and does not count as a collision.
- The conformance module found an endless loop for recursive schemas that are used twice; it is fixed and covered by a test in `z`.
- Fields from outside the body reach `z` as text fields (`z.WithTextFields`), which knows nothing about HTTP. A form or a command line could use the same mechanism.
- Undeclared query keys are reported after undeclared body keys, with `"in": "query"`.
- `z` reads JSON with its own scanner, because `jsontext.Decoder` took a large part of the time. A test and a fuzz test require that it accepts and refuses exactly the same text as `jsontext`. Values that no schema looks into are still checked by `jsontext`.
- Encoded dot segments are also rejected behind an encoded slash (`/files/..%2Fx`), so a decoded wildcard value never contains one.
- `/files/:id` and `/files/*rest` may coexist in the router, but both become `/files/{…}` in OpenAPI, which forbids that. `Finalize` reports it when OpenAPI is configured and neither route is hidden.

---

## 21. Test and Acceptance Plan

### 21.1 Levels

| Level | Covers | Tools |
|---|---|---|
| Unit | Tree, validator, binder, error resolution, generator | `testing`, table-driven |
| Integration | Every table in Sections 6 and 15, through `ServeHTTP` | `httptest.NewRecorder` |
| Server | HTTP/1.1 and HTTP/2, disconnects, deadlines, limits, `HEAD` | `httptest.NewServer`, `testing/synctest` where time is involved |
| Compile-fail | PR-3 | `go/types` over `testdata` |
| Fuzz | Router against a reference matcher; validator on arbitrary bytes; path decoding | `go test -fuzz` |
| Race | Finalisation and request isolation | `go test -race` |
| Golden | OpenAPI documents and error envelopes | `testdata/*.golden.json` |
| Conformance | Document validity; runtime and document agreement | `conformance/` module |
| Allocation | Targets in Section 14.2 | `testing.AllocsPerRun` |
| Examples | Programs in Section 5 build | `examples/` module |

The core tests use the standard library only.

### 21.2 Properties to test

1. For any route set and path, the tree and the reference matcher agree, for every registration order.
2. For any accepted input, decoding succeeds, and re-encoding the value and validating it again also succeeds (for schemas without refinements, and types without `omitempty`).
3. For any input, the names the decoder sees are a subset of the names the validator accepted.
4. For any response with status 500, the body equals the fixed internal envelope.
5. Generating the document twice gives identical bytes.

### 21.3 Definition of done for the MVP

Checked for the release 0.1.0-rc.1:

- [x] Every criterion in [Section 6](#6-functional-requirements-and-acceptance-criteria) has a test whose name contains its ID or that is listed in [Section 21.4](#214-tests-with-other-names).
- [x] The rows in [Section 15](#15-edge-cases) have tests; those without one of their own were added in `TestEdgeCases`.
- [ ] `go vet`, `staticcheck`, `govulncheck`, and `go test -race ./...` pass on Linux, macOS, and Windows with the minimum and the latest Go version. *Only partly: tests pass on Windows and Linux, the race detector on Linux. macOS was not tested. Go 1.27 is both the minimum and the latest version.*
- [x] Each fuzz target runs for 10 minutes without a finding before a release.
- [x] `go list -m all` in the core module lists only the module itself.
- [x] Statement coverage is at least 90 % in `internal/route` and `z`.
- [x] The example document passes OA-1 and renders in the pinned Scalar and Swagger UI versions (manual check).
- [ ] The benchmark report includes every disclosure item of [Section 14.5](#145-methodology). *The runs were shorter than required. The report says so.*
- [x] Every exported identifier has a doc comment.

### 21.4 Tests with other names

| Criteria | Tests |
|---|---|
| LC-6 | Review: `Router.ServeHTTP` loads the table through an `atomic.Pointer` and takes no lock afterwards |
| PR-2 | `ExampleProcedure`, and the programs in `examples` |
| IN-1, IN-2, IN-5, IN-8 | `TestIN_InvalidBodies` |
| IN-3, IN-6 | `TestIN_InvalidBodies`, `TestEdgeCases`; in `z`, the groups `strip`, `loose`, and `nested` of `TestConformsToZod` |
| IN-4 | `TestIN_InvalidBodies`; in `z`, `TestNoCaseFoldingBypass` |
| OUT-1 to OUT-5 | `TestOUT_Validation` |
| ER-1 | The helper `wantProblem`, which all tests of error responses use |
| OA-5 | `TestOpenAPIErrors`; in `z`, `TestJSONSchemaComponents` and `TestCollisionInsideItself` |
| OA-6 | In `z`, `TestJSONSchemaRecursion` and `TestRecursiveDefinitionsUsedTwice`; the conformance module |
| SC-1, SC-2, SC-9 | `TestConformsToZod` |
| SC-3 | `TestGoTypes`, `TestBindingErrors` |
| SC-4 | `TestSchemasAreImmutable` |
| SC-5 | `TestDefinitionErrors` |
| SC-6 | `TestConformsToZod`, `TestSuperRefine` |
| SC-7 | All tests in `z` |
| SC-8 | `FuzzParse`, `FuzzText`, `FuzzSyntax` |
| SC-10 | `TestMessagePrecedence` |
| SC-13 | `TestSC13_ForMistakes`; the compiler errors in `TestPR3_MistakesDoNotCompile` |

---

## 22. References

All accessed on 2026-12-30. Repository files were read in a shallow clone at the commit shown. "Docs source" means the source file of the published page.

### 22.1 oRPC — MIT — commit `ade7b79` (v2 beta)

Files under [`apps/content/docs`](https://github.com/middleapi/orpc/tree/ade7b795f5ea1ce41595886c51cd1feb71566637/apps/content/docs), published at [orpc.dev](https://orpc.dev/docs/procedure):
`procedure.mdx`, `middleware.mdx`, `error-handling.mdx`, `openapi/routing.mdx` (beginning), `openapi/input-and-output-mapping.mdx`, `openapi/specification.mdx`, `plugins/response-validation.mdx`; excerpts of `openapi/scalar.mdx`, `openapi/handler.mdx`, and `adapters/node-http.mdx`, which add no claims here.
Source: `packages/openapi/src/openapi-generator.ts` (version default), `packages/server/src/procedure-client.ts` (validation error code), `packages/client/src/error.ts`.

### 22.2 Fiber — MIT — commit `c44fd18`

[`docs/guide/routing.md`](https://github.com/gofiber/fiber/blob/c44fd18/docs/guide/routing.md), [`docs/guide/grouping.md`](https://github.com/gofiber/fiber/blob/c44fd18/docs/guide/grouping.md), and the "Zero Allocation" part of [`docs/intro.md`](https://github.com/gofiber/fiber/blob/c44fd18/docs/intro.md), published at [docs.gofiber.io](https://docs.gofiber.io/guide/routing).
Source: `go.mod`; matches for the route tree in `app.go`, `ctx.go`, and `router.go` (searched, not read in full).

### 22.3 bunrouter — MIT — commit `d3ef29e` (v1.0.23)

[`router.go`](https://github.com/uptrace/bunrouter/blob/d3ef29e/router.go), [`node.go`](https://github.com/uptrace/bunrouter/blob/d3ef29e/node.go), [`group.go`](https://github.com/uptrace/bunrouter/blob/d3ef29e/group.go), `config.go`, `request.go` (first part), `bench_test.go`, `README.md`.
Docs: [Golang HTTP router](https://bunrouter.uptrace.dev/guide/golang-router.html).

### 22.4 zog and ZSS — MIT — commit `2434a9a` (main); probed at v0.24.0

[`docs/docs/experimental/zss.md`](https://github.com/Oudwins/zog/blob/2434a9a/docs/docs/experimental/zss.md), `docs/docs/core-concepts/2-parsing-vs-validation.md`, `docs/docs/philosophy/core-design-decisions.md`, `docs/docs/advanced/performance.md`, `docs/docs/packages/zjson.md`, part of `docs/docs/reference.md`, `CHANGELOG.md` (recent releases), `LICENSE`, `go.mod`. Published at [zog.dev](https://zog.dev).
Source: `zogSchema.go`, `struct_strict.go`, `struct_typed.go` and `toZSS.go` (first parts), `schema_for.go`, `parsers/zjson/parseJson.go`, `pkgs/zss/core/zss_structures.go`, `pkgs/zss/jsonschema/jsonschema.go`, `pkgs/zss/jsonschema/draft2020_12/jsonschema.go`.
At tag v0.24.0, from the module cache: `go.mod`, `pkgs/zss/regexconv/regexconv.go`, and the declarations in `struct.go` and `toZSS.go`.

### 22.5 Zod — MIT — commit `43ef188` (v4)

[`packages/docs/content/api.mdx`](https://github.com/colinhacks/zod/blob/43ef188/packages/docs/content/api.mdx) (objects, emails, refinements, defaults) and [`json-schema.mdx`](https://github.com/colinhacks/zod/blob/43ef188/packages/docs/content/json-schema.mdx), published at [zod.dev/api](https://zod.dev/api) and [zod.dev/json-schema](https://zod.dev/json-schema).

### 22.6 OpenAPI

- [OpenAPI Specification v3.2.1](https://spec.openapis.org/oas/v3.2.1.html): OpenAPI Object, Paths Object, Path Item Object, Operation Object, and the opening of Schema Object, read in [`versions/3.2.1.md`](https://github.com/OAI/OpenAPI-Specification/blob/3.2.1/versions/3.2.1.md)
- [Specification versions and schema iterations](https://spec.openapis.org/oas/)
- [Releases](https://github.com/OAI/OpenAPI-Specification/releases)

### 22.7 Scalar and Swagger UI

- Scalar, commit `63c27ef`: [`documentation/guides/api-references/getting-started.md`](https://github.com/scalar/scalar/blob/63c27ef/documentation/guides/api-references/getting-started.md); searched, not read in full: `documentation/configuration.md`, `documentation/openapi.md`, `packages/openapi-parser/README.md`
- Swagger UI, commit `df77f07`: [`README.md`](https://github.com/swagger-api/swagger-ui/blob/df77f07/README.md) (compatibility), [`docs/usage/installation.md`](https://github.com/swagger-api/swagger-ui/blob/df77f07/docs/usage/installation.md), [`docs/usage/cors.md`](https://github.com/swagger-api/swagger-ui/blob/df77f07/docs/usage/cors.md), `src/core/plugins/oas32/fn.js`

### 22.8 Go

- [Go 1.27 release notes](https://go.dev/doc/go1.27): generic methods, `encoding/json/v2`, `jsontext`, allocation changes
- [Go specification](https://go.dev/ref/spec), method and type parameter declarations (searched); [release policy](https://go.dev/doc/devel/release)
- [`net/http`](https://pkg.go.dev/net/http): `Handler`, `ServeMux` patterns, `TimeoutHandler`, `Request.SetPathValue`
- [`encoding/json`](https://pkg.go.dev/encoding/json): "Migrating to v2"; [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2): `MatchCaseInsensitiveNames`, `RejectUnknownMembers`

Standard-library documentation was read from the Go 1.27.5 installation.

### 22.9 RFCs

- [RFC 9457, Problem Details for HTTP APIs](https://www.rfc-editor.org/rfc/rfc9457), section 3
- [RFC 9110, HTTP Semantics](https://www.rfc-editor.org/rfc/rfc9110), sections 15.5.6 and 15.5.21

Cited for definitions, not read for this document: RFC 6901 (JSON Pointer), RFC 3339, RFC 3986, and the WHATWG HTML email pattern. The implementer must take exact rules from those texts.

### 22.10 Local probes

Run in a temporary directory with Go 1.27.5 on Windows; no code was added to the repository.

| Probe | Result |
|---|---|
| Generic method with inferred type arguments | Compiles |
| v1 handling of mis-cased and duplicate names | As in Section 7.6 |
| Standard-library options for the JSON profile | All three behaviours confirmed |
| `1.0` into `int` | Decoding error |
| `jsontext.Decoder` | Rejects duplicate names; `StackPointer` gives RFC 6901 pointers |
| `URL.Path` and `URL.RawPath` for encoded paths | As in Section 9.5 |
| Lookahead in `regexp` | Rejected |
| `GOEXPERIMENT=nojsonv2` | `jsontext` and `json/v2` do not build |
| zog v0.24.0 parse and JSON Schema conversion | As in Section 3.4 |
| Declarations and Go examples in this document | Type-checked against stubs, with zog v0.24.0 for Section 8.3 |
| OpenAPI excerpt in Section 12.7 | Valid against the official 3.2 `schema/2026-11-12` and `schema-base/2026-11-12`, after adding the components the excerpt omits |
