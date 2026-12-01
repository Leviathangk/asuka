# 开发

`asuka dev` 会运行你的应用，并在你保存时重新加载。它可以运行在 iOS 模拟器或 iPhone、Android 模拟器或手机、你的 Mac、PC 或 Linux 电脑上，也可以运行在浏览器里。本页介绍它运行的开发 App、重载时会保留什么，以及设备、资源和日志、预览、编辑器和你可能遇到的问题。如果想在没有设备或显示器的情况下测试应用界面，请看[测试](testing.md)。

## asuka dev

```sh
asuka dev [flags] [dir]                     # 当前电脑：macOS、Windows 或 Linux
asuka dev --target ios [flags] [dir]         # iOS 模拟器
asuka dev --target ios --device iphone [dir]    # 连接着的 iPhone（或 iPad）
asuka dev --target android [flags] [dir]     # Android 模拟器或手机
asuka dev --target ios,android [dir]         # 同时在两种手机上运行
asuka dev --target web [flags] [dir]         # 浏览器
```

`--target` 可以是 `ios`、`android`、`mac`、`windows`、`linux` 和 `web` 之一；`asuka build` 也接受同样的参数。不指定时，应用会为你当前使用的电脑运行（或构建）。`ios,android` 会同时在已启动的 iOS 模拟器和第一台 Android 设备或模拟器上运行应用：每次保存，两边都会重新加载，各用自己平台的构建；改动设置、资源或平台代码时，两边都会重新启动。其他平台组合则需要开两个终端。它运行的是开发构建：[`@debug`](language/control-flow.md#开发构建的代码) 为 true。

`dir` 是应用所在的目录，默认是当前目录，里面有应用的 `.asuka` 文件（其中一个包含 `app` 块）和它的 `asuka.toml`。可用的参数有：

- `--target`：见上文。
- `--lang`：本次运行使用某种语言（如 `de`、`zh-Hans`），或者使用伪区域设置：`en-XA`（带重音符号且更长）或 `ar-XB`（从右到左）。`--dir rtl` 可以让任何应用按从右到左布局。参见 [多语言](i18n.md)。
- `--once`：只启动一次应用，不监听文件变化。
- `--debug-port`：编辑器的调试器连接的端口（见[调试器](#调试器)）。
- `-v`：打印 Asuka 执行的命令。

在手机上还有：

- `--device`：在 iOS 上可以是模拟器的名称或 UDID（默认使用已启动的 iPhone 模拟器，没有的话就选一个较新的 iPhone Pro 并启动它），也可以是已连接的 iPhone 或 iPad 的名称或 UDID，或者写 `iphone`，表示当前连接着的那一台（参见 [设备](#设备)）；在 Android 上是 adb 序列号或 AVD 名称（默认使用 adb 列出的第一台设备，没有的话就启动第一个 AVD）。
- `--team`：在 iPhone 上运行时，为开发 App 签名的 Apple 开发者团队。

在浏览器中还有 `--port`、`--lan`（向局域网提供服务，供手机浏览器访问）和 `--no-open`，详见 [Web](web.md#asuka-dev---target-web)。

`asuka dev` 运行时，可以在它的终端里按键：**r** 让应用从头开始（见[重载时会保留什么](#重载时会保留什么)），**i** 打开[检查器](#检查器)，**v** 列出应用的[预览](#预览)（按数字显示其中一个，按 **0** 回到应用），**p** 显示[性能浮层](#性能浮层)，**t** 录制[性能记录](#录制性能记录)，Ctrl-C 停止运行。

## 开发 App

开发时，应用运行在一个**开发 App** 里。它是应用的外壳（名称、ID、图标、`Info.plist` 或清单文件、平台包的代码），`asuka dev` 会为平台构建一次，然后安装并启动它。之后 `asuka dev` 把你的应用发送给它；每次保存都会重新编译（只需几毫秒）并发送新版本，开发 App 原地加载它，保留应用的状态，并报告重载的结果：

```
asuka: compiled in 3.1 ms
asuka: reloaded in 2.2 ms, 4 states kept
```

如果保存的代码无法编译，会以 `file:line:col: message` 的形式打印错误，并把它们显示在应用上方（见[应用上方的错误](#应用上方的错误)）；开发 App 继续运行原来的版本，下一次能够编译的保存会从那里接着来。应用其余部分的改动（`asuka.toml`、资源、平台包的 Swift、Kotlin 或 JavaScript 代码）会让开发 App 重新构建，有变化时重新安装，然后再次启动。

## 在桌面端

在 macOS、Windows 和 Linux 上，`asuka dev` 在一个窗口中运行开发 App。第一次运行时会为这台电脑构建开发 App，需要稍等片刻；之后就能立即启动。构建需要一个 C 编译器：Mac 上是 Xcode 的命令行工具；Windows 和 Linux 上是 Zig、clang 或 gcc（可以用 `ASUKA_CC` 指定）。

应用直接从原位置读取 `assets/`，所以修改资源后不需要复制。应用的数据（SQLite 数据库、文件）存放在 Asuka 缓存中该应用自己的 `data` 目录里（参见 [从头开始](#常见问题)），而不是已安装应用的数据目录，所以 `asuka dev` 和发布版本的数据互不共享。应用的输出和错误会打印到终端。

**macOS。** 开发 App 是 Asuka 缓存中的一个 `.app`，和发布版本的一样：有 `Info.plist`（其中的名称、bundle ID、URL scheme、权限用途说明和语言都来自 `asuka.toml`）和图标，并使用临时签名（ad hoc）。因此在系统看来，它就是这个应用本身，和从访达打开时一样：程序坞（Dock）显示的是它的名称和图标，通知归它自己所有，隐私权限提示（相机、定位、通讯录）也是以它的名义、带着它的用途说明弹出的，而不是以终端的名义。需要描述文件（provisioning profile）授权的包（推送、通过 Apple 登录、App Attest）只能在用描述文件签名的发布构建中使用，参见 [发布](shipping.md#macos)。

**Windows。** `asuka dev` 只能在 Windows 本机上运行；`asuka build --target windows` 则可以在任何系统上构建（借助 Zig），生成一个包含应用的 `.exe`。开发 App 是一个控制台程序，所以输出会打印到终端；发布版本没有控制台。

**Linux。** 在 Linux 上，`asuka dev` 基于 GTK 4 和 libadwaita 运行开发 App，因此需要先安装它们（参见 [快速上手](getting-started.md#准备工作)），它运行在你会话的显示服务器上，Wayland 或 X11 都可以。在 Mac 或 PC 上，`asuka dev --target linux` 只有在 `ASUKA_LINUX_RUN` 指定了一条命令时才能运行：这条命令要能在一台带显示器、并且能以相同路径访问本机文件的 Linux 机器上运行程序。这通常是一台虚拟机，例如 `ASUKA_LINUX_RUN="orb -m ubuntu"`（OrbStack）或 `ASUKA_LINUX_RUN="limactl shell default"`（Lima）。Asuka 会针对那台机器的架构构建开发 App，这需要 Zig；开发 App 通过网络连接 `asuka dev`：地址是这台电脑的第一个地址，或者 `ASUKA_DEV_HOST` 指定的地址。

## 重载时会保留什么

在每个平台上，重载都会保留应用中所有的 `state`，你不需要为此写任何代码。每个状态单元按它所在组件在视图树中的位置和它的名称保存（例如 `Inbox.query`，位于显示它的那个页面和那一行之下），新模块中位置相同、名称相同的状态单元就从这个值开始。值会按字段名和枚举成员名转换成新模块中的类型：新增的字段取默认值，删掉的字段被丢弃。如果状态的类型变了，而且无法转换（比如原来是 `int`，现在是 `string`），它会从初始值重新开始。视图会由新模块重新创建，显示它们原来的状态：屏幕看起来和之前一样，只是多了你的改动。

以下内容不会保留：

- 你修改了初始值的状态会从新的初始值开始（比如把 `state count = 0` 改成 `state count = 10`），其他状态仍然保留各自的值。只调整初始值的写法（空格、换行）不算修改。
- 被重命名的状态，或者被移到另一个组件里的状态，都会从头开始；所在组件被移到视图树中其他位置的状态也是如此。
- `let` 的值不会保留：它们会根据所读取的内容重新计算。
- task 和 effect 会在新模块中重新开始（保存时正在运行的 `task` 会被取消，然后运行新的那个）。

想让应用从头开始，在运行 `asuka dev` 的终端里按 **r**：每个开发 App 都会重新加载应用，不保留任何状态，所有 `state` 都从初始值开始，就像刚启动时一样，但开发 App 本身不会重新启动（`asuka: restarted in 2.0 ms`）。停止 `asuka dev` 再重新运行，应用同样会从零开始。无论哪种方式，应用写入的文件（SQLite 数据库、文件）都会保留下来：它们位于应用的数据目录中，在设备上，或者在桌面端的 Asuka 缓存中。

## 应用上方的错误

开发过程中出的错不只打印在终端里，还会直接显示在设备或窗口上，盖在应用上方：

- **没有被捕获的错误**：handler、effect 或 task 抛出、外面没有 `Boundary` 包着的错误，或者应用的 `init` 抛出的错误。覆盖层会显示错误消息、源码中抛出它的那几行，以及一路调用到那里的调用栈（最内层在最前）。
- **无法编译的保存**：显示第一个错误、出错位置附近的源码（用 `^` 标出有问题的部分）、该错误的说明页，以及其余的错误。只要有一次保存能够编译，它就会自动消失；它会优先于应用自己的错误显示，因为后者来自你正在改的那部分代码。

点 **Dismiss**（或按 Escape、Android 的返回键）会回到应用原来的样子：抛出错误的 handler 或 effect 停在了那里，其他一切照常运行。对于应用自己的错误，还会提供 **Reload**，效果和按 **r** 一样，让应用从头开始，所有 `state` 回到初始值。如果在显示一个错误时又出现了更多错误，覆盖层仍然显示第一个，并注明后面还有多少个：其余的通常都是由它引起的。一次能够编译的保存会清掉旧代码产生的那些应用错误。

覆盖层用各平台自己的视图绘制，盖在应用的页面、sheet 和 alert 之上，所以即使出问题的正是应用自己的视图，它也照样能显示出来。它只在 `asuka dev` 中出现：在构建出来的应用里，没有被捕获的错误只会记录到日志，要向用户展示错误，请用 `Boundary`。

## 重载

Asuka 会监听应用所在的目录及其本地依赖（`asuka.toml` 的 `[dependencies]` 中写成目录的依赖，如 `"../colors"`）的目录：

- `.asuka` 文件：编译后原地重载；
- `asuka.toml`、`assets/` 下的文件、语言目录（catalog）、平台包的 Swift、Kotlin 和 JavaScript 代码、`Info.plist` 和授权文件（entitlements）：重新构建并启动开发 App（应用从零开始）。

以 `.` 开头的目录以及 `testdata`、`build`、`dist` 和 `node_modules` 会被跳过。

## 设备

**你的电脑**：在 Mac、PC 或 Linux 上直接运行 `asuka dev` 即可。

**iOS 模拟器**不需要额外设置：它和 Mac 共享网络。

**Android 模拟器或手机**：`asuka dev` 通过 adb 连接模拟器或通过 USB 连接的手机。对于手机，在开发者选项中打开 USB 调试，连上电脑并同意弹出的授权提示，然后确认 `adb devices` 能列出它。`asuka dev --target android` 使用 adb 列出的第一台设备，不论是手机还是模拟器；连接了多台设备时，用 `--device` 加序列号指定。

**iPhone**（或 iPad），需要 Xcode 26 或更新版本：把它连上 Mac，解锁后点“信任”；再在它的“设置 › 隐私与安全性”中打开“开发者模式”（手机连接过 Xcode 之后才会出现这个选项，打开后手机会重启）。之后运行 `asuka dev --target ios --device iphone` 就会在它上面运行；连着多台设备时，用 `--device` 加上设备名称或 UDID 指定（`xcrun devicectl list devices` 可以列出它们）。

- **签名**：开发 App 由你的团队用开发证书签名。团队依次取自 `--team`、`ASUKA_TEAM_ID`、`asuka.toml` 的 `ios.team`，都没有的话就用钥匙串里 Apple Development 证书所属的团队。第一次运行时，Asuka 会让 Xcode 生成所需的开发描述文件，顺带把这台手机注册到团队，并打开应用用到的功能（推送、App Groups 等）。这一步使用 Xcode “设置 › 账户”中登录的 Apple ID；如果设置了 `ASUKA_ASC_KEY_ID`（或 `ios.appStoreConnect`），则改用 [App Store Connect API 密钥](shipping.md)。团队已有的描述文件如果合适（包括通配符描述文件），就直接使用。
- **连接到 Mac**：插着数据线时，Mac 会像 Xcode 一样经数据线连接开发 App，手机不需要连接任何网络。没有数据线时，开发 App 通过网络连接 `asuka dev`，依次尝试 Mac 的各个地址（或 `ASUKA_DEV_HOST` 指定的地址），端口在空闲时为 8791；iOS 会询问一次是否允许这个应用查找本地网络中的设备，请选择允许，之后也可以在手机的“设置 › App › 本地网络”中打开。无论哪种方式，`asuka dev` 重新启动后开发 App 都会自己重新连上，从主屏幕再次打开的开发 App 也能找到它。如果开发 App 一直没有连上，Asuka 会告诉你该检查什么。

**电视**：`asuka dev --target tvos` 会在 Apple TV 模拟器上运行应用，`asuka dev --target android --device <名称>` 则会在 Android TV 模拟器或 adb 能连上的电视上运行：见[电视](tv.md)。

**手表**：`asuka dev --target watchos` 会在 Apple Watch 模拟器上运行应用，`asuka dev --target wearos` 会在 Wear OS 模拟器或 adb 能连上的手表上运行应用：见 [Apple Watch 与 Wear OS](watch.md)。

**手机浏览器**：`asuka dev --target web --lan` 会向局域网提供应用，并打印可以打开的地址，第一个还附有二维码，用手机相机扫一下即可。

## 资源

在桌面端，开发 App 直接从原位置读取 `assets/`。在手机上，资源有变化时会被复制进开发 App。在浏览器中，则由开发服务器提供这些资源。修改资源会让开发 App 重新构建并启动。

## 日志

开发 App 会把它的输出和错误发送给 `asuka dev`，由后者打印到终端：在每个平台上都包括 `print`、未捕获的错误（附带一路调用到那里的调用栈，应用上也会显示，见[应用上方的错误](#应用上方的错误)），以及 Asuka 自己的警告和错误。开发 App 无法加载某个模块时，会说明原因（`asuka: the player: ...`）。在浏览器中，页面的错误也会打印到终端。

## 检查器

`asuka dev` 会打印它的检查器的地址：

```
asuka: the inspector (the app's views): http://127.0.0.1:52817/
```

在同一台电脑的浏览器中打开它（或在运行 `asuka dev` 的终端里按 **i**），就能以树的形式查看正在运行的应用的视图：每个视图的元素、文字，以及它在父视图中的 frame。把指针移到一个视图上或点击它，应用会在设备上把它高亮出来；点击还会显示它的详情，按 Escape 则取消选择。可以折叠不需要的部分，也可以按元素或文字筛选。这棵树每秒跟随应用更新一次（关掉 Live 可让它保持不动）。同时连接了多台设备时（例如一台 iPhone 和一个模拟器），可以在顶部选择其中一台。表单（sheet）、弹出框和其他窗口各自是一棵树，排在应用的树之后；列表的单元格则是列表的子视图。

检查器还有另外两个标签页：**Performance**（见[性能](#性能)）和 **Previews**。后者列出应用的预览，可以让设备显示其中一个来代替应用（见[预览](#预览)）。

## 预览

预览让你单独查看一个组件：在你想看的状态和设置下显示它，而且就写在实现它的代码旁边。它相当于 Asuka 版的 SwiftUI `#Preview`、Flutter 的 widget previewer 和 Storybook。预览是一个 `preview` 块，可以写在应用或包的任何 `.asuka` 文件里：

```asuka
preview "Counter" { Counter() }

preview "Dark, large text" (dark: true, fontScale: 1.5) { Counter() }

preview "Right to left, small" (rtl: true, width: 320, height: 240) { Counter() }
```

它的主体和组件一样是视图主体（可以有自己的 `state`，也可以 `provide` 它用到的 store），设置则决定怎样显示它：深色还是浅色、文字大小、语言和书写方向、frame 的尺寸。详见语言参考中的[预览](language/components.md#预览)。

`asuka dev` 会在运行应用的设备上显示预览，代替应用本身。在它的终端里按 **v**，会列出应用的所有预览，带有编号、各自的设置和所在位置：

```
asuka: the app's previews (press a number to show one, 0: the app):
  1  Counter  app.asuka:38
  2  Dark, large text (dark: true, fontScale: 1.5)  app.asuka:40
  3  Right to left, small (rtl: true, width: 320, height: 240)  app.asuka:42
```

按数字 1 到 9，就会在每台设备上显示对应的预览；按 **0** 或 Escape 回到应用。在检查器（见[检查器](#检查器)）的 **Previews** 标签页里也能看到同样的列表：点击一个预览就会显示它，**Show the app**（或 Escape）回到应用。同时连接了多台设备时，勾选 **On every device**（默认勾选）会在所有设备上显示；取消勾选，则只在顶部菜单里选中的那台设备上显示。

设备会按预览的设置来显示它：深色或浅色、它的文字大小、它的语言和书写方向；如果设了 `width` 或 `height`，它会在窗口正中、按这个尺寸的 frame 布局。每次保存，预览都会像应用一样重新加载，并保留它的状态（见[重载时会保留什么](#重载时会保留什么)）。给预览改名后，它会继续显示；删掉它，设备就回到应用。回到应用时，应用的状态和显示预览之前一样。在所有设备上显示预览期间新连接的设备，也会显示这个预览；在 Web 上，由页面来显示它。

在编辑器里，每个预览块上方都有 **▶ Preview**，点击后，运行这个文件所属应用的 `asuka dev` 会在它的设备上显示这个预览（见[编辑器](#编辑器)）。如果没有在运行的 `asuka dev`，编辑器会提示你在应用的目录里启动它。

预览不属于构建：`asuka build` 和 `asuka dev` 运行的应用里都没有预览，也没有只被预览用到的东西。`asuka test --previews` 会把每个预览当作测试运行，把它显示的内容和快照比较，所以你平时查看的预览同时也是回归测试（见[把预览当作测试](testing.md#把预览当作测试)）。

## 调试器

`asuka dev` 自带调试器。在 `.asuka` 文件里设一个断点，应用运行到那里就会在它所在的设备上停下（模拟器、iPhone、Android 模拟器或手机、你的 Mac、PC 或 Linux 电脑）；编辑器会显示是哪些调用一路走到这里的，以及每一层的变量，你还可以从这里开始单步执行。编辑器通过调试适配器协议（Debug Adapter Protocol，DAP）连接到 `asuka dev` 打印出的地址：

```
asuka: the debugger (an editor's, by DAP): 127.0.0.1:8791
```

端口默认是 8791；如果已被另一个 `asuka dev` 占用，就换一个空闲的端口，也可以用 `--debug-port` 指定。

在 **VS Code** 中，`editors/vscode` 里的扩展（见[编辑器](#编辑器)）会在 `launch.json` 中加入两种配置。**Asuka: Run and Debug** 会在终端里为应用运行 `asuka dev`，等应用跑起来后连接上去；`target`、`device` 和 `args` 决定在哪里、以什么方式运行，停止调试时 `asuka dev` 也会随之停止。**Asuka: Attach to asuka dev** 则连接到你自己启动的 `asuka dev`，用的是它的 `port`。没有 `launch.json` 时，在 `.asuka` 文件中按 F5，就会在当前电脑上运行并调试工作区里的应用。

```json
{
  "version": "0.2.0",
  "configurations": [
    { "type": "asuka", "request": "launch", "name": "Asuka: Run and Debug", "app": "${workspaceFolder}", "target": "ios" },
    { "type": "asuka", "request": "attach", "name": "Asuka: Attach to asuka dev", "port": 8791 }
  ]
}
```

**其他编辑器**只要它的 DAP 客户端能连接到某个地址上的调试适配器（监听 TCP 端口的服务），就可以用同一个端口，发送 `attach` 请求（`launch` 的效果一样：连接到正在运行的 `asuka dev`）。在 Neovim 中使用 nvim-dap：

```lua
local dap = require("dap")
dap.adapters.asuka = { type = "server", host = "127.0.0.1", port = 8791 }
dap.configurations.asuka = {
  { type = "asuka", request = "attach", name = "Attach to asuka dev" },
}
```

它能做的事：

- **断点**按行设置，可以设在应用自己的文件里，也可以设在它所用的包里。设在没有代码的行上时，断点会移到下一行有代码的地方，编辑器里也会显示出来。保存文件、应用重新启动之后，断点依然有效；设在应用暂时没用到的文件里的断点，会等到应用用上那个文件时才生效。
- **条件、命中次数和日志点。** 断点的条件是一个 Asuka 表达式（`todo.done && count > 3`），写法和那一行上的代码一样：能用这一层的名字、文件导入的包、组件的成员。只有条件成立时才会停下。命中次数决定在第几次命中时停下，只统计条件成立的那几次：`5`（第五次）、`>= 5`、`> 5`、`<= 5`、`< 5`、`% 5`（每五次一次）。日志点不会停下，而是把它的消息写到调试控制台里，消息中的每个 `{表达式}` 会像字符串插值那样换成它的值（`count is {count}`）。编译不通过的条件会在断点上说明原因；运行时抛出错误的条件会在那里停下，并说明原因。
- **错误。** 在编辑器的断点列表里，**Uncaught Errors**（默认打开）会在应用抛出一个没有任何代码捕获的错误时，在抛出的地方停下，此时还没有任何东西被展开：调用栈和变量都保持在 `throw` 那一刻的样子，或者出错的那次调用、那次运算（`a / 0`、越界的下标）时的样子。能捕获错误的有：外层的 `catch`、`try?`、表达式后面的 `catch`、包住组件的 `Boundary`，以及等待它所在任务的代码；`defer` 会运行，然后把错误继续抛出去，所以它不算捕获。**All Errors** 则在每个错误抛出时都停下，无论是否被捕获。编辑器会显示错误的类型和消息。
- **停下的位置**：调用栈，以及每一层的变量（参数、`let` 和 `var`、`self`、组件当前的各个 `state`），按 Asuka 的写法显示；结构体的字段、枚举的关联值，以及数组、map 和 set 的元素都可以展开查看。
- **求值**：应用暂停时，可以在你正在查看的那一层里对表达式求值：鼠标悬停在名字上、监视（Watch）视图、调试控制台。表达式会像那一行上的代码一样被编译，在设备上运行，结果的显示方式和变量一样，各个部分也可以展开。它就是应用的代码：调用的东西会真的运行（一个函数、store 的方法），也会产生相应的效果（写入的 state 会改变，应用继续运行后就会显示出来）；运行期间不会在断点或错误处停下。给这一层的变量赋值不是表达式，所以不能用这种方式修改值。表达式里不能 `await`。
- **继续、单步跳过、单步进入、单步跳出和暂停。** 暂停会让应用在下一次运行代码时停下（一次点击、一个定时器）；空闲的应用不运行任何代码。
- **每台设备是一个线程**：在 `asuka dev --target ios,android` 下，iPhone 和模拟器各自停下、各自继续。
- 应用的输出会显示在编辑器的调试控制台里。
- 应用暂停时保存文件，应用会继续运行，并在加载的新代码中照样在断点处停下；断点的条件和日志点也会为新代码重新编译。

应用暂停时，它的主线程在等待，就像在 Xcode 或 Android Studio 的调试器里一样：应用不会重绘，也不响应触摸，桌面系统可能会提示它的窗口没有响应。在 Android 上，`asuka dev` 会以“正在被调试”的方式启动应用，所以系统不会把这种暂停当成应用无响应。

暂时还不支持：

- 在编辑器里修改变量的值。
- 某个表达式会把应用里的类型当作某个接口的值来用，而应用自己的代码从来没有这样用过（比如应用里 `Circle` 从未被当作 `Shape`，却求值 `let s: Shape = circle`）：调试器会说明这一点。
- Web（`--target web`）：应用暂停时，页面无法让主线程停下来等待。
- `spawn` 在 worker 上运行的代码不会停下。
- 应用暂停时，设备上不会有任何提示，只有编辑器里能看到。
- 同一时间只能连接一个编辑器：后连接的会接管。

只有开发构建带有调试器，发布构建里没有。

## 性能

`asuka dev` 能让你在使用应用的同时看到它跑得有多快，每个平台都支持：一个叠在应用上方的性能浮层，以及你围绕一次操作录制、再在检查器、Perfetto 或 speedscope 里查看的性能记录（profile）。

应用的工作是以**刷新（flush）**为单位进行的：发生了某件事（一次点按、一个定时器、一个 task 完成、列表要显示新的行），应用的代码开始运行（先是事件处理函数，再是读到了被改动数据的 effect 和绑定），然后 Asuka 把变化一次性交给平台。一次刷新分为五个阶段：

- **App**：应用的代码，包括它的事件处理函数、effect 和 task，以及 Asuka 为它们做的工作。
- **Props**：平台应用这些变化（文字、颜色、创建和移除的视图）。
- **Layout**：对视图进行布局，期间由平台测量文字和控件的大小。
- **Frames**：平台把视图移动到新的 frame。
- **After**：`on layout` 处理函数，以及它们引起的变化。

如果因为应用正忙，显示器错过了一帧，这就是一个**掉帧**：屏幕把同一画面显示了两次，动画或滚动就会卡顿。每秒 60 帧时，一帧是 16.7 ms；每秒 120 帧时是 8.3 ms。

### 性能浮层

在运行 `asuka dev` 的终端里按 **p**，就会在应用所运行的每台设备上显示这个浮层（再按一次隐藏）；也可以在检查器的 **Performance** 标签页里只为某一台设备打开它。它是应用顶部的一个小框，盖在应用的页面和弹出面板之上，不会拦截你的点按：

```
UI 60 fps · dropped 0 · 4 flushes/s
last 1.8 ms: app 0.9 props 0.3 layout 0.4 frames 0.2
worst 6.1 ms · 42 ops · 7 effects · 3 measures
memory 31.2 MB · 1.2k allocs/s · 120 views
```

- **UI fps**：最近一秒内显示器画出的帧数，以及最近五秒内**掉了**多少帧（dropped）。
- **flushes/s**：最近一秒内运行了多少次刷新（空闲的应用一次也不会运行）。
- **last**：上一次刷新的耗时，按阶段列出（frames 里包含 after）。
- **worst**：最近五秒内最慢的一次刷新。
- **ops、effects、measures**：上一次刷新做的工作：发给平台的变更数、运行的 effect 和绑定数、平台测量的文字和控件数。
- **memory**：应用占用的内存；**allocs/s**：每秒的内存分配次数；**views**：它拥有的平台视图数。

浮层每秒更新两次，在重载和重启后依然保持打开；关闭时，测量几乎不会给应用带来任何开销。

### 录制性能记录

想知道一次缓慢的操作把时间花在了哪里，就把它录下来：

1. 打开检查器（**i**），切到 **Performance** 标签页，选择设备，然后按 **Record**。
2. 在应用里做那件慢的事：点按、滚动、打开某个页面。
3. 按 **Stop**。

也可以在终端里按 **t**，同时在所有设备上录制，再按一次 **t** 停止：每台设备的记录会以 `asuka-profile-<设备>-<时间>.json` 的文件名保存到当前目录，终端还会打印一份摘要：刷新的次数、最慢的那次、掉帧数，以及耗时最多的函数。

打开 **Sample the app's functions**（默认打开）时，记录还会告诉你应用把时间花在了你的哪些函数里：Asuka 每秒查看一千次当前正在运行的代码。Web 上没有这一项，那里的记录只包含刷新和帧。

### 阅读性能记录

Performance 标签页会显示录到的内容：

- **时间线**：每次刷新是一根按阶段着色的条；它下面用红色标出显示器掉的帧；再下面是你的函数的运行情况，调用者在上，被调用的函数在下。滚动滚轮缩放，拖动平移，双击查看全部，悬停查看详情，点击一次刷新或一个函数可以看到它的各项数据。
- **Top functions**：每个函数的自身耗时（花在它自己身上，不含它调用的函数）和总耗时（包含它调用的函数），最慢的排在前面，并附上文件和行号。名字带括号的函数表示花在你的代码之外的时间：`(layout)`、`(props batch)` 和 `(frames batch)` 是平台在这些阶段的工作，`(runtime)` 是 Asuka 在你的函数之间自己做的工作。
- **Flame graph**：以树的形式展示调用，每个调用的宽度对应它的耗时；点击一个可以放大查看它。
- **Slowest flushes**：按耗时排列的刷新，附有各阶段的时间和工作量；点击一个可以在时间线上找到它。

先看哪里：耗时超过一帧的刷新就会掉帧。如果它的 **app** 阶段很长，开销就在你的代码里，Top functions 会告诉你是哪个函数（比如每次改动都对一个长列表排序的 `let`，或者拼接字符串的循环）。如果 **layout** 很长、measures 很多，说明一棵很大的视图树被重新布局了：用 `List` 代替很长的 `Column`，就只会对屏幕上的那些行布局。如果 **props** 或 **frames** 很长、ops 很多，说明屏幕上同时有大量内容在变化。

**Export trace** 会把记录保存成可以在 [Perfetto](https://ui.perfetto.dev)（或 `chrome://tracing`）里打开的文件：把文件拖进去，就能看到同样的几条轨道，以及每次刷新的各项数据。**Export for speedscope** 会把它保存成 [speedscope](https://www.speedscope.app) 的格式，用它的火焰图、Left Heavy 视图和 Sandwich 视图来查看你的函数。按 `t` 保存的文件同样可以在 Perfetto 里打开。

性能记录来自开发构建：你的代码运行在 `asuka dev` 的开发 App 里，比预先编译的发布构建要慢。要看的是比例：是哪个阶段、哪个函数。

## 错误及其代码

每个错误和警告都有一个代码，也就是它所报告的那条规则的名称。终端会把代码连同帮助（如果有的话）和代码的页面一起显示：

```
app.asuka:14:9: error[write-in-binding]: can't assign to count here
  = help: what the UI follows is computed, not changed; change state in a handler (on press { … }), a fn, a task or an effect
  = see https://asuka.egoist.dev/docs/errors/write-in-binding
```

`asuka explain write-in-binding` 会在终端里用你的语言（`LANG`）显示这个页面，内容与所装的版本一致：这条规则为什么存在、违反时如何修正，以及一个违反它的程序和一个不违反它的程序。[错误代码](errors/README.md)列出了全部代码。

`asuka check --json` 和 `asuka test --json` 则改为每行输出一个 JSON 对象，供工具和编程智能体使用：`code`、`severity`、`file`、`range`（行号和列号从 1 开始）、`message`、`help` 和 `url`；只在部分目标上出现的诊断还有 `targets`。编辑器也会显示代码，并链接到它的页面。

在 `asuka dev`、`asuka run` 或 `asuka test` 下运行时，核心还会报告它在状态中发现的问题，同样带有代码：不断互相触发的 effect（`effect-loop`，附带 effect 所在的行和它最后写入的状态）、等待了另一个它并不使用的 load 的 load（`load-waterfall`）、显示上一次结果已达两秒却没有任何地方读取 `loading` 的 load（`long-hold`）、两次让 1,000 多个绑定重新运行的写入（`wide-fanout`），以及让绑定在同一次更新里再运行一次的 effect 写入（`effect-in-effect-pass`）。代码里的每个位置只报告一次，随开发 App 的日志一起输出。发布构建不做这些检查；崩溃报告会带上 panic 的代码。

## 编辑器

`asuka lsp` 是 Asuka 的语言服务器，为 `.asuka` 文件提供：输入时的诊断、补全、带 `///` 文档的悬停提示（悬停在 import 上时，还会显示这个包是纯包还是平台包，以及原因）、跳转到定义、查找引用、重命名、格式化（与 `asuka fmt` 相同）、符号、签名帮助和语义高亮。它会带着你尚未保存的修改检查正在编辑的包，以及导入它的包。

VS Code 的扩展在 `editors/vscode` 中：它为这门语言加上语法高亮，运行 `asuka lsp`（使用 `PATH` 中的 `asuka`，或 `asuka.server.path` 指定的那个），能显示预览，还能调试 `asuka dev` 运行的应用（见[调试器](#调试器)）。

```sh
cd editors/vscode
npm install
npx @vscode/vsce package
code --install-extension asuka-0.1.0.vsix
```

Zed 的扩展在 `editors/zed` 中：借助 Asuka 的 tree-sitter 语法（`editors/tree-sitter-asuka`）提供语法高亮、大纲、括号匹配、缩进和文本对象，在每个 `test`、`bench` 和 `app` 旁边显示运行按钮，并运行 `asuka lsp`。它使用 `PATH` 中的 `asuka`，或 Zed 设置里 `lsp.asuka.binary.path` 指定的那个；两者都没有时，会下载 Asuka 最新 release 的命令行工具。安装方法：在命令面板中执行 **zed: install dev extension**，选择 `editors/zed` 目录；Zed 会用 Rust 构建它，Rust 需通过 [rustup](https://rustup.rs) 安装。

```json
{
  "lsp": {
    "asuka": {
      "binary": { "path": "/path/to/asuka", "arguments": ["lsp", "--verbose"] }
    }
  }
}
```

语言服务器会在每个 `preview` 块上方显示 **▶ Preview**，这是一个 code lens，VS Code 和其他能显示 code lens 的编辑器都会显示它。点击它，运行这个文件所属应用的 `asuka dev` 就会在它的设备上显示这个预览（见[预览](#预览)）。编辑器按应用的目录找到对应的 `asuka dev`；没有在运行的，就会提示你在那里启动 `asuka dev`。在 VS Code 里，命令 **Asuka: Show the App** 回到应用（**Asuka: Show Preview** 是 code lens 执行的命令，显示光标所在的预览）。

任何带 LSP 客户端的编辑器也都能使用它：运行 `asuka lsp`，它通过标准输入和输出使用 LSP 3.17，处理 `.asuka` 文件，以 `asuka.toml` 所在的目录为根。`editors/vscode` 的 README 里有 Neovim 和 Helix 的设置，它们的语法高亮可以使用 `editors/tree-sitter-asuka` 这份 tree-sitter 语法。

## 快照与脚本

桌面应用支持几个环境变量，可以让应用显示某个状态并截取下来，方便你肉眼检查改动或在 CI 中使用。用这些变量运行发布构建的可执行文件，或者运行 `asuka dev`（它会把自己的环境变量传给开发 App）：

```sh
ASUKA_SNAPSHOT=shot.png ./MyApp.app/Contents/MacOS/MyApp            # 窗口显示后把它保存为 PNG，然后退出
ASUKA_SNAPSHOT=shot.png ASUKA_DUMP=1 asuka dev                      # 同时把视图树写入 shot.png.txt
ASUKA_SCRIPT="tap:Add;tap:Add" ASUKA_SNAPSHOT=shot.png asuka dev    # 先执行这些步骤
```

- `ASUKA_SNAPSHOT` 会在窗口显示后（以及脚本执行完后）把窗口保存为 PNG，然后退出；设置 `ASUKA_SNAPSHOT_STAY=1` 可以让应用继续运行。在 macOS 上，截图取自窗口服务器合成的窗口图像（连同其上的弹出面板），材质和 Liquid Glass 都和屏幕上一样；文件名为 `*.content.png` 时只保存内容，不含标题栏。
- `ASUKA_DUMP` 会在截图旁边写出视图树：每个视图的类型、frame（位置和尺寸）以及显示的内容。
- `ASUKA_SCRIPT` 会在截图前执行一系列以 `;` 分隔的步骤：`tap:<text>`（点按显示该文字的视图：按钮标题、文本、标签页、侧边栏的行、分段控件的段）、`type:<text>`（在获得焦点的输入框中输入）、`back`、`key:<shortcut>`（如 `ctrl+shift+k`）、`menu:<item>`（菜单栏中的菜单项）、`escape`、`close`（关闭当前窗口）、`wait:<duration>`（如 `500ms`）、`waitfor:<file>`（等到该文件出现：由测试决定何时继续）、`until:<text>`（等到窗口显示出该文字，最多一分钟）和 `snap:<file>`。

## 构建缓存

构建时编译和下载的内容都保存在 Asuka 的缓存中，由这台电脑上的所有应用共享：构建第二个应用，或者小改动之后再构建时，只会编译新的部分。某个平台的第一次构建会下载 Asuka 为该平台预先构建好的库，只下载一次，来源是命令行工具对应的 GitHub release，下载后会用命令行工具自带的校验和核对（你这台电脑自己的那份，安装脚本和 `asuka upgrade` 会提前下载好）；代理设置（`HTTPS_PROXY`、`NO_PROXY`）同样生效。要使用镜像，把 `ASUKA_PREBUILT_URL` 设为存放 release 中 `asuka-prebuilt-*.tar.gz` 文件的位置：可以是一个 URL，其中的 `{version}` 会替换成命令行工具的版本（如果设置了 `ASUKA_PREBUILT_TOKEN`，会作为 bearer token 发送给它）；在不联网的电脑上，也可以是你把这些文件复制进去的目录。其中的 Swift 库只能配合构建它们的 Xcode 或更新版本使用；如果你的 Xcode 更旧，它们会改为在你的电脑上编译一次。

- `asuka cache stats` 显示缓存的位置、大小，以及构建时在其中命中所需内容的次数。
- `asuka cache clean` 清空缓存；之后的构建会重新编译所有内容。
- 命令在编译或下载缓存里没有的内容时，终端会显示它正在做什么（正在编译的每个 C 文件、正在运行的每个工具，比如 `swiftc` 和 `xcodebuild`，以及 Gradle 的任务），完成后清除这些显示。所有命令都接受 `--quiet`（`-q`），加上后不显示任何进度。
- 它还保存构建时生成的值（[文件里的值](language/declarations.md#文件里的值)）和 `asuka test` 通过的测试（[保留的结果](testing.md#保留的结果)），代码没变时这两样都不会重做。在构建时生成值需要核心的运行器，第一次会用你的 C 编译器构建它；没有 C 编译器时，`asuka check` 会提示一次，这些值改在应用启动时生成。
- 缓存会保持在 10 GB 以内，优先删除最久没用到的内容。用 `ASUKA_CACHE_MAX` 设置别的上限（`ASUKA_CACHE_MAX=20G`、`500M`；`0` 表示不设上限），用 `ASUKA_CACHE` 把它放到别的位置。

## 常见问题

- **`cbuild: no C compiler`**：安装系统的 C 编译器（Xcode 命令行工具、`build-essential`、LLVM），或者安装 Zig 并设置 `ASUKA_CC=zig`。`building for the web needs Zig` 和 `cross-compiling for ... needs Zig`：安装 [Zig](https://ziglang.org/download)，它可以为 Web 和其他系统构建。
- **`no iOS simulator SDK (install Xcode)`**：安装 Xcode，打开一次，然后在它的 Components 设置中添加 iOS 模拟器运行时。`no iPhone simulator; add one in Xcode` 和 `no simulator "..."` 表示没有该名称的模拟器：可以用 `xcrun simctl list devices` 列出所有模拟器。
- **iPhone 没有准备好**：`... isn't paired with this Mac`（连上数据线，解锁后点“信任”）、`... isn't reachable`（连上数据线，或在 Mac 所在的 Wi-Fi 下唤醒它）、`... has Developer Mode off`（“设置 › 隐私与安全性 › 开发者模式”）、`... is locked`（解锁手机）。明明连着手机却提示 `no iPhone or iPad is connected` 时，检查 `xcrun devicectl list devices` 能否列出它。
- **`Xcode couldn't make the development profiles`**：在 Xcode 中登录团队的 Apple ID（Xcode › 设置 › 账户），或者设置 App Store Connect API 密钥；如果 bundle ID 已经属于另一个团队，就需要在 `asuka.toml` 里换一个 `id`。`the keychain has Apple Development certificates of N teams`：用 `--team` 选一个团队。
- **`the player hasn't connected yet`**：插上数据线并解锁手机；或者让手机连上 Mac 所在的网络，允许它访问本地网络，并在 Mac 的防火墙中允许 `asuka` 接受连接（“系统设置 › 网络 › 防火墙”）。
- **`no Android SDK: install Android Studio or set ANDROID_HOME`**：Asuka 会依次在 `ANDROID_HOME`、`ANDROID_SDK_ROOT` 中查找，然后是 Mac 上的 `~/Library/Android/sdk`、Windows 上的 `%LOCALAPPDATA%\Android\Sdk` 和 Linux 上的 `~/Android/Sdk`。
- **`no Android NDK`**：在 Android Studio 的 SDK Manager 中安装一个（SDK Tools 下的 NDK）。Asuka 会选用最新的、带有你这台电脑可用版本的 NDK（任何 Windows 电脑上都是 `windows-x86_64`，Arm 电脑也一样）。
- **`no Android device or emulator`**：在 Android Studio 的 Device Manager 中创建一个 AVD，或者连接一部手机。对于 Asuka 自己启动的模拟器，它最多会等四分钟让模拟器完成启动（超时会报 `the emulator didn't boot`）。
- **Java**：Gradle 需要 17 到 24 版的 JDK：`JAVA_HOME` 是其中之一时优先用它，否则使用 Android Studio 自带的 JDK，无论 Android Studio 是用安装程序还是 JetBrains Toolbox 装的（在 Windows 上，位于 Program Files 或 `%LOCALAPPDATA%\Programs` 下），再不然就用电脑上装的其他 JDK 中符合版本的最新一个。一个都没有时，构建会直接说明：把 `JAVA_HOME` 设成其中一个即可。
- **第一次 Android 构建很慢**：Gradle 要下载它自己和 Android 的库，这只发生一次。
- **手机上装有发布构建**：为了安装开发 App，由 `asuka build` 安装的应用（签名密钥不同）会被卸载，其数据也会一起删除。
- **`asuka dev --target windows runs the app on this computer`**：`asuka dev` 只能在 Windows 上运行 Windows 应用。在其他系统上可以用 `asuka build --target windows` 构建，再把生成的文件夹复制到 PC 上。
- **Linux 上提示 `... isn't installed`**：应用需要 GTK 4.14 和 libadwaita 1.5 或更高版本，某些包还需要各自的库：`WebView` 需要 WebKitGTK 6.0，视频和音频需要 GStreamer，安全存储需要 libsecret。错误信息会指出缺少的是哪个，用发行版的包管理器安装即可。
- **Linux 应用打不开**：它需要一个显示服务器。通过 SSH 或在 CI 中运行时，请在 Xvfb 下运行（`xvfb-run -a`），对于需要 D-Bus 的功能，还要加上会话总线（`dbus-run-session`）。
- **从头开始**：Asuka 的构建产物、缓存以及各应用的开发数据都存放在 Asuka 的缓存目录中：Mac 上是 `~/Library/Caches/asuka`，Linux 上是 `~/.cache/asuka`，Windows 上是 `%LocalAppData%\asuka`。用 `asuka cache clean` 清空它，就能在没有任何数据的情况下全部重新构建。

## asuka.toml

`asuka dev` 和 `asuka build` 读取的是同一个 `asuka.toml`。每个键的说明参见 [asuka.toml 参考](asuka-toml.md)，发布时它们如何配合参见 [发布](shipping.md#asukatoml)。
