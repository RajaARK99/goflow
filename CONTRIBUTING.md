# Contributing

## Structure

Goflow is a library, so its public packages are at the import paths that applications use, and everything else is in `internal`. The root directory is the package `goflow`, as it is with `net/http`; Go does not allow one package in several directories. Files that belong together begin with the same word.

```text
goflow/                 package goflow
├── router.go           registration of routes; finalize.go checks them, table.go holds the result
├── serve.go, run.go    a request, and a server
├── context.go          Context; body.go, response.go, cookie.go, key.go have its methods
├── middleware.go       the types, and adapters for net/http
├── procedure.go        the builder and Handler; check.go adds checks
├── input.go            where fields come from; input_reader.go, form.go, upload.go read them
├── output.go           one response; output_headers.go, output_responses.go
├── stream.go           what a stream sends; stream_procedure.go, stream_stop.go
├── auth.go             the interface for authentication; cross_origin.go, cors.go
├── external.go         schemas of other libraries; external_input.go
├── errors.go           errors and what clients are told about them
├── openapi.go          settings; openapi_generator.go, _input, _output, _security, _external
├── static.go           files
├── limits.go           every limit and default setting
│
├── z/                  the schema library, which does not know about HTTP
│   ├── schema.go       common methods; string.go, number.go, object.go, array.go, record.go,
│   │                   union.go, tuple.go, transform.go, file.go have the types
│   ├── for.go          schemas from structs; for_types.go, tag.go, tag_rules.go
│   ├── compile.go      checks a schema; bind.go compares it with a Go type
│   ├── walk.go         checks data; walk_scalar.go, _container, _union, _refine
│   ├── direct.go       checks and stores or writes valid data in one pass; direct_read.go,
│   │                   direct_write.go. Leaves everything else to the walk
│   ├── scan.go         reads JSON; decoding.go stores unions and transforms
│   ├── validator.go    Compile, Parse, Validate, Encode
│   ├── jsonschema.go   conversion; jsonschema_convert.go, jsonschema_rules.go
│   └── limits.go
├── auth/               bearer tokens, API keys, cookies, Basic
├── middleware/         request IDs, compression, rate limits, timeouts
├── internal/           route (patterns and the tree), jsonx, ordered, regexsyntax
│
├── adapters/           modules with dependencies: jwt, otel, websocket, zog
├── examples/           a module of programs; readme and website have the code of the README and
│                       the website, and todo is a module of its own
├── conformance/        a module that compares Goflow with independent validators
├── benchmarks/         a module; cmd has the programs, internal their code, results the numbers
├── website/            the home page and the documentation, see its README
├── docs/               the specification and the design of features
└── scripts/check.sh    all checks
```

`goflow` imports `z`, and never the other way round. Only modules in `adapters`, `examples`, `conformance`, and `benchmarks` may have dependencies. A test sits beside the code it tests.

## Rules

- **Numbers have names.** Limits and settings of a package are constants in its `limits.go`. A number that only one function uses is a constant in that function or file.
- **A file has at most 1,000 lines**, and one responsibility.
- **Everything exported has a comment** that begins with its name. New features have an example in `example_test.go`, which appears on pkg.go.dev.
- **Mistakes of the programmer are found at startup** and name the route or field. Mistakes of clients are answered with a stable code.
- **Everything that a client controls has a limit.**
- What Zod defines works as in Zod. `z/testdata/zod.mjs` creates the expected results.

## Checks

```sh
scripts/check.sh          # all modules at the same time; works in Git Bash too
scripts/check.sh --race   # needs a C compiler
```

The workflow on GitHub does the same on Linux and macOS, and starts only by hand. [RELEASING.md](RELEASING.md) lists what a release needs in addition.
