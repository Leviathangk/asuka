# プログラム

Asuka ではアプリとパッケージのほかに、**プログラム**も作れます。ウィンドウもビューも持たないコマンドラインツールです。パッケージのファイルが `fn main()` を宣言していれば、そのパッケージはプログラムになります。Go の `package main` や Cargo の `src/main.rs` と同じ考え方です。プログラムはアプリと同じようにビルドされ、同じ言語と同じパッケージ（`std/json` と `std/time`、`platform/fs`、`platform/http`、`platform/sqlite` など）を使い、macOS、Windows、Linux のネイティブな実行ファイルにコンパイルされます。

```asuka
import platform/os

fn main() {
  let name = os.args().first() ?? "world"
  print("Hello, {name}!")
}
```

## プログラムの作成

```sh
asuka new --bin greet   # asuka.toml と、main とテストを持つ main.asuka
cd greet
asuka run -- Ada        # Hello, Ada!
asuka test              # テストブロックを実行
asuka build             # 実行ファイル dist/greet
```

`asuka new` はアプリを、`asuka new --bin` はプログラムを、`asuka pkg new` はパッケージを作ります（[パッケージ](packages.md#パッケージの作成)）。アプリのプロジェクトも、それぞれ専用のディレクトリにプログラムを持てます。[アプリに付属するプログラム](#アプリに付属するプログラム)を参照してください。

## main

プログラムは `fn main()` から始まります。引数は受け取らず（コマンドライン引数は `os.args()` で読みます）、値も返しません（終了コードは `os.exit(code)` で指定します）。`async` にすることも、エラーを投げることもできます。`fn main` を持つパッケージには `app` ブロックを書けず、コンポーネントも宣言できません。プログラムはビューを表示しないからです。エントリーポイントになるのは、プログラムを構成するパッケージの `main` だけです。インポートしたパッケージにある `main` は、ほかの関数と変わりません。

```asuka
import platform/fs

async fn main() throws {
  let text = try await spawn { try fs.readText("notes.txt") }
  print("{text.lines().count()} lines")
}
```

プログラムは次のように動きます。

- まず各パッケージの値（`let`）が作られ、続いて `main` が実行されます。`async` の `main` は task として実行されます。アプリと同じく、`await` で待っているあいだもほかの処理は進み、メインスレッドを止めることはありません。
- `main` が戻ると、プログラムは終了コード 0 で終わります。その前に、開始したまま動いているもの（読み取り中の stream、パッケージの task）がキャンセルされ、それらの `defer` が実行されます。
- `main` が投げた（または捕まえなかった）エラーで、プログラムは 1 で終わります。stderr には `error: ` に続いてエラーのメッセージが出力され、投げられた場所が内側の関数から順に並びます。

  ```text
  error: bad name fail
      check (main.asuka:18)
      main (main.asuka:8)
  ```

- `os.exit(code)` はその場で `code` を終了コードとして終了します。stdout と stderr はフラッシュされます（writer がためている分も）が、`defer` やほかの task は実行されません。
- Ctrl-C は、非同期の `main` を、`main` 自身が終わるときと同じくキャンセルとして終わらせます。まずその `defer` が、続いてほかのすべての task のものが実行され、終了コードは 130 です（128 とシグナルの番号。`kill` が既定で送る終了シグナルは 143、ハングアップは 129）。もう一度 Ctrl-C を押すとその場で終了します。非同期でない `main` も同じくその場で終了します。await しないコードはキャンセルできないためです。`os.signals()` を使うと、シグナルをプログラム自身で扱えます（[シグナル](#シグナル)を参照）。
- `print(a, b)` は値をスペースで区切って stdout に 1 行書き、`eprint` は stderr に書きます。どちらも `separator:` と `terminator:` を取ります（`print("…", terminator: "")` は改行せずに終わります）。どちらも呼ぶたびにすぐ書き出します。たくさんの行は writer を通すほうが速く書けます（下の「大量の出力：writer」を参照）。

## プロセス：platform/os

| 関数 | 内容 |
|---|---|
| `os.args()` | コマンドライン引数（プログラム自身は含まない） |
| `os.program()` | 起動されたときのプログラム名やパス（`argv[0]`） |
| `os.env(name)` | 環境変数の値。設定されていなければ `none` |
| `os.environ()` | すべての環境変数（`[string: string]`） |
| `os.cwd()` | 作業ディレクトリ |
| `os.exit(code)` | プロセスをただちに終了する（型は `never`） |
| `os.readLine()` | stdin から行末を除いた 1 行。終わりに達すると `none`。行が来るまで待つ |
| `os.readAll()` | stdin の残り全部（`bytes`） |
| `os.lines()` | 届いた順の stdin の行（`Stream<string>`）。別のスレッドで読むので、そのあいだもプログラムは進む |
| `os.writeTo(.stdout, text)`、`writeBytesTo` | テキストやバイト列を、行末を付けずにそのまま `.stdout` か `.stderr` に書く |
| `os.writer(.stdout)` | `Writer`（`write(text)`、`writeBytes(data)`、`flush()`）。何度もの書き込みをまとめて、ブロック単位で書き出す（下を参照） |
| `os.terminal(.stdout)` | ストリームがパイプやファイルではなく端末（人が見ている）かどうか。色やプロンプトは端末のときだけ出す |
| `os.signals(kinds)` | 指定した種類のシグナルを届いた順に返す（`Stream<os.Signal>`：`.interrupt`、`.term`、`.hangup`）。読まれている種類ではプログラムは終了しない |
| `os.hostname()`、`os.pid()`、`os.ppid()` | マシンの名前、プロセスの ID、親プロセスの ID |
| `os.user()` | プロセスを実行しているユーザー。`name`、`home`、`uid`、`gid` を持つ `User`（Windows では `uid` と `gid` は `none`） |
| `os.target()`、`os.arch()` | 動いているシステムと CPU。`Target`（`.macOS`、`.windows`、`.linux` など）と `os.Arch`（`.arm64`、`.amd64` など） |
| `os.executable()` | プログラム自身の実行ファイル。リンクを解決した絶対パスです。一緒に配布したファイルは `fs.dir(os.executable() ?? ".")` にあります |

### 大量の出力：writer

`print` と `os.writeTo` はその場で書き出すので、1 回ごとにシステムコールが 1 回かかります。ときどき 1 行書くならそれで十分ですが、100 万行では遅くなります。`os.writer(.stdout)` は書いた内容をいったんバッファ（64 KiB。`size:` で変えられます）にためて、ブロック単位でまとめて書き出します。Go の `bufio.Writer` や Rust の `BufWriter` と同じです。

```asuka check
import platform/os

fn main() {
  let out = os.writer(.stdout)
  for i in 0..<100000 {
    out.write("line {i}\n")
  }
}
```

writer がためた内容が書き出されるのは、バッファがいっぱいになったとき、`out.flush()` を呼んだとき、同じストリームにほかのものを書く前（`print`、`eprint`、`os.writeTo`、ログの 1 行。なので writer の行との順序は崩れません）、プログラムが stdin を読む前やコマンドを起動する前、ほかにすることがなく待っているとき（`await`）、そしてプログラムが終わるとき（`main` が戻るかエラーを投げる、`os.exit`、シグナル）です。`flush()` を一度も呼ばなくても、出力は失われません。バッファはストリームのもので、stdout の writer はすべて同じバッファを共有します。`Writer` は値で、そのコピーも同じバッファに書くので、writer が使われなくなっても何も起きません。出力をすぐに見せたいとき、たとえば進捗の行や、パイプの向こうで出力を待っているプログラムがあるときは、`flush()` を呼びます。

コンパイルすると、`out.write("line {i}\n")` はメモリを確保しません。行は関数のフレームの中で組み立てられ、そのままバッファにコピーされます。テストでは、`FakeOS.run` が writer の出力もほかの出力と一緒に保持します（`o.stdout()`）。`spawn` の中では、writer はその場で書き出します。stdout がシステムのログに行くアプリでは、書いた内容はイベントを 1 つ処理するごとに書き出されます。

### シグナル

先に片付けておくこと（書きかけのファイル、サーバーで処理中のリクエスト）があるプログラムは、シグナルを自分で読みます。ある種類をストリームが読んでいる間は、その種類でプログラムは終了せず、どうするかはプログラムが決めます。`os.signals()` は Ctrl-C と終了シグナルを、`os.signals([.hangup])` はデーモンが「設定を読み直す」合図に使うハングアップを読みます。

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

Windows では、Ctrl-C と Ctrl-Break が `.interrupt`、コンソールを閉じたとき、ログオフ、システムのシャットダウンが `.term` で、Windows は数秒待ってくれます。スマートフォンと Web にはシグナルがなく、このストリームは何も返しません。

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

スマートフォンと Web のアプリでは、`os.args()` も stdin も空で、`os.exit` はエラーを投げます。そこでのアプリは自分のプロセスを終了できないからです。デスクトップアプリの `os.args()` は、そのアプリ自身のプロセスの引数です。

## コマンドラインのフラグ：std/flag

`os.flags<T>()` は、コンパイラーが `T` について知っていることをもとに、コマンドラインを `T` に読み込みます。フィールドと同期させておくフラグの一覧表は要りません。これは `platform/os` のもので、プロセス自身の引数を `std/flag` の `flag.parse<T>(args)` で読みます。`flag.parse` は純粋です。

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

- **デフォルト値のある**フィールドはオプションです。`dryRun` は `--dry-run` になります。ドキュメントコメントがヘルプの説明になり、その最初の単語が `-x`（英字か数字 1 文字）なら、それが短い名前になります。
- `bool` はスイッチです（`--verbose`、`-v`）。デフォルトでオンのもの（`color: bool = true`）は `--no-color` でオフにでき、`--color=false` とも書けます。
- `int`、`float`、`string`、ペイロードを持たない enum のケース（`--unit words`。ケース名をケバブケースにしたもの）は値を取ります。`--jobs 8`、`--jobs=8`、`-j8`、`-j 8` のどれでもかまいません。配列は何度でも指定でき（`--skip a --skip b`）、オプショナルは省略できます。
- 短いスイッチはまとめて書けます。`-vf` は `-v -f` と同じで、`-vu words` なら値は `-u` に渡ります。
- **デフォルト値のない**フィールドは位置引数で、フィールドの順に並びます。配列は残りをすべて受け取るので最後に置き、オプショナルは省略できるので、省略できないものの後に置きます。
- `--` でオプションの終わりを示します。その後ろは `-x` で始まっていても位置引数です。
- `-h` と `--help` はヘルプを表示して 0 で終了し、`--version` は asuka.toml の `version` を表示して 0 で終了します。
- 指定に誤りがあると、何が問題かと使い方を表示して 2 で終了します。

  ```text
  error: unknown option --jbos (did you mean --jobs?)

  Usage: wc [options] [<files>...]

  For more, try 'wc --help'.
  ```

構造体のドキュメントコメントは、ヘルプの最初の行になります。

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

パーサーが扱えないものは、そのフィールドでのコンパイルエラーになります。書き下されていないデフォルト値（関数の戻り値など）、マップ、短い名前としての `-h`、デフォルト値のないスイッチがそうです。`flag.parse<T>(args, program:)` は渡された引数を表示も終了もせずに読み、`flag.FlagError`（`.help(text)`、`.version(text)`、`.usage(problem, usage, program)`）を投げます。`os.flags` はそれを表示してから終了します。`flag.help<T>()` はヘルプの文字列を返します。

### サブコマンド

各ケースがオプションの構造体を持つ enum は、`git add` や `git commit` のようなサブコマンドの集まりになります。`os.flags<Command>()` で読むか、その enum 型のフィールドを構造体に置きます。フィールドは構造体自身のオプションの後に来ます。ケースのドキュメントコメントがヘルプの説明になり、`tool add --help` はそのサブコマンド自身のヘルプを表示します。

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

## ほかのプログラムの実行：platform/command

`platform/command` はほかのプログラムを実行します。引数はリストで、シェルを通さずにそのまま渡されます。空白や `;` を含むファイル名も 1 つの引数です。ブロックする処理（パイプの読み取り、終了の待機）はほかのスレッドで行われるので、メインスレッドは待たされません。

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

- `command.run(program, args, cwd:, env:, clearEnv:, stdin:, check:)` はプログラムを最後まで実行し、`Output` を返します。`code`、`stdout`、`stderr`（バイト列。`text()` と `errorText()` でテキストに、`ok()` もあります）を持ちます。`stdin:` の内容はそのプログラムに渡され、`check: true` にすると 0 以外の終了コードが `CommandError.failed` になります。
- `command.status(program, args, …)` は、実行中のプログラム自身の stdin、stdout、stderr をそのまま使わせて（出力はそのまま表示されます）実行し、終了コードを返します。
- `command.start(program, args, …, stdin:, stdout:, stderr:)` はプログラムを開始し、`Process` を返します。`pid`、`stdout()` と `stderr()`（バイト列のストリーム）または `lines()` と `errorLines()`、`write(text)` と `closeStdin()`、`wait()`、`output()`（すべて読んでから終了コードを取る）、`kill(.term)` があります。各ストリームは `Stdio` で、`.piped`（stdout と stderr のデフォルト）、`.inherit`、`.null`（stdin のデフォルト）のいずれかです。
- プログラム名がパスでなければ `PATH` から探します。`env:` は実行中のプログラムの環境変数に上書きされます（`clearEnv: true` ならそれだけになります）。見つからないプログラムは `CommandError.notFound` になります。
- プログラムを待っている（`run`、`output`、`wait`）task がキャンセルされると、そのプログラムも終了します。
- macOS と Linux では、シグナルで終わったプログラムの終了コードは 128 にシグナル番号を足した値です。Windows では `CreateProcess` と同じ規則でプログラムを探します（`.exe` が補われます）。`.bat` や `.cmd` は、`cmd /c` をプログラムとして実行します。

`command.shell("…")` はありません。シェルは渡されたテキストの引用符や `$`、`;` を解釈するため、ファイル名がコマンドに化けてしまうからです。シェルの 1 行を意図して実行したいときは、シェルそのものを実行します：`command.run("sh", ["-c", line])`。

プログラムとデスクトップアプリ（macOS、Windows、Linux）で使えます。スマートフォンと Web のアプリはほかのプログラムを実行できません（`CommandError.unsupported`）。

## 端末：platform/term

`platform/term` は、プログラムが動く端末そのものです。端末がスタイルを表示できるときにプログラムの出力にスタイルを付け、端末の前にいる人に質問します。次のプログラムはプロジェクトを作ります。プロジェクト名を尋ね、既存のディレクトリを上書きする前に確認し、出力の色は `--color` フラグでオンにもオフにもできます。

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

- **スタイル。** `term.bold(text)`、`dim`、`italic`、`underline` と 8 つの色（`red`、`green`、`yellow`、`blue`、`magenta`、`cyan`、`white`、`black`）は、テキストを端末の制御コードで囲みます。いくつかを同時に指定するには `std/text` の `Style` を使います。値として保存して使い回すこともできます：`let warn = text.Style(color: .yellow, bold: true)` としておき、`term.paint(t, warn)` を呼びます（`warn.paint(t)` は端末に関係なく制御コードを書きます。純粋だからです）。`Style` には明るい色（`.brightRed`）と `background` もあります。スタイル付きのテキストを別のスタイル付きテキストの中に入れると、内側は自分のスタイルを保ち、その後ろでは外側のスタイルが続きます。
- **スタイルが表示される条件。** 出力先のストリームが端末で、`NO_COLOR` が設定されておらず（[no-color.org](https://no-color.org)）、`TERM` が `dumb` でないときだけ表示されます。`FORCE_COLOR` が設定されていれば、パイプへの出力でも表示されます（`0` か `false` ならオフ）。スタイルの関数はどれも、テキストを書き出すストリームを `stream:` で受け取ります（省略すると `.stdout`）。`term.colors(.stderr)` で判断の結果がわかり、`term.setColors(.always)`、`.never`、`.auto` でそれを上書きできます。対象は両方のストリーム、または `stream:` で指定した一方です。オプションの構造体に `color: term.ColorMode = .auto` というフィールドを書けば、`--color always|never|auto` フラグになります。Windows では、最初に出力するときにコンソールが制御コードを解釈するように設定されます（仮想ターミナル処理を有効にします）。
- **質問。** `term.prompt(question, default:)` は質問をして、入力された行を前後の空白を除いて返します。何も入力しなければ `default`（`[demo]` のように表示されます）、`none` は stdin が終わったこと（Ctrl-D、閉じたパイプ）を表します。`term.confirm(question, default: false)` は `[y/N]`（デフォルトが true なら `[Y/n]`）と尋ね、y、yes、n、no か空の答えが返るまで繰り返します。`term.secret(question)` は端末のエコーを切って 1 行読みます。パスワードやトークンの入力向けです。行を読み終えたとき、task がキャンセルされたとき、Ctrl-C でプログラムが終了したときのいずれでも、エコーは元に戻ります。質問は git や gh と同じく stderr に書かれるので、出力をパイプに流しても（`new | tee log`）stdout にはプログラム本来の出力だけが残ります。これらは `async` です。行は別のスレッドで読まれ、そのあいだもプログラムのほかの task は動き続けます。
- **サイズ。** `term.width()` と `term.height()` は端末の列数と行数です（`COLUMNS` と `LINES` が数値ならそちらが優先）。どのストリームも端末でなければ `none` になります：`term.width() ?? 80`。

テストでは `os.fake(stdin:)` で質問に答え、質問そのものは `o.stderr()` で確認できます。テストのストリームは端末ではないのでスタイルは付きませんが、`os.fake(env: ["FORCE_COLOR": "1"])` や `term.setColors(.always)` で指定すれば付きます。見るのは `os.fake` の `env:` だけなので、テストを実行する環境の変数がテストの出力を変えることはありません。スマートフォンと Web には端末がありません。スタイルは付かず、`prompt` は `none` を返し、`width` も `none` です。

### 揃った表

列を揃えるには、どのセルも端末上で同じ桁数を占める必要があります。これは `count()` の値とは別物です。漢字・かな・ハングル、全角文字、たいていの絵文字は 2 桁を占め、結合用のアクセント記号やゼロ幅接合子（ZWJ）は桁を占めません。`std/text` の `text.width(t)` は端末が表示するとおりに桁数を数えます。書記素クラスターごとに数え（Rust の unicode-width や `Bun.stringWidth` と同じです）、制御コードは数に入れないので、スタイル付きのテキストも見た目どおりの幅になります。`text.padEnd`、`padStart`、`center`、`truncate`（切ったところに `…` を付け、文字を途中で切ることはありません）、`fit`（ちょうどその幅にします。はみ出せば切り、足りなければ埋めます。数値には `align: .end`）はこの幅で動き、`text.table(rows)` は表全体を並べます。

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

各列の幅はその列でいちばん広いセルに合わせ、列のあいだは `gap:` 個の空白（既定は 2）です。`width:` を指定すると、各行が収まるまでいちばん広い列から幅を譲り、収まらないセルは切り詰めます（この例では端末の幅で、パイプに出力するときは none なので制限しません）。東アジアの文字幅が「曖昧」な文字（`±`、`…`）は 1 桁です。特に設定しなければ端末もそう表示します。タブなどの制御文字は 0 桁なので、必要ならタブを先に展開してください。`std/flag` のヘルプも同じ方法でオプションを揃えています。

## ログ：platform/log

`platform/log` は、プログラムがしていることをその場で書き残します。各行にはレベル（`debug`、`info`、`warn`、`error`）があり、メッセージと、それが何についてのことかを示すフィールドからなります。次のプログラムはファイルをバックアップします。`-v` を付けるとファイルごとに表示し、`--json` を付けると機械が読むための JSON の行を書きます。

```asuka check
import platform/fs
import platform/log
import platform/os

/// ファイルをディレクトリにコピーします。
struct Options {
  /// -v ファイルごとに、していることを表示します。
  verbose: bool = false
  /// 機械が読むための JSON の行を書きます。
  json: bool = false
  /// コピー先。
  to: string = "backup"
  /// コピーするファイル。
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

- **フィールド。** 1 行のフィールドは `[string: json.Value]` で、JSON で表せる値ならそのまま入れられます（`["port": port, "tls": true, "peer": peer]`。`json.Value` が求められるところでは、値は自動でそれに変換されます）。そのため JSON の行では数値が数値として書かれます。テキストでは、文字列はそのテキスト、それ以外は JSON になり、空白、引用符、`=` を含む値は引用符で囲まれます（`path="my notes.md"`）。`log.with(fields)` は、書くすべての行にそれらのフィールドが付く `Logger` を返し、その `with` でさらに追加できます。行自身のフィールドが logger のフィールドと同じ名前なら、行のほうが優先されます。
- **レベル。** 最低レベルより下の行は書かれません。最低レベルは info ですが、`ASUKA_LOG` で変えられます（`debug`、`info`、`warn`、`error`、`off`。Rust の `RUST_LOG` と同じ）。プログラムが `log.setLevel(.debug)` で指定することもでき、その場合はプログラムの指定が優先されます。上のプログラムが `-v` のときだけ設定しているのはそのためです。書かれない行のコストは判定 1 回だけですが、フィールドはほかの関数呼び出しの引数と同じく先に計算されます。作るのに手間がかかるフィールドは `if log.enabled(.debug) { … }` で囲みます。
- **形式。** 端末では、時刻（ローカル時刻）が薄く、レベルが色付きで表示されます。色を付けるかどうかは `platform/term` が stderr について判断したとおりです（`NO_COLOR`、`FORCE_COLOR`、`term.setColors`）。`log.setFormat(.json)` にすると、Go の `log/slog` と同じく 1 行に 1 つの JSON オブジェクトを書きます：`{"time":"2026-11-19T10:04:05.125+08:00","level":"INFO","msg":"copied","to":"backup","files":2}`。`time: false` にすると時刻を書きません。journald やコンテナのランタイムがすでにタイムスタンプを付けるサービス向けです。
- **書き込み先。** プログラムの行は stderr に書かれるので、stdout はプログラムの出力のままです（`backup | tee list`）。アプリの行は、各プラットフォームの開発者がふだん見る場所に書かれます。iOS と macOS では統合ログ（Xcode のコンソール、コンソール App）、Android では logcat、Web ではブラウザのコンソール（レベルに応じて `console.debug` から `console.error`）、Windows ではデバッガの出力です。Linux では stderr に書かれ、デスクトップのアプリを端末から起動したときも stderr です。`asuka dev` は自分の端末にもそれらを表示します。

テストでは、これらの行は `o.stderr()` で確認でき、時刻はテストの時計のもの（`2026-01-01 00:00:00.000` から）です。テストの中で `ASUKA_LOG` を設定できるのは `os.fake(env:)` だけです。

## ファイルとディレクトリ：platform/fs

プログラムもアプリと同じく `platform/fs` でファイルを読み書きします（[データ](data.md)）。さらに、コマンドラインツールがファイルを探すのに必要な関数があります。

- `fs.home()`：ユーザーのホームディレクトリ（`HOME`、Windows では `USERPROFILE`。テストでは、`os.fake` の `env:` にあればその値）。
- `fs.tempDir()`：一時ファイル用のディレクトリ（`TMPDIR`、なければ `/tmp`。Windows では `GetTempPath` が返すもの）。
- `fs.abs(path)`：`path` を作業ディレクトリを基準に絶対パスにし、正規化したもの。
- `fs.walk(dir, skip:)`：ディレクトリの下にあるものすべてを、深さを問わず `Entry`（`path`、`name`、`isDir`、`size`、`modified`）のリストで返します。ディレクトリごとに、まずそれ自身、続いてその中身が名前順に並びます。`skip:` には中に入らないディレクトリの名前を書きます。ディレクトリへのリンクの中にも入りません。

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

ディスクにアクセスする呼び出し（`walk`、`readText`、`exists` など）は、システムが答えるまでブロックします。大きなディレクトリツリーをたどるときは `spawn { }` の中で呼べば、プログラムのほかの task は動き続けます。失敗すると、`platform/fs` のほかの呼び出しと同じく `FsError` を投げます。一覧を読む権限のないディレクトリは `.denied(path)` です。

### 大きなファイルを少しずつ

`readText` はファイルを丸ごと読みます。それには大きすぎるファイル（ログ、エクスポートしたデータ）は少しずつ読みます。`fs.lines(path)` はファイルの行をストリームで返し、64 KB ずつ読んで、最後の行の後でファイルを閉じます。`fs.open(path, mode:)` が返す `File` を使うと、処理しながら読み書きできます：`readLine()`、`read(count:)`、`readAll()`、`write(data)`、`writeText(text)`、`seek(offset, from:)`、`size()`、`flush()`、`close()`。どれも別のスレッドでシステムを待ちます。開き方は `.read`、`.write`（空から書く）、`.append`、`.readWrite` です。

```asuka check
import platform/fs

/// ログのエラー行を、1 行ずつ別のファイルにコピーする。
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

書いた内容がファイルに入るのは、バッファーがいっぱいになったとき、`flush()` のとき、`close()` のときです。使い終わった `File` は、上の `defer` のように閉じます。

`fs.glob(pattern)` はパターンに合うパスを並べ替えて返します。使えるのは `*`、`?`、`[a-z]`、`{a,b}`（`{` が補間にならないよう raw 文字列 `r"…"` に書きます）、任意の深さのディレクトリを表す `**` です。`fs.matches(pattern, path)` は 1 つのパスを調べます。`fs.chmod(path, 0o755)` は権限を設定し、`fs.symlink(target, at:)` と `fs.readLink(path)` はシンボリックリンクを作って読みます。`Entry` には `mode` と `isLink` もあります。

```asuka check
import platform/fs

async fn testFiles() throws -> [string] = try await spawn { try fs.glob(r"src/**/*_{test,spec}.asuka") }
```

## アーカイブと圧縮：std/archive、std/compress

`std/archive` はバイト列の zip と tar のアーカイブ（`.zip`、`.tar`、`.tar.gz`）を読み書きし、`std/compress` はバイト列を gzip（または zlib、生の DEFLATE）で圧縮します。どちらも純粋です。ファイルを扱う形は `platform/fs` のもので、`fs.listArchive`、`readFromArchive`、`extractArchive`、`createArchive`、そして `fs.compressFile(from: log, to: log + ".gz")` と `decompressFile` です。ファイルは少しずつ読み書きするので、どんなに大きなアーカイブでもメモリはわずかしか使いません。ただし処理のあいだ呼び出しはブロックするので、`spawn { }` の中で呼びます。

よそから来たアーカイブも安全に展開できます。ディレクトリの外に出てしまうエントリ（`../../.profile`、絶対パス、リンクを経由するパス）があると `unsafePath` を投げ、そこには何も書きません。展開する量は `limit:`（指定がなければ 1 GB）で制限されるので、zip 爆弾でディスクがいっぱいになることもありません。

```asuka check
import platform/os
import platform/fs

/// pack DIR OUT.zip：DIR をアーカイブにする。unpack ARCHIVE DIR：アーカイブを展開する。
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

## 複数を同時に

`all(items, f, limit:)` は、各要素で非同期関数を同時に呼び出し、結果を要素の順に返します。ダウンロード、リクエスト、ほかのプログラムの実行を並べて行えます。`limit:` は同時に動かす数です。最初のエラーが残りをキャンセルし、それらが止まってから `all` がそのエラーを投げます（[非同期処理](language/async.md#非同期処理)を参照）。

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

## 大量のデータから上位を：std/collections

優先度付きキューは、要素が出入りしても、次に扱うものを常に先頭に置いておけます。それが `std/collections` の `Heap` で、「より小さい」の比較で並べます。大量のデータから大きいものを k 個残すには、容量 k で最小のものから出ていくヒープを使えば十分で、入力全体を並べ替える必要はありません。要素一つにつき O(log k) の一手で済みます（[標準ライブラリ](stdlib.md)を参照）。

```asuka check
import std/collections.{Heap}
import platform/os

// stdin に最も多く出てくる十個の単語と、その回数。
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

## 形の決まっていない JSON

形がわかっている JSON は構造体で読みます（`json.decode<T>`、[データ](data.md)を参照）。ツールの設定ファイルやパイプで渡される任意の内容のように形がわからないものは `json.Value` で扱います。`json.parse(text)` はどんな JSON もそのまま読み込み、`get(key)`、`at(i)`、`asString()`、`asInt()` などで中身を見たり、`match` でケース（`.object(members)`、`.array(elements)`、`.string(s)` など）を取り出したりできます。表示しても `json.encode` で書き出しても JSON になります。

```asuka check
import std/json
import platform/os

/// stdin の JSON のうち、パスの位置にある値を表示する：pick user.emails.0
async fn main() throws {
  var v = try json.parse(os.readAll().string())
  for step in (os.args().first() ?? "").split(".") {
    if step.isEmpty() { continue }
    let next = if let i = step.toInt() { v.at(i) } else { v.get(step) }
    v = next ?? json.Value.null
  }
  match v {
    .string(s) => print(s)       // 引用符なしのテキストとして
    _ => print(json.encode(v, indent: 2))
  }
}
```

## 設定ファイルとデータ：TOML と CSV

`std/toml` は、`std/json` が JSON を読むのと同じように設定ファイルを構造体に読み込みます。`toml.decode<Config>(text)` はフィールド名で値を読み（`min-qty` や `min_qty` と書かれたキーも `minQty` に入ります）、ファイルにないオプショナルは `none` になります。`toml.encode(config)` で書き戻し、`toml.parse(text)` はどんなドキュメントも `json.Value` として読みます。ファイルにないフィールドは JSON と同じく空の値（0、`""`、none）になり、構造体のデフォルト値にはなりません。省略されうる設定はオプショナルにするか、デフォルト値で構造体を作っておき、ファイルがあるときだけ読み込みます。間違いがあれば場所を示します：`toml: 2:11: min-qty: expected an integer, not a string`。

`std/csv` は行を読みます。`csv.parse(text)` は `[[string]]` として、`csv.decode<T>(text)` はヘッダー行にもとづいて構造体として読み（セルはフィールドの型で読まれます：int、float、bool、列挙型のケース。オプショナルの空のセルは `none`）、`csv.encode(rows)` はヘッダーとともに書き戻します。メモリーに収まらないほど大きいファイルは、行のストリームから 1 行ずつ読めます：`csv.stream<T>(fs.lines("sales.csv"))`、標準入力なら `csv.stream<T>(os.lines())` です。次の例は、パイプで渡された売上データを `~/.config/sales/config.toml` の設定に従って集計します。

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

/// パイプで渡された CSV の売上を集計します。
struct Config {
  currency: string = "EUR"
  /// 個数がこれより少ない行は数えません。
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

`separator: "\t"` でタブ区切りのデータを読めます。`comment: "#"` はその文字で始まる行を飛ばし、`flexible: true` は行ごとにフィールド数が違ってもよいことにします。

## テンプレートからのテキスト：std/template

`std/template` はテンプレートと値からテキストを作ります。設定ファイル、リリースノート、メール、コード、サービスが返すページなどです。構文は Jinja のもので（MiniJinja、Nunjucks、Twig も同じ書き方です）、`{{ value }}`、`|` の後ろのフィルター、`{% if %}`、`{% for %}`、`{% include %}`、`{% extends %}`、`{% block %}` を使います。データは構造体か map で、`json.encode` が書き出すとおりに読まれるので、テンプレートで使う名前はそのフィールドです。テンプレートは raw 文字列に書けばそのまま保てます（普通の文字列では `{` が埋め込みの始まりになります）。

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

1 行に単独で書いた文は、その行ごと取り除かれます。そのため、テンプレートでロジックを書いた場所が出力に空行として残りません。`{{-` と `-}}` はタグの前後の空白を取り除きます。データにないフィールドは「未定義」です。`if` では false になり、`| default("…")` で置き換えられ、表示しようとするとエラーになります。未知のフィルターも同じで、エラーには場所が示されます（`template: notes.md:4:9: c.title is undefined`）。テンプレートは一度解析すれば、何度でもレンダリングできます。

HTML を出力するときはエスケープされます。表示する値の `&`、`<`、`>`、`"`、`'` は文字参照として書かれ、`| safe` を付けたものだけがそのまま出ます。`| json` は `<script>` の中に置ける形で値を書きます。`template.parseAll` でまとめて読んだテンプレート（`std/embed` が組み込むファイルなど）は名前で互いに include や extend ができ、名前が `.html` で終わるものはエスケープされます。

```asuka
import platform/http
import std/template

struct Note {
  id: int
  text: string
}

// pages：try template.parseAll(embed.texts("templates/*.html"))。組み込まれたファイル
fn site(pages: template.Templates, notes: [Note]) -> http.Router = http.Router()
  .get("/notes", req => .html(try pages.render("templates/notes.html", ["notes": notes])))
```

## Web サービス：platform/http

`http.serve` を使うと、Go の `net/http` や `Bun.serve` と同じようにプログラムを HTTP/1.1 サーバーにできます。リクエストはそれぞれハンドラーに渡されます。ハンドラーは `Reply` を返す async 関数です。`Router` はメソッドとパスでリクエストを振り分け、`:name` はパスの 1 セグメントに一致します。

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
  // Ctrl-C か終了シグナル：処理中のリクエストに先に答える。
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

- `http.serve(port, handler, host:, limits:, onError:)` は `port` で待ち受けを始め（0 ならシステムが選び、実際のポートは `server.port` でわかります）、待ち受けが始まると `Server` を返します。`host` を指定しなければ `127.0.0.1` で、このコンピューターのクライアントしか接続できません。`"0.0.0.0"` ならすべての IPv4 インターフェース（コンテナーやほかのマシン）から、`"::"` なら IPv6 からも受け付けます。待ち受けられないアドレス（使用中のポートなど）は `ServerError.listen` になります。
- 各リクエストのハンドラーは、メインスレッドでそれぞれ独立したタスクとして動きます。そのため、タスクが待てるものなら何でも await でき（データベース、`http.get`、ほかのプログラム）、そのあいだもほかのリクエストは処理されます。リクエストの読み込みと解析、返信の書き出しはサーバー専用のスレッドで行われます。多くの接続を同時に扱え、接続はリクエストのあいだも開いたままです。`workers:` を渡すと、この 2 つ以外のスレッドも使います（[すべてのコアで：workers](#すべてのコアでworkers) を参照）。
- `Request` には `method`、`path`（送られたまま。エスケープも残る）、`rawQuery` と `query(name)`、小文字の名前で引ける `headers` と大文字小文字を区別しない `header(name)`、先に全部読み込まれる `body`、`text()` と `json<T>()`、クライアントのアドレス `remote`、ルートが一致させた `params`（`param(name)`）があります。
- `Reply` は `.text`、`.json`、`.html`、`.data`、`.redirect` で作るか、`Reply(status: 204)` のように書きます。ヘッダーの値に複数の行があると、1 行ずつ別のヘッダーとして送られます（複数の Set-Cookie など）。`.stream(body)` はボディを作るそばからチャンクで送り、`.events(stream)` はサーバー送信イベントを送ります。これは `http.events` でもブラウザーの EventSource でも読めます。送っている途中でクライアントが去ると、ハンドラーはキャンセルされます。
- ルートのパターンは、そのままの文字列、`:name`（1 セグメント）、`*name`（パスの残り全部）でできています。ルートは追加した順に試されます。どのルートにも一致しないパスには 404、パスは一致してもメソッドが違うものには 405（`Allow` 付き）を返します。GET のルートは HEAD にも応えます。
- エラーを投げたハンドラーには 500 Internal Server Error を返し、そのエラーは `onError` に渡されます（指定がなければ stderr に書かれます）。
- `http.Limits(headerSize:, bodySize:, connections:, headerTimeout:, readTimeout:, idleTimeout:)` で、受け付ける量と待つ時間を決めます。既定ではヘッダー 64 KiB、ボディ 16 MiB、接続 10000、リクエストのヘッダーが届くまで 30 秒、ボディの途中で待つのは毎回 30 秒まで、次のリクエストまでは 60 秒です。上限を超えたものにはステータス（431、413、408）を返して接続を閉じます。
- `server.close(grace: 10s)` でサーバーを止めます。すぐに新しい接続の受け付けをやめ、処理中のリクエストには返信させ、`grace` を過ぎてもまだ動いているハンドラーはキャンセルします（`defer` は実行されます）。`server.wait()` は閉じるまで待ちます。サーバーはそれを始めたタスクに属するので、`main` が戻ると閉じます。そのため `main` は `server.wait()` を await するか、上の例のように終了のシグナルを待ちます。シグナルを読むストリームがないと、Ctrl-C で `main` が終わり、サーバーもすぐに閉じて、まだ動いているハンドラーはキャンセルされます。`os.signals()` を読んでから閉じれば、先に答えさせられます（[シグナル](#シグナル)を参照）。

`tls:` を渡せば、そのまま HTTPS を提供できます。`net.serverTLS` には証明書とその秘密鍵を PEM で渡します（Let's Encrypt や `mkcert` が書き出す形式です）。各接続は TLS 1.2 か 1.3 で通信します（[TLS](#tls) を参照）。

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

TLS をリバースプロキシー（Caddy、nginx）に任せることもでき、その場合は証明書の更新もプロキシーが行います。プロキシーは `127.0.0.1` で待ち受けるサーバーに HTTP でリクエストを渡し、クライアントのアドレスは `X-Forwarded-For` に入ります。デスクトップアプリも同じようにタスクからローカル API を提供でき、スマートフォンのアプリも動いているあいだは同じです。Web ページは待ち受けられません（`ServerError.unsupported`）。

ハンドラーはただの関数なので、テストでは `Request` を渡してハンドラーやルーターを直接呼べます。ソケットは介しません：`let r = try await api.handle(http.Request(method: "GET", path: "/notes/1"))`。

### すべてのコアで：workers

サーバー 1 つで使えるコアはおよそ 2 つです。サーバーのスレッドが読み書きし、メインスレッドがハンドラーを動かします。`workers: n` を渡すと n 個のスレッドで動き、それぞれが自分のイベントループを持って、接続の受け付け、リクエストの読み込み、ハンドラーの実行、返信の書き出しまでを自分で行います。Go や actix-web のサーバーと同じ方式で、接続は受け付けたスレッドに最後までとどまります。`os.cores()` はプログラムが使えるコアの数です。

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

- ハンドラーはすべてのスレッドで、同時に多くのリクエストに対して動くので、コンパイラーは `spawn` のブロックと同じようにチェックします（[spawn-captures-state](errors/spawn-captures-state.md) を参照）。値とそれを使って計算するコードは使えますが、state、store、ファイルの `var`、どこかで変更される `var`、メインスレッドのプラットフォーム関数は使えません。上のノートのサービスはハンドラーが `notes` に追加するので、workers は使えません。ノートはデータベースに置くべきものです。
- ハンドラーがキャプチャした値はスレッド間で共有され、読み取り専用です。`serve` がそれを一度だけ永続化する（カウントを取らなくなる）ので、リクエストごとにコピーされることはありません。ハンドラーがキャプチャした値を変更すると、変わるのは自分のコピーで、ほかのリクエストからは見えません。
- スレッド間で共有するものは、プログラムの外に置きます。データベース（platform/sqlite の呼び出しはどのスレッドからでも安全です）、worker、キャッシュサーバーなどです。プラットフォームのオブジェクトのメソッドはメインスレッドで動きます（ハンドラーはその完了を待ちます）。コールバックを受け取るメソッドは、workers を使うハンドラーからは呼べません。
- Linux では各スレッドがそのポートに自分のソケットを持ち、システムが接続を振り分けます（`SO_REUSEPORT`）。ほかのシステムでは、スレッドが 1 つのソケットから順番に受け付けます。
- `onError`、`close`、`wait` はスレッドが 1 つのときと同じように使えます。`close` はすべてのスレッドを止め、`onError` は失敗したスレッドで呼ばれます。共有できないハンドラー（コンパイラーがチェックしていないクロージャー、たとえば C から来たもの）は `ServerError.workers` になります。

bench/server の API では、4 つのコアで動く 4 つのスレッドが、サーバー 1 つのときと比べて、混合の負荷で 2.4 倍、HTML のページで 2.8 倍、一覧と health で 2.9 倍（毎秒 560,000 件）のリクエストに答えました。

## ほかのプロトコル：platform/net

HTTP 以外のプロトコルは `platform/net` で話します。Redis、SMTP、ゲームのサーバー、独自のプロトコルなどです。Go の `net`、Rust の `std::net`、Node の `net` や `dgram` と同じように、TCP の接続とサーバー、UDP のデータグラム、DNS の名前解決をそろえています。待ちはすべて async で、ソケットの読み書きはランタイム専用のスレッドで行われます。次の例は、クライアントが設定した値を覚えておく、行単位でやり取りするサーバーです。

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

そのクライアントです。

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

- `net.connect(host, port, timeout:, noDelay:, keepAlive:)` は `Conn` を返します。ホスト名は名前解決され、そのアドレスを Happy Eyeballs のやり方で試します。IPv6 と IPv4 のアドレスを交互に、前の試行が 250 ミリ秒以内につながらなければ次を始め、最初につながったものを使います。`timeout` は名前解決と接続を合わせた時間の上限です。
- `Conn` は `read(max:)`（届いた分。接続の終わりでは `none`）、`readExactly(n)`、`readLine(max:)`（`\n` や `\r\n` を除く）、`readUntil(delimiter, max:)`、`readAll(max:)` で読みます。ストリームとして `lines()`、`chunks()` でも読めます。書くのは `write(text)` と `writeBytes(data)` です。`closeWrite()` はこちら側の書き込みだけを閉じ（相手は終わりを読みますが、まだ返信できます）、`close()` は接続を閉じます。`readTimeout` と `writeTimeout` は 1 回ごとの待ちの上限です（超えると `NetError.timedOut`）。`localAddress` と `remoteAddress` で両端のアドレスがわかります。待てる読み込みは一度に一つで、書き込みは順番に並び、それぞれ全部が送られます。
- `net.serve(port, handler, host:, onError:)` は、クライアントの接続ごとに `handler` を独立したタスクとして動かし、多くの接続を同時に扱います。ハンドラーが戻ると接続は閉じます。自分で `accept()` したいときは、`net.listen(port, host:)` で `Listener` を作ります。`host` を指定しなければ `127.0.0.1` です。`"0.0.0.0"` ならすべての IPv4 インターフェースのクライアントを、`""` か `"::"` ならすべてのインターフェースのクライアントを受け付けます。ポートを 0 にするとシステムが選びます（`server.port`）。`server.close(grace:)` は受け付けをやめ、`grace`（既定では待たない）を過ぎてもまだ動いているハンドラーをキャンセルします。`server.wait()` は止まるまで待ちます。
- `net.udp(port:, host:, reuse:)` は `UDPSocket` を返します。`send(data, to:)`、`sendTo(data, host:, port:)`、`receive(timeout:)`（`data` と送り主の `from` を持つ `Datagram` を返す）、`datagrams()`、`connect(host, port)`、マルチキャストの `joinGroup(ip)`、`setBroadcast(on)` があります。
- `net.lookup(host)` は、システムのやり方（hosts ファイル、DNS）でホスト名の IP アドレスを引きます。ほかに `reverseLookup(ip)`、`lookupCNAME`、DNS のレコードを引く `lookupMX`、`lookupTXT`、`lookupSRV`、`lookupNS` があります。
- `net.IP` はアドレス（`IP.parse("2001:db8::1")`、`isLoopback()`、`isPrivate()`、`string()`）、`net.Prefix` はネットワーク（`Prefix.parse("10.0.0.0/8")!.contains(ip)`）、`net.Address` は IP とポートの組です。`joinHostPort` と `splitHostPort` は IPv6 の角かっこ（`"[::1]:80"`）を扱います。
- 待っているタスクをキャンセルすると（`race` で負けた、`withTimeout` の時間切れ、オーナーがなくなった）、その待ちは止まります。それまでに届いたデータは失われず、次の読み込みが受け取ります。書き始めた書き込みは最後まで書かれます。ソケットはそれを作ったタスクに属し、そのタスクが終わると閉じます。
- 失敗は `NetError` になります：`refused`、`reset`、`timedOut`、`unreachable`、`notFound`、`lookupFailed`、`closed`、`ended`、`addressInUse`、`addressUnavailable`、`denied`、`tooLarge`、`invalid`、`unsupported`、`failed`。

デスクトップアプリとスマートフォンのアプリ（動いているあいだ）は、プログラムと同じようにソケットを使えます。Web ページにはソケットがありません（`NetError.unsupported`）が、IP アドレスと host:port の補助関数は使えます。

### TLS

`net.connectTLS` は接続してから、その上で TLS 1.2 か 1.3 で通信します。Go の `tls.Dial` や Node の `tls.connect` と同じです。こちらのデータを送る前に、サーバーの証明書がホスト名に対して検証されます。そのあとの読み書きは、上の `Conn` とまったく同じです。

```asuka check
import platform/net

async fn main() throws {
  let c = try await net.connectTLS("example.com", 443, timeout: 10s)
  try await c.write("GET / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n")
  print(try await c.readLine())   // HTTP/1.1 200 OK
  c.close()
}
```

平文で始めて途中で切り替えるプロトコル（SMTP や IMAP の STARTTLS、PostgreSQL の SSLRequest）では、その接続の上で `startTLS` を呼びます：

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

- サーバーの証明書は、システムが信頼する認証局に照らして検証されます。macOS、iOS、Windows では、Safari や Edge と同じくシステム自身が検証します。ユーザーや管理者が信頼する・しないとした設定に従い、足りない中間証明書を取得し、失効も確かめます。Linux では、Go と同じようにシステムの CA バンドルを読みます。`SSL_CERT_FILE` があればそれを、なければ `/etc/ssl/certs/ca-certificates.crt`（Debian、Ubuntu）、`/etc/pki/tls/certs/ca-bundle.crt`（Fedora、RHEL）、`/etc/ssl/ca-bundle.pem`（openSUSE）、`/etc/ssl/cert.pem`（Alpine）などから最初に見つかったものを読み、続けて `SSL_CERT_DIR` のファイルを読みます。静的ビルドも同じ場所を読むので、コンテナーイメージには `ca-certificates` パッケージが必要です。Android では、システムの証明書ストアを使います。
- `net.clientTLS(ca:, certificate:, key:, alpn:, minVersion:, maxVersion:, insecureSkipVerify:, sessionCache:)` はクライアントの設定を作り、`connectTLS` と `startTLS` は `tls:` でそれを受け取ります。`ca`（PEM）は、システムの認証局の代わりに信頼されます。プライベートな認証局や、自己署名のサーバーの証明書に使います。`certificate` と `key` はこちら側の証明書と秘密鍵で、クライアント証明書を求めるサーバー（相互 TLS）向けです。`alpn` は提示するアプリケーションプロトコルです（`["h2", "http/1.1"]`）。`insecureSkipVerify` は何も検証しないので、だれでもサーバーになりすませます。テスト専用です。
- `net.serverTLS(certificate:, key:, others:, alpn:, clientCA:, requireClientCertificate:, sessionTickets:)` はサーバーの設定を作ります。`net.listen`、`net.serve`、`http.serve` は `tls:` でそれを受け取り、`conn.startServerTLS(tls)` は既存の接続をその場で切り替えます。`others` は追加の証明書（`KeyPair`）で、クライアントが求めた名前（SNI）に名前が一致するものが提示されます。`clientCA` を渡すと、各クライアントに、その認証局のどれかが署名した証明書を求めます。
- `key` は PEM で、PKCS#8、PKCS#1、SEC 1 のどれかです。暗号化された鍵や OpenSSH の形式の鍵は std/crypto で読み、その `pem()` を TLS に渡します：`key: (try await crypto.decryptPrivateKey(text, password: password)).pem()`。（こうすることで、どちらも読まない TLS アプリにはそのコードが含まれません。）
- クライアントはブラウザーと同じようにセッションを再開します。設定は、ハンドシェイクごとに合意した内容（TLS 1.3 のチケット、TLS 1.2 のセッション）をサーバーの名前とポートごとに覚えておき、次にそこへ接続するときはハンドシェイクが短くなり、証明書も送り直されません（以前に検証した証明書は、名前と有効期限をもう一度確かめます）。`sessionCache:` はいくつのサーバーのセッションを覚えておくかです（既定は 64。最も長く使われていないものから捨てられ、`0` なら何も覚えません）。サーバーはクライアントにチケットを渡します。チケットはメモリ上でランダムに作る鍵で封をし、その鍵はどこにも書き出さず、毎日新しくします。`sessionTickets: false` ならチケットを渡しません。データの先送り（TLS 1.3 の 0-RTT）はしません。ハンドシェイクが終わる前に送ったデータは、それを見た人ならだれでも再送できてしまうからです。
- `conn.handshake()` はハンドシェイクで合意した内容を `TLSState` で返します。`version`、`cipherSuite`、ALPN の `protocol`、`serverName`、セッションを再開したかどうかの `resumed`、相手の証明書 `peerCertificates`（DER）です。TLS サーバーの接続は、最初の読み込みか書き込みが待つときにハンドシェイクを行います。クライアントがハンドシェイクに失敗すると、その読み込みか書き込みが例外を投げます。
- 信頼できない証明書は `NetError.untrustedCertificate(problem, reason)` になります。`problem` は `expired`、`notYetValid`、`wrongHost`、`unknownIssuer`、`revoked`、`missing`、`invalid` のどれかで、`reason` は何が見つかったかを説明します（"example.com's certificate expired on 2025-03-01"）。それ以外の失敗は `NetError.tls(reason)` です。共通するバージョン、暗号スイート、ALPN プロトコルがない、相手からアラートが届いた、サーバーが TLS を話さない、といった場合です。

TLS はどのプラットフォームでも同じ実装（Mbed TLS）で、一度も呼ばないアプリには含まれません。Web ページにはそのためのソケットがありません。Web ページでも、ほかのすべてのプラットフォームと同じく、`platform/http` と `platform/websocket` が各プラットフォーム自身のクライアントを通して HTTPS と `wss:` を扱います。

### プライベートな認証局とクライアント証明書

`platform/http` のリクエストと `platform/websocket` の接続は、各プラットフォーム自身のクライアントを通り、システムと同じようにサーバーを検証します。システムが信頼しないサーバー（社内の認証局が署名した社内サービスや、テスト用のサーバー）や、クライアント証明書を求めるサーバーには、リクエストごとの TLS 設定 `http.TLS` を `tls:` で渡します。`http.get`、`post`、`request`、`download`、`stream`、`events`、`websocket.connect` が受け取ります。

```asuka check
import platform/fs
import platform/http

async fn main() throws {
  let tls = http.TLS(ca: try fs.readText("ca.pem"), certificate: try fs.readText("client.pem"), key: try fs.readText("client.key"))
  let r = try await http.get("https://orders.internal/health", tls: tls)
  print(r.status)
}
```

- `ca`（PEM）は、システムの認証局の代わりに信頼されます。`trustSystem: true` を付けると、システムの認証局に加えて信頼されます。どちらの場合も、サーバーの名前は検証されます。
- `certificate`（PEM。クライアント自身の証明書と、それに続けて署名した認証局の証明書）と `key`（PEM。PKCS#8、RSA、EC のいずれかで、暗号化されていないもの）は、証明書を求めるサーバーに提示されます（相互 TLS）。
- `insecureSkipVerify` は証明書をまったく検証しません。だれでもサーバーになりすませるので、自分のサーバーに対するテスト専用です。
- 設定が同じリクエストは接続を共有します。設定が違うリクエストや設定のないリクエストが、その接続を使うことはありません。
- 読み取れない設定は `HTTPError.tls(reason)` を投げます。設定が信頼しないサーバーへのリクエストは、理由を添えて失敗します（"orders.internal's certificate isn't trusted: ..."）。
- iOS と macOS では、`ca` で認証局を信頼していても、サーバー証明書は Apple の要件を満たす必要があります。有効期間が 825 日以内、サーバーの名前が subjectAltName にあること、SHA-256 以上で署名されていること、RSA 鍵なら 2048 ビット以上、extendedKeyUsage があるならサーバー用途を含むこと、です。
- Windows では、クライアント証明書の秘密鍵はプログラムの実行中だけシステムの鍵ストレージに置かれ、終了時に削除されます。また、証明書とルートのあいだの認証局の証明書は、ユーザーの中間証明機関ストアに追加されます。Windows は送る証明書チェーンをそこから組み立てるためです。
- Web ページではできません。だれを信頼し、どの証明書を提示するかはブラウザーが決めるので、Web ページで `tls:` を付けたリクエストは例外を投げます。

## 秘密、パスワード、署名：std/crypto

std/crypto はどのプラットフォームでも同じ C のコードで動き、Web も同じです。あるプラットフォームで暗号化、ハッシュ、署名したものは、ほかのどのプラットフォームでも復号して検証できます。サービスで webhook の HMAC を確かめるときは `crypto.equal` で比べます。これはバイト列がどこで違っても同じ時間で比較します。パスワードの保存には `hashPassword`（argon2id。ほかのシステムも読める PHC 形式で出力）を使います。これは別のスレッドで動きます：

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
  var users: [string: string] = [:]  // 実際のサービスではデータベースに置く
  let api = http.Router()
    .post("/hooks/github", req => {
      // GitHub はボディに署名する：X-Hub-Signature-256 は sha256=<HMAC の 16 進>。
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

RS256、PS256、ES256、EdDSA で署名された JWT は、発行元の公開鍵で検証します。公開鍵は PEM でも、発行元の JWK Set からでも読めます。どの方式で検証できるかは鍵の種類で決まるので、トークンの `alg` でもっと弱い方式を選ばせることはできません：

```asuka check
import std/crypto
import std/encoding
import platform/http
import std/json

struct Header {
  alg: string
  kid: string = ""
}

/// JWT の token が発行元の鍵のどれかで署名されているか。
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

- `crypto.seal(key, plaintext, nonce:, additionalData:)` は XChaCha20-Poly1305 と渡された nonce（24 バイトの乱数、`random.bytes(24)`。メッセージごとに新しくします）で暗号化と認証を行い、nonce を先頭に置きます。`open` は平文を返し、何かが変えられていれば `CryptoError.notAuthentic` を投げます。ほかのシステムと読み書きするなら `cipher: .aes256GCM`（または `.aes128GCM`、`.chaCha20Poly1305`）を、プロトコルが nonce を決める場合は `sealWithNonce` と `openWithNonce` を使います。
- `hkdf` は秘密から、`pbkdf2` と `argon2id` はパスワードから鍵を導出します。`hmac`、`hmacSHA256`、`hmacSHA512` は共有鍵で署名します。
- `hashPasswordBcrypt` と `verifyPassword` は bcrypt の `$2b$`、`$2a$`、`$2y$` も読めるので、ほかのシステムが作ったデータベースにも使えます。
- std/crypto は純粋です。鍵、nonce、ソルトは乱数のバイト列として渡します（`platform/random` の `bytes(n)`。鍵なら `random.bytes(32)`）。同じ入力からは同じ出力が得られ、テストでは固定のバイト列を渡せます。
- `newPrivateKey(random:)` は 32 バイトの乱数から ECDSA P-256 の鍵を作ります（`kind: .ed25519`、P-384、P-521 も可）。`sign` と `verify` は PEM（`publicKey`、`privateKey`）、DER、JWK から読んだ RSA（PKCS#1 v1.5 と PSS）、ECDSA、Ed25519 の鍵を受け取り、`pem()` と `jwk()` で書き出せます。
- `privateKey` は OpenSSH の鍵（`ssh-keygen` が書くもの）も読めます。暗号化された鍵は `decryptPrivateKey(pem, password:)` で読みます。OpenSSL の `ENCRYPTED PRIVATE KEY`（PBES2 で PBKDF2 か scrypt、AES かトリプル DES。古い OpenSSL や Java が使う PKCS#12 のトリプル DES も）、OpenSSL の古い `Proc-Type: 4,ENCRYPTED` の鍵、OpenSSH の暗号化された鍵（bcrypt と AES か ChaCha20-Poly1305）です。パスワードで鍵を復号できなければ `CryptoError.wrongPassword` になります。シングル DES、RC2、RC4 は弱いので読みません。`key.encryptedPEM(password:, random:)` は OpenSSL 3 と同じ形式で鍵を暗号化して書き出します（PBKDF2-HMAC-SHA256 を 600,000 回、AES-256-CBC。32 バイトの乱数をソルトと IV に使います）。どちらも意図的に時間がかかり、パスワードを推測するのにも同じだけかかります。どちらも別のスレッドで動きます。暗号化された鍵を読まないアプリには、これらの暗号のコードは含まれません。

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
  // -----BEGIN ENCRYPTED PRIVATE KEY-----（OpenSSL などで読める）
  try fs.writeText("deploy_key.pem", try await key.encryptedPEM(password: os.env("KEY_PASSWORD") ?? "", random: random.bytes(32)))
}
```
- `md5` はプロトコルが求めるチェックサム用で、セキュリティには使いません。CRC は std/compress の `crc32` と `crc32c` です。

## 実行

`asuka run` はプログラムの `main` をすぐに実行するので、ビルドを待つ必要がありません。`--` の後ろの引数はプログラムに渡され、プログラムの終了コードでそのまま終了します。`asuka dev` と同じく開発ビルドで（[`@debug`](language/control-flow.md#開発ビルド向けのコード) は true）、`asuka run --release` を付けると `asuka build` が作るものと同じように実行します。

```sh
asuka run -- --jobs 8 a.txt b.txt
asuka run --bin notes -- add "Buy milk"   # asuka.toml の [bin] にあるプログラムの 1 つ
```

`asuka dev` はプログラムを実行し、保存するたびに実行し直します（`cargo watch -x run` と同じ流れです）。保存したときに前の実行がまだ続いていれば、先にそれを止めます。`fn main` を持たないファイルやパッケージに対しては、`asuka run` はこれまでどおりテストブロックを実行し、アプリの画面を表示します。

## ビルド

`asuka build` はプログラムをコンパイルし、このコンピューター用の実行ファイルを `dist/` に作ります。

```sh
asuka build                          # dist/greet
asuka build --target linux-amd64     # dist/linux-amd64/greet
asuka build --target windows-arm64   # dist/windows-arm64/greet.exe
```

`--target` は `darwin`、`linux`、`windows` のいずれかと、`amd64` か `arm64` の組み合わせです。このコンピューター以外のシステム向けには、デスクトップアプリと同じく Zig でビルドします。実行ファイルはシステムが許す範囲で単体で動きます。Linux では、Zig がインストールされていれば musl で静的にリンクされます。ただし、使っているものがシステムのライブラリを読み込む場合（platform/http の libsoup）は除きます。Windows ではシステムの DLL だけに、macOS ではシステムのライブラリだけに依存します。Zig がない場合、Linux のプログラムはお使いのシステムの glibc にリンクされ、glibc がそれと同じか新しいシステムでのみ動きます。`asuka build` は実行ファイルのパスのあとにそう表示します。（glibc を静的にリンクしても単体では動きません。ホスト名やユーザーを調べるとき、実行中にシステムの glibc のライブラリを読み込むためです。）

プラットフォームのコードを持つパッケージも、どのデスクトップでもプログラムから使えます。`platform/http` はアプリと同じく、macOS では URLSession、Windows では WinHTTP、Linux では libsoup でリクエストを送ります。ただし、ウィンドウはありません。SQLite（`platform/sqlite`）は、アプリと同じく実行ファイルに組み込まれます。

### アプリに付属するプログラム

VS Code が `code` コマンドを付けているように、アプリはプログラムを付属させられます。ターミナルからアプリのデータを扱うコマンドです。1 つのパッケージに `app { }` と `fn main()` の両方は置けないので、プログラムはそれぞれ専用のディレクトリに置き、asuka.toml で宣言します。

```toml
[bin.notes]
path = "cli"
```

プログラムは、ほかのパッケージと同じように相対パスでプロジェクトのパッケージをインポートします（`import ../model`）。`asuka run --bin notes` で実行し（プログラムが 1 つだけなら `--bin` は省略できます）、`asuka test` はアプリのテストと一緒に各プログラムのテストも実行し、`asuka build --bin notes` はそのプログラムだけをビルドします。アプリに付属するプログラムは、データをアプリと同じ場所に保存します（platform/fs の `appDir` と、その中の SQLite データベース）。そのため両者は同じデータを読み書きします。開発中の `asuka run --bin` は `asuka dev` のデータを使います。

デスクトップアプリのビルドは、プログラムをアプリの中に入れます。

| ビルド | 置き場所 | ユーザーの PATH への追加 |
|---|---|---|
| macOS | `Notes.app/Contents/Helpers/notes`。アプリと同じアーキテクチャで、アプリと一緒に署名される | ユーザーが（またはアプリが案内して）リンクを作る：`ln -s /Applications/Notes.app/Contents/Helpers/notes /usr/local/bin/notes` |
| Linux | インストール先の `bin/notes`。アプリの実行ファイルの隣にあり、tarball と Flatpak にも入る | アプリと一緒に `~/.local/bin` や `/usr/bin` に入る。Flatpak では `flatpak run --command=notes <id>` |
| Windows | アプリの `.exe` の隣の `notes.exe` | インストーラーがアプリのフォルダーを `PATH` に追加する |

スマートフォンと Web は `[bin]` を無視します。[examples/notes](../../examples/notes) は `notes` コマンドを付属させたアプリで、このコマンドでアプリのメモの一覧表示、追加、完了ができます。

### ほかのツールチェーンがビルドするプログラム

ほかのツールチェーンがビルドするプログラム（Go で書いたサーバー、Rust で書いたツールなど、アプリが起動するもの）も同じようにアプリに入ります。その `[bin]` にはディレクトリの代わりにビルドするコマンドを書き、アプリをビルドするターゲットに対して実行されます。プレースホルダーはツールチェーンごとの名前でターゲットを表します。Go には `{goos}` と `{goarch}`、Rust にはトリプルの `{target}`。`{os}` と `{arch}` は Asuka の名前（`macos`、`x64`）で、自分のスクリプト向けです。`{out}` に書き出せないビルド（cargo など）は、`output` でプログラムを置く場所を指定します（一覧は [asuka.toml](asuka-toml.md#bin) にあります）。

```toml
[bin.notes-server]
build = ["go", "build", "-o", "{out}", "./cmd/server"]
env = { GOOS = "{goos}", GOARCH = "{goarch}", CGO_ENABLED = "0" }

[bin.notes-index]
build = ["cargo", "build", "--release", "--manifest-path", "index/Cargo.toml", "--target", "{target}"]
output = "index/target/{target}/release/notes-index{exe}"
```

そのシステム上でビルドするとき、`{target}` はそのシステムのトリプル（Windows では `x86_64-pc-windows-msvc`）です。クロスビルドでは、相手のシステムの SDK なしでビルドできるトリプル（`x86_64-pc-windows-gnu`、MinGW。`x86_64-unknown-linux-musl`、静的リンク）になります。Rust のターゲットは `rustup target add` で入れ、クロスビルドにはそのリンカーも必要です。

プレースホルダーが望む引数にならないときは、`build` で自分のスクリプトを実行し、実行時に引数を決めさせられます。ターゲットは環境変数（`ASUKA_OS`、`ASUKA_ARCH`、`ASUKA_EXE`、`ASUKA_TARGET`、`ASUKA_GOOS`、`ASUKA_GOARCH`）にあり、プログラムは `ASUKA_OUT` に書き出します。次のスクリプトは、どこでも静的リンクの Linux プログラムをビルドし、Mac では feature を有効にします。

```toml
[bin.notes-index]
build = ["sh", "index/build.sh"]
```

```sh
#!/bin/sh
# index/build.sh: プロジェクトのディレクトリで、ターゲットごとに 1 回実行されます。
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

スクリプトはアプリを実行するマシンではなく、ビルドするマシンで動きます。Mac から Windows 版をビルドするときは Mac の `sh` で実行されます。Windows でビルドするなら、Windows が実行できるものを指定します。`["pwsh", "-File", "index/build.ps1"]`（出力先は `$env:ASUKA_OUT`）や、任意の言語のプログラム `["go", "run", "./tools/build-index"]` などです。

アプリは `command.bundled(name)` で自分のプログラムを見つけます。ビルドの中のパスで、ない場合（スマートフォン、Web、テスト）は none です。`asuka dev` は起動時にビルドし、アプリは同じ方法で見つけます。

```asuka
import platform/command

async fn startServer() throws -> command.Process {
  let server = command.bundled("notes-server") ?? "notes-server" // なければ PATH から
  return try command.start(server, ["serve"])
}
```

## テスト

プログラムのテストブロックは、アプリと同じく `asuka test` で実行します。`main` は関数なので、テストでは `os.fake` を使って本物のプロセスと同じように実行します。`os.fake` は引数、環境変数、stdin を与え、書き出された内容を保存します。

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

`o.run(main)` は、プログラムが終わるはずの終了コードを返します。0、エラーを投げたときの 1（メッセージは `o.stderr()` に入ります）、または `os.exit` が指定した値です。このときの `os.exit` は、プロセスではなくテスト内の `main` をそこで終わらせます。`o.signal(.interrupt)` は、Ctrl-C を押したときのように、実行中の `main` にシグナルを送ります。`os.signals` のストリームが読んでいればそれが受け取り、そうでなければ `main` がキャンセルされて、`run` は 130 を返します。fake がなければ、テストの `os.args()` と stdin は空です。`command.fake()` はほかのプログラムの代わりに応答するので、それらは実際には実行されません。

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

プロパティテスト、スナップショット、ベンチマーク、カバレッジも、アプリと同じようにプログラムで使えます。`asuka test --bench` は `asuka build` が出荷する、C にコンパイルしたコードを計測し、`asuka test --cover` はプログラム自身のコードを計測します（[テスト](testing.md#プロパティテスト)を参照）。

## プラットフォームごとの対応

| | macOS | Windows | Linux | スマートフォン、Web |
|---|---|---|---|---|
| プログラム（`asuka build`） | ○ | ○ | ○ | × |
| `os.args`、`os.exit`、stdin | ○ | ○ | ○ | アプリでは空、`exit` はエラーを投げる |
| `platform/command` | ○ | ○ | ○ | `unsupported` |
| `std/flag` | ○ | ○ | ○ | ○（どんなリストでも解析できる） |
| `platform/term` | ○ | ○ | ○ | 端末がない（スタイルなし、`prompt` は `none`） |
| `platform/log` | stderr（アプリは統合ログ） | stderr（アプリはデバッガの出力） | stderr | 統合ログ、logcat、ブラウザのコンソール |
| `http.serve` | ○ | ○ | ○ | スマートフォンのアプリは動いているあいだ ○、Web は `unsupported` |
| `platform/net` | ○ | ○ | ○ | スマートフォンのアプリは動いているあいだ ○、Web は `unsupported` |
