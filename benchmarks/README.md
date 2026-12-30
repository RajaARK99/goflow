# Benchmarks

This module compares Goflow with `net/http` and its `ServeMux`, [chi](https://github.com/go-chi/chi), [bunrouter](https://github.com/uptrace/bunrouter), and [Fiber](https://github.com/gofiber/fiber). It is separate from Goflow, so the competitors are not dependencies of Goflow.

```sh
./run.sh my-computer          # 10 rounds of 0.5 s, then real connections; about 16 minutes
go test -bench Routing .      # one group, quickly
```

`run.sh` writes the raw output and the versions to `results/<name>`. Leave the computer alone while it runs. On Windows, use a Linux container: the clock of Windows is too coarse for the latencies measured here.

## Results of 2026-12-31

| | |
|---|---|
| Computer | Laptop, Intel Core i5-1135G7 (4 cores, 8 threads), 16 GB, on mains power |
| System | Linux container (Docker Desktop, WSL 2, kernel 6.6.87) on Windows 11, 8 threads and 7 GB available |
| Software | Go 1.27.5, chi 5.5.0, bunrouter 1.0.23, Fiber 3.8.0 with fasthttp 1.83.0 |

There are two runs. Unless stated otherwise, the numbers are medians of 10 rounds of the second.

- [`2026-12-31-first`](results/2026-12-31-first): before the JSON scanner and the direct matching of paths.
- [`2026-12-31-scanner`](results/2026-12-31-scanner): after them. Code that did not change was about 1.2 times slower than in the first run, because the laptop was warmer. **Compare numbers within a run, not between runs.**

**A thin laptop is not a good place to measure.** Trust the large differences, not the small ones.

### Against the targets

The targets are those of section 14.2 of the [specification](../docs/goflow-specification.md).

| Target | First run | Second run | |
|---|---|---|---|
| Routing: at most 1 allocation | 1 | 1 | met |
| Routing: at most 250 ns more than bunrouter | 133 to 184 ns | 75 to 151 ns | met |
| Routing: at most 1.25× `ServeMux` | 0.74× to 1.18× | 0.61× to 0.97× | met |
| Native middleware: no allocations | 0 | 0 | met |
| `WrapHTTP`: at most 4 allocations per layer | 4 | 4 | met |
| Input, 1 KB: at most 2.0× `json.Unmarshal`, 3 more allocations | 1.75×, none | 1.48×, none | met |
| Checked output, 1 KB: at most 2.75× unchecked, 1 more allocation | 2.5×, none | 1.9×, none | met |
| No output schema: like a raw handler | 5.7 and 5.5 µs | 6.7 and 6.8 µs | met |
| Real connections: at most 1.25× the median latency with 1 connection, and 80% of the throughput | 1.10×, 97%, 85% | not measured | met in the first run |

### Routing

Nanoseconds per request. The handler reads the parameters.

| | Goflow | chi | bunrouter | `ServeMux` |
|---|---|---|---|---|
| 1 static route | 169 | 330 | 31 | 237 |
| 50 static routes | 178 | 353 | 49 | 237 |
| 500 static routes | 224 | 403 | 73 | 251 |
| 1 parameter | 180 | 628 | 64 | 186 |
| 5 parameters | 357 | 971 | 282 | 587 |
| GitHub-like routes | 292 | 812 | 162 | 415 |
| Allocations | 1 | 2 to 4 | 0 | 0 to 4 |

Goflow allocates a `Context` for every request and does not reuse it, so that a handler that keeps one cannot see the data of another request. bunrouter allocates nothing. With 1 KB of input and output, a whole request takes about 36,000 ns.

### Validation

Microseconds. "By hand" uses `encoding/json` with `DisallowUnknownFields` and written-out checks. It does less: it accepts duplicate and differently cased names, and does not notice missing numbers and booleans.

| Input | `json.Unmarshal` only | By hand | Goflow |
|---|---|---|---|
| 100 B | 1.7 | 3.5 | 2.5 |
| 1 KB | 12.9 | 18.5 | 19.1 |
| 10 KB | 133 | 180 | 179 |
| 100 KB | 1,257 | 1,503 | 1,855 |
| 1 KB, first field invalid | – | 18.5 | 9.0 |
| 1 KB, 100 unknown fields | – | 41.9 | 34.3 |

### Whole requests without a network

Microseconds for `POST /orders` with the same input and output.

| | By hand | Goflow, input checked | Goflow, input and output checked |
|---|---|---|---|
| 100 B | 5.7 | 5.0 | 6.0 |
| 1 KB | 31.7 | 28.6 | 36.4 |
| 10 KB | 264 | 257 | 306 |
| 100 KB | 2,449 | 2,648 | 3,186 |

In the first run, Goflow with both checks took 1.55 times as long as the code written by hand for 1 KB. Now it is 1.15 times.

### Whole requests over real connections

**These numbers are from the first run**, before Goflow got faster and without chi. In the second run the same server gave results that differed up to fivefold between rounds, so they were discarded.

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
- The runs are shorter than the specification asks for. Real connections had 2 s of warm-up and 5 s of measurement instead of 10 s and 30 s. The other benchmarks ran for 0.5 s per round in the first run and 0.2 s in the second instead of 1 s.
- A run before the second one was discarded as a whole, because other programs kept the computer busy.
