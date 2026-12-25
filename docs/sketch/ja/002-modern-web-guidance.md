# 002 Modern Web Guidance を folio にどう取り入れるか

対象は main の `995b031`。以下は適用前の調査記録。適用後の判断は [TODO-021〜024](../../../TODO.md)、計測結果は [検証記録](../../findings.md) を参照。

まず **ダイアログの名前と、一覧での現在地の明示** を整えたい。次に watch で別のファイルが更新されたときのフォーカスを守る。性能面では、大きな 1 ファイルの検索結果を組み立てる間も次の入力を受け付けられるかを先に調べる。

[Chrome の Modern Web Guidance](https://developer.chrome.com/docs/modern-web-guidance) の案内ページは調査環境から HTTP 403 になったため、[公式配布版 1.0.5](https://www.npmjs.com/package/modern-web-guidance/v/1.0.5) の CLI で個別ガイドを検索・取得し、GoogleChrome の公開ソースも確認した。以下のガイド名は調査時のソースへのリンク。優先順位と folio での適用案は本レポートの判断で、まだ実装していない。

## 1. すぐに取り入れたいこと

### 読み上げ時に操作の目的と現在地が分かるようにする

- [dialog](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-components/dialog/guide.md) は、ダイアログに名前を付け、開いたときのフォーカス先を意図的に選ぶよう勧めている。[HTML](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/index.html) は既にネイティブの `dialog` を使い、探索画面には `aria-labelledby` がある。Chromium のアクセシビリティツリーで確認すると、探索画面は「探索設定」と識別できたが、ヘルプと再読込はどちらも名前が空だった。同じ仕組みで `#reloadDialog` を既存の見出しに結び付ける。メッセージ用にも短い名前を付け、長い本文全体が名前として読まれるのを避ける。Tab、Esc、閉じた後のフォーカス復帰を確認する。
- [scrollspy](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-components/scrollspy/guide.md) は視覚上の現在地を `aria-current` に反映する。[app.js の follow()](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/app.js) が左の一覧の `.active` を付け替える際に、同じボタンだけに `aria-current="location"` を付ける。スクロールで変わる現在地と、エディタで開くために `select()` が記録した行は別に扱う。結果が空になったときは現在地も消す。一覧はボタンなので、リンクとフラグメントを前提にする CSS への移行は保留する。
- [dynamic-sort](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-behaviors/dynamic-sort/guide.md) は並べ替えの完了を既設の `role="status"` で一度伝える。folio ではユーザーが並べ替えた結果が確定した時点で「更新日時の降順、42 ファイル」のように伝える。一覧全体を live region にすると、スクロールや watch のたびに読み上げが割り込む。キーボードとスクリーンリーダーで、操作したボタンにフォーカスが残り、完了だけが一度読まれることを確認する。

### watch で触っていないファイルのフォーカスを守る

[dynamic-sort](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-behaviors/dynamic-sort/guide.md) が扱う DOM の並べ替えを、folio の部分更新にも応用できる。[render()](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/app.js) は更新対象外の section を再利用する一方、いったん `view.replaceChildren()` で切り離し、左のボタンも作り直す。

Chromium で Markdown の watch を有効にし、`b.md` の折りたたみボタンにフォーカスしてから `a.md` を外部更新した。ファイル順は変わらず、更新後も元のボタンは DOM に残っていたが、`document.activeElement` は `body` に移っていた。キーボードで操作中に別のファイルが保存されるだけで、操作の続きが難しくなる。

まず順序が同じ場合は更新された section だけを置換する。[watch のブラウザテスト](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/tests/reload.py) に上の手順を加え、更新日時順で入れ替わる場合もフォーカスと読んでいた行を確認する。移動が必要なら `moveBefore` が使える環境では接続を保ったまま移動し、未対応なら通常の挿入後にパスと操作の種類からフォーカスを復元する。更新中に入力欄へ移った利用者からフォーカスを奪わないこと。

一覧ボタンは現在 `jump(i)` に生成時の添字を閉じ込めている。再利用するなら移動後の添字で動くようにし、Enter で正しいファイルへ飛ぶことも試す。grep 条件や内容が変わる通常の再検索では、パスだけを根拠に古い本文を再利用できない。

## 2. 性能はどこから調べるか

[tests/measure.py](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/tests/measure.py) を Linux、Chromium 156.0.8078.79、1280 × 720 で実行した。`^func ` の前 1 行、後 2 行から後 1 行へ変更したときの 5 回の中央値。

| ファイル数 | HTTP | 応答終了から JSON 処理・DOM 更新・同期レイアウトまで | 応答本文のバイト数 | 表示行数 |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 21.3 ms | 59.5 ms | 92,031 | 3,000 |
| 200 | 16.7 ms | 39.3 ms | 112,032 | 3,000 |

同じ表示行数で、応答が小さい 1 ファイルの方がブラウザ側の時間は長かった。ファイル単位で処理を分けるだけでは、このケースには効かない。計測は入力の debounce とペイントを含まない。59.5 ms が単一の長いタスクだったか、入力から次の描画までどれほど待ったか、INP がどう変わるかはこの数値から判断できない。

### 3 万行の全文表示に戻すときに長いフレームが発生した

[identify-heavy-scripts](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/performance/identify-heavy-scripts/guide.md) に沿って、同じ環境で `PerformanceObserver` の `long-animation-frame` を記録した。上のテストとは別に、Python の `("func X\n" + "// text\n" * 99) * 300` を書いた `demo.go` だけを開き、前後 2 行で `^func ` を検索してから検索欄を空にする操作を 3 回繰り返した。

1,498 行から 30,000 行に戻す際の最長フレームは順に **318.7、238.8、291.8 ms** で、各フレームの `blockingDuration` は 268.3、187.3、241.4 ms だった。3 回とも描画の遅れが見られた。これだけでは処理のどこを分割すべきかは決まらない。以下の 2 案を別々に試し、入力への応答と全文表示までの時間を比較したい。

### まず既存の描画省略が効く範囲を確認する

[defer-rendering-heavy-content](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/performance/defer-rendering-heavy-content/guide.md) は画面外の重い部分に `content-visibility: auto` と推定サイズを使い、初期表示部分を対象から外すよう勧めている。folio には既に次の仕組みがある。

- [app.js](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/app.js) は追加ページ、または `Count` の合計が 1,500 を超えるとファイル単位で遅延描画を指定する。検索後に実際に表示する行数とは限らない。
- [reader.js](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/reader.js) は 256 行を超える場合に 128 行ずつまとめる。[style.css](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/style.css) は折り返しなしの表示や折りたたみを除外している。未対応ブラウザでは通常の描画になる。

先頭や復元先も対象になり得る。最初に見える section と復元先の行を含むブロックだけ除外する案を現状と比較する。1 ファイルが巨大な場合はその内部の画面外ブロックまで全部除外しない。各行の高さを毎回読み取るとレイアウトを強制しかねない。Tab での境界越え、ページ内検索、範囲コピー、拡大、折りたたみ解除後の位置ずれも確認する。

### 行の生成で入力が止まる場合だけ処理を分ける

描画を省略しても行や `mark` の DOM 生成は残る。[break-up-long-tasks](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/performance/break-up-long-tasks/guide.md) は処理時間を見ながらループ途中で `scheduler.yield()` を使い、ブラウザに制御を返す方法を示している。

1. DevTools の Performance で、長い 1 ファイルを検索しながら続けて入力する。行生成、マッチ収集、レイアウトのどこで操作が待たされるかを特定する。
2. 行生成が支配的ならファイル内のループで経過時間を見て中断する。短い処理は同期のままにする。`globalThis.scheduler?.yield` がなければ `setTimeout(resolve, 0)` を使った Promise で代替する。
3. 新しい結果は切り離した `DocumentFragment` に組み立てる。再開時と差し替え直前にリクエストの世代と中断状態を調べ、古い検索結果を捨てる。折りたたみ状態は差し替え時点のものを使う。旧結果と新結果が同時に存在するのでピークメモリも測る。

現行の計測は `#view` の最初の子要素変更を観測して終了する。段階的に DOM を更新する実験では途中で計測が終わってしまう。最終行の追加と位置復元後に完了を記録し、3,000 行の検査を維持する。総時間に加え、連続入力から次の描画までの待ち時間と最長タスクを比較する。watch と検索の競合で古い結果に戻らないことも採用条件にする。

## 3. 今は保留するもの

| ガイド | folio で保留する理由と再検討の条件 |
| --- | --- |
| [declarative-dialog-popover-control](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-behaviors/declarative-dialog-popover-control/guide.md) | 静的スキャンの指摘は [メッセージを閉じる](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/app.js#L38) と [再読込のキャンセル](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/live.js#L34) の 2 件。どちらも `commandfor` と `command="close"` にできるが、互換性のため `HTMLButtonElement.prototype` に `commandForElement` がないときは既存処理が必要。対象ブラウザを整理した時に検討する。内容の準備や再読込処理を伴うボタンは対象外。 |
| [highlight-text-ranges](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-behaviors/highlight-text-ranges/guide.md) | CSS Custom Highlight API は本文の DOM を分割せずに範囲を着色できる。一方で現在は [検索移動と復元](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/position.js) が `mark` 要素を使う。多数の Range のメモリも要計測。マッチが多い場合の計測で `mark` 生成が支配的なら、サーバーが分割した文字列から UTF-16 の位置を求め、現在の一致と一般の一致を別管理する。`CSS.highlights` または `Highlight` がなければ `mark` を維持する。絵文字・タブ・コピー・折りたたみをまたぐ n/N と再検索時の古い範囲の破棄を試す。 |
| [search-hidden-content](https://github.com/GoogleChrome/modern-web-guidance-src/blob/c51a67c728c91a5ae30a541af1c99cfc36ed8673/guides/ui-behaviors/search-hidden-content/guide.md) | `hidden="until-found"` と `beforematch` でブラウザ内検索から自動展開できるが、明示的に閉じた状態を保つ方針と衝突する。[折りたたみの CSS](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/style.css) も見直す必要があり、サーバーから未取得の行は検索できない。検索時だけ一時展開したいという要件が出るまでは通常の開閉を維持する。 |

## 調査の再現

リポジトリ直下で実行する。`retrieve` の引数は各リンクのガイド名に差し替えられる。

```sh
npx -y modern-web-guidance@1.0.5 legacy-scan web
npx -y modern-web-guidance@1.0.5 search "break up long tasks"
npx -y modern-web-guidance@1.0.5 retrieve break-up-long-tasks
python3 tests/measure.py
```

静的スキャンの対象は判定ルールのある 38 ガイド（全体の約 20%）。指摘は上記の閉じる操作 2 件のみ。[探索のキャンセル](https://github.com/podhmo/folio/blob/995b0317b0cdf0bd2a18ccf6b6700069be1fffda/web/app.js#L71) も同様の操作だが検出されなかった。優先度の高い案は個別ガイドとコードの照合から得た。今回の実測は Chromium に限る。Firefox・Safari と支援技術での動作、各案の改善幅は未検証。
