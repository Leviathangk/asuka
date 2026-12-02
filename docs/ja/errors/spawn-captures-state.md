# spawn-captures-state

状態や値でないものを読み書きする `spawn` や、workers 付きサーバーのハンドラー。

コンパイラーが報告するエラーです。直すまでプログラムはビルドできません。

## 理由

`spawn` はブロックを別のスレッドで実行し、そのあいだもメインスレッドは状態やファイルの var を変え続けます。受け取るのは開始時にコピーされる値だけで、返すのも値です。`workers` を指定した `http.serve` は、ハンドラーを自分専用のスレッド（指定した数だけ）で実行し、それらのスレッドはハンドラーが持つもの、つまりサーバーの開始前に作られた値、値からなるクロージャー、プラットフォームオブジェクトを共有します。どちらも、メインスレッドのものであるプラットフォーム fn（`pure` でも `anythread` でもないもの。ホストのもの、ビューのもの）は呼べません。

## 直し方

先に状態を `let` に読み込んでから渡し、`spawn` が返したものを代入します。ハンドラーなら、必要なものを `serve` の前に `let` に読み込んで、それを使います。

## 誤った例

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

## 正しい例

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
