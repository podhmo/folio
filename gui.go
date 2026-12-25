package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/podhmo/folio/internal/search"
)

// reader is the state of a native window. Fields other than signals belong to
// the main thread. Searches run on goroutines and post their results back.
type reader struct {
	app *app
	c   *ui.Context
	st  *editor.State

	filter, grep, watch     *ui.Signal[string]
	regex, exact, wrap      *ui.Signal[bool]
	before, after           *ui.Signal[float64]
	noSidebar, textOnly     *ui.Signal[bool]
	help                    *ui.Signal[bool]
	count, notice, hitLabel *ui.Signal[string]
	warnings                *ui.Signal[[]string]
	more                    *ui.Signal[bool]
	version                 *ui.Signal[int] // bumped when page changes
	sidebar                 *ui.Signal[float32]

	view, gutter           ui.Element
	filterInput, grepInput ui.Element

	page    *page
	folded  map[string]bool
	opened  map[string]opening
	docs    []search.Document
	query   query
	next    *query
	checked int
	hit     int // index in page.hits, or -1

	timer   func()
	cancel  context.CancelFunc
	serial  int
	unwatch context.CancelFunc
	pending map[string]bool
	busy    bool
	settle  func() // runs once after the next layout
}

func newReader(a *app) *reader {
	r := &reader{
		app:    a,
		filter: ui.NewSignal(""), grep: ui.NewSignal(""), watch: ui.NewSignal(""),
		regex: ui.NewSignal(true), exact: ui.NewSignal(false), wrap: ui.NewSignal(true),
		before: ui.NewSignal(2.0), after: ui.NewSignal(2.0),
		noSidebar: ui.NewSignal(false), textOnly: ui.NewSignal(false), help: ui.NewSignal(false),
		count: ui.NewSignal(""), notice: ui.NewSignal(""), hitLabel: ui.NewSignal("0 件"),
		warnings: ui.NewSignalFunc([]string(nil), slices.Equal),
		more:     ui.NewSignal(false), version: ui.NewSignal(0),
		sidebar: ui.NewSignal[float32](250),
		folded:  map[string]bool{}, opened: map[string]opening{}, pending: map[string]bool{},
		hit:  -1,
		page: buildPage(nil, nil, nil),
	}
	buf := editor.NewBuffer("")
	buf.SetLanguage(&editor.Language{Name: "folio", Tokenizer: editor.HighlighterFunc(
		func(editor.Snapshot, func()) editor.Highlighter {
			return &highlighter{page: func() *page { return r.page }}
		})})
	r.st = &editor.State{
		Buffer: buf, ReadOnly: true, SoftWrap: true, Label: "本文", Whitespace: editor.WhitespaceNone,
		LineNumbers: editor.LineNumbersOff, NoFolding: true, NoStickyScroll: true, NoIndentGuides: true,
		WrapIndent: editor.WrapIndentNone, TabSize: 4, ScrollMargin: 3,
		// Single-letter keys keep working while a Japanese input method is on.
		NoInputMethod: true,
		OnInput:       r.input,
	}
	return r
}

func runGUI(a *app) error {
	r := newReader(a)
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: "folio — " + filepath.Base(a.root.Name()), Width: 1280, Height: 800,
			Content: ui.View(r.show),
		})
	})
	return mygo.App.Run()
}

// ---- Loading

func (r *reader) request() query {
	return query{
		Filter: r.filter.Peek(), Grep: r.grep.Peek(), Regex: r.regex.Peek(), Case: r.exact.Peek(),
		Before: int(r.before.Peek()), After: int(r.after.Peek()),
	}
}

func (r *reader) update(delay time.Duration) { r.load(delay, r.request()) }

// load replaces the page with the result of q, or extends it when q continues
// the previous result. Only the latest call may change the page.
func (r *reader) load(delay time.Duration, q query) {
	if r.timer != nil {
		r.timer()
	}
	if r.cancel != nil {
		r.cancel()
	}
	r.serial++
	r.busy = true
	id := r.serial
	run := func() {
		ctx, cancel := context.WithCancel(context.Background())
		r.cancel = cancel
		r.count.Set("読込中…")
		go func() {
			res, err := r.app.view(ctx, q)
			r.c.Post(func() {
				if id != r.serial {
					return
				}
				r.busy = false
				if err != nil {
					r.notice.Set(err.Error())
					r.count.Set("直前の結果")
				} else {
					r.accept(q, res)
				}
				r.reload(nil)
			})
		}()
	}
	if delay == 0 {
		run()
		return
	}
	r.timer = r.c.After(delay, run)
}

func (r *reader) accept(q query, res result) {
	docs := res.Docs
	warnings := res.Warnings
	if q.Reload != nil {
		for i, d := range docs {
			if d.Reuse {
				j := slices.IndexFunc(r.docs, func(old search.Document) bool { return old.Path == d.Path })
				if j < 0 {
					r.update(0)
					return
				}
				docs[i] = r.docs[j]
			}
		}
	}
	if q.Offset != 0 || q.Resume != nil {
		old := slices.Clone(r.docs)
		if q.Resume != nil && len(docs) > 0 {
			last := &old[len(old)-1]
			joined := *last
			joined.Hits += docs[0].Hits
			joined.Chunks = mergeChunks(last.Chunks, docs[0].Chunks)
			joined.Marks = map[int][]string{}
			for _, m := range []map[int][]string{last.Marks, docs[0].Marks} {
				for n, parts := range m {
					joined.Marks[n] = parts
				}
			}
			*last = joined
			docs = docs[1:]
		}
		docs = append(old, docs...)
		warnings = append(slices.Clone(r.warnings.Peek()), warnings...)
	} else {
		r.checked = 0
	}
	r.checked += res.Checked
	r.next = nil
	if res.Next != 0 || res.Resume != nil {
		next := q
		next.Offset, next.Resume, next.Generation = res.Next, res.Resume, res.Generation
		next.Refresh, next.Reload = false, nil
		r.next = &next
	}
	q.Reload, q.Refresh = nil, false
	resubscribe := r.query.Filter != q.Filter
	r.query, r.docs = q, docs
	r.count.Set(fmt.Sprintf("%d 表示 / %d 候補", len(docs), res.Total))
	r.warnings.Set(warnings)
	r.more.Set(r.next != nil)
	notice := ""
	if res.Limit != "" {
		notice = fmt.Sprintf("今回の上限 %s　確認済み %d / %d", res.Limit, r.checked, res.Total)
	}
	r.notice.Set(notice)
	r.render()
	if resubscribe {
		r.subscribe()
	}
}

// reload rereads changed files and keeps the others as they are.
func (r *reader) reload(paths []string) {
	for _, p := range paths {
		r.pending[p] = true
	}
	if r.busy || len(r.pending) == 0 {
		return
	}
	plan := &reloadPlan{Through: -1}
	for p := range r.pending {
		plan.Paths = append(plan.Paths, p)
	}
	clear(r.pending)
	for _, d := range r.docs {
		plan.Keep = append(plan.Keep, d.Path)
	}
	if r.next != nil {
		plan.Through, plan.Tail = r.next.Offset, r.next.Resume
	}
	q := r.request()
	if q.Filter == r.query.Filter && q.Grep == r.query.Grep && q.Regex == r.query.Regex && q.Case == r.query.Case &&
		q.Before == r.query.Before && q.After == r.query.After {
		q.Reload = plan
	}
	q.Refresh = true
	r.load(0, q)
}

func (r *reader) subscribe() {
	if r.unwatch != nil {
		r.unwatch()
		r.unwatch = nil
	}
	if r.watch.Peek() == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.unwatch = cancel
	req := eventRequest{Filter: r.query.Filter, Watch: r.watch.Peek()}
	fail := func(text string) {
		r.c.Post(func() {
			if ctx.Err() == nil {
				r.c.Toast(text)
				r.watch.Set("")
			}
		})
	}
	go func() {
		err := r.app.follow(ctx, req, func(v any) bool {
			switch m := v.(type) {
			case map[string]string:
				fail(m["error"])
			case map[string]any:
				paths := m["paths"].([]string)
				r.c.Post(func() {
					if ctx.Err() == nil {
						r.reload(paths)
					}
				})
			}
			return ctx.Err() == nil
		})
		if err != nil {
			fail(err.Error())
		}
	}()
}

// ---- Page

// spot is a source position that survives a rebuild of the page.
type spot struct {
	path string
	line int
	dy   float64 // distance from the top of the window
}

func (r *reader) spotAt(row int) (spot, bool) {
	if row < 0 || row >= len(r.page.rows) || r.page.rows[row].doc < 0 {
		return spot{}, false
	}
	at := r.page.rows[row]
	return spot{r.page.docs[at.doc].Path, at.line, r.textTop(row) - r.st.ScrollY()}, true
}

// textTop returns where the text of a row starts, below the blocks above it.
func (r *reader) textTop(row int) float64 {
	top := r.st.LineTop(row)
	for _, b := range r.page.blocksAt(row) {
		if !b.below {
			top += b.height()
		}
	}
	return top
}

// render rebuilds the page around the line at the top of the window.
func (r *reader) render() {
	first, last := r.st.VisibleLines()
	row := first
	for row < last && r.textTop(row) < r.st.ScrollY() {
		row++
	}
	top, scrolled := r.spotAt(row)
	scrolled = scrolled && r.st.ScrollY() > 0
	cursor, placed := r.spotAt(r.st.CursorPos().Line)
	hit := spot{line: -1}
	if r.hit >= 0 {
		hit, _ = r.spotAt(r.page.hits[r.hit].row)
	}

	r.page = buildPage(r.docs, r.folded, r.opened)
	r.st.Buffer.Reset(r.page.text)
	r.hit = slices.IndexFunc(r.page.hits, func(h pageHit) bool {
		at := r.page.rows[h.row]
		return r.page.docs[at.doc].Path == hit.path && at.line == hit.line
	})
	r.st.SetBlocks(r.blocks())
	r.paint()
	if placed {
		if row := r.page.nearest(cursor.path, cursor.line); row >= 0 {
			r.st.SetSelections(caret(r.page.starts[row]))
		}
	}
	place := func() {
		y := 0.0
		if scrolled {
			if row := r.page.nearest(top.path, top.line); row >= 0 {
				y = max(0, r.textTop(row)-top.dy)
			}
		}
		r.st.SetScrollY(y)
	}
	// The editor only counts the new blocks in its heights once it has been laid
	// out, so the first position is a guess that settle corrects a frame later.
	place()
	r.settle = place
	r.version.Update(func(n int) int { return n + 1 })
}

func caret(offset int) editor.Selection { return editor.Selection{Anchor: offset, Head: offset} }

// paint highlights the matches of grep.
func (r *reader) paint() {
	all := make([]editor.TextBackground, len(r.page.hits))
	for i, h := range r.page.hits {
		color := s.LightDark(s.RGB(255, 225, 130), s.RGB(105, 80, 10))
		if i == r.hit {
			color = s.LightDark(s.RGB(255, 165, 50), s.RGB(180, 100, 0))
		}
		at := r.page.starts[h.row]
		all[i] = editor.TextBackground{Start: at + h.start, End: at + h.end, Color: color}
	}
	r.st.TextBackgrounds = all
	r.st.Refresh()
	label := fmt.Sprintf("%d 件", len(all))
	if r.hit >= 0 {
		label = fmt.Sprintf("%d/%d", r.hit+1, len(all))
	}
	r.hitLabel.Set(label)
}

func (r *reader) blocks() []editor.Block {
	var out []editor.Block
	for _, b := range r.page.blocks {
		d := r.page.docs[b.doc]
		block := editor.Block{Line: b.row, Above: !b.below, Interactive: true, Height: float32(b.height())}
		if b.heading {
			block.Label = d.Path
			block.Content = func(e ui.Element, _ editor.Block) { r.heading(e, d) }
		} else {
			block.Label = fmt.Sprintf("%d 行省略", b.end-b.start)
			block.Content = func(e ui.Element, _ editor.Block) {
				e.Style(s.Height(gapHeight), s.Direction(s.Horizontal), s.Align(s.Center), s.PaddingX(8),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
					OnClick(func() { r.expand(d, b.start, b.end) }).
					Children(func() {
						ui.Textf("⋯ %d 行省略　%d–%d", b.end-b.start, b.start+1, b.end).
							Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
			}
		}
		out = append(out, block)
	}
	return out
}

func (r *reader) heading(e ui.Element, d search.Document) {
	arrow := "▾"
	if r.folded[d.Path] {
		arrow = "▸"
	}
	detail := ""
	switch {
	case d.BinaryBytes > 0:
		arrow, detail = "", fmt.Sprintf("バイナリ %d バイト", d.BinaryBytes)
	case d.Hits > 0:
		detail = fmt.Sprintf("%d 件", d.Hits)
	}
	e.Style(s.Height(headingHeight), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingX(8),
		s.Background(s.Palette.Surface), s.Cursor(s.CursorPointer)).
		OnClick(func() { r.toggle(d.Path) }).
		Children(func() {
			ui.Text(arrow).Style(s.Width(12), s.TextColor(s.Palette.TextMuted))
			ui.Text(d.Path).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
}

func (r *reader) toggle(path string) {
	r.folded[path] = !r.folded[path]
	r.render()
}

// expand opens up to 2,000 omitted lines.
func (r *reader) expand(d search.Document, start, end int) {
	req := readRequest{Path: d.Path, Version: d.Version, Start: start, End: min(end, start+2000)}
	go func() {
		chunk, err := r.app.readRange(req)
		r.c.Post(func() {
			if err != nil {
				r.c.Toast(err.Error())
				return
			}
			o := r.opened[d.Path]
			if o.version != d.Version {
				o = opening{version: d.Version}
			}
			o.chunks = mergeChunks(o.chunks, []search.Chunk{chunk})
			r.opened[d.Path] = o
			r.render()
		})
	}()
}

// ---- Movement and copying

// headingTop returns where the heading of a document starts.
func (r *reader) headingTop(doc int) float64 {
	b := r.page.blocks[r.page.headings[doc]]
	top := r.st.LineTop(b.row)
	if b.below {
		top = r.st.LineTop(b.row + 1)
	}
	at := r.page.blocksAt(b.row)
	if b.below {
		slices.Reverse(at)
	}
	for _, other := range at {
		switch {
		case other.below != b.below:
		case b.below:
			top -= other.height()
			if other == b {
				return top
			}
		case other == b:
			return top
		default:
			top += other.height()
		}
	}
	return top
}

// document returns the file at the top of the window.
func (r *reader) document() int {
	y := r.st.ScrollY() + 1
	return sort.Search(len(r.page.docs), func(i int) bool { return r.headingTop(i) > y }) - 1
}

func (r *reader) jump(doc int) {
	if doc < 0 || doc >= len(r.page.docs) {
		return
	}
	if row := r.page.first[doc]; row >= 0 {
		r.st.SetSelections(caret(r.page.starts[row]))
	}
	r.st.SetScrollY(r.headingTop(doc))
}

func (r *reader) match(delta int) {
	n := len(r.page.hits)
	if n == 0 {
		return
	}
	if r.hit < 0 && delta < 0 {
		r.hit = 0
	}
	r.hit = (r.hit + delta + n) % n
	h := r.page.hits[r.hit]
	r.paint()
	r.st.GoTo(editor.Pos{Line: h.row, Col: h.start})
}

// selection returns the selected source, or the whole current line.
func (r *reader) selection() []excerpt {
	sel := r.st.Selection()
	if !sel.Empty() {
		return r.page.excerpts(sel.Start(), sel.End())
	}
	row, _ := r.page.at(sel.Head)
	at := r.page.starts[row]
	return r.page.excerpts(at, at+len(r.page.rows[row].text))
}

func (r *reader) copy(mode string) {
	parts := r.selection()
	if len(parts) == 0 {
		return
	}
	text := formatExcerpts(parts, mode)
	if mode == "path" {
		text = parts[0].path
	}
	r.c.WriteClipboard(text)
	r.c.Toast("コピーしました")
}

func (r *reader) launch(command string) {
	parts := r.selection()
	if len(parts) == 0 {
		return
	}
	row, _ := r.page.at(r.st.Cursor())
	cmd, err := r.app.command(action{Path: r.page.docs[r.page.rows[row].doc].Path, Command: command, Line: r.page.rows[row].line + 1})
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		r.c.Toast(err.Error())
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Print(err)
		}
	}()
}

func (r *reader) input(ev editor.InputEvent) bool {
	switch ev.Kind {
	case editor.InputCommand:
		if ev.Text == "copy" && !r.st.Selection().Empty() {
			r.c.WriteClipboard(formatExcerpts(r.selection(), "raw"))
			return true
		}
	case editor.InputKeyDown:
		if ev.Mods == ui.Cmd && ev.Key == ui.KeyC && !r.st.Selection().Empty() {
			r.c.WriteClipboard(formatExcerpts(r.selection(), "raw"))
			return true
		}
		if ev.Key == ui.KeyEscape && r.textOnly.Peek() {
			r.textOnly.Set(false)
			return true
		}
		if ev.Mods&^ui.Shift == 0 {
			return r.key(ev.Key, ev.Mods == ui.Shift, ev.Repeat)
		}
	}
	return false
}

// A read-only editor gets no text input, only keys. The key that types +
// depends on the layout: Shift+= in the US, Shift+; in Japan.
func (r *reader) key(key ui.Key, shift, repeat bool) bool {
	type stroke struct {
		key   ui.Key
		shift bool
	}
	k := map[stroke]string{
		{ui.KeyJ, false}: "j", {ui.KeyK, false}: "k", {ui.KeyJ, true}: "J", {ui.KeyK, true}: "K",
		{ui.KeyN, false}: "n", {ui.KeyN, true}: "N", {ui.KeyF, false}: "f", {ui.KeyG, false}: "g",
		{ui.KeyEqual, true}: "+", {ui.KeySemicolon, true}: "+", {ui.KeyMinus, false}: "-",
		{ui.KeySlash, false}: "/", {ui.KeySlash, true}: "?", {ui.KeyZ, false}: "z", {ui.KeyB, false}: "b",
		{ui.KeyY, false}: "y", {ui.KeyE, false}: "e", {ui.KeyO, false}: "o",
	}[stroke{key, shift}]
	if k == "" || repeat && !strings.Contains("jkJKnN", k) {
		return k != ""
	}
	switch k {
	case "j":
		r.st.SetScrollY(r.st.ScrollY() + 80)
	case "k":
		r.st.SetScrollY(max(0, r.st.ScrollY()-80))
	case "J":
		r.jump(r.document() + 1)
	case "K":
		r.jump(r.document() - 1)
	case "n":
		r.match(1)
	case "N":
		r.match(-1)
	case "+", "-":
		d := map[string]float64{"+": 1, "-": -1}[k]
		r.before.Set(max(0, r.before.Peek()+d))
		r.after.Set(max(0, r.after.Peek()+d))
	case "f", "g":
		r.textOnly.Set(false)
		ui.Flush()
		if k == "f" {
			r.filterInput.Focus()
		} else {
			r.grepInput.Focus()
		}
	case "/":
		r.st.Run(editor.Find)
	case "z":
		r.textOnly.Update(func(on bool) bool { return !on })
	case "b":
		r.noSidebar.Update(func(on bool) bool { return !on })
	case "y":
		r.copy("pos")
	case "e":
		r.launch("edit")
	case "o":
		r.launch("open")
	case "?":
		r.help.Set(true)
	}
	return true
}

// ---- View

var (
	fill  = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	bar   = s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(6, 10), s.Align(s.Center), s.Background(s.Palette.Surface))
	muted = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
)

func (r *reader) show() {
	r.c = ui.Current()
	hidden := func() bool { return r.textOnly.Get() }
	ui.WatchFunc(func() struct{} {
		r.filter.Get()
		r.grep.Get()
		r.before.Get()
		r.after.Get()
		return struct{}{}
	}, func(_, _ struct{}) { r.update(160 * time.Millisecond) }, nil)
	ui.WatchFunc(func() struct{} {
		r.regex.Get()
		r.exact.Get()
		return struct{}{}
	}, func(_, _ struct{}) { r.update(0) }, nil)
	ui.Watch(r.watch.Get, func(_, _ string) { r.subscribe() })
	ui.Watch(r.wrap.Get, func(on, _ bool) {
		r.st.SoftWrap = on
		r.st.Refresh()
	})
	ui.OnCleanup(func() {
		if r.unwatch != nil {
			r.unwatch()
		}
	})
	ui.Column().Style(fill).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Hidden(hidden).Children(r.controls)
		ui.Split(r.sidebar, r.contents, r.body).
			Collapsed(func() bool { return r.noSidebar.Get() || r.textOnly.Get() }).
			Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		ui.Row().Style(bar).Hidden(hidden).Children(r.status)
	})
	ui.Dialog(r.help, func(panel ui.Element) {
		panel.Label("キー操作")
		ui.Text(`f  パス     g  grep     Esc  閲覧に戻る
/  ページ内検索     b  目次を開閉     z  本文のみ
j / k  上下スクロール     J / K  次・前のファイル
n / N  次・前の一致     + / -  前後行を増減
e  エディタ     o  開く     y  位置をコピー
パスは空白で AND、! で除外、^ で先頭、$ で末尾一致。`)
	})
}

func (r *reader) controls() {
	back := func() { r.view.Focus() }
	field := func(in *ui.TextInputElement, ref *ui.Element) {
		in.OnSubmit(back).Style(s.Grow(1)).Ref(ref).OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				back()
				return true
			}
			return false
		})
	}
	ui.Row().Style(bar).Children(func() {
		ui.Text("パス").Style(muted)
		field(ui.TextInput(r.filter).Placeholder("ファイルを絞り込み　例　.go$ !_test.go$"), &r.filterInput)
		ui.SelectNamed(r.watch, []string{"", "md", "all"}, func(v string) string {
			return map[string]string{"": "監視オフ", "md": "監視 · Markdown", "all": "監視 · パス一致"}[v]
		}).Label("ファイル監視")
		ui.Toggle(r.wrap, "折り返し")
		ui.Button("↻").Label("全体を再読み込み").OnClick(func() {
			q := r.request()
			q.Refresh = true
			r.load(0, q)
		})
		ui.Button("?").Label("キー操作").OnClick(func() { r.help.Set(true) })
	})
	ui.Row().Style(bar).Children(func() {
		ui.Text("grep").Style(muted)
		field(ui.TextInput(r.grep).Placeholder("本文を検索　例　^func "), &r.grepInput)
		ui.Toggle(r.regex, ".*").Tooltip("正規表現")
		ui.Toggle(r.exact, "Aa").Tooltip("大文字小文字を区別")
		ui.Text("前").Style(muted)
		ui.NumberInput(r.before, 0, 1000000, 1).Label("前").Style(s.Width(112))
		ui.Text("後").Style(muted)
		ui.NumberInput(r.after, 0, 1000000, 1).Label("後").Style(s.Width(112))
		ui.Text(r.hitLabel).Style(muted)
		ui.Button("↑").Label("前の一致").OnClick(func() { r.match(-1) })
		ui.Button("↓").Label("次の一致").OnClick(func() { r.match(1) })
	})
	ui.Row().Style(bar).Hidden(func() bool { return r.notice.Get() == "" }).Children(func() {
		ui.Text(r.notice).Style(muted, s.Grow(1))
		ui.Button("続きを読み込む").Hidden(func() bool { return !r.more.Get() }).OnClick(func() {
			if r.next != nil {
				r.load(0, *r.next)
			}
		})
	})
}

type entry struct {
	index  int
	path   string
	folded bool
}

func (r *reader) contents() {
	entries := ui.NewMemoFunc(func() []entry {
		r.version.Get()
		var out []entry
		for i, d := range r.page.docs {
			out = append(out, entry{i, d.Path, r.folded[d.Path]})
		}
		return out
	}, slices.Equal)
	current := ui.NewMemo(func() int {
		r.version.Get()
		r.st.ScrollY()
		r.st.VisibleLines()
		return r.document()
	})
	ui.Column().Style(fill).Children(func() {
		ui.Text(r.count).Style(muted, s.Padding(8))
		list := ui.List(entries, func(e entry) string { return e.path }, func(e entry, _ ui.ListRow) {
			name := e.path
			if e.folded {
				name = "▸ " + name
			}
			ui.Text(name).Tooltip(e.path).Style(s.Width(s.Fill), s.Padding(4, 8), s.FontSize(13), s.SingleLine(true),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Background(func() s.Color {
					if current.Get() == e.index {
						return s.Palette.SurfacePressed
					}
					return s.Transparent
				})).OnClick(func() { r.jump(e.index) })
		}).Label("ファイルの目次")
		list.Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		ui.Watch(current.Get, func(i, _ int) {
			if i >= 0 {
				list.ScrollTo(i, 0)
			}
		})
	})
}

func (r *reader) body() {
	ui.Row().Style(fill, s.Align(s.Stretch)).Children(func() {
		r.gutter = ui.Box().Style(s.Width(64), s.NoShrink(true), s.Height(s.Fill), s.Overflow(s.Clip)).Draw(r.numbers).AccessHidden(true)
		r.view = editor.View(r.st).Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
		r.view.AutoFocus()
		// The editor's own menu copies without marking the gaps between excerpts.
		r.view.ContextMenu(func(m *ui.Menu) {
			for _, item := range [][2]string{{"raw", "原文をコピー"}, {"pos", "位置をコピー"}, {"md", "Markdown をコピー"}} {
				m.Item(item[1]).OnClick(func() { r.copy(item[0]) })
			}
			m.Separator()
			m.Item("エディタで開く").OnClick(func() { r.launch("edit") })
		})
	})
	ui.Effect(func() {
		r.version.Get()
		r.st.ScrollY()
		r.st.VisibleLines()
		r.st.CursorPos()
		r.gutter.Repaint()
	})
}

// numbers draws the source line numbers beside the rows in view.
func (r *reader) numbers(p *ui.Painter, box ui.Rect) {
	if fn := r.settle; fn != nil {
		r.settle = nil
		r.c.Post(fn)
	}
	first, last := r.st.VisibleLines()
	cursor := r.st.CursorPos().Line
	theme := ui.Current().Theme()
	for doc := max(0, r.document()); doc < len(r.page.docs); doc++ {
		y := box.Y + float32(r.headingTop(doc)-r.st.ScrollY())
		if y > box.Y+box.H {
			break
		}
		p.Fill(ui.Rect{X: box.X, Y: y, W: box.W, H: headingHeight}, theme.Surface, 0)
	}
	for i := max(0, first); i <= last && i < len(r.page.rows); i++ {
		if r.page.rows[i].doc < 0 {
			continue
		}
		at, ok := r.st.Rect(r.page.starts[i])
		if !ok {
			continue
		}
		color := theme.TextMuted
		if i == cursor {
			color = theme.Accent
		}
		l := p.ShapeText(fmt.Sprint(r.page.rows[i].line+1), numberStyle, 0)
		p.Text(l, box.X+box.W-10-l.Width, float32(math.Round(float64(box.Y+at.Y+(at.H-l.Height)/2))), color)
	}
}

var numberStyle = s.Of(s.Font("monospace"), s.FontSize(12))

func (r *reader) status() {
	ui.Button(func() string { return fmt.Sprintf("注意 %d", len(r.warnings.Get())) }).
		Hidden(func() bool { return len(r.warnings.Get()) == 0 }).
		OnClick(func() { r.c.Toast(strings.Join(r.warnings.Peek(), "\n")) })
	ui.Text(func() string {
		r.version.Get()
		sel := r.st.Selection()
		if sel.Empty() {
			row, _ := r.page.at(sel.Head)
			if at := r.page.rows[row]; at.doc >= 0 {
				return fmt.Sprintf("%s:%d", r.page.docs[at.doc].Path, at.line+1)
			}
			return ""
		}
		parts := r.page.excerpts(sel.Start(), sel.End())
		text := formatExcerpts(parts[:min(1, len(parts))], "pos")
		if len(parts) > 1 {
			text += fmt.Sprintf(" ほか %d 箇所", len(parts)-1)
		}
		return text
	}).Style(s.Grow(1), s.SingleLine(true), s.Font("monospace"), s.FontSize(12))
	for _, b := range [][2]string{{"path", "パス"}, {"pos", "位置"}, {"raw", "原文"}, {"md", "Markdown"}} {
		ui.Button(b[1]).KeepFocus().OnClick(func() { r.copy(b[0]) })
	}
	ui.Button("開く").KeepFocus().OnClick(func() { r.launch("open") })
	ui.Button("エディタ ↗").KeepFocus().OnClick(func() { r.launch("edit") })
}
