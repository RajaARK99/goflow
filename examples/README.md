# Examples

Start one with `go run ./<name>` in this directory.

| Example | Shows |
|---|---|
| [`quickstart`](quickstart) | A small API in one file: two routes, validation, errors, OpenAPI, and a test |
| [`users`](users) | A complete API: typed procedures, authentication, errors, OpenAPI, and tests |
| [`todo`](todo) | A complete project: PostgreSQL, login, tests, and Docker. A module of its own |
| [`auth`](auth) | Logging in with JSON Web Tokens, optional login, and routes for administrators |
| [`messages`](messages) | Schemas made from structs, custom validation messages, and a rule about two fields |
| [`advanced`](advanced) | Dates, nullable fields, and recursive schemas |
| [`interop`](interop) | Goflow together with existing `net/http` handlers and middleware |
| [`live`](live) | Messages to all browsers with server-sent events and a WebSocket |
| [`docsui`](docsui) | An API reference with Scalar at `/docs`. `swagger.html` is the same for Swagger UI |
| [`zogapp`](zogapp) | A schema of zog |

`readme` and `website` hold the shorter code samples of the main README and of the website, so that they are compiled and tested.

They are a module of their own and use the Goflow of this repository.
