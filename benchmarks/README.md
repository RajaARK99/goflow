# Benchmarks

This module compares Goflow with `net/http` and its `ServeMux`, [chi](https://github.com/go-chi/chi), [bunrouter](https://github.com/uptrace/bunrouter), and [Fiber](https://github.com/gofiber/fiber). It is separate from Goflow, so the competitors are not dependencies of Goflow.

```sh
./run.sh my-computer          # 10 rounds of 0.5 s, then real connections; about 25 minutes
go test -bench Routing .      # one group, quickly
```

`run.sh` writes the raw output and the versions to `results/<name>`. Leave the computer alone while it runs. On Windows, use a Linux container: the clock of Windows is too coarse for the latencies measured here.

## Results of 2026-12-31

| | |
|---|---|
| Computer | Laptop, Intel Core i5-1135G7 (4 cores, 8 threads), 16 GB, on mains power |
| System | Linux container (Docker Desktop, WSL 2, kernel 6.6.87) on Windows 11, 8 threads and 7 GB available |
| Software | Go 1.27.5, chi 5.5.0, bunrouter 1.0.23, Fiber 3.8.0 with fasthttp 1.83.0 |

The numbers are medians of 10 rounds of [`2026-12-31-features`](results/2026-12-31-features), which was made with all features of 0.1.0-rc.1 in the code. Two older runs show the way there: [`2026-12-31-first`](results/2026-12-31-first), and [`2026-12-31-scanner`](results/2026-12-31-scanner) after the JSON scanner and the direct matching of paths. **Compare numbers within a run, not between runs**, because the laptop was not equally warm.

**A thin laptop is not a good place to measure.** Trust the large differences, not the small ones.

### Against the targets

The targets are those of section 14.2 of the [specification](../docs/goflow-specification.md). All are met.

| Target | Result |
|---|---|
| Routing: at most 1 allocation | 1 |
| Routing: at most 250 ns more than bunrouter | 67 to 119 ns |
| Routing: at most 1.25× `ServeMux` | 0.58× to 0.96× |
| Native middleware: no allocations | 0 |
| `WrapHTTP`: at most 4 allocations per layer | 4 |
| Input, 1 KB: at most 2.0× `json.Unmarshal`, 3 more allocations | 1.31×, none |
| Checked output, 1 KB: at most 2.75× unchecked, 1 more allocation | 1.93×, none |
| No output schema: like a raw handler | 6.0 and 5.7 µs |
| Real connections: at most 1.25× the median latency with 1 connection | 0.99× |
| Real connections: at least 80% of the throughput with 64 and 256 | 106% and 94% |

### Routing

Nanoseconds per request. The handler reads the parameters.

| | Goflow | chi | bunrouter | `ServeMux` |
|---|---|---|---|---|
| 1 static route | 144 | 275 | 25 | 200 |
| 50 static routes | 142 | 327 | 39 | 202 |
| 500 static routes | 171 | 391 | 55 | 218 |
| 1 parameter | 146 | 592 | 50 | 153 |
| 5 parameters | 293 | 905 | 226 | 508 |
| GitHub-like routes | 242 | 697 | 149 | 329 |
| Allocations | 1 | 2 to 4 | 0 | 0 to 4 |

Goflow allocates a `Context` for every request and does not reuse it, so that a handler that keeps one cannot see the data of another request. bunrouter allocates nothing. With 1 KB of input and output, a whole request takes about 30,000 ns.

### Validation

Microseconds. "By hand" uses `encoding/json` with `DisallowUnknownFields` and written-out checks. It does less: it accepts duplicate and differently cased names, and does not notice missing numbers and booleans. Schemas made with `z.For` and `z.Object` are equally fast.

| Input | `json.Unmarshal` only | By hand | Goflow |
|---|---|---|---|
| 100 B | 1.4 | 3.0 | 2.0 |
| 1 KB | 11.5 | 16.4 | 15.1 |
| 10 KB | 107 | 140 | 145 |
| 100 KB | 1,062 | 1,354 | 1,493 |
| 1 KB, first field invalid | – | 16.0 | 7.3 |
| 1 KB, 100 unknown fields | – | 33.6 | 26.6 |

A list of 10 objects of about 60 bytes takes 6.3 µs with one type, 10.0 µs as a discriminated union of 4 types, and 40.1 µs as a plain union, where the fourth variant is the right one. **Prefer discriminated unions.**

### Whole requests without a network

Microseconds for `POST /orders` with the same input and output.

| | By hand | Goflow, input checked | Goflow, input and output checked |
|---|---|---|---|
| 100 B | 4.8 | 4.5 | 5.3 |
| 1 KB | 24.3 | 23.2 | 29.7 |
| 10 KB | 205 | 204 | 267 |
| 100 KB | 1,978 | 2,169 | 2,684 |

### Whole requests over real connections

`POST /orders` with 1 KB in and out. The load generator runs on the same computer. Medians of 5 runs of 5 seconds. "Goflow" also checks the output, which nobody else does; "input only" does the same work as the others.

| Connections | | Goflow | Goflow, input only | `net/http` | chi | bunrouter | Fiber | Fiber, `Immutable` |
|---|---|---|---|---|---|---|---|---|
| 1 | requests/s | 4,943 | 4,505 | 4,719 | 4,481 | 5,050 | 5,742 | 5,843 |
| | median / p99, µs | 200 / 309 | 207 / 422 | 202 / 388 | 209 / 434 | 195 / 314 | 170 / 288 | 169 / 245 |
| 64 | requests/s | 26,124 | 27,693 | 24,661 | 24,502 | 24,818 | 36,600 | 34,917 |
| | median / p99, ms | 1.7 / 10.5 | 1.6 / 10.1 | 1.2 / 12.4 | 1.2 / 12.7 | 1.2 / 12.2 | 1.1 / 9.5 | 1.1 / 10.0 |
| 256 | requests/s | 30,515 | 33,400 | 32,557 | 31,971 | 32,354 | 45,022 | 43,206 |
| | median / p99, ms | 3.7 / 45.2 | 3.2 / 41.9 | 2.2 / 44.2 | 2.2 / 45.3 | 2.1 / 44.5 | 3.4 / 33.8 | 3.3 / 35.2 |

- **Goflow, chi, bunrouter, and plain `net/http` are within about 10% of each other.** Single runs differ by up to 30%, so this is no ranking: with one connection, Goflow even came out faster with the output check than without. The router hardly matters once there is a connection and JSON.
- Fiber does not use `net/http` but fasthttp, so its lead of 22 to 48% over plain `net/http` is that of the HTTP server, not of its router.
- With 64 and 256 connections the computer is saturated, and the load generator competes with the server for the processor. The latencies then mostly show waiting.

### Features

What a request costs in addition, compared with the same route without the feature.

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
