# 语言参考

Asuka 应用用 Asuka 语言编写。这是一门小巧的语言，专为使用各平台原生控件的界面而设计。它是静态类型的：发布构建时会预先编译；开发时则原地重新加载，所以保存后几毫秒内就能看到改动，所有的值和原生视图都会保留下来。

```asuka check
component Counter {
  state count = 0

  SafeArea {
    justify: .center; align: .center; gap: 16; padding: 24

    Text("Count: {count}") { font: .largeTitle.bold() }
    Row {
      gap: 12
      Button("Reset") { variant: .gray; on press { count = 0 } }
      Button("Add") { variant: .filled; on press { count += 1 } }
    }
    if count >= 10 {
      Text("That's a lot") { color: .secondaryLabel }
    }
  }
}

app { Counter() }
```

这些页面按主题介绍这门语言的全部内容。初次了解可以先读[Asuka 速览](../language-tour.md)；元素本身（`Text`、`Button`、`List`、`Stack` ……）另有专门的页面：[组件](../components.md)。

## 各页内容

- [文件、包与导入](packages.md)：文件、包与导入；特定目标的文件；应用、程序与库
- [值与类型](types.md)：值与类型、运算符、内置方法、值语义
- [声明](declarations.md)：let、var、state 等声明；结构体与枚举；私有的声明
- [函数与闭包](functions.md)：函数与闭包；接口与泛型
- [控制流](control-flow.md)：if、match、循环与模式；特定目标的代码（@target）与开发构建的代码（@debug）；构建给出的值（@define）
- [组件](components.md)：组件：组件体、处理函数、双向绑定、视图列表、effect 与 task
- [Store](stores.md)：在使用它的组件之间共享的状态
- [异步](async.md)：异步函数、task、流、spawn；需要加载的数据
- [错误](errors.md)：抛出、捕获，以及作为值的错误
- [样式](styles.md)：样式，以及给视图命名以便引用
- [动画](animation.md)：animate { }、动画中的值，以及逐帧的工作（onFrame）
- [绘制](drawing.md)：Canvas、Shape、路径与着色器
- [系统功能](system.md)：应用向系统请求的事（提示框、窗口；分享面板和触感反馈在平台 SDK 里），以及它收到的事件（URL、文件、退出）
- [导航](navigation.md)：屏幕、标签页与导航栈；push、present、pop 与 dismiss
- [多语言文本](languages.md)：其他语言的文本
- [平台代码](native.md)：平台接口与平台组件，以及 C
- [测试](tests.md)：测试块、mount，以及操作和检查应用

## 内存与性能

没有垃圾回收器，所以也就没有停顿。值采用引用计数，并在写入时复制。状态、store、effect 和 task 都属于创建它们的组件，并随它一起销毁。

- 一次变化只会运行读取了变化内容的那些绑定，也只把变化了的 prop 发给平台，每帧一次。
- 发布构建会预先编译，所以你发布的应用里没有解释器。
- 列表只构建屏幕上可见的部分，并复用单元格。

## 关键字

`app as async await bind break catch component continue defer do effect
else emit enum event extend extern false fn for if import in interface
key let load match mut none on prop provide pub reload return
screen self spawn state store struct style task test throw throws true
try type use var while worker`

`mut`、`extend` 和 `worker` 从 0.2.7 起是关键字，`reload` 从 0.2.9 起是关键字：以前用它们作名字的地方会报错，并提示你改名。

`shader`（[着色器](../components.md#着色器)的声明）、`at`（带路由的屏幕的模式）、`static`（类型的函数：`static fn`）、`variant`（组件的变体）、`preview`（[预览](components.md#预览)，位于顶层、名称字符串之前）`pure`（标准库里只由参数计算结果的 `platform fn` 之前）、`anythread`（标准库里任何线程都能调用的 `platform fn` 之前：`spawn` 的、worker 的、带 workers 的服务器的）和 `platform`（`fn`、`async`、`interface`、`component` 或 `(` 之前：[平台代码](native.md)）只在那个位置是关键字，在别处都是普通的名字（`import platform/camera`）。

`load` 后面跟一个调用时，它是 [load](async.md#需要加载的数据) 关键字（`load api.user(id)`，或 `load (api.user(id))`），括号里有几个元素、其中至少一个是调用时也是（`load (api.user(id), api.posts(id))`，[一组 load](async.md#一起到达的-load)）；后面跟的括号里是别的内容时（`load()`、`load(id)`），它调用的是名为 `load` 的函数。`reload` 后面跟一个名字时，它是 [reload](async.md#重新加载改动影响到的数据) 关键字（`reload api.notes(id)`、`reload api.notes`）；后面跟 `(` 时，它调用的是名为 `reload` 的函数。
