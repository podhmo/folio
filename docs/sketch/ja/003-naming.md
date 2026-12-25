# 003 folio の改名候補

対象は main の `4c45c2b`。機能がある程度固まった段階で、リポジトリ名・CLI 名・ツール名を同じ名前に統一する案を検討する。改名そのものはまだ行わない。外部同名プロジェクトの調査は 2026-12-25 時点の簡易なもので、商標調査ではない。

## 結論

第一候補は **orihon**、英語圏への説明しやすさを優先するなら **fanfold**、抜粋をつなぐ文学性を優先するなら **cento** としたい。連続性だけを最優先するなら **rotulus** も有力だが、綴りと発音の障壁が高い。

| 順位 | 候補 | 短評 |
|---:|---|---|
| 1 | **orihon** | 折本。複数の紙を長い一枚に貼り合わせ、蛇腹に折った書物形式。ファイル境界を残した連続閲覧に最も近い。6 文字で打ちやすい。 |
| 2 | **fanfold** | 連続印刷用紙。ページの孔目と折り目を残しながら連続して送られる。英語として説明しやすいが、物理メディアの印象が強い。 |
| 3 | **cento** | 他作品の行や節を集めて作る詩。grep 抜粋にはよく合う。全文表示の説明としてはやや寄り道。 |
| 4 | **rotulus** | 複数の素材をつないだ縦読み巻物。連続性は最も正確だが、日本人にも英語圏にも即座には伝わりにくい。 |

今すぐ改名するかは別の判断。`folio` は書物の葉・ページ・判型を示す言葉として悪くない一方、「複数ファイルを一続きに読む」構造までは表していない。公開範囲がまだ GitHub Release とソースアーカイブ中心なら、利用者が増える前の今が改名コストの低い時期ではある。

## 1. 名前に載せたい性質

[AGENTS.md](../../../AGENTS.md) の目的は「未知のファイル群を条件変更しながら連続して読めること」。ここから、名前が表したい性質を次の順で考える。

1. **連続性**　複数ファイルを境界ごと一つの読書面として扱う。
2. **動的な絞り込み**　パス、grep、前後行、Git 状態、除外条件を閲覧中に変えられる。
3. **原文への帰属**　抜粋表示でもコピーとエディタ移動は元ファイルの行を指す。
4. **未知の対象の探索**　最初に仕様や索引を知らなくても読み始められる。

一方、次の用途は名前から連想させたくない。

- 差分ビューア。Git 変更集合はあるが、行差分の表示ではない。
- AI による要約。表示するのは原文で、要約しない。
- 静的サイトや電子書籍の生成。ローカル閲覧用の一時サーバーであり、出版ツールではない。
- 単なる端末 pager。ブラウザ UI を起動する CLI だが、`less` 系の代替とは限らない。

## 2. 命名要件

リポジトリ名・コマンド名・ツール名は同じ小文字 ASCII を使う前提で考える。

- 4〜8 文字程度を目安に短く、ハイフンや数字を避ける。
- 聞いた名前をそのまま綴れ、シェルで打ちやすい。
- コードでも Markdown でも画像混入でも破綻しない一般的な名前にする。
- 既存の読書ツール、開発ツール、AI エージェント基盤と強く衝突しない。
- 機能拡張で Markdown リンク、Git 連携、画像表示が増えても意味が残る。

Go 製なので `go install github.com/podhmo/<name>@latest` のモジュールパスがそのまま配布名になる。npm や PyPI の名前空間は必須ではないが、将来 Homebrew やパッケージ配布を考えると同名 CLI の有無は重要。

## 3. 方向性の比較

| 方向 | 例 | 強み | 弱み |
|---|---|---|---|
| 連続した紙・巻物 | orihon、fanfold、rotulus | 全文表示でも grep 表示でも成り立つ。境界を残す連続閲覧を直接表せる。 | 書物・印刷メタファーから外れられない。 |
| 抜粋の継ぎ合わせ | cento、catena、patchwork、interleave | grep の一致区間と文脈を集める性質に合う。 | 全文表示や画像閲覧では比喩が薄れる。要約ツールや結合ツールに見える。 |
| 読む行為 | peruse、riffle、scan | 何をするツールか即座に分かる。 | 差別化できず、既存の reader / viewer と衝突しやすい。 |
| 探索と横断 | throughline、traverse、forage、surveyor | 未知のファイル群を調べる用途に合う。 | 連続閲覧や原文帰属が見えない。AI コード探索ツールと混ざりやすい。 |

現状のコアは「探索」よりも、探索条件を変えながら **同じ読書面に留まる** ことにある。このため連続した紙・巻物の方向を優先した。抜粋の継ぎ合わせは副次的な意味として説明に使える。

## 4. 候補の比較

評価は ◎ > ○ > △ > ×。衝突調査は同名の著名性と CLI として混同しやすさを重視した。同名リポジトリがゼロであることは要件にしない。

| 候補 | 意味と適合性 | CLI | 主な衝突・懸念 | 評価 |
|---|---|---:|---|---:|
| **orihon** | 折本。長くつないだ紙を蛇腹に折った書物。ファイルをページとして残し、全体を一続きに読む構図に合う。 | 6 | npm に小規模な地図ライブラリ `orihon` がある。CLI ではない。国際的には意味が分からない。 | ◎ |
| **fanfold** | 連続印刷用紙。ページ孔目と交互の折り目を持つ。連続供給と折り畳みの両方を表す。 | 7 | Resolume 用の視覚プラグイン、Fanfold AI。直接的な読書 CLI は見つからなかった。 npm・PyPI の裸名は空いていた。 | ◎ |
| **cento** | 他作品の行や節から作る collage poem。grep 抜粋の連結に合う。 | 5 | PyPI `cento` はバイナリ exploit payload 組立てライブラリ。nProbe Cento。CentOS に綴りが近い。 | ○ |
| **rotulus** | 巻物。複数の writing support を縫い合わせ・貼り合わせた連続した書物。 | 7 | npm `rotulus`、GTK4 scrollback の小規模プロジェクト。ラテン語で説明が必要。 | ○ |
| **zfold** | fanfold paper の別名 z-fold paper から。短く、折り畳みを表す。 | 5 | PyPI `zfold` は Django コード生成器。紙の連続性は名前だけでは伝わらない。 | △ |
| **peruse** | 精読する。機能を直接説明できる。 | 6 | Parquet/CSV/DuckDB viewer、Markdown/code viewer など直接近い viewer が複数ある。 | △ |
| **catena** | 引用や注釈の連鎖。抜粋列に合う。 | 6 | 現在も更新されている Catena CLI があり、`catena` コマンドを配布している。 | △ |
| **throughline** | 複数の箇所を貫く筋。grep で共通項を追う印象。 | 11 | AI context / memory / requirements 系で同名が多く、長い。 | × |
| **quire** | 折り帖。folio に近い書物用語。 | 5 | Getty の Quire publishing framework と CLI が存在する。 | × |
| **patchwork** | 断片の継ぎ合わせ。 | 9 | patched.codes の大規模な AI workflow automation CLI。 | × |
| **passage** | 文章の一節と通行の両義。 | 7 | age ベース password manager `passage` が有名。 | × |
| **interleave** | 交互に挟み込む。 | 10 | byte interleave utility、QA CLI。交互配置は folio のファイル順連結とは少し違う。 | × |
| **braid** | 複数筋を編み込む。 | 5 | repo-local issue tracker、agent orchestration など同名 CLI が増えている。 | × |

## 5. 上位候補の詳細

### orihon

[Getty AAT](https://www.getty.edu/research/vocabularies/aat/300455819) は orihon を「長い一枚の紙を concertina 状に折った日本の書物」と説明している。[JAANUS](https://projects.mcah.columbia.edu/jaanus/record/orihon) は、複数の紙を長い帯状に貼り合わせてから accordion fashion に折る形式と説明している。

この構造は folio の表示モデルに近い。

- ファイルは独立したページだが、閲覧面は一枚に連なる。
- ファイル見出しと折りたたみが「折り目」に対応する。
- grep 結果や省略区間も、原本を切り離さずに畳んだ状態として説明できる。
- 日本語圏では「折本」から意味を推測できる。英語圏では説明が必要だが、書物形式を示す固有名詞として一貫して使える。

```sh
orihon ./internal/search
orihon --no-browser --port 8080 .
rg --files | orihon -
```

懸念は既存語として日本語以外では無意味に近いことと、npm に [Orihon Maps](https://github.com/whahedev/orihon) があること。ただしこれはブラウザ地図ライブラリで、ローカル閲覧 CLI とは領域が離れている。Go モジュールは `github.com/podhmo/orihon` として独立できる。

### fanfold

[Collins](https://www.collinsdictionary.com/dictionary/english/fanfold-paper) は fanfold paper を「一定間隔で孔目のある連続用紙」、[Computer Hope](https://www.computerhope.com/jargon/f/ffpaper.htm) は continuous feed paper / z-fold paper の別名と説明している。

- 「ページごとの区切れ」と「連続した送り」が一語に入っている。
- `fold` を含むので、ファイル折りたたみや省略区間とも自然に結び付く。
- orihon より英語の説明がしやすく、紙の書物というより計算機出力に近い。

```text
fanfold reads local files as one continuous sheet, without losing their original boundaries.
```

懸念はドットマトリクス印刷の時代を連想させること。ただしツールの plain text・キーボード操作・ローカルサーバーという性格とは矛盾しない。2026-12-25 時点で npm と PyPI の裸名 `fanfold` は見つからなかったが、CLI の占有を保証するものではない。

### cento

[Academy of American Poets](https://poets.org/glossary/cento) は cento を「他の詩人の行だけで構成される collage poem」、[Poetry Foundation](https://www.poetryfoundation.org/education/glossary/cento) は「他の著者の verse や passage を collage した文学作品」と説明している。

grep で一致行と前後文脈だけを抜き出して連ねる表示には非常に合う。5 文字で短く、発音も比較的簡単。一方で全文表示は抜粋ではないため、名前が主要機能の半分だけを強調する。また PyPI の `cento` はバイナリ exploit payload を「borrowed fragments」から組み立てるツールで、命名の根拠まで近い。悪用用途という意味ではなく、同じ比喩を先に使われている点が弱み。

### rotulus

[Medieval Scrolls at Harvard](https://medievalscrolls.fas.harvard.edu/intro/) は scroll / rotulus を「複数の素材を glue、thread、thong でつないだ巻物」と説明し、多くの中世 scroll は縦方向に一続きの column を読むとしている。[University of Hamburg](https://www.csmc.uni-hamburg.de/profiling-guide/types/scroll.html) も複数の folio を stitch / glue して作る形式を説明している。

連続した原文面という意味では最も正確。一方、ラテン語形を知らない利用者には意味も発音も伝わらない。npm に同名パッケージがあり、GTK4 scrollback プロジェクトも同じ比喩で `rotulus` を使っている。候補としては残るが、第一候補にはしにくい。

## 6. 却下候補から分かったこと

読書行為を直接表す語は衝突が多い。`peruse` はデータファイル viewer と Markdown/code viewer、`carrel` は Markdown reader / document indexing / web reader、`riffle` は Markdown vault / web agent / log tail に使われている。汎用な reader 系の語を選んでも検索性と差別化は改善しにくい。

探索・横断を表す語は AI コード探索や context 管理と衝突しやすい。`throughline` は AI session memory、`traverse` は repository analysis、`braid` は agent workflow、`tessera` は agent workspace に使われている。folio は AI ツールではないので、この領域の語は避けた方が誤解が少ない。

書物語でも `quire` は Getty の publishing framework、`passage` は password manager、`patchwork` は AI workflow framework が強い。比較的空いているのは、やや特殊な書物形式を指す `orihon` と、印刷用紙を指す `fanfold` だった。

## 7. folio を残す場合の評価

`folio` を残す利点は次の通り。

- 既に v0.1.0 を公開済みで、リンク・記録・試用手順が一致している。
- ファイルを単独のページとして扱い、表示面を連結する点と最低限矛盾しない。
- 短く、綴りやすく、発音も安定している。

弱さは次の通り。

- folio は単独の葉やページ、判型の印象が強く、「つないで読む」構造が出ない。
- 一般的すぎて検索性は高くない。ソフトウェア以外の用語としても広い。
- 画像プレビューや監視など機能が増えるほど、ページビューアという印象だけでは狭い。

つまり `folio` は間違いではないが、機能の芯を説明する名前ではない。改名するなら「単ページ」より「連結された長い支持体」へ移すのが自然。

## 8. 改名時に揺れる箇所

実際に改名する場合、単純な文字列置換だけでは済まない。

| 箇所 | 現在 | 改名時の判断 |
|---|---|---|
| リポジトリ / Go module | `github.com/podhmo/folio` | GitHub rename の redirect に頼らず go.mod を更新する。 |
| コマンド | `folio` | `go install` で入る binary 名が変わる。README の全例を更新する。 |
| 環境変数 | `FOLIO_RELOAD_TOKEN` | 新環境変数名にし、少なくとも 1 リリースは旧名も受け付けるか決める。 |
| HTTP ヘッダー | `X-Folio` | 新名前に変える。ローカル UI 内部の互換は不要か判断する。 |
| キャッシュ | `~/.cache/folio/thumbnails` など | 新ディレクトリへ移すか、旧キャッシュを読むか決める。 |
| 画面・文書 | UI タイトル、README、DESIGN、manual testing | 「旧 folio」への言及を残す範囲を決める。 |
| release | v0.1.0 | 改名後は v0.2.0 以降とし、v0.1.x 系は folio として残すのが分かりやすい。 |

## 9. 決め方の提案

1. まず「連続した紙・巻物」の方向でよいか決める。書物比喩自体を捨てたいなら、このレポートの上位候補ではなく探索系の別候補を作り直す。
2. `orihon` と `fanfold` のどちらに重心を置くか決める。日本語の含蓄と短さなら `orihon`、英語での説明しやすさと一般語としての意味の通りやすさなら `fanfold`。
3. 採用前に、主要 OS の一般的な環境で `command -v <name>`、GitHub 検索、Go module proxy、Homebrew、重複する商標・サービス名を再確認する。
4. 採用後はリポジトリ rename、go.mod、README、環境変数、キャッシュ、HTTP ヘッダーを一連の変更として扱う。ドキュメントだけ先に変えない。

個人的な暫定案は **orihon**。`folio` の書物性を捨てずに、単独のページから「貼り合わせて連続に読む形式」へ意味を進められるため。
