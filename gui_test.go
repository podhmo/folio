package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// openReader runs the native view without a window. Searches still run on
// goroutines, so settle waits for them in real time.
func openReader(t *testing.T, paths ...string) (*reader, *ui.Tester) {
	t.Helper()
	c, err := source(paths, []string{".git"}, false)
	if err != nil {
		t.Fatal(err)
	}
	r := newReader(&app{catalog: c, commands: map[string][]string{}})
	tt := ui.NewTester(r.show, 1280, 800)
	t.Cleanup(func() { tt.Close(); c.root.Close() })
	settle(t, r, tt)
	return r, tt
}

func settle(t *testing.T, r *reader, tt *ui.Tester) {
	t.Helper()
	tt.Advance(200 * time.Millisecond) // the typing delay
	until(t, tt, func() bool { return !r.busy && r.settle == nil })
	tt.Frame()
}

func until(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		tt.Frame()
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout", tt.Texts())
		}
	}
}

func saveImage(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("FOLIO_SNAPSHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestReaderWalkthrough(t *testing.T) {
	r, tt := openReader(t, "testdata/sample")
	saveImage(t, tt, "full")
	r.filter.Set(".go$ !_test.go$")
	r.grep.Set("^func ")
	r.before.Set(0)
	r.after.Set(0)
	settle(t, r, tt)
	saveImage(t, tt, "grep")
	if len(r.page.rows) != 2 || r.page.rows[0].line != 5 || r.page.rows[1].line != 10 {
		t.Fatalf("rows %+v", r.page.rows)
	}
	if y := r.st.ScrollY(); y != 0 {
		t.Errorf("scrolled to %v", y)
	}
	if err := tt.Click("4 行省略"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	until(t, tt, func() bool { return len(r.page.rows) == 6 })
	saveImage(t, tt, "expanded")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	want, _ := os.ReadFile("testdata/sample/parser/parser.go")
	if got := tt.Clipboard(); got != strings.Join(strings.Split(string(want), "\n")[5:11], "\n") {
		t.Errorf("copied %q", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Error("untracked", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Error("owned writes", w)
	}
}

// Filtering back and forth, folding and expanding above must not move the line
// being read.
func TestReaderKeepsPosition(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		var b strings.Builder
		for i := range 400 {
			if i%10 == 0 {
				b.WriteString("KEY ")
			}
			b.WriteString(name + " 日本語の行\n")
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r, tt := openReader(t, dir)
	row := r.page.nearest("b.txt", 200)
	r.st.SetScrollY(r.textTop(row))
	tt.Frame()
	check := func(step string) {
		t.Helper()
		settle(t, r, tt)
		row := r.page.nearest("b.txt", 200)
		if at := r.page.rows[row]; at.line != 200 || r.textTop(row) != r.st.ScrollY() {
			t.Errorf("%s: line %d is %v from the top", step, at.line, r.textTop(row)-r.st.ScrollY())
		}
	}
	check("start")
	r.grep.Set("^KEY")
	check("grep")
	r.after.Set(5)
	check("context")
	r.grep.Set("")
	check("full text")
	r.toggle("a.txt")
	check("fold above")
	if err := os.WriteFile(filepath.Join(dir, "0.txt"), []byte("new\nfile\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	q := r.request()
	q.Refresh = true
	r.load(0, q)
	check("new file above")
}

func TestReaderCopiesOffscreenRows(t *testing.T) {
	r, tt := openReader(t, "testdata/sample")
	r.toggle("example.html")
	settle(t, r, tt)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	var want []string
	for _, p := range []string{"docs/読み方 メモ.md", "parser/parser.go", "parser/parser_test.go"} {
		b, err := os.ReadFile(filepath.Join("testdata/sample", p))
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, strings.TrimSuffix(string(b), "\n"))
	}
	if got := tt.Clipboard(); got != strings.Join(want, "\n\n…\n\n") {
		t.Errorf("copied %q", got)
	}
	box, _ := tt.Find("本文")
	tt.RightClickAt(ui.Point{X: box.X + 30, Y: box.Y + 45})
	if err := tt.ChooseMenuItem("Markdown をコピー"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.HasPrefix(got, "### docs/読み方 メモ.md:1-") || strings.Count(got, "\n```go\n") != 2 {
		t.Errorf("copied %q", got)
	}
}

func TestReaderWatch(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "one\n")
	r, tt := openReader(t, dir)
	r.watch.Set("md")
	tt.Frame()
	time.Sleep(200 * time.Millisecond) // the watcher starts on a goroutine
	write("a.md", "two\n")
	until(t, tt, func() bool { return strings.Contains(r.page.text, "two") })
	write("b.md", "three\n")
	until(t, tt, func() bool { return strings.Contains(r.page.text, "three") })
	write("a.md", "four\n")
	until(t, tt, func() bool { return r.page.text == "four\nthree" })
}

func TestReaderContinues(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("x\n", lineLimit+500)), 0o600); err != nil {
		t.Fatal(err)
	}
	r, tt := openReader(t, dir)
	r.grep.Set("x")
	settle(t, r, tt)
	if len(r.page.rows) != lineLimit || r.next == nil {
		t.Fatal(len(r.page.rows), r.next)
	}
	if err := tt.Click("続きを読み込む"); err != nil {
		t.Fatal(err)
	}
	settle(t, r, tt)
	if len(r.page.rows) != lineLimit+500 || r.next != nil || len(r.page.docs) != 1 || len(r.page.hits) != lineLimit+500 {
		t.Fatal(len(r.page.rows), r.next, len(r.page.docs), len(r.page.hits))
	}
}

func TestReaderKeys(t *testing.T) {
	r, tt := openReader(t, "testdata/sample")
	tt.Key(ui.Shift, ui.KeyJ)
	if d := r.document(); d != 1 {
		t.Error("J", d)
	}
	tt.Key(ui.Shift, ui.KeyK)
	if d := r.document(); d != 0 {
		t.Error("K", d)
	}
	tt.Key(0, ui.KeyG)
	tt.Type("string")
	settle(t, r, tt)
	if r.grep.Peek() != "string" || len(r.page.hits) == 0 {
		t.Fatal(r.grep.Peek(), len(r.page.hits))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyN)
	tt.Key(0, ui.KeyN)
	if r.hit != 1 {
		t.Error("hit", r.hit)
	}
	tt.Key(0, ui.KeyY)
	tt.Frame()
	at := r.page.rows[r.page.hits[r.hit].row]
	if got := tt.Clipboard(); got != fmt.Sprintf("%s:%d", r.page.docs[at.doc].Path, at.line+1) {
		t.Errorf("copied %q", got)
	}
	tt.Key(0, ui.KeyZ)
	saveImage(t, tt, "textonly")
	if !r.textOnly.Peek() {
		t.Error("z")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeySlash)
	tt.Type("return")
	tt.Advance(300 * time.Millisecond)
	saveImage(t, tt, "find")
	if n, _ := r.st.FindMatches(); n == 0 {
		t.Error("find")
	}
}
