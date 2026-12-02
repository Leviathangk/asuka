# spawn-captures-state

`spawn` 或带 workers 的服务器处理函数读取或修改了状态，或者用了不是值的东西。

编译器报告的错误：修正之前程序无法构建。

## 原因

`spawn` 在另一个线程上运行它的代码块，而主线程会继续修改状态和文件里的 var；它只接收值（开始时复制一份），并返回一个值。带 `workers` 的 `http.serve` 会在它自己的若干线程上运行处理函数（数量由 `workers` 决定），这些线程共享处理函数持有的东西：值、由值组成的闭包和平台对象，它们都在服务器启动前创建好。两者都不能调用属于主线程的平台 fn（既不是 `pure` 也不是 `anythread` 的：宿主的、视图的）。

## 如何修正

先把状态读进一个 `let` 再传进去；把 `spawn` 的返回值赋给状态。对于处理函数，在 `serve` 之前把它需要的东西读进一个 `let`，然后使用它。

## 错误示例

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

## 正确示例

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
