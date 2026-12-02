# spawn-captures-state

`spawn`, or a server's handler with workers, that reads or changes state, or what isn't a value.

An error the compiler reports: the program doesn't build until it's fixed.

## Why

`spawn` runs its block on another thread, while the main thread goes on changing state and a file's vars; it takes values only, copied as it starts, and gives a value back. `http.serve` with `workers` runs its handler on threads of its own, as many as it's given, which share what it holds: values, closures made of them and platform objects, made before it starts. Neither calls a platform fn that's the main thread's (one that isn't `pure` or `anythread`: a host's, a view's).

## How to fix

Read the state into a `let` first, and pass that; assign what `spawn` returns. For a handler, read what it needs before `serve`, into a `let`, and use that.

## Wrong

```asuka
component Total {
  state items: [int] = []
  state sum = 0
  task {
    sum = await spawn { items.count() }
  }
  Text("{sum}")
}
```

## Right

```asuka
component Total {
  state items: [int] = []
  state sum = 0
  task {
    let xs = items
    sum = await spawn { xs.count() }
  }
  Text("{sum}")
}
```
