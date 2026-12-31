# Benchmarks

This module compares Goflow with `net/http` and its `ServeMux`, [chi](https://github.com/go-chi/chi), [Echo](https://github.com/labstack/echo), [bunrouter](https://github.com/uptrace/bunrouter), and [Fiber](https://github.com/gofiber/fiber). It is separate from Goflow, so the competitors are not dependencies of Goflow.

```sh
./run.sh my-computer          # 10 rounds of 0.5 s, then real connections; about 30 minutes
go test -bench Routing .      # one group, quickly
```

`run.sh` writes the raw output and the versions to `results/<name>`. Leave the computer alone while it runs. On Windows, use a Linux container: the clock of Windows is too coarse for the latencies measured here.

## Results of 2026-12-31

| | |
|---|---|
| Computer | Laptop, Intel Core i5-1135G7 (4 cores, 8 threads), 16 GB, on mains power |
| System | Linux container (Docker Desktop, WSL 2, kernel 6.6.87) on Windows 11, 8 threads and 7 GB available |
| Software | Go 1.27.5, chi 5.5.0, Echo 5.5.0, bunrouter 1.0.23, Fiber 3.8.0 with fasthttp 1.83.0 |

The numbers are medians of 10 rounds of [`2026-12-31-direct`](results/2026-12-31-direct), made after 0.1.0 with the JSON code that will be in 0.2.0. Older runs show the way there: [`first`](results/2026-12-31-first), [`scanner`](results/2026-12-31-scanner) after the JSON scanner and the direct matching of paths, and [`features`](results/2026-12-31-features), whose code is that of 0.1.0. **Compare numbers within a run, not between runs**: in this one the laptop was about 20% slower than in `features`.

**A thin laptop is not a good place to measure.** Trust the large differences, not the small ones.

### Against the targets

The targets are those of section 14.2 of the [specification](../docs/goflow-specification.md).

| Target | Result |
|---|---|
| Routing: at most 1 allocation | 1 |
| Routing: at most 250 ns more than bunrouter | 83 to 148 ns |
| Routing: at most 1.25× `ServeMux` | 0.61× to 0.97× |
| Native middleware: no allocations | 0 |
| `WrapHTTP`: at most 4 allocations per layer | 4 |
| Input, 1 KB: at most 2.0× `json.Unmarshal` | 0.50× |
| Input: at most 3 more allocations | **Missed here: 20 more.** `encoding/json` remembers short texts, and the benchmark always sends the same ones. With new texts it is 1 more, which a test checks. |
| Checked output, 1 KB: at most 2.75× unchecked, 1 more allocation | 0.64×, none |
| No output schema: like a raw handler | 6.7 and 6.6 µs |
| Real connections: at most 1.25× the median latency with 1 connection | 1.00× |
| Real connections: at least 80% of the throughput with 64 and 256 | 160% and 163% |

### Routing

Nanoseconds per request. The handler reads the parameters.

| | Goflow | chi | Echo | bunrouter | `ServeMux` |
|---|---|---|---|---|---|
| 1 static route | 177 | 341 | 89 | 29 | 228 |
| 50 static routes | 173 | 405 | 94 | 45 | 238 |
| 500 static routes | 199 | 462 | 107 | 65 | 247 |
| 1 parameter | 182 | 747 | 90 | 64 | 188 |
| 5 parameters | 364 | 1,112 | 207 | 281 | 601 |
| GitHub-like routes | 297 | 856 | 148 | 168 | 386 |
| Allocations | 1 | 2 to 4 | 0 | 0 | 0 to 4 |

Goflow allocates a `Context` for every request and does not reuse it, so that a handler that keeps one cannot see the data of another request. Echo reuses its own, and bunrouter allocates nothing. With 1 KB of input and output, a whole request takes about 13,000 ns.

### Validation

Microseconds. "By hand" uses `encoding/json` with `DisallowUnknownFields` and written-out checks. It does less: it accepts duplicate and differently cased names, and does not notice missing numbers and booleans. Schemas made with `z.For` and `z.Object` are equally fast.

| Input | `json.Unmarshal` only | By hand | Goflow |
|---|---|---|---|
| 100 B | 1.6 | 3.5 | 0.8 |
| 1 KB | 13.6 | 20.0 | 6.9 |
| 10 KB | 129 | 171 | 67 |
| 100 KB | 1,251 | 1,604 | 638 |
| 1 KB, first field invalid | – | 18.6 | 8.7 |
| 1 KB, 100 unknown fields | – | 39.0 | 32.9 |

Goflow is faster than `json.Unmarshal` because it reads the text once, knows the type in advance, and leaves rare cases to slower code.

A list of 10 objects of about 60 bytes takes 3.2 µs with one type, 9.9 µs as a discriminated union of 4 types, and 41.9 µs as a plain union, where the fourth variant is the right one ([`union.txt`](results/2026-12-31-direct/union.txt)). **Prefer discriminated unions.**

### Whole requests without a network

Microseconds for `POST /orders` with the same input and output.

| | By hand | Goflow, input checked | Goflow, input and output checked |
|---|---|---|---|
| 100 B | 5.7 | 3.6 | 2.9 |
| 1 KB | 30.2 | 15.7 | 13.1 |
| 10 KB | 255 | 138 | 116 |
| 100 KB | 2,465 | 1,425 | 1,377 |

With an output schema, a response is written by Goflow's own code, and without one by `encoding/json`. So the check does not slow a request down here.

### Whole requests over real connections

`POST /orders` with 1 KB in and out. The load generator runs on the same computer. Medians of 5 runs of 5 seconds. "Goflow" also checks the output, which nobody else does; "input only" does the same work as the others.

| Connections | | Goflow | Goflow, input only | `net/http` | chi | Echo | bunrouter | Fiber | Fiber, `Immutable` |
|---|---|---|---|---|---|---|---|---|---|
| 1 | requests/s | 4,223 | 4,137 | 4,298 | 4,257 | 3,938 | 3,441 | 4,999 | 4,998 |
| | median / p99, µs | 221 / 498 | 226 / 533 | 220 / 493 | 215 / 484 | 239 / 556 | 272 / 673 | 189 / 417 | 189 / 443 |
| 64 | requests/s | 29,905 | 27,625 | 18,648 | 19,066 | 21,622 | 20,271 | 32,457 | 30,021 |
| | median / p99, ms | 1.4 / 9.6 | 1.6 / 9.8 | 1.7 / 15.8 | 1.6 / 15.9 | 1.4 / 14.4 | 1.5 / 14.6 | 1.2 / 10.7 | 1.3 / 11.6 |
| 256 | requests/s | 36,952 | 31,040 | 22,645 | 22,946 | 22,586 | 26,409 | 34,449 | 34,771 |
| | median / p99, ms | 2.8 / 39.2 | 3.4 / 44.6 | 3.5 / 67.6 | 3.2 / 65.4 | 3.6 / 68.2 | 2.7 / 56.6 | 4.2 / 44.6 | 3.9 / 44.3 |

- **With one connection, all except Fiber are about equally fast.** Most of that time goes into the connection, and single runs differ by up to 50%, so this is no ranking.
- **With 64 and 256 connections, Goflow answers 38 to 64% more requests than `net/http`, chi, Echo, and bunrouter**, and about as many as Fiber. The computer is saturated then, so what counts is the work for each request.
- **That lead comes from reading and writing JSON, not from the router.** The others use `encoding/json`, as most applications do. With a faster JSON library they would come closer.
- Fiber does not use `net/http` but fasthttp, which is a faster HTTP server.
- The load generator competes with the server for the processor, so the latencies with 64 and 256 connections mostly show waiting.

### Features

What a request costs in addition, compared with the same route without the feature. These numbers are from `features`.

| Feature | Time | Allocations |
|---|---|---|
| `WithCORS`, request without an `Origin` | 0.02 µs | 0 |
| `WithCORS`, request from another website | 0.06 µs | 0 |
| `auth.Bearer`, without the check of the token | 0.2 µs | 2 |
| `middleware.RateLimit` | 0.2 µs | 1 |
| `middleware.Timeout` | 0.7 µs | 5 |
| `middleware.RequestID` | 0.8 µs | 3 |
| `middleware.Compress`, 1 KB and 10 KB | 11 and 29 µs | 9 |

| Work | Time |
|---|---|
| 1,000 events over a connection, one by one | 7.3 ms |
| The same events, already encoded for another client | 5.0 ms |
| The same events with one `SendAll` | 0.9 ms |
| Upload of a file of 100 KB, kept in memory | 0.14 ms |
| Upload of a file of 10 MB, kept on disk | 15 ms |

Most of the time of single events goes into sending each at once.

## Long and large

`cmd/soak` looks for problems that short tests do not show. It needs Linux and many open files:

```sh
ulimit -n 200000
go run ./cmd/soak -test mix -for 1h
go run ./cmd/soak -test live -conns 10000
```

The results of 2026-12-31, with the library code of 0.1.0-rc.1, are in [`2026-12-31-soak`](results/2026-12-31-soak). Server and clients shared the laptop.

**One hour of mixed requests**: valid and invalid JSON, tokens, rate limits, errors, panics, uploads, clients that disappear in the middle of one, streams, and WebSockets. Every answer was checked.

| | |
|---|---|
| Requests | 39.6 million, about 11,000 per second |
| Wrong answers or failures | 0 |
| Memory of the server | 34 to 54 MB, without a trend in the number of objects: 61,400 on average in the first quarter of an hour, 61,700 in the last |
| Afterwards | 6 goroutines, no uploaded file left on disk |

The heap differs from minute to minute, because uploads of 2 MB are under way when it is measured. The median of the later part of the hour is 4.8% higher for that reason. The lowest value was reached in the last quarter.

**10,000 streams at the same time**, with one event per second for a minute:

| | |
|---|---|
| Events that arrived | 600,000 of 600,000 |
| Until an event arrived at a client | median 25 ms, slowest 61 ms |
| Memory of the server | 31 KB for each connection |
| An ordinary request meanwhile | median 1.1 ms, slowest 2.1 ms |
| Stopping the server | all streams ended properly within 0.2 s |

## What this does not show

- Applications usually wait for a database, which takes far longer than anything here.
- One kind of payload, one computer, and a virtual machine.
- The runs are shorter than the specification asks for: 0.5 s per round instead of 1 s, and for real connections 2 s of warm-up and 5 s of measurement instead of 10 s and 30 s.
