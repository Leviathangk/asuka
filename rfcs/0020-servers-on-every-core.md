# 0020: Servers on every core: `http.serve(workers:)`, handlers that run in parallel

- **Status**: Implemented (milestones 1, 3 and 4; stage 1, processes,
  not: see Decisions)
- **Created**: 2026-12-02
- **Related**: bench/server (the measurements), DESIGN.md (Threads,
  platform/http's server), 0011 (workers), the `spawn-captures-state`
  diagnostic, 0018 (what a function does), 0019 (platform packages);
  Rust's actix-web and tokio, Go's net/http, Node's cluster

## Summary

- **`http.serve(port, handler, workers: n)`** answers requests on n
  event loops, one per core, instead of one. Without `workers` nothing
  changes: one loop, the main thread's, as today.
- **The handler is copied to each loop, as `spawn` copies its block**:
  it may use values, not state, stores, views or a file's `var`s, and
  the compiler says so, with the rule `spawn` already has. What it
  captures is made immortal once and read by every loop, never copied
  per request.
- **Each loop answers its own connections, start to end**: the kernel
  spreads them (`SO_REUSEPORT`), and a request is read, handled and
  answered on one thread, with no handoff, as Go's and Zig's are.
- **Two stages.** First, processes: `serve` forks a copy of the program
  per extra loop (Linux, macOS). Then threads: the core's scheduler and
  signal graph become per loop, and the loops share one process.
  The language doesn't change between them.

```asuka
async fn main() throws {
  let users = try loadUsers()          // made once, read by every loop
  let api = http.Router()
    .get("/api/users/:id", async req => {
      if let u = users.find(u => u.id == req.param("id").toInt()) {
        return http.Reply.json(u)
      }
      return http.Reply.json(Problem(error: "not found"), status: 404)
    })
  let s = try await http.serve(8080, api.handler(), workers: os.cores())
  await s.wait()
}
```

## Why

platform/http's server (core/src/std/httpserver.c) has one thread that
accepts, reads, parses and writes, and posts each request to the main
thread, where its handler runs as a task. Two threads: it can't use
more than about two cores. bench/server measured it against Go, Zig and
Roc on four cores (an 8-core Ryzen, the load generator on the others):

| | Roc | Go | Zig | Asuka |
|---|---:|---:|---:|---:|
| mix, req/s | 36k | 72k | 417k | 127k |
| health, req/s | 84k | 359k | 550k | 194k |
| CPU µs a request (mix) | 97 | 43 | 7.7 | 13.9 |
| cores busy (mix) | 3.5 | 3.1 | 3.2 | 1.8 |

Asuka's request costs a third of Go's, but Go uses all four cores and
Asuka under two. The time per thread says where it stops:

| | req/s | main thread | server's thread |
|---|---:|---:|---:|
| mix | 130k | 1.00 | 0.78 |
| health | 197k | 0.52 | 0.68 |

On the mix the main thread is full: the handlers' work is the limit. On
health neither thread is: each request crosses from the server's thread
to the main thread and its reply back, a lock and a wake-up each way,
and the round trips are the limit.

Running copies of the program on the same four cores, each on its own
port with its share of the connections, is what `workers` would do:

| copies | mix req/s | health req/s | peak RSS each |
|---:|---:|---:|---:|
| 1 | 127k | 197k | 15 MB |
| 2 | 245k | 364k | 15 MB |
| 3 | 235k | 401k | 13 MB |
| 4 | 222k | 399k | 13 MB |

Two copies, two threads each, fill four cores: 1.9× on the mix (3.4×
Go's), Go's throughput on health. A loop that does its own I/O (stage
2) needs one thread, not two, so n loops fill n cores.

## How others do it

- **Go**: a goroutine per connection, on as many threads as cores, the
  network's waits parked by the runtime. Handlers run in parallel and
  share memory, which a concurrent garbage collector and the locks the
  program takes keep safe: bench/server's Go spent 43 µs a request, and
  its p99 was 6–11 ms under load.
- **Zig** (std.Io, bench/server's): a thread per connection, reading,
  handling and writing; an arena per request; nothing shared but what's
  read-only. The fastest, and the largest (64 threads' stacks, 44 MB);
  shared mutable state and memory safety are the program's to get right.
- **Rust** has two: tokio's work stealing (axum), where any task may move
  to any thread, so what it holds must be `Send` and what's shared
  `Arc<Mutex<T>>`; and actix-web's thread per core, a single-threaded
  runtime on each, a connection kept on the one that accepted it, so a
  handler may hold `Rc` and `RefCell`. The compiler checks both.
- **Node** (cluster) and Python's servers (gunicorn): processes, each
  single-threaded, sharing a port.

Asuka's values are reference counted without atomics, its state has no
locks, and its scheduler and signal graph are one per process. Tokio's
model would need atomic counts on every value (every program pays) and
locks on state. Actix's needs neither: nothing moves between loops while
it runs. Asuka already has its check: what `spawn` and a `worker` take
are values, which the compiler holds them to (`spawn-captures-state`).

## The language

`workers: int = 1` on `http.serve`. With more than one:

- **The handler runs on any of the loops.** Its closure, and the closures
  it calls (the router's, the route handlers), are checked as `spawn`'s
  block is: values, a file's `let`s that are values, functions, pure
  code (0018) and platform calls that may run on any thread (below). Not
  state, stores, views, a file's `var`, a closure that captures one, or a
  platform object made on another thread. The error is
  `spawn-captures-state`'s: it's the same rule, said for the handler.
- **What it captures is shared, read-only.** `serve` makes the captured
  values immortal (`ak_make_immortal`: a count that never changes, which
  any thread may read, as the core's constants are). A handler that
  changes one changes its own copy: an immortal value's count is more
  than one, so copy on write copies it.
- **Nothing a handler does in one loop is seen in another**, except
  through what's outside the program: a database, a cache server, a
  file. A `worker` (0011) is shared in stage 2, where its calls are
  messages to its thread from any loop; in stage 1 each process has its
  own.
- **`onError`** is copied too and called on the loop that failed.
- **`Server.close()` and `wait()`** stop and wait for every loop. A loop
  that crashes takes its process (stage 1) or the program (stage 2)
  with it, as a crash does today.

`os.cores()` (new: platform/os) is the cores the program may run on (its
affinity), what `workers` is usually given.

### Platform calls on any thread

A handler may call platform code that the core runs on whatever thread
calls it: platform/http's client, platform/sqlite, platform/fs, the
clock, crypto. Code a host implements (a `platform interface` in Swift
or Kotlin, a view) runs on the main thread only. A `platform fn` says
which it is (`platform fn ... anythread`, or the reverse as the
default: open question 3); the checker reads it as it reads purity
(0018).

## Stage 1: processes

`serve` with `workers: n` binds its port with `SO_REUSEPORT`, then forks
n − 1 copies of the process before its server starts any thread. Each
child is the parent as it was at `serve`: its values (the captured ones
included) copied by the system on write, its main thread running its own
loop and server. The parent answers too, and closing the server closes
the children (a pipe each; a child whose parent dies exits).

- Linux and macOS. Windows has no fork: `workers` there waits for stage
  2 and serves with one loop (said once on stderr).
- A fork copies one thread. The core's own threads (the timer thread,
  spawn's workers, an I/O thread of another server) are stopped before
  and started again after in each process (`pthread_atfork`), and its
  locks reset. A thread the core doesn't own (a C library's, GLib's
  worker threads) may hold a lock the child never gets back, so `serve`
  refuses to fork while one runs: `ServerError.workers(reason:)`, saying
  which. A program's host (platform/desktop/program/headless.c) starts
  GLib's main loop, not its worker threads; a program that has used a
  package that starts them gets the error.
- Memory: each process has its own heap: 13–15 MB each in bench/server,
  some of it pages the children share with the parent until written.

Stage 1 needs no change in the core's scheduler and ships what the
measurements above show.

## Stage 2: threads

One process, a loop per thread:

- **The scheduler per loop.** sched.c's ready ring, posted queues,
  timers and trim become a `ak_loop`'s, reached through a thread-local
  (`ak_vm_cur` already is one; `ak_sig` is already a pointer). `ak_post`
  posts to the loop that's current, or one it's given; a timer's thread
  wakes the loop that set it. The main thread's loop is the first,
  so an app with one loop is what it is today.
- **The signal graph per loop.** Handlers on other loops don't write
  state (the check), so their graph only holds their tasks' owners.
- **The server does its own I/O.** Each loop has its own listening
  socket (`SO_REUSEPORT`) and its connections in its own poll (epoll
  on Linux, kqueue on Apple's, IOCP's Wait on Windows), read and written
  on the loop's thread: no handoff, one thread a loop. The single-loop
  server keeps its thread, so a UI app's main thread never waits on a
  socket.
- **Allocation is already per thread** (mimalloc's pages). A value made
  on one loop stays on it; a `worker`'s results cross as they do today.
- **Workers are shared**: a `worker`'s queue takes calls from any loop
  and answers on the loop that called.

Stage 2 works on Windows too, needs no fork and its caveats, and drops
the per-process heaps and the duplicated read-only data.

## Also: one loop, faster

Neither stage helps a server that keeps one loop (a phone's app with a
server, `workers` left at 1). Its round trips can be cheaper, measured
with bench/server's health scenario:

- Posts batched: the server's thread posts the requests it read in one
  turn as one callback, and the main thread sends replies as one
  command per turn, not one each.
- epoll (and kqueue) for the server's thread, not `poll()` over every
  connection each turn.
- A program that loads no GLib package runs the core's own loop, not
  GLib's (`g_idle_add` per post).

## Not doing

- **Atomic reference counts on every value**, so that tasks could move
  between threads (tokio's model). Every program, a UI's included, would
  pay for it in every retain and release.
- **Handlers that write state from any loop**, with locks. The UI's
  state is the main thread's (DESIGN.md), and a lock-free graph is what
  keeps it cheap.
- **A pool of threads running one VM under a lock** (Python's GIL). One
  handler at a time is today's limit.
- **Running `main` again in each process** (Node's cluster without
  preloading): what a program does before `serve` (a migration, a log
  line) would run n times. Forking at `serve` copies it done.

## Tests

- The checker: `spawn-captures-state` for a handler given to `serve`
  with `workers` that reads state, a store, a file's `var`, or calls a
  main-thread-only platform fn, through a route's closure and a function
  it calls; none for one that captures values (lang/diag's wrong and
  right programs; the check's own tests).
- The core (C, the fake host): a server with 4 loops answers every
  connection, each on one loop, counted per loop; closing it disposes
  every loop's handlers' owners and runs their cleanups (stage 2); a
  handler's change to a captured value isn't seen by another request.
- Stage 1: the fork refused while a thread the core doesn't own runs;
  children gone when the parent's server closes, and when the parent is
  killed.
- bench/server: `workers: 2` and `workers: 4`, the tables above
  measured again, and the single-loop numbers not worse.

## Open questions

1. Stage 1 or straight to stage 2? Stage 1 is small and measured, but
   fork's rule about other threads may refuse real programs (ones that
   used a GLib-based package before serving). If it does often, stage 1
   isn't worth shipping on its own.
2. `workers` on phones: a phone's server is rarely busy enough, and an
   app's handlers may want its state. Allow it there, or desktop and
   programs only?
3. Which way does a `platform fn` default: any thread (most of the
   core's are) or main only (every host's are)? The core's are few and
   known; packages' are many.
4. `spawn-captures-state` reused, or a code of its own for handlers
   (rfcs/0015: one per rule)? It's the same rule; its message would
   name the handler.
5. Stage 2's loops and `spawn`'s workers: share the threads (fewer
   threads, a busy loop slows a spawn), or keep them apart?

## Decisions

1. **Straight to stage 2; no fork.** A fork copies one thread, and the
   core has others it would have to stop and restart around it (the
   timer thread, spawn's pool, another server's I/O thread, platform/net's),
   with their locks; a child would start with its parent's random
   generator (ChaCha20, seeded once) and draw the same numbers until
   reseeded; Apple's libdispatch and GLib's worker threads aren't
   fork-safe, and a program host had loaded GLib at its start; Windows
   has none. Stage 2 needs none of it, and one loop a thread does what
   two copies of two threads did (below).
2. **`workers` wherever a server can listen**, phones too: nothing in
   the language is per target, and a phone's app that doesn't need it
   leaves it at 1.
3. **A `platform fn` is the main thread's unless it says `anythread`**
   (the standard library's and the platform SDK's that the core
   implements: platform/http's, sqlite's, fs's, os's, the clock's,
   crypto's, command's, net's...). `pure` ones are any thread's too.
   A package's own (Swift, Kotlin, C) stay the main thread's.
4. **`spawn-captures-state`**, its text saying the handler's case: it's
   one rule.
5. **Loops and spawn's pool apart.** A handler's `spawn` runs on the
   pool every loop shares, its result posted back to the loop that
   spawned; a worker's calls likewise answer on their caller's loop.
6. **A platform object on a loop**: its methods run on the main thread
   (a sync call waits there for its answer, an async one's comes back to
   the loop), so a handler may use a database or a keychain a platform
   interface opens. A method that takes a callback isn't allowed there
   (the checker's, and the core refuses one at run time): the callback
   would run on the main thread.
7. **The shared values are never freed.** They're immortal, and the main
   thread may still hold them (uncounted now), so nothing can tell when
   the last use ends: the server keeps its dispatch closures (and what
   they hold) for the program's life, where a leak checker sees them. A
   program serves once; one that serves again and again with new
   closures keeps each one's.

## What was built

- **The checker** (lang/check/threads.go): a handler given to `serve`
  with `workers` (any value but a literal 1), and what it calls, through
  route closures and local functions, checked as `spawn`'s block:
  state, stores, a file's `var`, a `var` something changes, a platform
  fn that isn't `anythread` or `pure`, a platform method that takes a
  callback. The compiler flags the functions that use the main thread's
  (`FMain`, lang/ir), which the core reads at run time.
- **`os.cores()`**: the CPUs the process may run on: its affinity on
  Linux (sched_getaffinity: taskset, a container's cpuset) and Windows
  (GetProcessAffinityMask), Apple's `hw.activecpu`, else the online
  ones; 1 on the web.
- **Loops** (core/src/rt/sched.c, `ak_loop`): the ready ring, the posted
  queue, timers and holds a loop's, `cur` thread-local (the main
  thread's loop by default, so threads that run no loop post to the main
  thread as before); `ak_loop_post` to a given loop. The signal graph
  per loop (`ak_sig` thread-local). spawn, workers, platform/net's and
  command's operations, sqlite's queries, timers and native calls'
  answers go back to the loop that asked; net's and command's tables are
  per loop.
- **The server** (core/src/std/httpserver.c): the group on the main
  thread, a loop a thread, each its own listener (Linux:
  `SO_REUSEPORT`), its I/O and handlers on that thread; `ak_share`
  checks and freezes the dispatch closure (rt/obj.c).
- **One loop, faster**: the I/O thread's posts batched per turn, the
  main thread's commands waking it only when its queue was empty; epoll
  and kqueue (sock.c's poller, poll() elsewhere), a connection's
  interest changed only when it changes and timeouts swept when due; a
  Linux program on the core's own loop until a package loads GLib.

### Measured

bench/server, the same machine and settings as above (four cores, the
load generator on the other four, 64 connections), each cell one run of
3 s after 1 s of warm-up:

| scenario | before | workers 1 | workers 2 | workers 4 |
|---|---:|---:|---:|---:|
| mix | 127k | 130k | 166k | 301k |
| user | 193k | 203k | 272k | 517k |
| list | 70k | 70k | 107k | 203k |
| create | 184k | 194k | 257k | 477k |
| page | 92k | 91k | 142k | 256k |
| health | 194k | 203k | 305k | 576k |

With 4 workers the mix used 3.27 cores at 10.9 µs a request (one loop:
1.66 at 12.8): what the handoff between two threads cost is gone too.
Health's 576k is above Zig's 551k (bench/server/README.md's median of three 5 s runs: 560k, level with it; the mix 300k). Peak RSS: 15 MB with one loop, 23 MB
with four. Two workers fill two cores, not four: each loop is one
thread. With 512 connections on one loop, epoll answered 200k a second
at a p99 of 4.3 ms, poll() 194k at 5.0 ms; with four loops 589k. The
core's own loop instead of GLib's: the same throughput, 3 MB less.

## Milestones

1. The checker's rule for `serve` with `workers`, and `os.cores()`.
2. Stage 1: fork at serve, `SO_REUSEPORT`, children's lifetime; Linux
   and macOS; bench/server's Asuka with `workers`.
3. One loop, faster: batched posts, epoll and kqueue, the core's loop
   for programs without GLib.
4. Stage 2: the scheduler and signal graph per loop, a server's I/O on
   its loop's thread, shared workers; Windows.
