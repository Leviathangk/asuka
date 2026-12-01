# Development

`asuka dev` runs an app and reloads it as you save: on the iOS simulator
or an iPhone, an Android emulator or phone, your Mac, PC or Linux
machine, or your browser. This page covers the player it runs, what a
reload keeps, devices, assets and logs, previews, editors, and the
problems you may meet. To test an app's interface with no device or display, see
[Testing](testing.md).

## asuka dev

```sh
asuka dev [flags] [dir]                     # this computer: macOS, Windows or Linux
asuka dev --target ios [flags] [dir]         # the iOS simulator
asuka dev --target ios --device iphone [dir]    # the iPhone (or iPad) plugged in
asuka dev --target android [flags] [dir]     # an Android emulator or phone
asuka dev --target ios,android [dir]         # both phones at once
asuka dev --target web [flags] [dir]         # your browser
```

`--target` is one of `ios`, `android`, `mac`, `windows`, `linux` and
`web`; `asuka build` takes it likewise. Without it, the app runs (or
builds) for the computer you're on. `ios,android` runs the app on the
booted simulator and the first Android device or emulator at once: each
save reloads both, each with its platform's build, and changing the
settings, assets or platform code launches both again. Another pair of
platforms takes two terminals. What it runs is a development build:
[`@debug`](language/control-flow.md#code-for-development-builds) is
true.

`dir` is the app's directory, the current one by default: its `.asuka`
files, one of which has the `app` block, and its `asuka.toml`. The
flags:

- `--target`: as above.
- `--lang`: show a language for this run (`de`, `zh-Hans`), or a pseudo
  locale: `en-XA` (accented and longer) or `ar-XB` (right to left).
  `--dir rtl` lays any app out right to left. See
  [Languages](i18n.md).
- `--once`: launch the app once, without watching for changes.
- `--debug-port`: the port your editor's debugger attaches to (see
  [The debugger](#the-debugger)).
- `-v`: print the commands Asuka runs.

On a phone:

- `--device`: on iOS, a simulator's name or UDID (by default the booted
  iPhone, else a recent iPhone Pro, which it boots), a connected iPhone's
  or iPad's name or UDID, or `iphone` for the one connected (see
  [Devices](#devices)); on Android, an adb serial or an AVD's name (by
  default the first device adb lists, else the first AVD, which it
  starts).
- `--team`: on an iPhone, the Apple Developer team that signs the
  player.

In a browser: `--port`, `--lan` (serve to your network, for a phone's
browser) and `--no-open`; see [the
web](web.md#asuka-dev---target-web).

While it runs, its terminal takes keys: **r** starts the app over
([What a reload keeps](#what-a-reload-keeps)), **i** opens [the
inspector](#the-inspector), **v** lists the app's
[previews](#previews) (a digit shows one, **0** the app again), **p**
shows [the performance overlay](#the-overlay), **t** records [a
profile](#recording-a-profile), and Ctrl-C stops.

## The player

In development, the app runs in a **player**: the app's shell (its
name, ID, icon, `Info.plist` or manifest, its platform packages' code),
which `asuka dev` builds once for the platform, installs and launches.
It then sends the player your app; on each save it compiles again (a
few milliseconds) and sends the new version, which the player loads in
place, keeping the app's state, and reports how it went:

```
asuka: compiled in 3.1 ms
asuka: reloaded in 2.2 ms, 4 states kept
```

A save that doesn't compile prints its errors, as `file:line:col:
message`, and shows them over the app (see [Errors over the
app](#errors-over-the-app)); the player keeps running what it had, and
the next save that compiles goes on from there. A change to the rest of the app (its
`asuka.toml`, its assets, its platform packages' Swift, Kotlin or
JavaScript) builds the player again, reinstalls it if it changed, and
launches it.

## On the desktop

On macOS, Windows and Linux, `asuka dev` runs the player in a window.
The first run builds the player for this computer, which takes a
moment; later runs start at once. It needs a C compiler: Xcode's command
line tools on a Mac; on Windows and Linux Zig, clang or gcc (`ASUKA_CC`
picks one).

The app reads its `assets/` where they are, so changing one needs no
copy. Its data (SQLite databases, files) is in a `data` directory of its
own in Asuka's cache (see [Starting over](#common-problems)), not the
installed app's, so `asuka dev` and a release don't share it. Its output
and its errors print in the terminal.

**macOS.** The player is an `.app` like a release's, in Asuka's cache:
its `Info.plist` (its name, bundle ID, URL scheme, purpose strings and
languages from `asuka.toml`) and icon, signed ad hoc. So the app is
itself to the system, as when it's opened from the Finder: the Dock
shows its name and icon, notifications are its own, and its privacy
prompts (the camera, location, contacts) ask for it, with its purpose
strings, not for the terminal. Packages that need a provisioning
profile's entitlements (push, Sign in with Apple, App Attest) work only
in a release build signed with one: see [Shipping](shipping.md#macos).

**Windows.** `asuka dev` runs only on Windows itself; `asuka build
--target windows` builds from any system (with Zig), one `.exe` with
the app in it. The player is a console program, so its output prints in
the terminal; a release has no console.

**Linux.** `asuka dev` on Linux runs the player on GTK 4 and libadwaita,
which it needs installed (see [Getting
started](getting-started.md#what-you-need)), under your session's
display, Wayland or X11. On a Mac or a PC, `asuka dev --target linux`
runs it only where `ASUKA_LINUX_RUN` names a command that runs a program
on a Linux machine with a display, which sees this computer's files at
the same paths: a VM, as `ASUKA_LINUX_RUN="orb -m ubuntu"` (OrbStack) or
`ASUKA_LINUX_RUN="limactl shell default"` (Lima). Asuka builds the
player for that machine's architecture, which needs Zig, and the player
reaches `asuka dev` over the network: at this computer's first address,
or `ASUKA_DEV_HOST`'s.

## What a reload keeps

A reload keeps every `state` of the app, with no code of yours, on every
platform: each state cell is kept under its component's place in the
view tree and its name (`Inbox.query`, under the screen and the row
that show it), and the new module's cell at the same place, with the
same name, starts from its value. Values are converted to the new
module's types by their fields' and cases' names: a field added starts
from its default, one removed is dropped. A state whose type changed in
a way that can't be converted (an `int` that's now a `string`) starts
again from its initial value. The views are made again from the new
module, showing the state they had: the screen looks as it did, with
the change.

What isn't kept:

- A state whose initial value you edited starts from the new one
  (`state count = 0` changed to `state count = 10`); the other states
  keep theirs. Laying the initial value out differently (spaces, line
  breaks) doesn't count as an edit.
- A state renamed, or moved to another component, starts over; so does
  one whose component moved to another place in the view tree.
- `let` values aren't kept: they're computed again from what they read.
- Tasks and effects start again in the new module (a `task` running
  when you save is cancelled, and the new one runs).

To start the app over, press **r** in the terminal `asuka dev` runs in:
every player loads the app again with none of its state, every `state`
from its initial value, as when it launches, without the player
launching again (`asuka: restarted in 2.0 ms`). Stopping `asuka dev`
and running it again starts the app from nothing too. Either way, files
the app writes (SQLite databases, files) are kept: they're in the app's
data directory, on the device or, on the desktop, in Asuka's cache.

## Errors over the app

What goes wrong while you work shows on the device or in the window,
over the app, not only in the terminal:

- **An error nothing caught**: one a handler, an effect or a task threw
  with no `Boundary` around it, or one the app's `init` threw. The
  overlay shows its message, the lines of your source where it was
  thrown, and the calls that led there, innermost first.
- **A save that doesn't compile**: its first error, the lines at it with
  a caret under the part that's wrong, the error's page, and the other
  errors. It goes by itself as soon as a save compiles, and shows before
  an error of the app's, which came from the code you're changing.

**Dismiss** (or Escape, or Android's back) goes back to the app as it
was: the handler or effect that threw stopped there, everything else
runs on. **Reload**, offered for an error of the app's, starts the app
over as **r** does, every `state` from its initial value. When more
errors come while one shows, the first stays, with how many came after
it: the others usually follow from it. A save that compiles clears the
app's errors with the old code.

The overlay is drawn in each platform's own views, over the app's
screens, sheets and alerts, so it shows even when the app's own views
are what broke. It's only in `asuka dev`: in a build, an error nothing
caught is logged, and a `Boundary` is how the app shows one to its
users.

## Reloading

Asuka watches the app's directory and its local dependencies'
(a directory in `asuka.toml`'s `[dependencies]`, `"../colors"`):

- `.asuka` files: compiled and reloaded in place;
- `asuka.toml`, files under `assets/`, the language
  catalogs, platform packages' Swift, Kotlin and JavaScript, `Info.plist`
  and entitlements: the player is built and launched again (the app
  starts from nothing).

It skips directories starting with `.`, and `testdata`, `build`, `dist`
and `node_modules`.

## Devices

**Your computer**: `asuka dev` alone, on a Mac, a PC or Linux.

**The iOS simulator** needs nothing more: it shares the Mac's network.

**An Android emulator or phone**: `asuka dev` reaches an emulator, or a
phone over USB, through adb. For a phone, turn on USB debugging in its
developer options, plug it in and accept the prompt, and check that
`adb devices` lists it. `asuka dev --target android` takes the first
device adb lists, phone or emulator; with several, name it with
`--device` and its serial.

**An iPhone** (or iPad), with Xcode 26 or later: plug it in, unlock it
and tap Trust; turn on Developer Mode in its Settings › Privacy &
Security (it shows once the phone has met Xcode; the phone restarts).
Then `asuka dev --target ios --device iphone` runs on it, or
`--device` with its name or UDID when several are connected (`xcrun
devicectl list devices` lists them).

- **Signing**: the player is signed for development by your team:
  `--team`, else `ASUKA_TEAM_ID`, else `asuka.toml`'s `ios.team`, else
  the team of the Apple Development certificate in your keychain. The
  first run has Xcode make the development profiles it needs,
  registering the phone with
  the team and turning on the capabilities the app uses (push, App
  Groups...), with the Apple ID in Xcode › Settings › Accounts, or with
  an [App Store Connect API key](shipping.md) if `ASUKA_ASC_KEY_ID` (or
  `ios.appStoreConnect`) sets one. A team's profiles that already fit,
  wildcard ones too, are used as they are.
- **Reaching your Mac**: plugged in, the Mac connects to the player
  through the cable, as Xcode does, and the phone needn't be
  on any network. Unplugged, the player connects to `asuka dev` over the
  network, trying each of the Mac's addresses (or `ASUKA_DEV_HOST`), on
  port 8791 when it's free; iOS asks once whether the app may find
  devices on it (allow it; its Settings › Apps › Local Network turns it
  on later). Either way it reconnects by itself when `asuka dev` comes
  back, and a player opened again from the home screen finds it. If the
  player doesn't connect, Asuka says what to check.

**A TV**: `asuka dev --target tvos` runs the app on an Apple TV
simulator, and `asuka dev --target android --device <name>` on an
Android TV emulator or a TV that adb reaches: see [TVs](tv.md).

**A watch**: `asuka dev --target watchos` runs the app on an Apple
Watch simulator, and `asuka dev --target wearos` on a Wear OS emulator
or a watch that adb reaches: see [Apple Watch and Wear OS](watch.md).

**A phone's browser**: `asuka dev --target web --lan` serves the app to
your network, and prints the addresses to open, the first as a QR code
for the phone's camera.

## Assets

On the desktop, the player reads `assets/` in place. On a phone,
they're copied into the player when they change. In the browser, the dev
server serves them. A change to an asset builds and launches the player
again.

## Logs

The player sends its output and its errors to `asuka dev`, which prints
them in the terminal: `print`, uncaught errors (with the calls that led
there, which the app also shows: [Errors over the
app](#errors-over-the-app)), and Asuka's own warnings and errors, on
every platform. A module the player couldn't load
says why (`asuka: the player: ...`). In the browser, the page's errors
print there too.

## The inspector

`asuka dev` prints the address of its inspector:

```
asuka: the inspector (the app's views): http://127.0.0.1:52817/
```

Open it in a browser on the same computer (or press **i** in the
terminal `asuka dev` runs in) to see the running app's
views as a tree: each one's element, its text, and its frame in its
parent. Point at a view, or click it, and the app highlights it on the
device; the click shows its details too, and Escape lets it go. Fold the
parts you don't need, or filter by an element or a text. The tree follows the app every second
(turn off Live to keep one still). With several devices connected
(an iPhone and an emulator), pick one at the top. Sheets, popovers and
other windows are trees of their own, after the app's, and a list's
cells are its children.

Its other tabs are **Performance** ([Performance](#performance)) and
**Previews**, the app's previews, to show one on the devices in place
of the app ([Previews](#previews)).

## Previews

A preview shows a component on its own, in the states and settings you
want to see it in, beside the code that makes it: Asuka's take on
SwiftUI's `#Preview`, Flutter's widget previewer and Storybook. It's a
`preview` block in any of the app's or a package's `.asuka` files:

```asuka
preview "Counter" { Counter() }

preview "Dark, large text" (dark: true, fontScale: 1.5) { Counter() }

preview "Right to left, small" (rtl: true, width: 320, height: 240) { Counter() }
```

Its body is a view body like a component's (with its own `state`, the
stores it `provide`s), and its settings say how it's shown: dark or
light, the text size, the language and its direction, a frame's size.
See [Previews](language/components.md#previews) in the language
reference.

`asuka dev` shows a preview on the devices it runs the app on, in place
of the app. In its terminal, press **v** to list the app's previews,
numbered, each with its settings and where it's written:

```
asuka: the app's previews (press a number to show one, 0: the app):
  1  Counter  app.asuka:38
  2  Dark, large text (dark: true, fontScale: 1.5)  app.asuka:40
  3  Right to left, small (rtl: true, width: 320, height: 240)  app.asuka:42
```

A digit, 1 to 9, shows that one on every device; **0** or Escape goes
back to the app. In the inspector ([The inspector](#the-inspector)),
the **Previews** tab lists them likewise: click one to show it, and
**Show the app** (or Escape) goes back. With several devices connected,
**On every device** (checked by default) shows it on all of them;
unchecked, only on the device picked in the menu at the top.

The device shows the preview with its settings applied: in dark or
light, at its text size, in its language and direction, and, with a
`width` or `height`, laid out in a frame of that size in the middle of
the window. Each save reloads it as it reloads the app, keeping its
state ([What a reload keeps](#what-a-reload-keeps)). A preview you
rename goes on showing; one you delete goes back to the app. Back to
the app, its state is as it was before the preview. A device that
connects while a preview shows on every device shows it too; on the
web, the page shows it.

In an editor, **▶ Preview** above each preview block shows it on the
devices of the `asuka dev` running that file's app ([Editors](#editors)).
With none running, the editor says to start `asuka dev` in the app's
directory.

Previews aren't part of a build: `asuka build` and the app `asuka dev`
runs have none of them, nor what only they use. `asuka test --previews`
runs each one as a test, comparing what it shows with its snapshot, so
the previews you look at are regression tests too ([Previews as
tests](testing.md#previews-as-tests)).

## The debugger

`asuka dev` has a debugger. Set a breakpoint in an `.asuka` file and the
app stops there on the device it runs on (the simulator, an iPhone, an
emulator or Android phone, your Mac, PC or Linux machine); your editor
shows the calls that led there and each one's variables, and steps
through the code from there. Editors attach to it by the Debug Adapter
Protocol (DAP), at the address `asuka dev` prints:

```
asuka: the debugger (an editor's, by DAP): 127.0.0.1:8791
```

The port is 8791, unless another `asuka dev` has it (then it's a free
one) or `--debug-port` names another.

In **VS Code**, the extension in `editors/vscode` (see
[Editors](#editors)) adds two configurations to `launch.json`. **Asuka:
Run and Debug** runs `asuka dev` for the app in a terminal and attaches
once the app runs; `target`, `device` and `args` say where and how,
and stopping the debugger stops `asuka dev`. **Asuka: Attach to asuka
dev** attaches to an `asuka dev` you started, on its `port`. With no
`launch.json`, F5 in an `.asuka` file runs and debugs the workspace's
app on this computer.

```json
{
  "version": "0.2.0",
  "configurations": [
    { "type": "asuka", "request": "launch", "name": "Asuka: Run and Debug", "app": "${workspaceFolder}", "target": "ios" },
    { "type": "asuka", "request": "attach", "name": "Asuka: Attach to asuka dev", "port": 8791 }
  ]
}
```

**Other editors** whose DAP client can attach to a debug adapter at an
address (a server on a TCP port) use the same port, with an `attach`
request (`launch` does the same: it attaches to the `asuka dev` that's
running). In Neovim, with nvim-dap:

```lua
local dap = require("dap")
dap.adapters.asuka = { type = "server", host = "127.0.0.1", port = 8791 }
dap.configurations.asuka = {
  { type = "asuka", request = "attach", name = "Attach to asuka dev" },
}
```

What it does:

- **Breakpoints** by line, in the app's files and its packages'. One on
  a line without code moves to the next line that has some, as the
  editor shows. They stay set as you save and as the app launches
  again; one in a file the app doesn't use yet waits until it does.
- **Conditions, hit counts and logpoints.** A breakpoint's condition is
  an Asuka expression (`todo.done && count > 3`), written as code on
  that line would be: the frame's names, the file's imports, a
  component's members. It stops only where the condition holds. A hit
  count stops at the hits it says, counted where the condition holds:
  `5` (the fifth), `>= 5`, `> 5`, `<= 5`, `< 5`, `% 5` (every fifth). A
  logpoint doesn't stop: it writes its message in the debug console,
  each `{expression}` in it replaced by its value, as in a string
  (`count is {count}`). One that doesn't compile says why on the
  breakpoint; one that throws as it runs stops there, saying why.
- **Errors.** In the editor's breakpoints, **Uncaught Errors** (on at
  first) stops the app where an error nothing in it catches is thrown,
  before anything unwinds: the stack and its variables are as they were
  at the `throw`, or at the call or the operation that failed (`a / 0`,
  an index out of range). An error is caught by a `catch` around it, a
  `try?`, a `catch` after an expression, a `Boundary` around the
  component, or what awaits the task it's thrown in; a `defer` runs and
  throws it on, so it doesn't catch it. **All Errors** stops at every
  one, caught or not. The editor shows the error's type and message.
- **Where it stopped**: the stack, and each frame's variables (its
  parameters, `let`s and `var`s, `self`, a component's `state`s as they
  are now), written as Asuka writes them, with a struct's fields, an
  enum's payload and the items of an array, a map or a set to expand.
- **Evaluating** an expression in the frame you're looking at, while the
  app is paused: hovering over a name, the Watch view, the debug
  console. It's compiled as code at that line would be and runs on the
  device, written as variables are, with its parts to expand. It's code
  of the app's: what it calls runs (a function, a store's method), with
  what that does (state it writes changes, the app shows it once it
  goes on), and nothing stops at a breakpoint or an error meanwhile.
  Assigning to a variable of the frame isn't an expression: you can't
  change a value that way. It can't `await`.
- **Continue, step over, step into, step out and pause.** A pause stops
  the app the next time it runs code (a tap, a timer): an idle app runs
  none.
- **Each device is a thread**: under `asuka dev --target ios,android`
  the iPhone and the emulator stop and go on each by itself.
- The app's output, in the editor's debug console.
- A save while the app is paused lets it go on, and the new code it
  loads stops at the breakpoints, their conditions and logpoints
  compiled again for it.

While the app is paused, its main thread waits, as it does in Xcode's or
Android Studio's debugger: the app doesn't draw or answer touches, and a
desktop system may say its window isn't responding. On Android, `asuka
dev` starts the app as one being debugged, so the system doesn't take
the pause for an app that isn't responding.

Not yet:

- Changing a variable's value from the editor.
- An expression that would make a type of the app's an interface's
  value where the app's own code never does (`let s: Shape = circle`
  with `Circle` never a `Shape` in the app): the debugger says so.
- The web (`--target web`): a page can't wait on its main thread while
  the app is paused.
- Code a `spawn` runs on a worker doesn't stop.
- The device shows nothing while the app is paused: the editor does.
- One editor at a time: another that attaches takes over.

Only development builds have the debugger; a release build has none.

## Performance

`asuka dev` shows how fast the app runs as you use it, on every
platform: a performance overlay over the app, and profiles you record
around an interaction and read in the inspector, in Perfetto or in
speedscope.

The app's work comes in **flushes**: something happens (a tap, a timer,
a task finishing, a list showing new rows), the app's code runs (the
handler, then the effects and bindings that read what it changed), and
Asuka sends the platform what changed in one go. A flush has five
phases:

- **App**: the app's code, its handlers, effects and tasks, and Asuka's
  own work for them.
- **Props**: the platform applying what changed (texts, colors, views
  made and removed).
- **Layout**: laying the views out, with the platform measuring texts
  and controls.
- **Frames**: the platform moving the views to their new frames.
- **After**: `on layout` handlers, and what they change.

A frame the display misses because the app was busy is a **dropped
frame**: the screen shows the same picture twice, and an animation or a
scroll stutters. At 60 frames a second, a frame lasts 16.7 ms; at 120,
8.3 ms.

### The overlay

Press **p** in the terminal `asuka dev` runs in to show the overlay on
every device the app runs on (press it again to hide it), or turn it on
for one device in the inspector's **Performance** tab. It's a small box
at the top of the app, over its screens and sheets, that doesn't take
your taps:

```
UI 60 fps · dropped 0 · 4 flushes/s
last 1.8 ms: app 0.9 props 0.3 layout 0.4 frames 0.2
worst 6.1 ms · 42 ops · 7 effects · 3 measures
memory 31.2 MB · 1.2k allocs/s · 120 views
```

- **UI fps**: frames the display drew in the last second, and how many
  it **dropped** in the last five.
- **flushes/s**: how many flushes ran in the last second (an idle app
  runs none).
- **last**: the last flush's time, by phase (frames includes after).
- **worst**: the slowest flush of the last five seconds.
- **ops, effects, measures**: the last flush's work: the changes it sent
  the platform, the effects and bindings that ran, the texts and
  controls the platform measured.
- **memory**: the app's memory; **allocs/s**: its allocations a second;
  **views**: the platform's views it has.

It updates twice a second, stays on across reloads and restarts, and
measuring costs the app almost nothing while it's off.

### Recording a profile

To see where a slow interaction's time goes, record it:

1. Open the inspector (**i**) and its **Performance** tab, pick the
   device, and press **Record**.
2. Do the slow thing in the app: tap, scroll, open the screen.
3. Press **Stop**.

Or press **t** in the terminal to record on every device at once, and
**t** again to stop: each device's profile is saved in the current
directory as `asuka-profile-<device>-<time>.json`, and the terminal
prints a summary: its flushes, the slowest, the frames dropped, and the
functions that took the most time.

With **Sample the app's functions** on (the default), the profile also
says which of your functions the app spent its time in: Asuka looks at
what's running a thousand times a second. Not on the web, whose
profiles have the flushes and the frames.

### Reading a profile

The Performance tab shows the recording:

- **The timeline**: each flush as a bar, colored by phase; below it, the
  display's dropped frames in red; below them, your functions as they
  ran, callers above the functions they called. Scroll to zoom, drag to
  move, double-click to see it all, hover for details, and click a
  flush or a function to see its numbers.
- **Top functions**: each function's own time (in it, not in what it
  called) and total time (with what it called), the slowest first, with
  its file and line. A function in parentheses is time outside your
  code: `(layout)`, `(props batch)` and `(frames batch)` are the
  platform's work in those phases, `(runtime)` Asuka's own between your
  functions.
- **Flame graph**: the calls as a tree, each as wide as its time; click
  one to zoom into it.
- **Slowest flushes**: the flushes by their time, with their phases and
  work; click one to find it in the timeline.

Where to look first: a flush that takes longer than a frame drops
frames. If its **app** phase is long, your code is the cost: the top
functions say which (a `let` that sorts a long list on every change, a
loop that builds strings). A long **layout** with many measures is a
big tree laid out again: a `List` instead of a long `Column` lays out
only the rows on screen. Long **props** or **frames** with many ops is
a lot of the screen changing at once.

**Export trace** saves the profile for [Perfetto](https://ui.perfetto.dev)
(or `chrome://tracing`): drag the file in to see the same tracks, with
every flush's numbers. **Export for speedscope** saves it for
[speedscope](https://www.speedscope.app), whose flame graphs, left
heavy view and sandwich view show your functions. A file `t` saved
opens in Perfetto too.

A profile is of a development build: your code runs in `asuka dev`'s
player, which is slower than a release build, compiled ahead of time.
The proportions are what to read: which phase, which function.

## Errors and their codes

Every error and warning has a code, the name of the rule it reports a
break of. The terminal says it with the help, when there is some, and
the code's page:

```
app.asuka:14:9: error[write-in-binding]: can't assign to count here
  = help: what the UI follows is computed, not changed; change state in a handler (on press { … }), a fn, a task or an effect
  = see https://asuka.egoist.dev/docs/errors/write-in-binding
```

`asuka explain write-in-binding` prints that page in the terminal, in
your language (`LANG`), for the version installed: why the rule is
there, how to fix what breaks it, a program that breaks it and one that
doesn't. [Error codes](errors/README.md) lists them all.

`asuka check --json` and `asuka test --json` write one JSON object per
line instead, for tools and coding agents: `code`, `severity`, `file`,
`range` (lines and columns from 1), `message`, `help` and `url`, and
`targets` when it's some targets' only. The editor shows the code
too, linked to its page.

As the app runs under `asuka dev`, `asuka run` or `asuka test`, the
core reports what it sees go wrong in its state, with codes too: effects
that keep triggering each other (`effect-loop`, with the effect's line
and the state it wrote last), a load that waited for another one it
doesn't use (`load-waterfall`), a load that has shown its last answer
for two seconds with nothing reading its `loading` (`long-hold`), a
write that ran more than 1,000 bindings, twice (`wide-fanout`), and an
effect's write that ran a binding again in the same update
(`effect-in-effect-pass`). Each is said once per place in the code, with
the player's logs. Release builds don't look for them; a crash report
says a panic's code.

## Editors

`asuka lsp` is Asuka's language server: diagnostics as you type,
completion, hover with `///` docs (on an import, whether the package
is pure or a platform package, and why), go to definition, references,
rename, formatting (`asuka fmt`'s), symbols, signature help and
semantic highlighting for `.asuka` files. It checks the package being
edited with your unsaved changes, and the packages that import it.

For VS Code, the extension is in `editors/vscode`: it adds the
language's highlighting, runs `asuka lsp` (the `asuka` on your `PATH`
or the one `asuka.server.path` names), shows previews, and debugs the
app `asuka dev` runs ([The debugger](#the-debugger)).

```sh
cd editors/vscode
npm install
npx @vscode/vsce package
code --install-extension asuka-0.1.0.vsix
```

For Zed, the extension is in `editors/zed`: highlighting, the outline,
brackets, indentation and text objects from Asuka's tree-sitter grammar
(`editors/tree-sitter-asuka`), a run button on each `test`, `bench`
and `app`, and `asuka lsp`. It runs the `asuka` on your `PATH`, or the
one `lsp.asuka.binary.path` names in Zed's settings; without either, it
downloads the CLI of Asuka's latest release. Install it with **zed:
install dev extension** (in the command palette) and the `editors/zed`
directory; Zed builds it with Rust, from [rustup](https://rustup.rs).

```json
{
  "lsp": {
    "asuka": {
      "binary": { "path": "/path/to/asuka", "arguments": ["lsp", "--verbose"] }
    }
  }
}
```

The language server shows **▶ Preview** above each `preview` block, a
code lens, in VS Code and any editor that shows them: clicking it has
the `asuka dev` running that file's app show the preview on its devices
([Previews](#previews)). The editor finds it by the app's directory;
with none running, it says to start `asuka dev` there. In VS Code, the
command **Asuka: Show the App** goes back to the app (and **Asuka: Show
Preview**, the lens's, shows the preview at the cursor).

Any editor with an LSP client can use it too: run `asuka lsp`, which
speaks LSP 3.17 over standard input and output, for `.asuka` files,
with the directory of `asuka.toml` as the root. `editors/vscode`'s
README has Neovim's and Helix's settings, and
`editors/tree-sitter-asuka` is a tree-sitter grammar for their
highlighting.

## Snapshots and scripts

Desktop apps take a few environment variables that make the app
show a state and capture it, for checking a change by eye or in CI. Run
a release build's executable with them, or `asuka dev` (which passes its
environment to the player):

```sh
ASUKA_SNAPSHOT=shot.png ./MyApp.app/Contents/MacOS/MyApp            # the window as a PNG, once it has shown, then quit
ASUKA_SNAPSHOT=shot.png ASUKA_DUMP=1 asuka dev                      # and its view tree, in shot.png.txt
ASUKA_SCRIPT="tap:Add;tap:Add" ASUKA_SNAPSHOT=shot.png asuka dev    # steps first
```

- `ASUKA_SNAPSHOT` writes the window as a PNG once it has shown (and
  the script has run), and quits; `ASUKA_SNAPSHOT_STAY=1` keeps the app
  running. On macOS it's the window server's image of the window, with
  its sheets over it, so materials and Liquid Glass show as they do on
  screen; a file named `*.content.png` is the content alone, without the
  title bar.
- `ASUKA_DUMP` writes the view tree beside it: each view's kind, frame
  and what it shows.
- `ASUKA_SCRIPT` runs steps, separated by `;`, before the snapshot:
  `tap:<text>` (the view showing it: a button's title, a text, a tab, a
  sidebar's row, a segment), `type:<text>` (into the focused field),
  `back`, `key:<shortcut>` (`ctrl+shift+k`), `menu:<item>` (the menu
  bar's), `escape`, `close` (the window in use), `wait:<duration>`
  (`500ms`), `waitfor:<file>` (until the file exists: a test says when
  to go on), `until:<text>` (until the window shows the text, a minute
  at most) and `snap:<file>`.

## The build cache

What builds compile and download is kept in Asuka's cache and shared by
every app on your computer: a second app, or a build after a small
change, compiles only what's new. The first build for a platform
downloads Asuka's prebuilt libraries for it, once, from the CLI's
GitHub release, checked against the checksums the CLI carries (the
install script and `asuka upgrade` download your computer's own ahead
of it); your proxy (`HTTPS_PROXY`, `NO_PROXY`) applies. For a mirror, set
`ASUKA_PREBUILT_URL` to where the release's `asuka-prebuilt-*.tar.gz`
files are: a URL, in which `{version}` stands for the CLI's version
(`ASUKA_PREBUILT_TOKEN`, if set, is sent to it as a bearer token), or,
on a computer without the network, a directory you copied them into.
Its Swift
libraries are used with the Xcode they were built with or a newer one;
with an older Xcode, they're compiled once on your computer instead.

- `asuka cache stats` prints where the cache is, its size, and how often
  builds found what they needed in it.
- `asuka cache clean` empties it; the next builds compile everything
  again.
- While a command compiles or downloads what isn't in the cache, the
  terminal shows what it's doing (each C file it compiles, each tool it
  runs, such as `swiftc` or `xcodebuild`, and Gradle's tasks) and clears
  it when it's done. `--quiet` (`-q`), which every command takes, leaves
  it out.
- It also keeps the values builds make at build time ([a file's
  values](language/declarations.md#a-files-values)) and the tests
  `asuka test` passed ([results kept](testing.md#results-kept)), so
  neither is done again for code that didn't change. Making values at
  build time takes the core's runner, built with your C compiler the
  first time; without one, `asuka check` says so once and they're made
  as the app starts.
- The cache stays under 10 GB, removing what was used least lately.
  `ASUKA_CACHE_MAX` sets another limit (`ASUKA_CACHE_MAX=20G`, `500M`;
  `0` for none), and `ASUKA_CACHE` another place for it.

## Common problems

- **`cbuild: no C compiler`**: install your system's (Xcode's command
  line tools, `build-essential`, LLVM), or Zig with `ASUKA_CC=zig`.
  `building for the web needs Zig` and `cross-compiling for ... needs
  Zig`: install [Zig](https://ziglang.org/download), which builds for
  the web and for other systems.
- **`no iOS simulator SDK (install Xcode)`**: install Xcode, open it
  once, and add an iOS simulator runtime in its Components settings.
  `no iPhone simulator; add one in Xcode` and `no simulator "..."`
  mean there's no simulator of that name: `xcrun simctl list devices`
  lists them.
- **An iPhone that isn't ready**: `... isn't paired with this Mac`
  (plug it in, unlock it and tap Trust), `... isn't reachable` (plug it
  in, or wake it on the Mac's Wi-Fi), `... has Developer Mode off`
  (Settings › Privacy & Security › Developer Mode), `... is locked`
  (unlock it). `no iPhone or iPad is connected` with one plugged in:
  check that `xcrun devicectl list devices` lists it.
- **`Xcode couldn't make the development profiles`**: sign in to Xcode
  with the team's Apple ID (Xcode › Settings › Accounts), or set an App
  Store Connect API key; a bundle ID another team has needs another
  `id` in `asuka.toml`. `the keychain has Apple Development certificates
  of N teams`: pick one with `--team`.
- **`the player hasn't connected yet`**: plug the phone in and unlock
  it, or put it on the Mac's network, allow its Local Network access,
  and let `asuka` take connections in the Mac's firewall (System
  Settings › Network › Firewall).
- **`no Android SDK: install Android Studio or set ANDROID_HOME`**: Asuka
  looks in `ANDROID_HOME`, `ANDROID_SDK_ROOT`, then
  `~/Library/Android/sdk` on a Mac, `%LOCALAPPDATA%\Android\Sdk` on
  Windows and `~/Android/Sdk` on Linux.
- **`no Android NDK`**: install one from Android Studio's SDK Manager
  (SDK Tools, NDK). Asuka takes the newest that has a build for your
  computer (`windows-x86_64` on any Windows PC, Arm too).
- **`no Android device or emulator`**: make an AVD in Android Studio's
  Device Manager, or plug in a phone. Asuka waits up to four minutes for
  an emulator it starts to boot (`the emulator didn't boot`).
- **Java**: Gradle needs a JDK from 17 to 24: `JAVA_HOME` when it's one
  of those, else Android Studio's own, where its installer or JetBrains
  Toolbox put it (on Windows, in Program Files or
  `%LOCALAPPDATA%\Programs`), else the newest other JDK installed that
  is. With none, the build says so: set `JAVA_HOME` to one.
- **The first Android build is slow**: Gradle downloads itself and
  Android's libraries, once.
- **A release build on the phone**: an app installed by `asuka build`
  (another signing key) is uninstalled, with its data, to install the
  player.
- **`asuka dev --target windows runs the app on this computer`**:
  `asuka dev` runs a Windows app on Windows only. Build it elsewhere
  with `asuka build --target windows`, and copy the folder to a PC.
- **`... isn't installed` on Linux**: an app needs GTK 4.14 and
  libadwaita 1.5 or later, and some packages a library of their own:
  WebKitGTK 6.0 for `WebView`, GStreamer for video and audio, libsecret
  for secure storage. The error names it; install it with your
  distribution's package manager.
- **A Linux app that doesn't open**: it needs a display. Over SSH or in
  CI, run it under Xvfb (`xvfb-run -a`), with a session bus
  (`dbus-run-session`) for what goes through D-Bus.
- **Starting over**: Asuka's builds, caches and the apps' development
  data are in Asuka's cache directory: `~/Library/Caches/asuka` on a
  Mac, `~/.cache/asuka` on Linux, `%LocalAppData%\asuka` on Windows.
  `asuka cache clean` empties it, to build everything again, with no
  data.

## asuka.toml

`asuka dev` and `asuka build` read the same `asuka.toml`; see
[the asuka.toml reference](asuka-toml.md) for its keys, and
[Shipping](shipping.md#asukatoml) for how they come together for a
release.
