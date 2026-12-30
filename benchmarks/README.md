# Benchmarks

This module compares Goflow with `net/http` and its `ServeMux`, [bunrouter](https://github.com/uptrace/bunrouter), and [Fiber](https://github.com/gofiber/fiber). It is separate from Goflow, so the competitors are not dependencies of Goflow.

```sh
./run.sh my-computer          # 10 rounds of 0.5 s, then real connections; about 16 minutes
go test -bench Routing .      # one group, quickly
```

`run.sh` writes the raw output and the versions to `results/<name>`. Leave the computer alone while it runs. On Windows, use a Linux container: the clock of Windows is too coarse for the latencies measured here.

## Results of 2026-12-31

Raw data: [`results/laptop-linux-container`](results/laptop-linux-container). Medians of 10 rounds.

| | |
|---|---|
| Computer | Laptop, Intel Core i5-1135G7 (4 cores, 8 threads), 16 GB, on mains power |
| System | Linux container (Docker Desktop, WSL 2, kernel 6.6.87) on Windows 11, 8 threads and 7 GB available |
| Software | Go 1.27.5, bunrouter 1.0.23, Fiber 3.8.0 with fasthttp 1.83.0 |

**A thin laptop is not a good place to measure.** Single rounds differ by 10 to 25%, and sometimes more. Trust the large differences, not the small ones.

### Against the targets

The targets are those of section 14.2 of the [specification](../docs/goflow-specification.md).

| Target | Measured | |
|---|---|---|
| Routing: at most 1 allocation | 1 | met |
| Routing: at most 1.5× bunrouter | 1.6× (5 parameters) to 7.7× (1 static route) | **missed** |
| Routing: at most 1.0× `ServeMux` | 0.74× (5 parameters), 0.93× (GitHub), 0.99× and 1.06× (50 and 500 static; no significant difference), 1.12× (1 static), 1.18× (1 parameter) | **partly missed** |
| Native middleware: no allocations | 0, about 2 ns each | met |
| `WrapHTTP`: at most 4 allocations per layer | 4 | met |
| Input, 1 KB: at most 2.0× `json.Unmarshal`, 3 more allocations | 1.75×, none more | met |
| Checked output, 1 KB: at most 1.75× unchecked, 1 more allocation | 2.5×, none more | **missed** (time) |
| No output schema: like a raw handler | 5.7 µs and 5.5 µs | met |
| Real connections: median latency at most 1.25× plain `net/http` | 1.10× with 1 connection, 1.56× with 64, 1.94× with 256 | **missed** under load |

### Routing

Nanoseconds per request. The handler reads the parameters.

| | Goflow | bunrouter | `ServeMux` |
|---|---|---|---|
| 1 static route | 211 | 27 | 188 |
| 50 static routes | 197 | 40 | 200 |
| 500 static routes | 227 | 61 | 214 |
| 1 parameter | 185 | 52 | 157 |
| 5 parameters | 368 | 228 | 497 |
| GitHub-like routes | 322 | 154 | 347 |

Goflow allocates a `Context` for every request and does not reuse it, so that a handler that keeps one cannot see the data of another request. The smallest possible request takes about 130 ns, and profiles show memory allocation and garbage collection as a large part of it. bunrouter allocates nothing and needs 22 ns. A request with a 1 KB body takes about 36,000 ns.

### Validation

Microseconds. "By hand" uses `encoding/json` with `DisallowUnknownFields` and written-out checks. It does less: it accepts duplicate and differently cased names, and does not notice missing numbers and booleans.

| Input | `json.Unmarshal` only | By hand | Goflow |
|---|---|---|---|
| 100 B | 1.4 | 2.9 | 2.6 |
| 1 KB | 11.0 | 16.0 | 19.3 |
| 10 KB | 104 | 139 | 185 |
| 100 KB | 1,035 | 1,301 | 1,884 |
| 1 KB, first field invalid | – | 14.9 | 11.2 |
| 1 KB, 100 unknown fields | – | 31.1 | 45.3 |

Goflow allocates less memory than the code written by hand: 1.7 KB instead of 6.3 KB for 1 KB of input.

### Whole requests over real connections

`POST /orders` with 1 KB in and out. **Goflow also checks the output, which nobody else does.** The load generator runs on the same computer. Medians of 5 runs of 5 seconds.

| Connections | | Goflow | `net/http` | bunrouter | Fiber | Fiber, `Immutable` |
|---|---|---|---|---|---|---|
| 1 | requests/s | 4,000 | 4,516 | 4,544 | 5,550 | 5,392 |
| | median / p99, µs | 231 / 448 | 209 / 462 | 208 / 452 | 173 / 329 | 178 / 381 |
| 64 | requests/s | 21,949 | 22,728 | 22,073 | 32,087 | 32,910 |
| | median / p99, ms | 2.1 / 12.1 | 1.3 / 13.3 | 1.4 / 14.8 | 1.2 / 11.1 | 1.2 / 10.5 |
| 256 | requests/s | 25,271 | 29,773 | 30,195 | 40,924 | 39,494 |
| | median / p99, ms | 4.7 / 55.0 | 2.4 / 49.3 | 2.4 / 49.6 | 3.8 / 37.8 | 3.4 / 39.1 |

- Goflow serves 11% fewer requests per second than plain `net/http` with one connection, 3% fewer with 64, and 15% fewer with 256.
- Fiber does not use `net/http` but fasthttp, so its lead of 23 to 41% over plain `net/http` is that of the HTTP server, not of its router.
- With 64 and 256 connections the computer is saturated, and the load generator competes with the server for the processor. The latencies then mostly show waiting.

## What this does not show

- Applications usually wait for a database, which takes far longer than anything here.
- One kind of payload, one computer, and a virtual machine.
- The runs over real connections are shorter than the specification asks for: 2 s of warm-up and 5 s of measurement instead of 10 s and 30 s. The other benchmarks ran for 0.5 s per round instead of 1 s.
