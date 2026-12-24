# folio

ローカルの複数ファイルを、ひと続きの文書として読むためのブラウザビューアです。名前をまだ知らない関数や資料を探すとき、条件に合った本文をまとめて眺め、気になる行からエディタへ移れます。

![サンプルを連続表示した画面](docs/sample.png)

## 試す

Go 1.27 以上と、ディレクトリ探索に ripgrep（`rg`）を使います。macOS は `brew install ripgrep`、Debian 系は `apt install ripgrep` で導入できます。Node.js のビルドは不要です。

```sh
git clone -b prototype https://github.com/podhmo/folio.git
cd folio
go run . ./testdata/sample
```

パスに `.go$ !_test.go$`、grep に `^func ` を入力し、「前後」を 0 にします。関数宣言が2件並びます。省略行をクリックして実装を読み、行番号をクリックして「位置」を押すと `parser/parser.go:11` のような位置をコピーできます。

## 起動

```sh
go install .
# go env GOPATH の bin を PATH に追加して使う
folio
folio ./internal/parser
folio --no-browser --port 8080 .
folio *.go
rg --files | folio -
git -c core.quotePath=false diff --name-only --diff-filter=ACMR | folio -
```

引数なしなら現在地をルートにします。空きポートの URL を標準エラーに出し、Linux の `xdg-open` または macOS の `open` を呼びます。`--no-browser` なら同じマシンのブラウザに URL を貼り付けます。終了は Ctrl+C。信頼できるローカル環境で使ってください。隠しファイルも読みます。ポートを公開しないでください。

ディレクトリ指定では、Git 管理外でも `.gitignore` を読み、rg の通常の ignore 規則も適用します。シンボリックリンクはたどりません。既定で全階層の `.git` と `node_modules` を探索前に除外します。プロジェクトごとに変更できます。

```sh
# 全階層の tmp と、ルート直下から見た frontend/generated のみを追加除外
folio --exclude-dir tmp --exclude-dir ./frontend/generated .
# 既定を解除し .git だけを除外する。ignore 規則は残る
folio --default-excludes=false --exclude-dir .git .
```

名前だけならどの深さにも適用します。`./cache` はルート直下だけです。glob 記号は指定できません。ディレクトリ自体を起動ルートにした場合、名前による枝刈りはその子孫に適用します。

ファイルの明示指定と標準入力は ignore と除外を通さず、渡したファイルだけが対象です。共通の親をルートとし、重複は最初の一件を採用します。標準入力は1行1パスで、空行は無視します。改行入りの名前は引数で渡してください。

## 読む・探す

- 上部のパンくずと「移動…」で対象を変更し、↻ で再列挙します。候補ファイルのないディレクトリは移動先に出ません。◧ で一覧を隠せます。
- パスは現在のディレクトリからの相対表記に対し、大文字小文字を区別しません。`prsr` は順番を保った飛び飛びの文字にも一致します。空白で AND、`!` で否定、`^` と `$` はそれぞれ連続した先頭・末尾一致、両方で完全一致です。例は `parser .go`、`^docs/ .md$`、`_test.go$`。引用やエスケープ、スコア順はありません。
- 初期順は相対パス昇順。ファイル名、更新日時、サイズ、入力順を選べます。矢印で反転し、同順位はパスで決めます。ディレクトリ指定での入力順は rg の列挙順です。
- grep は行単位です。`.*` は Go の正規表現、オフでリテラル。`Aa` で大小文字を区別します。「前」「後」「前後」は grep の -B、-A、-C 相当です。空欄の grep は全文に戻ります。ブラウザの検索は展開済みの本文で使えます。
- 行番号または行をクリックすると青い現在行と下部の位置が更新されます。左のファイル名で本文へ移動できます。

| キー | 動作 |
|---|---|
| f、/、Esc | パス入力、grep 入力、閲覧へ戻る |
| j、k | 下、上へスクロール |
| J、K | 次、前のファイル |
| n、N | 次、前の一致 |
| +、- | 前後の行数を増減 |
| y、e、o | 位置コピー、エディタ、OS で開く |
| ? | キー操作の表示 |

## コピーとエディタ

本文を選択して Ctrl+C / Cmd+C で部分コピーできます。行番号、装飾、表示上の折り返しは混ぜません。改行は LF にそろえ、最終行末の改行は含めません。省略やファイル境界をまたぐ原文には区切りとして空行と `…` の行を挿入します。連続した原文だけが必要なら先に省略を展開してください。

「位置」「原文」「Markdown」は選択範囲、未選択なら現在行を使います。位置は起動ルート基準の `path:line` または `path:start-end` です。「パス」は現在のファイルです。一括コピーは表示対象全体に適用し、未展開行は省きます。Markdown は範囲ごとに見出しとコードフェンスを付けます。

「開く」は OS の関連付け先、「エディタ」は既定で `code --goto` を使います。信頼するコマンドを JSON 配列で設定できます。行は1始まり、列は現在 1 固定です。

```sh
folio --edit '["emacsclient","-n","+{line}:{column}","{path}"]' .
```

## 上限と開発

UTF-8 の通常ファイルを扱い、NUL を含むデータと 1 MiB 超はスキップします。1回の読込予算は 64 MiB、表示は 200 ファイル、原文計 4 MiB、3 万行、5 万一致までです。展開用の省略行も含みます。上限に達したらパスを絞ってください。「注意」で個別の理由を確認できます。内容は検索時に読み直し、追加・削除・並び順のメタデータは ↻ で更新します。

```sh
go build .
go test -race ./...
go vet ./...
go test ./testdata/sample/parser
# 任意。Python の playwright と Chromium を導入した環境
python tests/browser.py
```

[設計](DESIGN.md) · [判断記録](docs/decisions.md) · [検証結果](docs/findings.md) · [試用手順](docs/manual-testing.md) · [TODO](TODO.md)
