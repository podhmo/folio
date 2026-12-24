# folio スパイク結果報告 — 連続閲覧と原文上の位置

対象は [prototype の 90a34e5](https://github.com/podhmo/folio/tree/90a34e5)。この記録は main の設計着手前の評価と提案をまとめたもの。測定の詳細は [検証記録](https://github.com/podhmo/folio/blob/90a34e5/docs/findings.md) を参照。

## 結論

プロトタイプの方向性を維持し、main ではデータモデルと探索・表示の境界を設計し直したい。特に「原文上の位置を保持した表示区間の列」を中心に据えると、全文、grep、将来の関数単位の閲覧を同じ連続閲覧モデルで扱える。prototype は動く参照実装として残す。

## 1. 実装から分かったこと

```go
Preview(filtered)
ScrollTo(filtered[cursor])
```

ファイル選択と本文の生成を分離すると、一覧クリック、次のファイルへの移動、連続スクロールを自然に実装できた。未知の大きなコードベースを長時間読むときの有用性は、人間による試用で確かめたい。

Go、net/http、go:embed、Vanilla JavaScript で連続閲覧、部分選択と原文コピー、grep と前後行の展開、キー操作、エディタ連携、動的な探索条件変更が成立した。Node.js のビルドや React、Electron、Wails を追加する理由は今のところ見当たらない。

### DOM 描画の負担

Linux amd64、Go 1.27.5、rg 15.2.0、Chromium 156。各 100 行の 1,000 ファイルを列挙済みの状態で計測した。

| 条件 | 検索・通信 | DOM・レイアウト |
|---|---:|---:|
| 200 ファイル、2 万行 | 45.8 ms | 1,575.7 ms |
| 同条件、画面外の描画を遅延 | 37.8 ms | 111.1 ms |
| パスで 10 ファイルに絞り込み | 8.7 ms | 68.9 ms |
| 1,000 ファイルを grep、11 件表示 | 70.7 ms | 10.6 ms |

各条件 1 回の参考値。初回列挙、入力待ち、最終ペイントは含まない。この全文表示では DOM の負担が想像以上に大きく、CSS の `content-visibility: auto` が効いた。通常の DOM は標準検索や選択コピーとも相性がよい。最初から仮想スクロールを導入する必要性は低そうだ。

## 2. 検索結果と本文取得を分ける

[当時の search.go](https://github.com/podhmo/folio/blob/90a34e5/search.go) の文書は次の構造だった。

```go
type document struct {
    Path   string
    Lines  []string
    Ranges []interval
    Marks  map[int][]string
    Hits   int
}
```

省略箇所を即座に展開できる一方、3 行の表示にもファイル全体を送る。各 1,000 行の 100 ファイルから宣言を 5 行ずつ読む例では、必要な 500 行に対して原文は 10 万行。表示上限 3 万行に抵触する。これは folio の主要用途と相性が悪い。

提案するモデルの概略を示す。行番号、範囲端、文字の単位は設計時に決める。

```go
type File struct {
    Path string
    Size int64
    ModTime time.Time
}
type Location struct {
    Path string
    Line, Column int
}
type LineRange struct { Start, End int }
type Chunk struct {
    Path string
    Range LineRange
    Matches []Match
}
type Match struct { Line, Start, End int }
```

`Search(files, condition) []Chunk` で表示対象を決め、`Read(path, lineRange) []string` で必要な原文を取得する。初回表示分は HTTP でまとめて返してよい。grep の展開、関数、Git diff、Markdown セクション、複数のマークも同じ区間で表せる。AST 対応は保留する。

## 3. 探索から表示までの再計算を分ける

探索条件を動的に変えられるようにして、操作による再計算範囲の違いが明確になった。

| 操作 | 再計算を始める場所 |
|---|---|
| 除外・ignore の変更 | ファイル列挙 |
| cwd の変更 | パス候補の抽出 |
| パス条件の変更 | パスフィルター |
| ソート変更 | 並べ替え |
| grep 変更 | 本文検索 |
| 前後行数の変更 | 表示区間の計算 |
| 省略部分の展開 | 対象区間の本文取得 |
| 折り返し | 描画 |
| ファイル選択 | スクロール |

試作では列挙をキャッシュしたが、前後行や順序の変更でも再検索が発生した。特に + と - の操作は即座に反映したい。次の程度に状態を分ける。汎用的な依存グラフを作る必要はなさそうだ。

```go
type State struct {
    Scope Scope
    Filter Filter
    Search Search
    Display Display
    Cursor Location
}
type Scope struct {
    Root, Cwd string
    Exclude []string
    Ignore bool
}
type Filter struct {
    Query string
    Sort SortKey
    Reverse bool
}
type Search struct {
    Pattern string
    Regex, CaseSensitive bool
}
type Display struct {
    Before, After int
    Wrap bool
}
```

## 4. カーソルと閲覧位置の意味

一覧の現在地、画面上端、クリックした行、現在の一致、コピー範囲は異なる。42 行目を選んで少しスクロールした直後に e でどこを開くか。試作ではスクロールで対象が変わる場合があった。

```go
type Navigation struct {
    Cursor Location
    Viewport Location
    Match *Location
}
```

クリックやキー移動で指定したカーソルを持ち、スクロール位置は別に保持する。一覧は画面に追従し、grep 変更時は元ファイルと元行を基準に復元する。コピーは明示的な範囲選択を優先する。この挙動をまず試したい。

## 5. 上限を用途ごとに扱う

試作では単体 1 MiB、200 ファイル、表示原文 4 MiB、3 万行、5 万一致、検索読込 64 MiB を上限とした。200 件で読み進められなくなるのは避けたい。

| 種類 | 例 | 方針 |
|---|---|---|
| 安全上の制限 | 巨大ファイル | 明示的に解除 |
| 検索の予算 | 読込バイト数、時間 | 中断・続行 |
| 描画の予算 | DOM 行数 | 段階的に追加 |

例えば 1,284 件中 200 件を表示し「次の 200 ファイルを表示」を用意する。初回描画の負担を減らし通常の DOM とコピーを維持できる。閲覧に影響する制限は可能な限り起動中に変更可能にしたい。

## 6. rg 依存は当面維持

Git 管理外とネストした .gitignore、隠しファイル、任意の名前と特定サブツリーの除外、ignore の動的な切り替えを確認した。枝刈りは strace でも確認した。自前で ignore を再実装する優先度は低い。本文検索は大規模ツリーで Go と `rg --json` を比較して判断したい。

## 7. フロントエンド

約 500 行の app.js を ES Modules に分けたい。特に選択復元は日本語、タブ、部分選択、非連続区間、Markdown 化を独立してテストする価値がある。

## 8. main の構成案

```text
main.go
internal/
  catalog/   catalog.go ripgrep.go
  filter/    filter.go sort.go
  search/    search.go range.go
  viewer/    state.go viewer.go
  server/    server.go commands.go
web/
  index.html style.css app.js api.js reader.js selection.js keyboard.js
testdata/
docs/
```

分割は暫定案。filter と search は同居してもよい。ブラウザを起動せずに閲覧モデルをテストできることが重要。

## 9. 引き継ぎと着手順

| 判断 | 対象 |
|---|---|
| 維持 | Go とブラウザ、rg、連続閲覧、動的探索、外部コマンド設定、安全対策 |
| 流用 | パス条件、区間マージ、原文コピー、テスト、サンプル |
| 再設計 | 検索結果、全文転送、状態管理、上限 |
| 仕様を詰める | カーソルとスクロール位置 |
| 保留 | AST、Git 連携、プラグイン |

1. File、Location、Match、Chunk を定義する。
2. 探索、絞り込み、検索、区間計算を分離する。
3. 前後行数の変更による再検索をなくす。
4. 必要な区間だけ取得できるようにする。
5. prototype の GUI とコピー処理を移植する。
6. 実際の大きなリポジトリで試用する。
