# Programs

Besides apps and packages, Asuka makes **programs**: command-line
tools, with no window and no views. A program is a package whose files
declare `fn main()`, as Go's `package main` and Cargo's `src/main.rs`
are. It's built as an app is: the same language, the same packages
(`std/json` and `std/time`, `platform/fs`, `platform/http`,
`platform/sqlite`...), compiled to a native executable for macOS,
Windows and Linux.

```asuka
import platform/os

fn main() {
  let name = os.args().first() ?? "world"
  print("Hello, {name}!")
}
```

## Making one

```sh
asuka new --bin greet   # asuka.toml, and main.asuka with main and a test
cd greet
asuka run -- Ada        # Hello, Ada!
asuka test              # its test blocks
asuka build             # an executable, dist/greet
```

`asuka new` makes an app, `asuka new --bin` a program, and `asuka pkg
new` a package ([Packages](packages.md#making-a-package)). A project that's an app can ship programs too, in
directories of their own: see [An app's programs](#an-apps-programs).

## main

`fn main()` is where the program starts. It takes no parameters (the
arguments are `os.args()`) and returns nothing (`os.exit(code)` says the
exit code); it may be `async` and may throw. A package with `fn main`
has no `app` block and declares no components: a program shows no
views. Only the package a program is made of has an entry: a `main` in
a package it imports is a function as any other.

```asuka
import platform/fs

async fn main() throws {
  let text = try await spawn { try fs.readText("notes.txt") }
  print("{text.lines().count()} lines")
}
```

The program runs as follows:

- The packages' values are made (their `let`s), then `main` runs. An
  async `main` runs as a task: `await` lets other work run while it
  waits, as in an app, and nothing holds the main thread.
- When `main` returns, the program ends with the exit code 0. What it
  started and left running (a stream it was reading, a task of a
  package's) is cancelled first: their `defer`s run.
- An error `main` throws, or doesn't catch, ends it with 1: `error: `
  and the error's message go to stderr, with where it was thrown, the
  innermost function first:

  ```text
  error: bad name fail
      check (main.asuka:18)
      main (main.asuka:8)
  ```

- `os.exit(code)` ends it at once with `code`: stdout and stderr are
  flushed (what a [writer](#many-lines-a-writer) holds too), but
  `defer`s and other tasks don't run.
- Ctrl-C ends an async `main` as its cancellation, as its own end
  would: its `defer`s run, then every task's, and the exit code is 130
  (128 and the signal's number: a terminate, `kill`'s default, is 143;
  a hangup 129). A second Ctrl-C ends it at once, as one ends a `main`
  that isn't async, since code that doesn't await can't be cancelled.
  `os.signals()` hands them to the program instead ([Signals](#signals)).
- `print(a, b)` writes a line to stdout, its values separated by spaces;
  `eprint` writes one to stderr. Both take `separator:` and
  `terminator:` (`print("…", terminator: "")` ends without a line
  ending). Each is written at once; many lines go faster through a
  [writer](#many-lines-a-writer).

## The process: platform/os

| Function | What it does |
|---|---|
| `os.args()` | the arguments, without the program itself |
| `os.program()` | the program as it was started (`argv[0]`) |
| `os.env(name)` | an environment variable's value, `none` when it isn't set |
| `os.environ()` | every environment variable, `[string: string]` |
| `os.cwd()` | the working directory |
| `os.exit(code)` | ends the process at once (its type is `never`) |
| `os.readLine()` | a line of stdin without its line ending, `none` at its end; it waits for the line |
| `os.readAll()` | the rest of stdin, as `bytes` |
| `os.lines()` | stdin's lines as they come (a `Stream<string>`), read on another thread: the program goes on meanwhile |
| `os.writeTo(.stdout, text)`, `writeBytesTo` | text or bytes as they are, without a line ending, to `.stdout` or `.stderr` |
| `os.writer(.stdout)` | a `Writer` (`write(text)`, `writeBytes(data)`, `flush()`): many writes gathered and written a block at a time ([below](#many-lines-a-writer)) |
| `os.terminal(.stdout)` | whether a stream is a terminal (a person), not a pipe or a file: colors and prompts only for one |
| `os.signals(kinds)` | the signals of kinds as they come (a `Stream<os.Signal>`: `.interrupt`, `.term`, `.hangup`), which then don't end the program |
| `os.hostname()`, `os.pid()`, `os.ppid()` | the machine's name, the process's id and its parent's |
| `os.user()` | who the process runs as: a `User` with `name`, `home`, `uid` and `gid` (`none` on Windows) |
| `os.target()`, `os.arch()` | the system and the CPU it runs on: a `Target` (`.macOS`, `.windows`, `.linux`...) and an `os.Arch` (`.arm64`, `.amd64`...) |
| `os.executable()` | the program's own file, an absolute path with its links resolved: what it ships beside itself is in `fs.dir(os.executable() ?? ".")` |

### Many lines: a writer

`print` and `os.writeTo` write at once, a system call each: right for a
line now and then, slow for a million. `os.writer(.stdout)` gathers
what's written in a buffer (64 KiB; `size:` sets it) and writes it out
a block at a time, as Go's `bufio.Writer` and Rust's `BufWriter` do:

```asuka check
import platform/os

fn main() {
  let out = os.writer(.stdout)
  for i in 0..<100000 {
    out.write("line {i}\n")
  }
}
```

What a writer holds goes out when its buffer fills, on `out.flush()`,
before anything else written to its stream (`print`, `eprint`,
`os.writeTo`, a log line: they keep their place among its lines),
before the program reads stdin or starts a command, while it waits
with nothing else to run (an `await`), and when it ends: `main` returns
or throws, `os.exit`, a signal. A program that never calls `flush()`
loses nothing. The buffer is the stream's: every writer of stdout
shares one, and a `Writer` is a value whose copies write to it too, so
nothing happens when one goes away. Call `flush()` when the output must
be seen now: a progress line, or a program at the other end of a pipe
waiting for it.

Compiled, `out.write("line {i}\n")` allocates nothing: the line is
built in the function's frame and copied into the buffer. In a test,
`FakeOS.run` keeps a writer's output with the rest (`o.stdout()`). In
`spawn`, a writer writes at once. In an app, where stdout goes to the
system's log, what's written goes out after each event.

### Signals

A program that has something to finish first (a file half written, a
server's requests in flight) reads the signals itself: while a stream
reads a kind, that kind doesn't end the program, and the program decides
what to do. `os.signals()` reads Ctrl-C and a terminate; `os.signals([.hangup])`
the hangup a daemon takes to mean "read the config again".

```asuka check
import platform/os

async fn main() throws {
  let jobs = ["a", "b", "c"]
  for await s in os.signals() {
    eprint("{s}: finishing {jobs.count()} jobs first")
    break
  }
}
```

On Windows, Ctrl-C and Ctrl-Break are `.interrupt`, and the console
closing, the user logging off or the system shutting down `.term`, for
which Windows waits a few seconds. Phones and the web have no signals:
the stream gives none.

```asuka
import platform/os

async fn main() throws {
  var total = 0
  for await line in os.lines() {
    total += line.toInt() ?? 0
  }
  print(total)
  if os.env("DEBUG") != none {
    eprint("summed stdin")
  }
}
```

On a phone and the web, an app's `os.args()` is empty, stdin is empty
and `os.exit` throws: an app there can't end its own process. A desktop
app's `os.args()` are its own process's.

## Command-line flags: std/flag

`os.flags<T>()` reads the command line into a `T`, from what the
compiler knows of `T`: no table of flags to keep in step with the
fields. It's `platform/os`'s: the process's arguments, read by
`std/flag`'s `flag.parse<T>(args)`, which is pure.

```asuka
import platform/os

enum Unit { lines, words, bytes }

/// Counts what's in files.
struct Options {
  /// -v Say each file's count.
  verbose: bool = false
  /// -u What to count.
  unit: Unit = .lines
  /// How many files at once.
  jobs: int = 4
  /// Names to leave out.
  skip: [string] = []
  /// The files to count.
  files: [string]
}

fn main() {
  let o = os.flags<Options>()
  print("{o.unit} in {o.files.count()} files, {o.jobs} at once")
}
```

- A field **with a default** is an option: `dryRun` is `--dry-run`. Its
  doc comment is its line in the help; a first word `-x` (a letter or a
  digit) is its short name.
- A `bool` is a switch: `--verbose`, `-v`; `--no-color` turns off one
  that's on by default (`color: bool = true`), and `--color=false` says
  it too.
- An `int`, a `float`, a `string`, or an enum's case without a payload
  (`--unit words`: its name in kebab case) takes a value: `--jobs 8`,
  `--jobs=8`, `-j8`, `-j 8`. An array may be given again and again
  (`--skip a --skip b`); an optional may be left out.
- Short switches group: `-vf` is `-v -f`, and `-vu words` gives `-u`
  its value.
- A field **without a default** is an argument, in the order of the
  fields: an array takes the rest (it's the last), an optional may be
  left out (after the ones that may not).
- `--` ends the options: what comes after is arguments, `-x` or not.
- `-h` and `--help` print the help and exit with 0; `--version` prints
  asuka.toml's `version` and exits with 0.
- A mistake prints what's wrong, with the usage, and exits with 2:

  ```text
  error: unknown option --jbos (did you mean --jobs?)

  Usage: wc [options] [<files>...]

  For more, try 'wc --help'.
  ```

The struct's doc comment is the help's first line:

```text
Counts what's in files.

Usage: wc [options] [<files>...]

Arguments:
  [<files>...]  The files to count.

Options:
  -v, --verbose                   Say each file's count.
  -u, --unit <lines|words|bytes>  What to count. (default: lines)
      --jobs <n>                  How many files at once. (default: 4)
      --skip <skip>...            Names to leave out.
  -h, --help                      Show this help.
      --version                   Show the version.
```

What the parser can't take is a compile error at the field: a default
that isn't written out (a function's result), a map, `-h` as a short
name, a switch without a default. `flag.parse<T>(args, program:)`
reads the arguments it's given, without printing or exiting: it throws
a `flag.FlagError` (`.help(text)`, `.version(text)`, `.usage(problem,
usage, program)`), which `os.flags` prints before it exits; `flag.help<T>()`
is the help.

### Commands

An enum whose cases carry structs of options is a set of commands, as
`git add` and `git commit` are: `os.flags<Command>()`, or a field
of a struct of the enum's type, which comes after the struct's own
options. A case's doc comment is its line in the help; `tool add
--help` shows the command's own.

```asuka
import platform/os

struct AddOptions {
  /// -f Add ignored files too.
  force: bool = false
  /// The files to add.
  paths: [string]
}

struct CommitOptions {
  /// -m The commit's message.
  message: string = ""
}

/// A tiny version control.
enum Command {
  /// Add files to the index.
  add(AddOptions)
  /// Record the index.
  commit(CommitOptions)
  /// Show the working tree's state.
  status
}

struct Cli {
  /// -q Say less.
  quiet: bool = false
  command: Command
}

fn main() {
  let cli = os.flags<Cli>()
  match cli.command {
    .add(o) => print("adding {o.paths}")
    .commit(o) => print("committing: {o.message}")
    .status => print("on main")
  }
}
```

## Other programs: platform/command

`platform/command` runs other programs. Their arguments are a list, passed
as they are, never through a shell: a file name with a space or a `;` is
one argument. What blocks (reading a pipe, waiting for the end) happens
on other threads, so the main thread doesn't wait.

```asuka
import platform/command

async fn main() throws {
  let out = try await command.run("git", ["status", "--short"])
  print(out.text())

  let p = try command.start("ping", ["-c", "3", "example.com"])
  for await line in p.lines() {
    print("> {line}")
  }
  print("ping exited with {await p.wait()}")
}
```

- `command.run(program, args, cwd:, env:, clearEnv:, stdin:, check:)`
  runs a program to its end and returns an `Output`: its `code`,
  `stdout` and `stderr` (bytes; `text()` and `errorText()` as text,
  `ok()`). `stdin:` is given to it; `check: true` makes a code that
  isn't 0 a `CommandError.failed`.
- `command.status(program, args, …)` runs one with the program's own
  stdin, stdout and stderr (what it prints shows) and returns its code.
- `command.start(program, args, …, stdin:, stdout:, stderr:)` starts one
  and returns a `Process`: its `pid`, `stdout()` and `stderr()` (streams
  of bytes) or `lines()` and `errorLines()`, `write(text)` and
  `closeStdin()`, `wait()`, `output()` (everything, then the code) and
  `kill(.term)`. Each stream is a `Stdio`: `.piped` (the default for
  stdout and stderr), `.inherit` or `.null` (stdin's default).
- A program is looked for on `PATH` unless it's a path; `env:` goes over
  the program's environment (`clearEnv: true`: it alone). No such
  program is `CommandError.notFound`.
- A task that's cancelled while it waits for a program (`run`,
  `output`, `wait`) ends the program too.
- An exit code a signal caused is 128 and the signal's number on macOS
  and Linux. On Windows a program is found as `CreateProcess` finds it
  (`.exe` added); a `.bat` or `.cmd` runs through `cmd /c` given as the
  program.

There's no `command.shell("…")`: a shell reads quotes, `$` and `;` in
the text it's given, which is how a file name becomes a command. To run
a shell's line on purpose, run the shell: `command.run("sh", ["-c",
line])`.

It runs in programs and in desktop apps (macOS, Windows, Linux); an app
on a phone or the web can't run other programs
(`CommandError.unsupported`).

## The terminal: platform/term

`platform/term` is the terminal a program runs in: it styles what the
program prints where the terminal shows it, and asks the person at it. This one makes a project: a name asked for, a question before
it overwrites, and colors a `--color` flag can turn on or off.

```asuka check
import platform/fs
import platform/os
import platform/term

/// Makes a project.
struct Options {
  /// When to use colors.
  color: term.ColorMode = .auto
  /// Where to make it (the name asked for, if not given).
  dir: string?
}

async fn main() throws {
  let o = os.flags<Options>()
  term.setColors(o.color)
  let name = await term.prompt("Project name:", default: "demo") ?? "demo"
  let target = try fs.abs(o.dir ?? name)
  if fs.exists(target) && !(await term.confirm("{target} exists. Overwrite?")) {
    eprint("{term.red("error:", stream: .stderr)} nothing was made")
    os.exit(1)
  }
  try await spawn { try fs.mkdirAll(target) }
  print("{term.green("✓")} made {term.bold(target)}")
}
```

```text
$ new
Project name: [demo] notes
✓ made /home/ann/notes
```

- **Style.** `term.bold(text)`, `dim`, `italic`, `underline` and the
  eight colors (`red`, `green`, `yellow`, `blue`, `magenta`, `cyan`,
  `white`, `black`) wrap text in the terminal's codes. `std/text`'s
  `Style` says several at once and is a value to keep: `let warn =
  text.Style(color: .yellow, bold: true)`, then `term.paint(t, warn)`
  (`warn.paint(t)` writes the codes whatever the terminal: it's pure).
  It has the bright colors (`.brightRed`) and a `background`. Styled text
  inside styled text keeps its own style, and the outer one goes on
  after it.
- **When styles show.** Only when the stream is a terminal, `NO_COLOR`
  isn't set ([no-color.org](https://no-color.org)) and `TERM` isn't
  `dumb`; `FORCE_COLOR` turns them on even into a pipe (`0` or `false`:
  off). Each style function takes `stream:` (`.stdout` unless said),
  the stream it's printed to. `term.colors(.stderr)` says what was
  decided, and `term.setColors(.always)`, `.never` or `.auto` overrides
  it, for both streams or for one (`stream:`). A field `color:
  term.ColorMode = .auto` is a `--color always|never|auto` flag. On
  Windows, the console is set to show the codes (its virtual terminal
  processing) the first time.
- **Questions.** `term.prompt(question, default:)` asks and returns the
  line typed, without spaces around it: an empty answer is `default`
  (shown as `[demo]`), and `none` means stdin ended (Ctrl-D, a closed
  pipe). `term.confirm(question, default: false)` asks `[y/N]` (`[Y/n]`
  when the default is true) until it gets y, yes, n, no or nothing.
  `term.secret(question)` reads a line with the terminal's echo off, for
  a password or a token; the echo comes back when the line is read, when
  the task is cancelled and when Ctrl-C ends the program. The questions
  go to stderr, as git's and gh's do, so stdout stays the program's
  output when it's piped (`new | tee log`). They're `async`: the line is
  read on another thread, and the program's other tasks go on.
- **Size.** `term.width()` and `term.height()` are the terminal's
  columns and rows (`COLUMNS` and `LINES` first, when they're numbers),
  `none` when no stream is a terminal: `term.width() ?? 80`.

A test answers the questions with `os.fake(stdin:)`, and finds them in
`o.stderr()`. Its streams aren't terminals, so nothing is styled, unless
the test says otherwise with `os.fake(env: ["FORCE_COLOR": "1"])` or
`term.setColors(.always)`; only `os.fake`'s `env:` counts, so the
environment the tests run in doesn't change what they print. On a phone
and the web there's no terminal: no styles, `prompt` gives `none` and
`width` is `none`.

### An aligned table

A column lines up when each of its cells takes as many of the
terminal's columns, which isn't what `count()` says: a Chinese,
Japanese or Korean character, a fullwidth form and most emoji take two,
a combining accent and a zero-width joiner none. `std/text`'s
`text.width(t)` counts columns as terminals draw them, a grapheme cluster at a time
(as Rust's unicode-width and `Bun.stringWidth` do), its escape codes
none, so styled text measures as it shows. `text.padEnd`, `padStart`,
`center`, `truncate` (an `…` where it's cut, never half a character)
and `fit` (exactly a width: truncated, then padded, `align: .end` for
numbers) work by it, and `text.table(rows)` lays a whole table out:

```asuka check
import platform/term
import std/text

struct Row {
  name: string
  city: string
  score: int
}

fn main() {
  let rows = [Row(name: "王小明", city: "北京", score: 98), Row(name: "Ana", city: "Lisboa 🇵🇹", score: 7), Row(name: "佐藤花子", city: "東京", score: 85)]
  var cells = [["Name", "City", "Score"]]
  for r in rows {
    cells.push([r.name, r.city, "{r.score}"])
  }
  print(text.table(cells, align: [.start, .start, .end], width: term.width()))
}
```

```text
Name      City       Score
王小明    北京          98
Ana       Lisboa 🇵🇹      7
佐藤花子  東京          85
```

Each column is as wide as its widest cell, `gap:` spaces apart (2);
with `width:`, the widest columns give way until the lines fit, their
cells truncated (here: the terminal's width, none when the output is
piped). East Asian Ambiguous characters (`±`, `…`) take one column, as
terminals show them unless they're set otherwise, and a tab or another
control character none: expand tabs first. `std/flag`'s help lines its
options up the same way.

## Logging: platform/log

`platform/log` writes what a program does as it does it: lines at a level
(`debug`, `info`, `warn`, `error`), each a message and fields that say
what it was about. This one backs files up: `-v` shows each file, and
`--json` writes lines for a machine to read.

```asuka check
import platform/fs
import platform/log
import platform/os

/// Copies files into a directory.
struct Options {
  /// -v Says what it does, file by file.
  verbose: bool = false
  /// Writes JSON lines, for a machine to read.
  json: bool = false
  /// Where to copy them.
  to: string = "backup"
  /// The files.
  files: [string]
}

async fn main() throws {
  let o = os.flags<Options>()
  if o.verbose {
    log.setLevel(.debug)
  }
  if o.json {
    log.setFormat(.json)
  }
  let run = log.with(["to": o.to])
  try await spawn { try fs.mkdirAll(o.to) }
  for file in o.files {
    run.debug("copying", ["file": file])
    let target = fs.join([o.to, fs.base(file)])
    try await spawn { try fs.copy(from: file, to: target) } catch e {
      run.error("copy failed", ["file": file, "error": "{e}"])
      os.exit(1)
    }
  }
  run.info("copied", ["files": o.files.count()])
}
```

```text
$ backup -v notes.md todo.md
2026-11-19 10:04:05.120 DEBUG copying                                  to=backup file=notes.md
2026-11-19 10:04:05.123 DEBUG copying                                  to=backup file=todo.md
2026-11-19 10:04:05.125 INFO  copied                                   to=backup files=2
```

- **Fields.** A line's fields are a `[string: json.Value]`: any value
  JSON can say goes in one as it is (`["port": port, "tls": true,
  "peer": peer]`; a value converts to a `json.Value` where one is
  expected), so a JSON line writes a number as a number. As text, a
  string is its text and anything else its JSON; a value with spaces,
  quotes or `=` is quoted (`path="my notes.md"`). `log.with(fields)`
  is a `Logger` whose lines all carry them, and its `with` adds more; a
  line's own field of the same name replaces the logger's.
- **Levels.** Lines below the least level aren't written. It's info,
  unless `ASUKA_LOG` says otherwise (`debug`, `info`, `warn`, `error` or
  `off`, as Rust's `RUST_LOG`), or the program does with
  `log.setLevel(.debug)`, which counts over it: that's why the program
  above sets it only when `-v` is given. A line that isn't written costs a
  check, but its fields are still made, as any call's arguments are:
  put `if log.enabled(.debug) { … }` around those that take work.
- **Formats.** At a terminal, the time (local) is dimmed and the level
  colored, as `platform/term` decides for stderr (`NO_COLOR`, `FORCE_COLOR`,
  `term.setColors`). `log.setFormat(.json)` writes a JSON object a line,
  as Go's `log/slog` does:
  `{"time":"2026-11-19T10:04:05.125+08:00","level":"INFO","msg":"copied","to":"backup","files":2}`;
  `time: false` leaves the time out, for a service whose logs journald
  or a container's runtime stamps already.
- **Where they go.** A program's lines go to stderr, so stdout stays its
  output (`backup | tee list`). An app's go where its platform's
  developers look: unified logging on iOS and macOS (Xcode's console,
  Console.app), logcat on Android, the browser's console on the web
  (`console.debug` to `console.error`, by level), the debugger's output
  on Windows; stderr on Linux, and on a desktop when the app was started
  from a terminal. `asuka dev` prints them in its terminal too.

A test finds the lines in `o.stderr()`, stamped by the test's clock
(`2026-01-01 00:00:00.000` and on), and only `os.fake(env:)` sets
`ASUKA_LOG` there.

## Files and directories: platform/fs

A program reads and writes files with `platform/fs`, as an app does
([Data](data.md)), and finds them with what a command-line tool needs:

- `fs.home()`: the user's home directory (`HOME`, `USERPROFILE` on
  Windows; in a test, `os.fake`'s `env:` when it has them).
- `fs.tempDir()`: the directory for temporary files (`TMPDIR`, else
  `/tmp`; on Windows, `GetTempPath`'s).
- `fs.abs(path)`: `path` made absolute against the working directory,
  and cleaned.
- `fs.walk(dir, skip:)`: everything under a directory, at every depth,
  as `Entry`s (`path`, `name`, `isDir`, `size`, `modified`): each
  directory, then what's in it, in name order. `skip:` names directories
  it doesn't go into; it doesn't go into links to directories either.

```asuka check
import platform/fs

async fn main() throws {
  let root = try fs.abs(".")
  let entries = try await spawn { try fs.walk(root, skip: [".git", "node_modules"]) }
  let sources = entries.filter(e => !e.isDir && fs.ext(e.name) == ".asuka")
  print("{sources.count()} files in {root}")
  let config = fs.join([fs.home(), ".config", "count", "config.toml"])
  if fs.exists(config) {
    print("using {config}")
  }
}
```

The calls that touch the disk (`walk`, `readText`, `exists`...) block
until the system answers: a large tree is walked in `spawn { }`, so
the program's other tasks go on. A failure is an `FsError`, as for every
call of `platform/fs`: a directory it may not list is `.denied(path)`.

### Large files, a part at a time

`readText` reads a file whole. One too large for that (a log, an
export) is read a part at a time: `fs.lines(path)` gives its lines as a
stream, reading 64 KB at a time and closing the file after the last.
`fs.open(path, mode:)` gives a `File` to read or write as the program
goes: `readLine()`, `read(count:)`, `readAll()`, `write(data)`,
`writeText(text)`, `seek(offset, from:)`, `size()`, `flush()` and
`close()`, each waiting on another thread. Its modes are `.read`,
`.write` (from empty), `.append` and `.readWrite`.

```asuka check
import platform/fs

/// Copies a log's error lines to another file, a line at a time.
async fn main() throws {
  let out = try await fs.open("errors.log", mode: .write)
  defer { try? await out.close() }
  var kept = 0
  for await line in fs.lines("server.log") {
    if line.contains("ERROR") {
      try await out.writeText(line + "\n")
      kept += 1
    }
  }
  print("{kept} errors")
}
```

What's written reaches the file as the buffer fills, on `flush()` and
on `close()`; close a `File` when it's done, as `defer` does above.

`fs.glob(pattern)` lists the paths a pattern matches, sorted: `*`, `?`,
`[a-z]`, `{a,b}` (in a raw string, `r"…"`, where `{` isn't an
interpolation) and `**` for any directories. `fs.matches(pattern, path)`
tests one path. `fs.chmod(path, 0o755)` sets permissions, `fs.symlink(target, at:)`
and `fs.readLink(path)` make and read symbolic links, and an `Entry` says
`mode` and `isLink`.

```asuka check
import platform/fs

async fn testFiles() throws -> [string] = try await spawn { try fs.glob(r"src/**/*_{test,spec}.asuka") }
```

## Archives and compression: std/archive, std/compress

`std/archive` reads and makes zip and tar archives (`.zip`, `.tar`,
`.tar.gz`) in bytes, and `std/compress` compresses bytes with gzip (or
zlib, or raw DEFLATE); both are pure. Their file forms are
`platform/fs`'s: `fs.listArchive`, `readFromArchive`, `extractArchive`
and `createArchive`, and `fs.compressFile(from: log, to: log + ".gz")`
and `decompressFile`. A file is read and written a piece at a time, so
an archive of any size takes little memory, and the calls block while
they work: make them in `spawn { }`.

An archive from elsewhere is safe to extract: an entry that would land
outside the directory (`../../.profile`, an absolute path, a path
through a link) throws `unsafePath` and nothing is written there, and
`limit:` bounds what it may decompress to (1 GB unless it says), so a
zip bomb can't fill the disk.

```asuka check
import platform/os
import platform/fs

/// pack DIR OUT.zip: archives DIR. unpack ARCHIVE DIR: extracts it.
async fn main() throws {
  let a = os.args()
  if a.count() == 3 && a[0] == "pack" {
    try await spawn { try fs.createArchive(a[2], from: a[1]) }
  } else if a.count() == 3 && a[0] == "unpack" {
    let entries = try await spawn { try fs.listArchive(a[1]) }
    print("{entries.count()} entries")
    try await spawn { try fs.extractArchive(a[1], to: a[2], limit: 8 << 30) }
  } else {
    eprint("usage: pack DIR OUT.zip | unpack ARCHIVE DIR")
    os.exit(2)
  }
}
```

## Many at once

`all(items, f, limit:)` calls an async function with each item at once
and gives the results in the items' order: downloads, requests, other
programs run side by side. `limit:` says how many run at a time; the
first error cancels the rest, and `all` throws it once they've stopped
([Async](language/async.md#async)).

```asuka check
import platform/http
import platform/os

/// Downloads pages, a few at a time.
struct Options {
  /// -j How many at once.
  jobs: int = 4
  /// The pages' URLs.
  urls: [string]
}

async fn main() throws {
  let o = os.flags<Options>()
  let sizes = try await all(o.urls, u => try await http.get(u).body.count(), limit: o.jobs)
  for (u, n) in o.urls.zip(sizes) {
    print("{n}\t{u}")
  }
}
```

## The most of many: std/collections

A priority queue keeps what comes next in order as items come and go:
`std/collections`' `Heap`, by a less-than. Keeping the k greatest of
many is a heap of k whose least is the first to go, so the whole input
is never sorted: each item is one O(log k) step
([Standard library](stdlib.md)).

```asuka check
import std/collections.{Heap}
import platform/os

// The ten words said most often on stdin, with their counts.
fn main() {
  var counts: [string: int] = [:]
  for line in os.readAll().string().lines() {
    for w in line.lower().fields() { counts[w, default: 0] += 1 }
  }
  var top = Heap<(string, int)>(by: (a, b) => a.1 < b.1)
  for (w, n) in counts {
    if top.count() < 10 { top.push((w, n)) } else { let _ = top.pushPop((w, n)) }
  }
  for (w, n) in top.sorted().reversed() { print("{n}\t{w}") }
}
```

## JSON of any shape

A struct reads JSON whose shape the program knows (`json.decode<T>`,
[Data](data.md)). What it can't know, a tool's config or whatever is
piped in, is a `json.Value`: `json.parse(text)` reads any JSON as it is,
`get(key)`, `at(i)` and `asString()`, `asInt()`... look inside, and a
`match` takes its cases (`.object(members)`, `.array(elements)`,
`.string(s)`...). It prints, and `json.encode` writes it, as JSON.

```asuka check
import std/json
import platform/os

/// Prints what's at a path in the JSON on stdin: pick user.emails.0
async fn main() throws {
  var v = try json.parse(os.readAll().string())
  for step in (os.args().first() ?? "").split(".") {
    if step.isEmpty() { continue }
    let next = if let i = step.toInt() { v.at(i) } else { v.get(step) }
    v = next ?? json.Value.null
  }
  match v {
    .string(s) => print(s)       // as text, not quoted
    _ => print(json.encode(v, indent: 2))
  }
}
```

## Config files and data: TOML and CSV

`std/toml` reads a config file into a struct as `std/json` reads JSON:
`toml.decode<Config>(text)`, its fields by their names (a key written
`min-qty` or `min_qty` reads into `minQty`), an optional left out of the
file `none`; `toml.encode(config)` writes one back, and `toml.parse(text)`
reads any document as a `json.Value`. A field the file leaves out is
empty, as with JSON (0, `""`, none), not the struct's default: a setting
that may be missing is an optional, or the struct is made with its
defaults and read only when the file is there. A mistake says where:
`toml: 2:11: min-qty: expected an integer, not a string`.

`std/csv` reads rows: `csv.parse(text)` as `[[string]]`, `csv.decode<T>(text)`
into structs by the header row (a cell read as the field's type: an int,
a float, a bool, an enum's case; an empty one `none` for an optional),
and `csv.encode(rows)` writes them back with the header. A file too big
to hold is read a row at a time from a stream of its lines,
`csv.stream<T>(fs.lines("sales.csv"))`, or `csv.stream<T>(os.lines())`
for stdin's: here a sales file piped in, totalled with
what `~/.config/sales/config.toml` sets.

```toml
currency = "USD"
min-qty = 2
```

```
item,qty,price
"Tea, green",2,3.5
Cake,1,4.25
```

```asuka check
import std/csv
import platform/fs
import platform/os
import std/toml

/// Totals the sales piped in, as a CSV.
struct Config {
  currency: string = "EUR"
  /// Rows of fewer units are left out.
  minQty: int? = none
}

struct Sale {
  item: string
  qty: int
  price: float
}

async fn main() throws {
  let path = fs.join([fs.home(), ".config", "sales", "config.toml"])
  var config = Config()
  if fs.exists(path) {
    config = try toml.decode<Config>(try await spawn { try fs.readText(path) })
  }
  var total = 0.0
  for await sale in csv.stream<Sale>(os.lines()) {
    if sale.qty >= (config.minQty ?? 1) {
      total += sale.price * float(sale.qty)
    }
  }
  print("{total} {config.currency}")
}
```

`separator: "\t"` reads tab-separated values; `comment: "#"` skips the
lines that start with it, `flexible: true` lets rows have different
numbers of fields.

## Text from templates: std/template

`std/template` makes text from a template and a value: a config file,
release notes, an email, code, a page a service returns. Its syntax is
Jinja's (as MiniJinja, Nunjucks and Twig write it): `{{ value }}`, a
filter after a `|`, `{% if %}`, `{% for %}`, `{% include %}`,
`{% extends %}` and `{% block %}`. The data is a struct or a map, read
as `json.encode` writes it, so a template's names are its fields. A raw
string holds a template as it is (in a plain one, `{` starts an
interpolation):

```asuka check
import std/template

struct Change {
  kind: string
  text: string
  issue: int? = none
}

struct Release {
  version: string
  date: string
  changes: [Change]
}

fn main() throws {
  let notes = try template.parse(r"""
    # {{ version }} ({{ date }})

    {% for c in changes %}
    - **{{ c.kind | capitalize }}**: {{ c.text }}{% if c.issue %} (#{{ c.issue }}){% endif %}
    {% else %}
    Nothing changed.
    {% endfor %}
    """)
  let release = Release(version: "1.4.0", date: "2026-11-19", changes: [Change(kind: "added", text: "term.table", issue: 412), Change(kind: "fixed", text: "a crash on empty input")])
  print(try notes.render(release))
}
```

```text
# 1.4.0 (2026-11-19)

- **Added**: term.table (#412)
- **Fixed**: a crash on empty input
```

A statement alone on its line takes the line with it, so the output
has no blank lines where the template's logic is; `{{-` and `-}}` strip
the white space before or after a tag. A field the data hasn't is
undefined: false in an `if`, what `| default("…")` replaces, an error
when it's printed, as an unknown filter is, the error saying where
(`template: notes.md:4:9: c.title is undefined`). A template is parsed
once and rendered as often as asked.

For HTML, the output is escaped: what's printed has its `&`, `<`, `>`,
`"` and `'` written as character references, unless it's marked
`| safe`; `| json` writes a value for a `<script>`. Templates read
together with `template.parseAll`, from the files `std/embed` compiles
in, include and extend each other by name, and those whose names end in
`.html` are escaped:

```asuka
import platform/http
import std/template

struct Note {
  id: int
  text: string
}

// pages: try template.parseAll(embed.texts("templates/*.html")), the files compiled in
fn site(pages: template.Templates, notes: [Note]) -> http.Router = http.Router()
  .get("/notes", req => .html(try pages.render("templates/notes.html", ["notes": notes])))
```

## A web service: platform/http

`http.serve` makes a program an HTTP/1.1 server, as Go's `net/http`
and `Bun.serve` do: each request goes to a handler, an async function
that returns a `Reply`. A `Router` sends requests to handlers by
method and path, `:name` taking a segment of the path.

```asuka check
import platform/http
import platform/os

struct Note {
  id: int
  text: string
}

struct Draft {
  text: string
}

async fn main() throws {
  var notes: [Note] = []
  let api = http.Router()
    .get("/notes", req => .json(notes))
    .get("/notes/:id", req => {
      if let n = notes.find(n => n.id == req.param("id").toInt()) {
        return .json(n)
      }
      return .text("no such note", status: 404)
    })
    .post("/notes", req => {
      let draft = try req.json<Draft>()
      let note = Note(id: notes.count() + 1, text: draft.text)
      notes.push(note)
      return .json(note, status: 201)
    })
  let port = (os.env("PORT") ?? "8080").toInt() ?? 8080
  let server = try await http.serve(port, api.handler(), host: "0.0.0.0")
  print("listening on {server.url}")
  // Ctrl-C or a terminate: the requests in flight are answered first.
  for await _ in os.signals() {
    break
  }
  await server.close(grace: 10s)
}
```

```sh
$ curl -d '{"text":"milk"}' localhost:8080/notes
{"id":1,"text":"milk"}
$ curl localhost:8080/notes/1
{"id":1,"text":"milk"}
```

- `http.serve(port, handler, host:, limits:, onError:)` listens at
  `port` (0: one the system picks, which `server.port` says) and
  returns the `Server` once it does. `host` is `127.0.0.1` unless said:
  only this computer's clients reach it. `"0.0.0.0"` takes every IPv4
  interface's (a container, another machine), `"::"` IPv6's too. An
  address it can't listen at (a port in use) is `ServerError.listen`.
- Each request's handler runs on the main thread as a task of its own,
  so it may await what any task does (a database, `http.get`, another
  program) while the others go on. Reading and parsing requests and
  writing replies happen on the server's own thread; many connections
  are served at once, and kept open between requests. With `workers:`
  it runs on more threads than these two ([Every core](#every-core-workers)).
- A `Request` has its `method`, `path` (as sent, escapes kept),
  `rawQuery` and `query(name)`, `headers` by lower-case name and
  `header(name)` in any case, its `body` (read whole first), `text()`
  and `json<T>()`, the client's `remote` address, and the `params` a
  route matched (`param(name)`).
- A `Reply` is made by `.text`, `.json`, `.html`, `.data` and
  `.redirect`, or as `Reply(status: 204)`; a header's value with lines
  in it is sent once per line (several Set-Cookie). `.stream(body)`
  sends a body as it's made, in chunks, and `.events(stream)`
  server-sent events, which `http.events` and a browser's EventSource
  read; a client that goes away while they're sent cancels the handler.
- A route's pattern has text, `:name` (one segment) and `*name` (the
  rest of the path). Routes are tried in the order they were added; a
  path none has is answered 404, one whose routes take other methods 405
  (with `Allow`), and a GET route answers HEAD too.
- A handler that throws is answered 500 Internal Server Error, and its
  error goes to `onError` (stderr when there's none).
- `http.Limits(headerSize:, bodySize:, connections:, headerTimeout:,
  readTimeout:, idleTimeout:)` says how much it takes and how long it
  waits: 64 KiB of headers, a 16 MiB body, 10000 connections, 30 s for
  a request's headers and for each wait in its body, 60 s between
  requests. What goes past is answered (431, 413, 408) and its
  connection closed.
- `server.close(grace: 10s)` stops it: it stops accepting at once, lets
  the requests in flight be answered, and after `grace` cancels the
  handlers still running (their `defer`s run). `server.wait()` waits
  until it's closed. The server belongs to the task that started it,
  so when `main` returns it closes: `main` awaits `server.wait()`, or,
  as above, the signals that end it. Ctrl-C without a stream reading it
  ends `main`, and with it the server at once: the handlers still
  running are cancelled. Reading `os.signals()` and closing lets them
  answer first ([Signals](#signals)).

With `tls:` it serves HTTPS: `net.serverTLS` takes a certificate and
its key, PEM, as Let's Encrypt and `mkcert` write them, and each
connection speaks TLS 1.2 or 1.3 ([TLS](#tls)).

```asuka check
import platform/fs
import platform/http
import platform/net

async fn main() throws {
  let tls = try net.serverTLS(certificate: try fs.readText("cert.pem"), key: try fs.readText("key.pem"))
  let server = try await http.serve(8443, req => .text("hello over TLS"), host: "0.0.0.0", tls: tls)
  print("listening on {server.url}")
  await server.wait()
}
```

A reverse proxy (Caddy, nginx) can do TLS instead, renewing its
certificates itself: it passes the requests on over HTTP to a server on
`127.0.0.1`, the client's address in `X-Forwarded-For`. A desktop app
serves a local API the same way, from a task, and a phone's app while
it runs; a web page can't listen (`ServerError.unsupported`).

A handler is a function, so a test calls it, or the router, with a
`Request`, no socket between: `let r = try await
api.handle(http.Request(method: "GET", path: "/notes/1"))`.

### Every core: workers

One server uses about two cores: its thread reads and writes, the main
thread runs the handlers. With `workers: n` it runs on n threads, each
an event loop of its own that accepts connections, reads their
requests, runs their handlers and writes their replies, as Go's and
actix-web's servers do; a connection stays on the thread that accepted
it. `os.cores()` is how many cores the program may run on.

```asuka check
import platform/http
import platform/os

struct User {
  id: int
  name: string
}

async fn main() throws {
  let users = [User(id: 1, name: "Ann"), User(id: 2, name: "Bo")]
  let api = http.Router()
    .get("/users/:id", req => {
      if let u = users.find(u => u.id == req.param("id").toInt()) {
        return .json(u)
      }
      return .text("no such user", status: 404)
    })
  let server = try await http.serve(8080, api.handler(), host: "0.0.0.0", workers: os.cores())
  print("listening on {server.url}")
  await server.wait()
}
```

- The handler runs on every thread, many requests at once, so the
  compiler checks it as it checks `spawn`'s block
  ([spawn-captures-state](errors/spawn-captures-state.md)): it may use
  values and what computes with them, not state, a store, a file's
  `var`, a `var` something changes, or a platform function that's the
  main thread's. The notes service above, whose handlers add to
  `notes`, can't have workers: its notes belong in a database.
- What it captures is shared by the threads, read-only: `serve` makes it
  immortal once (no count is kept), so no thread copies it per request.
  A handler that changes a value it captured changes its own copy,
  which no other request sees.
- What the threads share, they share outside the program: a database
  (platform/sqlite's calls are safe from any thread), a worker, a cache
  server. A platform object's methods run on the main thread (the
  handler waits for them); one that takes a callback can't be called
  from a handler with workers.
- On Linux each thread has its own socket at the port, and the system
  spreads the connections between them (`SO_REUSEPORT`); elsewhere the
  threads take turns at one.
- `onError`, `close` and `wait` work as they do with one thread:
  `close` stops every thread, and `onError` is called on the thread
  that failed. A handler that can't be shared (a closure the compiler
  didn't see, from C) is `ServerError.workers`.

In bench/server's API, four threads on four cores answered 2.4 times
the requests one server did in its mix, 2.8 times on its HTML page,
and 2.9 times on its list and on health (560,000 a second).

## Other protocols: platform/net

`platform/net` speaks what isn't HTTP: Redis, SMTP, a game's server, a
protocol of your own. It has TCP connections and servers, UDP
datagrams and DNS lookups, as Go's `net`, Rust's `std::net` and Node's
`net` and `dgram` do; every wait is async, the sockets' work on a
thread of the runtime's own. A line-based server keeps values a client
sets:

```asuka check
import platform/net
import platform/os

async fn main() throws {
  var values: [string: string] = [:]
  let server = try await net.serve(7000, c => {
    for await line in c.lines() {
      let words = line.split(" ", count: 3)
      if words.count() == 3 && words[0] == "SET" {
        values[words[1]] = words[2]
        try await c.write("OK\r\n")
      } else if words.count() == 2 && words[0] == "GET" {
        try await c.write("{values[words[1]] ?? "-"}\r\n")
      } else {
        try await c.write("ERR unknown command\r\n")
      }
    }
  })
  print("listening on {server.address.string()}")
  for await _ in os.signals() {
    break
  }
  await server.close()
}
```

And a client of it:

```asuka check
import platform/net

async fn main() throws {
  let c = try await net.connect("localhost", 7000, timeout: 5s)
  try await c.write("SET greeting hello\r\n")
  print(try await c.readLine())   // OK
  try await c.write("GET greeting\r\n")
  print(try await c.readLine())   // hello
  c.close()
}
```

- `net.connect(host, port, timeout:, noDelay:, keepAlive:)` gives a
  `Conn`. A name is looked up, and its addresses tried as Happy
  Eyeballs does (IPv6's and IPv4's in turn, the next started after
  250 ms, the first to connect kept); `timeout` covers the lookup and
  the connecting.
- A `Conn` reads `read(max:)` (what has come, `none` at the end),
  `readExactly(n)`, `readLine(max:)` (without its `\n` or `\r\n`),
  `readUntil(delimiter, max:)` and `readAll(max:)`, or as a stream,
  `lines()` and `chunks()`; it writes `write(text)` and
  `writeBytes(data)`. `closeWrite()` closes this side's writing (the
  other side reads its end, and may still answer), `close()` the
  connection. `readTimeout` and `writeTimeout` limit each wait
  (`NetError.timedOut`); `localAddress` and `remoteAddress` say where
  the two sides are. One read waits at a time; writes queue, each sent
  whole.
- `net.serve(port, handler, host:, onError:)` handles each client's
  connection with `handler`, a task of its own, many at once; the
  connection closes as the handler returns. `net.listen(port, host:)`
  gives a `Listener` to `accept()` from yourself. `host` is
  `127.0.0.1` unless said; `"0.0.0.0"` takes every IPv4 interface's
  clients, `""` or `"::"` every interface's. Port 0 is one the system
  picks (`server.port`). `server.close(grace:)` stops accepting and
  cancels the handlers still running after `grace` (none by default);
  `server.wait()` waits until it has stopped.
- `net.udp(port:, host:, reuse:)` gives a `UDPSocket`: `send(data,
  to:)`, `sendTo(data, host:, port:)`, `receive(timeout:)` (a
  `Datagram`, its `data` and who it's `from`), `datagrams()`,
  `connect(host, port)`, `joinGroup(ip)` for multicast and
  `setBroadcast(on)`.
- `net.lookup(host)` gives a name's IP addresses, as the system looks
  them up (the hosts file, DNS); `reverseLookup(ip)`, `lookupCNAME`,
  and DNS's records: `lookupMX`, `lookupTXT`, `lookupSRV`, `lookupNS`.
- `net.IP` is an address (`IP.parse("2001:db8::1")`, `isLoopback()`,
  `isPrivate()`, `string()`), `net.Prefix` a network
  (`Prefix.parse("10.0.0.0/8")!.contains(ip)`), `net.Address` an IP and
  a port; `joinHostPort` and `splitHostPort` handle IPv6's brackets
  (`"[::1]:80"`).
- Cancelling the task that waits (a `race` it lost, `withTimeout`, its
  owner going) stops the wait, and what had come by then isn't lost:
  the next read gets it. A write that has begun goes on to its end. A
  socket belongs to the task that made it: when that task ends, it
  closes.
- A failure is a `NetError`: `refused`, `reset`, `timedOut`,
  `unreachable`, `notFound`, `lookupFailed`, `closed`, `ended`,
  `addressInUse`, `addressUnavailable`, `denied`, `tooLarge`,
  `invalid`, `unsupported`, `failed`.

A desktop app and a phone's app (while it runs) use sockets as a
program does; a web page has none (`NetError.unsupported`), though its
IP addresses and host:port helpers work.

### TLS

`net.connectTLS` connects and speaks TLS 1.2 or 1.3 over the
connection, as Go's `tls.Dial` and Node's `tls.connect` do: the
server's certificate is checked for the host before anything of yours
is sent, and what's read and written from then on is a `Conn`'s, as
above.

```asuka check
import platform/net

async fn main() throws {
  let c = try await net.connectTLS("example.com", 443, timeout: 10s)
  try await c.write("GET / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n")
  print(try await c.readLine())   // HTTP/1.1 200 OK
  c.close()
}
```

A protocol that starts in plaintext and then upgrades (SMTP's and
IMAP's STARTTLS, PostgreSQL's SSLRequest) calls `startTLS` on its
connection, in place:

```asuka check
import platform/net

async fn main() throws {
  let c = try await net.connect("mail.example.com", 587)
  let _ = try await c.readLine()   // 220 mail.example.com ESMTP
  try await c.write("STARTTLS\r\n")
  let _ = try await c.readLine()   // 220 Ready to start TLS
  let state = try await c.startTLS("mail.example.com")
  print("{state.version} {state.cipherSuite}")
  try await c.write("EHLO me.example.com\r\n")
}
```

- The server's certificate is checked against the authorities the
  system trusts. On macOS, iOS and Windows the system checks it, as
  Safari and Edge do: what the user and their administrator trust or
  don't, missing intermediates fetched, revocation. On Linux the
  system's CA bundle is read, as Go reads it: `SSL_CERT_FILE`, else the
  first of `/etc/ssl/certs/ca-certificates.crt` (Debian, Ubuntu),
  `/etc/pki/tls/certs/ca-bundle.crt` (Fedora, RHEL),
  `/etc/ssl/ca-bundle.pem` (openSUSE), `/etc/ssl/cert.pem` (Alpine) and
  the like, then `SSL_CERT_DIR`'s files; a static build reads the same,
  so a container image needs its `ca-certificates` package. On Android,
  the system's store.
- `net.clientTLS(ca:, certificate:, key:, alpn:, minVersion:,
  maxVersion:, insecureSkipVerify:, sessionCache:)` makes
  a client's configuration, which `connectTLS` and `startTLS` take as
  `tls:`. `ca` (PEM) is trusted instead of the system's authorities: a
  private one's, a self-signed server's. `certificate` and `key` are
  this side's, for a server that asks for one (mutual TLS). `alpn` is
  the application protocols offered (`["h2", "http/1.1"]`).
  `insecureSkipVerify` checks nothing, so anyone can pretend to be the
  server: it's for tests.
- `net.serverTLS(certificate:, key:, others:, alpn:, clientCA:,
  requireClientCertificate:, sessionTickets:)` makes a
  server's: `net.listen`, `net.serve` and `http.serve` take it as
  `tls:`, and `conn.startServerTLS(tls)` upgrades a connection in
  place. `others` are more certificates (`KeyPair`s): a client is shown
  the one whose names match the name it asks for (SNI). `clientCA` asks
  each client for a certificate one of its authorities signed.
- A `key` is PEM: PKCS#8, PKCS#1 or SEC 1. One that's encrypted, or
  OpenSSH's, std/crypto reads, and its `pem()` is what TLS takes:
  `key: (try await crypto.decryptPrivateKey(text, password: password)).pem()`.
  (So a TLS app that reads neither carries neither's code.)
- A client resumes its sessions, as browsers do: its configuration
  keeps what each handshake agreed (TLS 1.3's tickets, TLS 1.2's
  session) for the server's name and port, and the next connection
  there makes a shorter handshake, the certificate not sent again (the
  one checked before is still checked for its name and dates).
  `sessionCache:` is how many servers' sessions it keeps (64; the
  least recently used go first; `0` keeps none). A server gives its
  clients tickets, sealed with keys it makes at random in memory, never
  written anywhere, made new each day; `sessionTickets: false` gives
  none. Nothing is sent early (TLS 1.3's 0-RTT): data sent before the
  handshake ends can be replayed by anyone who saw it.
- `conn.handshake()` says what the handshake agreed: a `TLSState`, its
  `version`, `cipherSuite`, ALPN's `protocol`, `serverName`, whether it
  `resumed` a session, and the other side's `peerCertificates` (DER). A
  TLS server's connection does its handshake as its first read or write
  waits on it; a client that fails it makes that read or write throw.
- A certificate that isn't trusted is
  `NetError.untrustedCertificate(problem, reason)`, `problem` one of
  `expired`, `notYetValid`, `wrongHost`, `unknownIssuer`, `revoked`,
  `missing`, `invalid`, and `reason` what was found ("example.com's
  certificate expired on 2025-03-01"). Any other failure is
  `NetError.tls(reason)`: no version, cipher suite or ALPN protocol in
  common, an alert from the other side, a server that doesn't speak
  TLS.

TLS is the same implementation on every platform (Mbed TLS), and an
app that never calls it doesn't carry it. A web page has no sockets for
it: `platform/http` and `platform/websocket` speak HTTPS and `wss:` there, and
everywhere else through each platform's own client.

### Private authorities and client certificates

`platform/http`'s requests and `platform/websocket`'s connections check the
server as the system does, through each platform's own client. A server
the system doesn't trust (an internal service whose certificate your
company's authority signed, a test server) or one that asks for the
client's certificate takes TLS settings of the request's own,
`http.TLS`, as `tls:`: on `http.get`, `post`, `request`, `download`,
`stream`, `events` and `websocket.connect`.

```asuka check
import platform/fs
import platform/http

async fn main() throws {
  let tls = http.TLS(ca: try fs.readText("ca.pem"), certificate: try fs.readText("client.pem"), key: try fs.readText("client.key"))
  let r = try await http.get("https://orders.internal/health", tls: tls)
  print(r.status)
}
```

- `ca` (PEM) is trusted instead of the system's authorities; with
  `trustSystem: true`, besides them. The server's name is checked
  either way.
- `certificate` (PEM: the client's, then the authorities' that signed
  it) and `key` (PEM: PKCS#8, RSA or EC, not encrypted) are shown to a
  server that asks for a certificate (mutual TLS).
- `insecureSkipVerify` checks no certificate at all: anyone can pretend
  to be the server, so it's for a test against a server of your own.
- Requests with the same settings share their connections; requests
  with other settings, or none, never use them.
- Settings that can't be read throw `HTTPError.tls(reason)`. A server
  the settings don't trust fails the request, saying why
  ("orders.internal's certificate isn't trusted: ...").
- iOS and macOS hold a server's certificate to Apple's requirements even
  when `ca` trusts its authority: valid for 825 days or fewer, the
  server's names in its subjectAltName, signed with SHA-256 or better,
  an RSA key of 2048 bits or more, and an extendedKeyUsage for a server
  if it has one.
- On Windows, the client certificate's key is kept in the system's key
  storage while the program runs and removed as it exits, and the
  authorities between the certificate and its root are added to the
  user's intermediate certificates, where Windows finds the chain it
  sends.
- A web page can't: its browser decides whom to trust and which
  certificate to show, so a request with `tls:` throws there.

## Secrets, passwords and signatures: std/crypto

std/crypto is the same C on every platform, the web's too: what one
seals, hashes or signs, any other opens and verifies. A service checks
a webhook's HMAC with `crypto.equal`, which takes the same time wherever
the bytes differ, and stores passwords with `hashPassword` (argon2id,
in the PHC format other systems read), which runs on another thread:

```asuka check
import std/crypto
import std/encoding
import platform/http
import platform/os
import platform/random

struct Login {
  name: string
  password: string
}

async fn main() throws {
  let secret = (os.env("WEBHOOK_SECRET") ?? "").bytes()
  var users: [string: string] = [:]  // a database's, in a real service
  let api = http.Router()
    .post("/hooks/github", req => {
      // GitHub signs the body: X-Hub-Signature-256 is sha256=<HMAC in hex>.
      let sent = (req.header("X-Hub-Signature-256") ?? "").trimPrefix("sha256=")
      let mac = encoding.hexEncode(crypto.hmacSHA256(secret, req.body))
      if !crypto.equal(mac.bytes(), sent.bytes()) {
        return .text("bad signature", status: 401)
      }
      return .text("ok")
    })
    .post("/signup", req => {
      let login = try req.json<Login>()
      users[login.name] = try await crypto.hashPassword(login.password, salt: random.bytes(16))
      return .text("welcome", status: 201)
    })
    .post("/login", req => {
      let login = try req.json<Login>()
      let stored = users[login.name] ?? ""
      if stored != "" && (try await crypto.verifyPassword(login.password, hash: stored)) {
        return .text("hello, {login.name}")
      }
      return .text("wrong name or password", status: 401)
    })
  let server = try await http.serve(8080, api.handler())
  for await _ in os.signals() {
    break
  }
  await server.close(grace: 10s)
}
```

A JWT signed with RS256, PS256, ES256 or EdDSA is checked with the
issuer's public key, from PEM or its JWK Set; the key's kind decides
which schemes may check it, so a token's `alg` can't pick a weaker one:

```asuka check
import std/crypto
import std/encoding
import platform/http
import std/json

struct Header {
  alg: string
  kid: string = ""
}

/// Whether token, a JWT, was signed with one of the issuer's keys.
async fn verified(token: string, jwksURL: string) throws -> bool {
  let keys = try crypto.publicKeys((try await http.get(jwksURL)).text())
  let parts = token.split(".")
  if parts.count() != 3 {
    return false
  }
  let header = try json.decode<Header>((try encoding.base64Decode(parts[0])).string())
  if let key = keys[header.kid], let scheme = crypto.SignatureScheme.jws(header.alg) {
    return try crypto.verify(key, "{parts[0]}.{parts[1]}".bytes(), try encoding.base64Decode(parts[2]), scheme: scheme)
  }
  return false
}
```

- `crypto.seal(key, plaintext, nonce:, additionalData:)` encrypts and
  authenticates with XChaCha20-Poly1305 and the nonce (24 random bytes,
  `random.bytes(24)`: new for each message), which it puts first; `open`
  gives the plaintext back, or throws
  `CryptoError.notAuthentic` when anything changed. `cipher:
  .aes256GCM` (or `.aes128GCM`, `.chaCha20Poly1305`) is for what other
  systems read; `sealWithNonce` and `openWithNonce` for a protocol that
  gives the nonce.
- `hkdf` derives keys from a secret, `pbkdf2` and `argon2id` from a
  password; `hmac`, `hmacSHA256` and `hmacSHA512` sign with a shared key.
- `hashPasswordBcrypt` and `verifyPassword` read bcrypt's `$2b$`, `$2a$`
  and `$2y$` too, for a database another system filled.
- std/crypto is pure: a key, a nonce or a salt is given as random bytes,
  `platform/random`'s `bytes(n)` (a key `random.bytes(32)`), so the same
  input gives the same output, and a test can give fixed bytes.
- `newPrivateKey(random:)` makes an ECDSA P-256 key (`kind: .ed25519`,
  P-384, P-521) from 32 random bytes; `sign` and `verify` take RSA (PKCS#1 v1.5 and PSS), ECDSA and
  Ed25519 keys read from PEM (`publicKey`, `privateKey`), DER or a JWK,
  and give them back as `pem()` and `jwk()`.
- `privateKey` reads OpenSSH's keys too (what `ssh-keygen` writes).
  `decryptPrivateKey(pem, password:)` reads encrypted ones: OpenSSL's
  `ENCRYPTED PRIVATE KEY` (PBES2 with PBKDF2 or scrypt, AES or Triple
  DES; older OpenSSL's and Java's PKCS#12 Triple DES), its older
  `Proc-Type: 4,ENCRYPTED` keys, and OpenSSH's (bcrypt with AES or
  ChaCha20-Poly1305). A password that doesn't decrypt the key is
  `CryptoError.wrongPassword`; single DES, RC2 and RC4 are weak and
  aren't read. `key.encryptedPEM(password:, random:)` writes a key
  encrypted, as OpenSSL 3 does (PBKDF2-HMAC-SHA256 of 600,000
  iterations, AES-256-CBC; 32 random bytes for its salt and IV). Both take time on purpose, so a guess at the password
  does too, and run on another thread. An app that reads no encrypted
  key carries none of their ciphers.

```asuka check
import std/crypto
import platform/fs
import platform/os
import platform/random

async fn main() throws {
  let text = try fs.readText("deploy_key")  // ssh-keygen -t ed25519 -f deploy_key
  let key = try await crypto.decryptPrivateKey(text, password: os.env("KEY_PASSWORD") ?? "")
  let signature = try crypto.sign(key, "release 1.4.0".bytes(), scheme: .ed25519)
  print(signature.count())  // 64
  // -----BEGIN ENCRYPTED PRIVATE KEY-----, for OpenSSL and the like
  try fs.writeText("deploy_key.pem", try await key.encryptedPEM(password: os.env("KEY_PASSWORD") ?? "", random: random.bytes(32)))
}
```
- `md5` is for checksums a protocol asks for, not security; a CRC is
  std/compress's `crc32` and `crc32c`.

## Running

`asuka run` runs a program's `main` at once, with no build to wait for: the arguments after `--` are its own, and it exits with the
program's code. It's a development build, as `asuka dev`'s is
([`@debug`](language/control-flow.md#code-for-development-builds) is
true); `asuka run --release` runs it as `asuka build` makes it.

```sh
asuka run -- --jobs 8 a.txt b.txt
asuka run --bin notes -- add "Buy milk"   # one of asuka.toml's [bin] programs
```

`asuka dev` runs it, and runs it again with each change you save
(`cargo watch -x run`'s loop): a run still going when you save is
stopped first. For a file or a package without `fn main`, `asuka run`
runs its test blocks and shows what its app shows, as before.

## Building

`asuka build` compiles a program to an executable for this computer, in
`dist/`:

```sh
asuka build                          # dist/greet
asuka build --target linux-amd64     # dist/linux-amd64/greet
asuka build --target windows-arm64   # dist/windows-arm64/greet.exe
```

`--target` is `darwin`, `linux` or `windows`, and `amd64` or `arm64`;
another system than this computer's is built with Zig, as the desktop
apps are. The executable stands alone, as far as the system allows: on
Linux it's linked statically with musl when Zig is installed, unless what
it uses loads the system's libraries (platform/http's libsoup); on
Windows it needs only the system's DLLs; on macOS, the system's
libraries. Without Zig, a Linux program is linked with your system's
glibc and runs where glibc is at least as new as yours; `asuka build`
says so after the executable's path. (A static glibc wouldn't stand
alone: its name and user lookups load the system's glibc libraries
while the program runs.)

A package with platform code works in a program on every desktop:
`platform/http` sends its requests with URLSession on macOS, WinHTTP on
Windows and libsoup on Linux, as in an app, with no window. SQLite
(`platform/sqlite`) is compiled into the executable, as into an app.

### An app's programs

An app can ship programs, as VS Code ships `code`: a command that works
on the app's data from a terminal. A package can't have both `app { }`
and `fn main()`, so each program is a directory of its own, named in
asuka.toml:

```toml
[bin.notes]
path = "cli"
```

The program imports the project's packages relatively, as any package
does (`import ../model`). `asuka run --bin notes` runs it (`--bin` can
be left out when it's the only one), `asuka test` runs every
program's tests with the app's, and `asuka build --bin notes` builds it
alone. An app's program keeps its data where the app does (platform/fs's
`appDir`, a SQLite database in it), so the two read and write the same;
under development, `asuka run --bin` uses `asuka dev`'s.

A desktop app's build puts its programs in the app:

| Build | Where | On the user's PATH |
|---|---|---|
| macOS | `Notes.app/Contents/Helpers/notes`, for the app's architecture, signed with the app | a link the user makes, or the app offers to: `ln -s /Applications/Notes.app/Contents/Helpers/notes /usr/local/bin/notes` |
| Linux | the prefix's `bin/notes`, beside the app's, in the tarball and the Flatpak | installed in `~/.local/bin` or `/usr/bin` with the app; a Flatpak's as `flatpak run --command=notes <id>` |
| Windows | `notes.exe` beside the app's `.exe` | the app's folder added to `PATH` by its installer |

Phones and the web leave `[bin]` out. [examples/notes](../examples/notes)
is an app with a `notes` command, which lists, adds and checks off the
app's notes.

### Programs another toolchain builds

A program another toolchain builds goes in the app the same way: a
server written in Go, a tool in Rust, which the app runs. Its `[bin]`
names the command that builds it instead of a directory, run for the
target the app is built for. Placeholders name the target in each toolchain's own
words: `{goos}` and `{goarch}` for Go, `{target}`, the triple, for
Rust; `{os}` and `{arch}` are Asuka's (`macos`, `x64`), for a script of
your own. A build that can't write to `{out}`, as cargo can't, says
where it leaves the program with `output` ([asuka.toml](asuka-toml.md#bin)
lists them all):

```toml
[bin.notes-server]
build = ["go", "build", "-o", "{out}", "./cmd/server"]
env = { GOOS = "{goos}", GOARCH = "{goarch}", CGO_ENABLED = "0" }

[bin.notes-index]
build = ["cargo", "build", "--release", "--manifest-path", "index/Cargo.toml", "--target", "{target}"]
output = "index/target/{target}/release/notes-index{exe}"
```

`{target}` is the system's own triple when the app is built on that
system (`x86_64-pc-windows-msvc` on Windows), and when it's cross-built,
one that builds without the other system's SDK (`x86_64-pc-windows-gnu`,
MinGW; `x86_64-unknown-linux-musl`, static). The Rust targets come from
`rustup target add`, and a cross build needs a linker for them too.

When the placeholders aren't the arguments you want, `build` can run a
script of your own, which decides them as it runs: the target is in its
environment (`ASUKA_OS`, `ASUKA_ARCH`, `ASUKA_EXE`, `ASUKA_TARGET`,
`ASUKA_GOOS`, `ASUKA_GOARCH`), and it writes the program to `ASUKA_OUT`.
This one builds a static Linux program everywhere, and turns on a
feature for the Mac:

```toml
[bin.notes-index]
build = ["sh", "index/build.sh"]
```

```sh
#!/bin/sh
# index/build.sh: run in the project's directory, once per target.
set -e
target=$ASUKA_TARGET
features=
case $ASUKA_OS in
  linux)
    case $ASUKA_ARCH in
      x64) target=x86_64-unknown-linux-musl ;;
      arm64) target=aarch64-unknown-linux-musl ;;
    esac ;;
  macos) features="--features metal" ;;
esac
cargo build --release --manifest-path index/Cargo.toml --target "$target" $features
cp "index/target/$target/release/notes-index$ASUKA_EXE" "$ASUKA_OUT"
```

The script runs where the app is built, not where it runs: a Windows
build from a Mac runs it with the Mac's `sh`. To build on Windows, name
something Windows runs: `["pwsh", "-File", "index/build.ps1"]` (where
`$env:ASUKA_OUT` is the output), or a program in any language,
`["go", "run", "./tools/build-index"]`.

The app finds its programs with `command.bundled(name)`: the path in
the build, or none (a phone, the web, a test). `asuka dev` builds them
as it starts and the app finds them there the same way:

```asuka
import platform/command

async fn startServer() throws -> command.Process {
  let server = command.bundled("notes-server") ?? "notes-server" // else on PATH
  return try command.start(server, ["serve"])
}
```

## Testing

A program's test blocks run with `asuka test`, as an app's do. `main`
is a function: a test runs it as the process would with `os.fake`,
which gives it its arguments, its environment and its stdin, and keeps
what it writes:

```asuka
import platform/os

fn main() {
  let name = os.args().first() ?? "world"
  print("Hello, {name}!")
}

test "greets whom it's given" {
  let o = os.fake(args: ["Ada"], env: ["LANG": "en"], stdin: "")
  expect(await o.run(main) == 0)
  expect(o.stdout() == "Hello, Ada!\n")
}
```

`o.run(main)` returns the exit code the program would end with: 0, 1
for an error it throws (its message in `o.stderr()`), or what `os.exit`
said, which ends the test's `main` there instead of the process.
`o.signal(.interrupt)` sends the `main` it runs a signal, as Ctrl-C
would: an `os.signals` stream gets it, else `main` is cancelled and
`run` returns 130. Without a fake, a test's `os.args()` and stdin are
empty. `command.fake()`
answers for other programs, which then don't run:

```asuka
import platform/command

test "reads git's branch" {
  let git = command.fake()
  git.answer("git", ["branch", "--show-current"], stdout: "main\n")
  let out = try await command.run("git", ["branch", "--show-current"])
  expect(out.text() == "main\n")
  expect(git.calls == [["git", "branch", "--show-current"]])
}
```

A program's property tests, snapshots, benches and coverage are an
app's too: `asuka test --bench` times what `asuka build` ships,
compiled to C, and `asuka test --cover` measures the program's code
([Testing](testing.md#property-tests)).

## What runs where

| | macOS | Windows | Linux | Phones, the web |
|---|---|---|---|---|
| A program (`asuka build`) | yes | yes | yes | no |
| `os.args`, `os.exit`, stdin | yes | yes | yes | an app: empty, `exit` throws |
| `platform/command` | yes | yes | yes | `unsupported` |
| `std/flag` | yes | yes | yes | yes (it parses any list) |
| `platform/term` | yes | yes | yes | no terminal: no styles, `prompt` gives `none` |
| `platform/log` | stderr (an app: unified logging) | stderr (an app: the debugger's output) | stderr | unified logging, logcat, the browser's console |
| `http.serve` | yes | yes | yes | a phone's app: while it runs; the web: `unsupported` |
| `platform/net` | yes | yes | yes | a phone's app: while it runs; the web: `unsupported` |
