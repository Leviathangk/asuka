# A practical web server: Asuka, Go, Zig, Bun and Roc

The same small JSON and HTML API five times, each written the way its
own documentation would have it:

- `asuka/`: platform/http's Router, std/json and std/template,
  compiled to C by `asuka build`; `http.serve(workers: os.cores())`, a
  loop per core (rfcs/0020).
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
unknown paths), and Bun gives Go's answer to 19 like them. JSON is
compared parsed, since Roc writes a record's fields in alphabetical
order, and HTML by its text.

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

AMD Ryzen 7 8745HS (8 cores, 16 threads), Linux 7.2, 2026-12-02 (four
cores) and 2026-12-03 (one core): Go 1.27.4, Zig 0.17.1 (ReleaseFast),
Bun 1.4.5, Roc 0.1.0 with basic-webserver 0.22.0 (static musl: the only
Linux target it ships), Asuka at b45836fb, with `workers: os.cores()`
(rfcs/0020): four event loops on four cores, one on one. The five ran
together, interleaved, on physical cores 0–3 (or on core 0 alone),
without their SMT siblings. The load generator ran on the other four
cores and never used more than 4.8 of its 8 CPUs, so it wasn't the
limit. All 180 runs had no errors. The three runs of each cell
differed by under 6%, except Roc's (up to 16%, its page on one core),
Go's mix on four cores and health on one (6–7%), and Zig's list on one
(6.3%).

"cores busy" is the server's CPU time over the measured time.
"CPU µs/req" is that time divided by the requests: the cost of a
request, however many cores served it.

### Four cores

| scenario | server | req/s | p50 | p99 | cores busy | CPU µs/req | peak RSS |
|---|---|---:|---:|---:|---:|---:|---:|
| **mix** | Roc | 36,934 | 1.66 ms | 4.05 ms | 3.52 | 95.2 | 13 MB |
| | Go | 71,726 | 231 µs | 6.15 ms | 3.05 | 42.5 | 25 MB |
| | Zig | **422,609** | **127 µs** | **506 µs** | 3.17 | **7.5** | 19 MB |
| | Bun | 106,546 | 556 µs | 1.20 ms | 0.82 | 7.7 | 51 MB |
| | Asuka | 311,860 | 177 µs | 556 µs | 3.29 | 10.6 | 18 MB |
| user | Roc | 79,165 | 798 µs | 1.69 ms | 3.20 | 40.4 | 12 MB |
| | Go | 340,336 | 142 µs | 829 µs | 3.16 | 9.3 | 21 MB |
| | Zig | **526,789** | 111 µs | 414 µs | 3.07 | 5.8 | 19 MB |
| | Bun | 143,870 | 416 µs | 885 µs | 0.76 | 5.3 | 51 MB |
| | Asuka | 515,473 | 109 µs | 314 µs | 3.01 | 5.8 | 18 MB |
| list | Roc | 21,776 | 2.89 ms | 5.84 ms | 3.26 | 149.7 | 13 MB |
| | Go | 35,003 | 441 µs | 10.95 ms | 2.99 | 85.4 | 25 MB |
| | Zig | **297,120** | 206 µs | 565 µs | 3.40 | 11.4 | 19 MB |
| | Bun | 75,202 | 800 µs | 1.42 ms | 0.86 | 11.4 | 52 MB |
| | Asuka | 206,095 | 265 µs | 634 µs | 3.52 | 17.1 | 18 MB |
| create | Roc | 72,854 | 847 µs | 1.91 ms | 3.26 | 44.8 | 13 MB |
| | Go | 296,648 | 159 µs | 950 µs | 3.24 | 10.9 | 23 MB |
| | Zig | **497,456** | 118 µs | 430 µs | 3.09 | 6.2 | 19 MB |
| | Bun | 118,952 | 513 µs | 967 µs | 0.81 | 6.8 | 51 MB |
| | Asuka | 486,857 | 113 µs | 323 µs | 3.05 | 6.3 | 18 MB |
| page | Roc | 17,948 | 3.36 ms | 8.90 ms | 3.73 | 207.6 | 13 MB |
| | Go | 101,749 | 462 µs | 2.55 ms | 3.68 | 36.1 | 25 MB |
| | Zig | **512,462** | 113 µs | 426 µs | 3.08 | 6.0 | 18 MB |
| | Bun | 128,898 | 455 µs | 1.00 ms | 0.80 | 6.2 | 52 MB |
| | Asuka | 267,514 | 205 µs | 645 µs | 3.38 | 12.6 | 18 MB |
| health | Roc | 84,919 | 740 µs | 1.61 ms | 3.17 | 37.3 | 13 MB |
| | Go | 368,127 | 132 µs | 776 µs | 3.11 | 8.4 | 25 MB |
| | Zig | 552,848 | 103 µs | 415 µs | 3.05 | 5.5 | 19 MB |
| | Bun | 154,087 | 392 µs | 797 µs | 0.74 | 4.8 | 52 MB |
| | Asuka | **583,329** | 95 µs | 273 µs | 2.92 | 5.0 | 18 MB |

### One core

| scenario | server | req/s | p50 | p99 | cores busy | CPU µs/req | peak RSS |
|---|---|---:|---:|---:|---:|---:|---:|
| **mix** | Roc | 25,547 | 1.97 ms | 9.35 ms | 0.93 | 36.5 | 12 MB |
| | Go | 36,126 | 1.76 ms | 4.09 ms | 0.92 | 25.4 | 17 MB |
| | Zig | **106,328** | **479 µs** | 1.93 ms | 0.82 | **7.7** | 8 MB |
| | Bun | 105,855 | 566 µs | **1.21 ms** | 0.82 | 7.7 | 51 MB |
| | Asuka | 67,120 | 1.03 ms | 1.55 ms | 0.88 | 13.0 | 13 MB |
| user | Roc | 44,385 | 1.41 ms | 2.16 ms | 0.90 | 20.3 | 12 MB |
| | Go | 97,719 | 647 µs | 1.57 ms | 0.82 | 8.4 | 17 MB |
| | Zig | 134,494 | 455 µs | 1.35 ms | 0.77 | 5.7 | 8 MB |
| | Bun | **144,570** | 417 µs | 873 µs | 0.76 | 5.2 | 51 MB |
| | Asuka | 132,972 | 471 µs | 689 µs | 0.78 | 5.9 | 13 MB |
| list | Roc | 14,669 | 4.30 ms | 5.58 ms | 0.95 | 64.7 | 12 MB |
| | Go | 19,012 | 3.68 ms | 7.80 ms | 0.95 | 49.8 | 17 MB |
| | Zig | **75,385** | 799 µs | 2.69 ms | 0.84 | 11.2 | 8 MB |
| | Bun | 72,928 | 823 µs | 1.61 ms | 0.84 | 11.6 | 51 MB |
| | Asuka | 41,424 | 1.57 ms | 2.69 ms | 0.92 | 22.1 | 13 MB |
| create | Roc | 31,371 | 2.08 ms | 3.40 ms | 0.94 | 29.8 | 12 MB |
| | Go | 85,421 | 743 µs | 1.74 ms | 0.82 | 9.6 | 17 MB |
| | Zig | **129,298** | 475 µs | 1.33 ms | 0.78 | 6.0 | 8 MB |
| | Bun | 116,605 | 524 µs | 1.00 ms | 0.81 | 6.9 | 51 MB |
| | Asuka | 127,585 | 492 µs | 685 µs | 0.79 | 6.2 | 13 MB |
| page | Roc | 20,880 | 2.92 ms | 4.90 ms | 0.94 | 45.0 | 12 MB |
| | Go | 28,005 | 2.28 ms | 5.25 ms | 0.94 | 33.7 | 17 MB |
| | Zig | **130,622** | 468 µs | 1.35 ms | 0.77 | 5.9 | 8 MB |
| | Bun | 129,597 | 458 µs | 974 µs | 0.79 | 6.1 | 51 MB |
| | Asuka | 52,049 | 1.23 ms | 2.09 ms | 0.90 | 17.4 | 13 MB |
| health | Roc | 45,389 | 1.36 ms | 2.38 ms | 0.90 | 19.8 | 12 MB |
| | Go | 103,728 | 606 µs | 1.53 ms | 0.80 | 7.7 | 17 MB |
| | Zig | 140,562 | 434 µs | 1.33 ms | 0.76 | 5.4 | 8 MB |
| | Bun | **152,772** | 392 µs | 802 µs | 0.74 | 4.9 | 51 MB |
| | Asuka | 151,354 | 415 µs | 582 µs | 0.76 | 5.0 | 13 MB |

## What it says

- **Zig is the fastest in the mix**: 1.4× Asuka's throughput on four
  cores, 5.9× Go's, and level with Bun on one core (1.6× Asuka's). Its
  lead is in the work: writing 20 records as JSON costs Zig 11.4 µs a
  request and Asuka 17.1 µs, and the page 6.0 µs against 12.6 µs. Part
  of the page's gap is the method: Zig and Bun write the HTML by hand
  (neither has a template engine), while Asuka renders std/template and
  Go html/template. Zig's memory is 8 MB on one core and 19 MB on four
  in this run, but 8–14 MB in runs of its own on four: what moves it is
  how many 2 MB pages the kernel gives its threads' memory (this
  machine's transparent huge pages are `always`). That's after turning
  off std's alternate signal stack (`std_options` in zig/main.zig): by
  default std gives every thread 256 KiB of thread-local memory for a
  crash's stack trace, resident from the thread's start, and with a
  thread per connection the server peaked at 44 MB, at the same speed.
- **Asuka comes second on four cores, and first on health.** With a
  loop per core it uses 2.9–3.5 of the four: 4.3× Go's throughput in
  the mix, 2.9× Bun's, 8.4× Roc's. On health it answers 583k requests a
  second, 5% more than Zig; on user and create it's 2% behind Zig.
  Each request costs 1.6–5× less CPU than Go's. Its p99 is the lowest
  of the five on user, create and health (273–323 µs), and within 10%
  of Zig's in the mix. Its memory is 18 MB on four cores, 13 MB on one.
- **On one core Asuka beats Go everywhere** (1.4–2.2×) and Bun on
  create (1.1×), level with it on health. Bun leads it in the mix
  (1.6×), on the list (1.8×) and on the page (2.5×): JavaScriptCore's
  JIT, with JSON and HTML escaping in native code, against Asuka's
  compiled C, std/json and std/template. Asuka's p99 is again the
  lowest on user, create and health.
- **Bun is fast on one core, and stays there.** Bun.serve runs
  JavaScript on one thread, so it never used more than 0.86 of the four
  cores, and its numbers are the same on one core and four. Its
  requests are cheap: the cheapest of all on user and health (4.8–5.3
  µs), and next to Zig's in the mix (7.7 µs). On one core it edges Zig
  on user and health (7–9%) and is level with it in the mix and on the
  page. On four, Asuka and Zig are 2.9× and 4× ahead in the mix, and Go
  overtakes it on the light endpoints; Bun on one core still beats Go
  on four in the mix, on the list and on the page. Its memory is the
  largest: 51 MB. One process per core (`reusePort`) would scale it, as
  Node's cluster does; that isn't measured here.
- **Go's tail is long under multi-core load**: p99 6 ms against a
  231 µs p50 in the mix, and 11 ms on the list, which allocates most
  (GC).
- **Roc gets worse per request as cores are added**: 37 µs a request
  in the mix on one core, 95 µs on four. basic-webserver runs Roc on a
  fixed pool of handler threads fed through a mutex and condition
  variable, with tokio and hyper for I/O. On Linux it ships only for
  musl, so the Roc app's allocations go through musl's malloc. Our
  guess is that one or both of these is where the time goes, but
  `perf` wasn't available to confirm it. Using the platform's default
  limits (32 handlers) instead of 64 made no difference.

## Workers (rfcs/0020)

The server runs `workers: os.cores()` (`WORKERS=n` overrides it): one
event loop per core, each accepting its own connections (Linux's
`SO_REUSEPORT`), reading them, running their handlers and writing the
replies on its own thread. Before it, platform/http had one thread
that accepted, read and wrote, and ran every handler on the main
thread: given four cores, Asuka used 1.2–1.8 of them. The one-loop
server also got cheaper: the I/O thread's posts batched per turn,
epoll, and a program on the core's own loop rather than GLib's.
Asuka's req/s before (at e3437abe with the memory fixes below, measured
on 2026-12-02 with the same settings) and now (the tables above):

| scenario | four cores, before | now | | one core, before | now | |
|---|---:|---:|---:|---:|---:|---:|
| **mix** | 127,332 | 311,860 | 2.4× | 59,128 | 67,120 | +14% |
| user | 192,831 | 515,473 | 2.7× | 119,424 | 132,972 | +11% |
| list | 70,103 | 206,095 | 2.9× | 36,291 | 41,424 | +14% |
| create | 184,443 | 486,857 | 2.6× | 114,830 | 127,585 | +11% |
| page | 91,914 | 267,514 | 2.9× | 46,128 | 52,049 | +13% |
| health | 193,775 | 583,329 | 3.0× | 134,768 | 151,354 | +12% |

A request in the mix costs 10.6 µs of CPU, from 13.9, with no handoff
between two threads; before, Go beat Asuka on health, user and create
on four cores (1.6–1.9×), and now Asuka beats Go on every endpoint.
Memory went from 16 to 18 MB on four cores (four loops' heaps and
stacks), and from 15 to 13 MB on one, where no GLib is loaded any more.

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

With both, Asuka's peak RSS was 16 MB on four cores and 15 MB on one
(before workers), below Go's 25 MB and 17 MB. The mix also got 6% faster (120k to 127k
req/s), with the allocator no longer churning hundreds of megabytes.

What this doesn't measure: a database or other I/O inside a handler
(the data is in memory), HTTP/2, TLS, or a client on another machine.
Go's numbers are with its standard library: a faster router or JSON
package would move them, as a framework (http.zig, zap) might Zig's.
