# A practical web server: Asuka, Go, Zig, Bun and Roc

The same small JSON and HTML API five times, each written the way its
own documentation would have it:

- `asuka/`: platform/http's Router, std/json and std/template,
  compiled to C by `asuka build`.
- `go/`: the standard library: net/http's ServeMux, encoding/json and
  html/template.
- `zig/`: Zig 0.17's standard library: std.Io's threaded
  implementation (a thread per connection), std.http.Server, std.json,
  and an arena per request. std has no templates, so the HTML is
  written and escaped by hand.
- `bun/`: Bun 1.4's own APIs: Bun.serve's routes, JSON.stringify and
  JSON.parse, and Bun.escapeHTML. Bun has no templates either, so the
  HTML is a template literal. One process, as Bun.serve runs by
  default; built with `bun build --compile`.
- `roc/`: Roc 0.1.0 on basic-webserver 0.22.0: its Server, the builtin
  Json and pf.Html, built with `roc build --opt=speed` (LLVM).

## The API

1,000 users are made at startup and kept in memory: id, name, email,
age, active, and a bio holding `<b>`, `&` and `"`, so both JSON and
HTML have something to escape.

| endpoint | what it does |
|---|---|
| `GET /api/users/:id` (user) | a path parameter, a lookup, one user as JSON; 404 as JSON |
| `GET /api/users?min_age=&offset=&limit=` (list) | the query read, the 1,000 filtered, a page of 20 as `{"total","users"}` |
| `POST /api/users` (create) | a JSON body decoded and validated: 201 with the new user, or 400 |
| `GET /users/:id` (page) | an HTML page, escaped: the user and 10 others |
| `GET /health` (health) | `ok`, a floor for the server's overhead |

The four give the same answer to each of 16 requests, the edge cases
included (bad ids, offsets past the end, invalid and non-JSON bodies,
unknown paths), and Bun gives Go's answer to 19 like them. JSON is compared parsed, since Roc writes a record's
fields in alphabetical order, and HTML by its text.

## The load

`go/load` is the load generator: 64 keep-alive HTTP/1.1 connections,
each sending a request and reading the whole response before sending
the next. It checks every status, then prints throughput and latency
for the whole run and for each endpoint, plus the server's CPU time
and resident memory from `/proc`. Requests come from a fixed seed: 4,096
of each kind (random ids, filters, offsets and bodies). "mix" is 35%
user, 25% list, 20% create and 20% page. Each other scenario is one
endpoint on its own.

```sh
BIN=$(mktemp -d)
(cd bench/server/go && CGO_ENABLED=0 go build -o "$BIN/go-server" . && CGO_ENABLED=0 go build -o "$BIN/load" ./load)
(cd bench/server/zig && zig build-exe -OReleaseFast main.zig -femit-bin="$BIN/zig-server")
(cd bench/server/bun && bun build --compile --minify main.ts --outfile "$BIN/bun-server")
go run ./cmd/asuka build bench/server/asuka && cp bench/server/asuka/dist/server-bench "$BIN/asuka-server"
(cd bench/server/roc && roc build --opt=speed --output="$BIN/roc-server" main.roc)
SERVER_CPUS=0-3 bench/server/run.sh "$BIN" 4cores > results.jsonl
SERVER_CPUS=0   bench/server/run.sh "$BIN" 1core >> results.jsonl
```

Each server listens on `PORT` (default 8080) at 127.0.0.1. `run.sh`
pins the servers to `SERVER_CPUS` and the load generator to
`LOAD_CPUS` (default `4-7,12-15`). It runs every scenario on every
server, interleaved, `RUNS` times (default 3): 1 s of warm-up, then 5 s
measured. The tables show the median.

## Results

AMD Ryzen 7 8745HS (8 cores, 16 threads), Linux 7.2, 2026-12-02: Go
1.27.4, Zig 0.17.1 (ReleaseFast), Bun 1.4.5, Roc 0.1.0 with basic-webserver
0.22.0 (static musl: the only Linux target it ships), Asuka at
e3437abe with the two memory fixes below. Zig's rows are from a rerun
with std's per-thread signal stack turned off (see below), and Bun's
from a run of its own with the same settings. The servers ran on
physical cores 0–3 (or on core 0 alone), without their SMT siblings. The load
generator ran on the other four cores and never used more than 4.4 of
its 8 CPUs, so it wasn't the limit. All 144 runs had no errors. The
three runs of each cell differed by under 6%, except the mix on four
cores (Go's 14%, Zig's 7.5%) and Bun's list on four cores (6.5%).

"cores busy" is the server's CPU time over the measured time.
"CPU µs/req" is that time divided by the requests: the cost of a
request, however many cores served it.

### Four cores

| scenario | server | req/s | p50 | p99 | cores busy | CPU µs/req | peak RSS |
|---|---|---:|---:|---:|---:|---:|---:|
| **mix** | Roc | 36,271 | 1.69 ms | 4.11 ms | 3.51 | 97.0 | 16 MB |
| | Go | 71,947 | 230 µs | 6.10 ms | 3.09 | 42.9 | 25 MB |
| | Zig | **402,713** | **131 µs** | **542 µs** | 3.18 | **7.9** | 8 MB |
| | Bun | 98,366 | 601 µs | 1.33 ms | 0.84 | 8.6 | 61 MB |
| | Asuka | 127,332 | 495 µs | 732 µs | 1.78 | 13.9 | 16 MB |
| user | Roc | 77,284 | 814 µs | 1.76 ms | 3.18 | 41.1 | 16 MB |
| | Go | 333,010 | 144 µs | 856 µs | 3.16 | 9.5 | 25 MB |
| | Zig | **514,422** | 111 µs | 439 µs | 3.06 | 5.9 | 9 MB |
| | Bun | 141,668 | 423 µs | 890 µs | 0.77 | 5.4 | 62 MB |
| | Asuka | 192,831 | 356 µs | 525 µs | 1.38 | 7.2 | 16 MB |
| list | Roc | 21,914 | 2.88 ms | 5.80 ms | 3.29 | 150.2 | 16 MB |
| | Go | 34,530 | 446 µs | 10.98 ms | 2.99 | 86.3 | 25 MB |
| | Zig | **292,796** | 207 µs | 594 µs | 3.40 | 11.6 | 9 MB |
| | Bun | 69,565 | 855 µs | 1.70 ms | 0.87 | 12.5 | 65 MB |
| | Asuka | 70,103 | 898 µs | 1.17 ms | 1.85 | 26.3 | 16 MB |
| create | Roc | 73,131 | 845 µs | 1.86 ms | 3.28 | 44.9 | 16 MB |
| | Go | 293,428 | 159 µs | 985 µs | 3.24 | 11.1 | 25 MB |
| | Zig | **491,961** | 118 µs | 440 µs | 3.09 | 6.3 | 9 MB |
| | Bun | 111,563 | 543 µs | 1.12 ms | 0.82 | 7.3 | 65 MB |
| | Asuka | 184,443 | 374 µs | 549 µs | 1.40 | 7.6 | 16 MB |
| page | Roc | 18,701 | 3.28 ms | 7.37 ms | 3.76 | 201.1 | 16 MB |
| | Go | 99,821 | 473 µs | 2.59 ms | 3.68 | 36.8 | 25 MB |
| | Zig | **509,875** | 114 µs | 431 µs | 3.07 | 6.0 | 8 MB |
| | Bun | 122,464 | 481 µs | 1.07 ms | 0.81 | 6.6 | 65 MB |
| | Asuka | 91,914 | 681 µs | 919 µs | 1.82 | 19.8 | 16 MB |
| health | Roc | 83,923 | 751 µs | 1.59 ms | 3.17 | 37.8 | 16 MB |
| | Go | 358,836 | 134 µs | 809 µs | 3.09 | 8.6 | 25 MB |
| | Zig | **550,548** | 104 µs | 414 µs | 3.04 | 5.5 | 9 MB |
| | Bun | 151,351 | 398 µs | 821 µs | 0.75 | 4.9 | 64 MB |
| | Asuka | 193,775 | 355 µs | 509 µs | 1.21 | 6.3 | 16 MB |

### One core

| scenario | server | req/s | p50 | p99 | cores busy | CPU µs/req | peak RSS |
|---|---|---:|---:|---:|---:|---:|---:|
| **mix** | Roc | 26,805 | 1.85 ms | 9.01 ms | 0.93 | 34.7 | 13 MB |
| | Go | 36,227 | 1.75 ms | 4.01 ms | 0.92 | 25.3 | 17 MB |
| | Zig | **108,019** | **476 µs** | 1.80 ms | 0.81 | **7.5** | 8 MB |
| | Bun | 101,216 | 588 µs | **1.33 ms** | 0.83 | 8.2 | 61 MB |
| | Asuka | 59,128 | 1.11 ms | 1.78 ms | 0.89 | 15.1 | 15 MB |
| user | Roc | 45,420 | 1.38 ms | 2.03 ms | 0.90 | 19.8 | 13 MB |
| | Go | 96,778 | 653 µs | 1.58 ms | 0.82 | 8.5 | 17 MB |
| | Zig | 133,989 | 457 µs | 1.34 ms | 0.77 | 5.7 | 8 MB |
| | Bun | **142,100** | 422 µs | 913 µs | 0.76 | 5.4 | 61 MB |
| | Asuka | 119,424 | 525 µs | 750 µs | 0.81 | 6.8 | 15 MB |
| list | Roc | 16,158 | 3.89 ms | 5.82 ms | 0.95 | 58.7 | 13 MB |
| | Go | 19,202 | 3.59 ms | 8.85 ms | 0.95 | 49.3 | 17 MB |
| | Zig | **76,020** | 797 µs | 2.77 ms | 0.84 | 11.1 | 8 MB |
| | Bun | 70,436 | 850 µs | 1.72 ms | 0.85 | 12.1 | 63 MB |
| | Asuka | 36,291 | 1.89 ms | 2.96 ms | 0.92 | 25.5 | 15 MB |
| create | Roc | 30,674 | 2.12 ms | 3.31 ms | 0.93 | 30.4 | 13 MB |
| | Go | 84,443 | 751 µs | 1.80 ms | 0.83 | 9.8 | 17 MB |
| | Zig | **129,286** | 474 µs | 1.36 ms | 0.78 | 6.0 | 7 MB |
| | Bun | 113,529 | 533 µs | 1.15 ms | 0.81 | 7.1 | 65 MB |
| | Asuka | 114,830 | 548 µs | 771 µs | 0.81 | 7.1 | 15 MB |
| page | Roc | 24,592 | 2.52 ms | 3.96 ms | 0.93 | 38.0 | 13 MB |
| | Go | 27,960 | 2.29 ms | 5.03 ms | 0.94 | 33.7 | 17 MB |
| | Zig | **132,202** | 464 µs | 1.34 ms | 0.77 | 5.8 | 8 MB |
| | Bun | 124,544 | 475 µs | 1.05 ms | 0.80 | 6.4 | 65 MB |
| | Asuka | 46,128 | 1.40 ms | 2.25 ms | 0.92 | 19.8 | 15 MB |
| health | Roc | 45,920 | 1.36 ms | 1.95 ms | 0.90 | 19.6 | 13 MB |
| | Go | 105,790 | 597 µs | 1.45 ms | 0.80 | 7.6 | 17 MB |
| | Zig | 141,499 | 431 µs | 1.32 ms | 0.76 | 5.4 | 7 MB |
| | Bun | **152,607** | 395 µs | 810 µs | 0.74 | 4.9 | 59 MB |
| | Asuka | 134,768 | 467 µs | 655 µs | 0.79 | 5.8 | 15 MB |

## What it says

- **Zig is the fastest almost everywhere**: 3.2× Asuka's throughput
  and 5.6× Go's in the mix on four cores, and 1.8× Asuka's on one. On
  one core, Bun edges it on health and user (8% and 6%). On the plain
  endpoints (health, user, create) its cost per request is close to
  Asuka's (5.4–6.3 µs against 5.8–7.6 µs). The gap is in the work:
  writing 20 records as JSON costs Zig 11.1 µs and Asuka 25.5 µs, and
  the page 5.8 µs against 19.8 µs. Part of the page's gap is the
  method: Zig writes the HTML by hand with no template engine (std has
  none), while Asuka renders std/template and Go html/template. Zig
  also uses all four cores, and the least memory (7–9 MB), once its
  alternate signal stack is turned off (`std_options` in zig/main.zig).
  By default std gives every thread 256 KiB of thread-local memory for
  a crash's stack trace, resident from the thread's start: with a
  thread per connection, the server peaked at 44 MB, and 10 MB without
  it, at the same speed.
- **Asuka comes second on four cores.** It uses 1.2–3.3× less CPU per
  request than Go and 2–10× less than Roc, but more than Bun (level on
  create). On one core it beats Go on every endpoint (1.6× in the mix,
  1.9× on the list, 1.65× on the page). Its p99 stays about
  1.5× its p50: the tightest tails after Zig's on four cores. On one
  core its p99 is the lowest of the five on user, create and health
  (about half Zig's), and level with Zig's in the mix.
- **Asuka didn't scale past about two cores** in this run.
  platform/http had one thread that accepted, read and wrote, and ran
  every handler on the main thread. Given four cores it used 1.2–1.8,
  and Go, using all four, beat it on the light endpoints (health, user,
  create: 1.6–1.9×). `http.serve(workers:)` (rfcs/0020) runs it on a
  loop per core since: see [Workers](#workers-rfcs0020) below.
- **Bun is fast on one core, and stays there.** Bun.serve runs
  JavaScript on one thread, so it never used more than 0.87 of the four
  cores, and its numbers are the same on one core and four. Per request
  it's the cheapest after Zig in the mix (8.2 µs against Asuka's 15.1
  and Go's 25.3), and the cheapest of all on health and user:
  JavaScriptCore's JIT, with JSON and HTML escaping in native code. On one core it beats Asuka on every endpoint but
  create (level): 1.7× in the mix, 1.9× on the list, 2.7× on the page.
  On four, Asuka's two threads put it ahead (1.3× in the mix, 1.65× on
  create), except on the page (Bun 1.3×) and the list (level). On one
  core against Go's four, Bun still beats Go in the mix, on the list and
  on the page. Its memory is the largest: 59–65 MB. One process per core
  (`reusePort`) would scale it, as Node's cluster does; that isn't
  measured here.
- **Go's tail is long under multi-core load**: p99 6 ms against a
  230 µs p50 in the mix, and 11 ms on the list, which allocates most
  (GC).
- **Roc gets worse per request as cores are added**: 35 µs a request
  in the mix on one core, 97 µs on four. basic-webserver runs Roc on a
  fixed pool of handler threads fed through a mutex and condition
  variable, with tokio and hyper for I/O. On Linux it ships only for
  musl, so the Roc app's allocations go through musl's malloc. Our
  guess is that one or both of these is where the time goes, but
  `perf` wasn't available to confirm it. Using the platform's default
  limits (32 handlers) instead of 64 made no difference.

## Workers (rfcs/0020)

The server now runs `workers: os.cores()` (`WORKERS=n` overrides it):
one event loop per core, each accepting its own connections (Linux's
`SO_REUSEPORT`), reading them, running their handlers and writing the
replies on its own thread. The one-loop server also got cheaper: the
I/O thread's posts batched per turn, epoll, and a program on the
core's own loop rather than GLib's. Asuka alone, measured again as
above (the same machine and settings, three runs, the median; all 36
runs without errors, each cell's runs within 5.5%); before is the
tables above:

### Four cores

| scenario | req/s | before | p50 | p99 | cores busy | CPU µs/req | peak RSS |
|---|---:|---:|---:|---:|---:|---:|---:|
| **mix** | 299,613 | 127,332 | 181 µs | 685 µs | 3.22 | 10.7 | 20 MB |
| user | 500,769 | 192,831 | 109 µs | 335 µs | 2.96 | 5.9 | 20 MB |
| list | 202,191 | 70,103 | 269 µs | 716 µs | 3.48 | 17.2 | 20 MB |
| create | 481,370 | 184,443 | 114 µs | 339 µs | 3.03 | 6.3 | 20 MB |
| page | 258,225 | 91,914 | 214 µs | 704 µs | 3.31 | 12.8 | 20 MB |
| health | 559,575 | 193,775 | 97 µs | 350 µs | 2.82 | 5.0 | 20 MB |

### One core

| scenario | req/s | before | p50 | p99 | cores busy | CPU µs/req | peak RSS |
|---|---:|---:|---:|---:|---:|---:|---:|
| **mix** | 67,317 | 59,128 | 1.03 ms | 1.47 ms | 0.88 | 13.0 | 12 MB |
| user | 132,757 | 119,424 | 472 µs | 646 µs | 0.79 | 5.9 | 12 MB |
| list | 41,499 | 36,291 | 1.57 ms | 2.68 ms | 0.92 | 22.1 | 12 MB |
| create | 127,622 | 114,830 | 493 µs | 687 µs | 0.79 | 6.2 | 12 MB |
| page | 52,495 | 46,128 | 1.22 ms | 2.09 ms | 0.90 | 17.2 | 12 MB |
| health | 152,658 | 134,768 | 413 µs | 547 µs | 0.76 | 5.0 | 12 MB |

- **2.4–2.9× on four cores.** Asuka uses 2.8–3.5 of them and answers
  more than Go on every endpoint (4.2× in the mix, 1.5× on health) and
  than Bun (3× in the mix); health's 560k is level with Zig's 551k,
  user and create within 3% of Zig's. Zig still leads in the mix
  (1.3×), on the list (1.4×) and on the page (2×): what's left is the
  work, JSON and the template.
- **A request costs less**: 10.7 µs in the mix against 13.9, with no
  handoff between two threads; tails stay tight (p99 under 0.75 ms on
  every endpoint, 3–4× the p50).
- **On one core, 11–14% faster** (one loop, as `os.cores()` is 1
  there): health's 153k is level with Bun's, the best of the five.
- **Memory**: 20 MB on four cores (four loops' heaps and stacks), 12
  MB on one, where no GLib is loaded any more.

## Asuka's memory: two fixes

The first run of this benchmark measured Asuka's peak RSS at 255 MB on
four cores (32 MB on one), against Go's 25 MB. Two causes, both fixed
with this benchmark:

- **A program loaded GTK.** A program's host on Linux
  (platform/desktop/program/headless.c) runs GLib's main loop, and got
  it from `asuka_linux()`, which loads the toolkit too: GTK 4 and
  libadwaita, which map about 110 libraries (GStreamer, Vulkan, CUPS…),
  19 MB resident before any request. The HTTP and WebSocket clients and
  TLS (fetch.c, websocket.c, tls.c) did the same. They now call
  `asuka_linux_glib()`, which opens only GLib, GObject and GIO. A
  program's idle RSS went from 30 MB to 13.6 MB.
- **The ready queue waited for posts to stop.**
  `ak_sched_run_posted` (core/src/rt/sched.c) ran callbacks posted from
  other threads until none were left, and only then the ready queue:
  where a task's end is handled (its future's waiters) and what it
  held is let go. With the server's thread on a core of its own, a new
  request is always posted by the time the main thread finishes one,
  so finished handler tasks piled up for seconds. Live memory went up
  and down between 12 and 138 MB, and the ready ring grew to 4 MB and
  stayed. The ready queue now runs after each batch of posted
  callbacks (test: `run_posted_runs_ready_between_posts` in
  core/test/rt_test.c). This also stops an awaiting handler (a timer, a
  fetch) from being starved while requests keep coming.

With both, Asuka's peak RSS is 16 MB on four cores and 15 MB on one,
below Go's 25 MB and 17 MB. The mix also got 6% faster (120k to 127k
req/s), with the allocator no longer churning hundreds of megabytes.

What this doesn't measure: a database or other I/O inside a handler
(the data is in memory), HTTP/2, TLS, or a client on another machine.
Go's numbers are with its standard library: a faster router or JSON
package would move them, as a framework (http.zig, zap) might Zig's.
