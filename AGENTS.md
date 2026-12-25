# folio の開発

目的は未知のファイル群を条件変更しながら連続して読めること。選択は本文内の移動として扱い、表示する一群を保つ。コピーとエディタは常に元の行を基準にする。

- Go 1.27 以上と rg を用意し、`go build .`、`go test -race ./...`、`go vet ./...`。サンプルは `go run . testdata/sample`。UI 変更時には可能なら `python tests/browser.py`、`python tests/reload.py` と [試用手順](docs/manual-testing.md) を使う。
- main.go は CLI、server.go は HTTP 境界と外部操作。catalog.go と filter.go は列挙・条件・順序、git.go は任意の Git 絞り込み。internal/search は一致と区間、viewer.go は表示計画、range.go は版を検査して展開する。reload.go、discovery.go と web/live.js は外部通知とファイル監視。thumbnail.go、thumbnail_cache.go と web/previews.js は任意の画像表示を扱う。gui.go、gui_page.go、gui_highlight.go は `--gui` の試作で、gui_page.go が本文の行と原文の位置を対応させる。web/ は埋め込み UI。pages.js はページ再取得、expansions.js は手動展開、position.js は位置復元、selection.js は選択とコピーを扱う。変更後は再ビルドする。
- ルート内の許可されたファイルに限定する。閲覧本文のコードを実行せず、外部起動には明示操作と引数配列を使う。
- [TODO](TODO.md) の ID は保ち、観測した症状と未検証の案を分ける。完了・見送りの理由と再現条件を残す。方式や上限を変えたら [設計](DESIGN.md) と [検証結果](docs/findings.md) を更新する。現在の依存や上限は比較して変更できる。

利用者向けの変更は [README](README.md) と [試用手順](docs/manual-testing.md) に反映する。[スパイク報告](docs/sketch/ja/001-spike.md) は設計前の記録として残す。性能の比較には `go test -run '^$' -bench BenchmarkReader -benchmem .` と `python tests/measure.py` を使う。
