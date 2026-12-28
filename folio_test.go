package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"

	"slices"
	"strings"
	"testing"
)

func TestFilter(t *testing.T) {
	files := []file{{Path: "z/parser.go"}, {Path: "a/parser.go"}, {Path: "parser_test.go"}, {Path: "docs/設計.md"}}
	for expr, want := range map[string]string{
		"prsr .go$ !_test.go$": "a/parser.go z/parser.go",
		"^docs/ 設計 .md$":       "docs/設計.md",
		"^parser_test.go$":     "parser_test.go",
		"!go$":                 "docs/設計.md",
		"no-match":             "",
	} {
		for _, key := range []string{"name", "time", "size", "path"} {
			got, _ := filter(files, query{Filter: expr, Sort: key})
			var paths []string
			for _, f := range got {
				paths = append(paths, f.Path)
			}
			if strings.Join(paths, " ") != want {
				t.Errorf("%s %s: %v", key, expr, paths)
			}
		}
	}
	got, _ := filter(files, query{Cwd: "a", Filter: "^parser"})
	if len(got) != 1 || got[0].Path != "a/parser.go" {
		t.Fatal(got)
	}
	for _, key := range []string{"time", "size", "name", "input", "path"} {
		got, _ := filter([]file{{Path: "z/b", Size: 2, Modified: 2, Order: 1}, {Path: "a/a", Size: 1, Modified: 1, Order: 0}}, query{Sort: key, Reverse: true})
		if got[0].Path != "z/b" {
			t.Error(key)
		}
	}
	got, _ = filter([]file{
		{Path: "old", CommitOrder: 200},
		{Path: "new", CommitOrder: 100},
		{Path: "untracked"},
	}, query{Sort: "commit"})
	if got[0].Path != "new" || got[1].Path != "old" || got[2].Path != "untracked" {
		t.Error(got)
	}
	got, _ = filter([]file{
		{Path: "old", CommitOrder: 200},
		{Path: "new", CommitOrder: 100},
		{Path: "untracked"},
	}, query{Sort: "commit", Reverse: true})
	if got[0].Path != "old" || got[1].Path != "new" || got[2].Path != "untracked" {
		t.Error(got)
	}
}

func TestFileServing(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/index.html", "<link rel=stylesheet href=style.css><h1>rendered</h1>")
	write(t, root, "docs/style.css", "h1 { color: red }")
	write(t, root, "node_modules/hidden.html", "secret")
	if err := os.Symlink(filepath.Join(root, "docs/style.css"), filepath.Join(root, "docs/link.css")); err != nil {
		t.Fatal(err)
	}
	c := openCatalog(t, root)
	idx, err := c.index(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	host := "127.0.0.1:3999"
	a := app{catalog: c, host: "127.0.0.1:3001", fileHost: host, fileBase: "http://" + host}
	handler := a.fileHandler()
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "http://"+host+path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	base := fmt.Sprintf("/files/%d", idx.generation)
	html := get(base + "/docs/index.html")
	if html.Code != 200 || !strings.Contains(html.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%d %v", html.Code, html.Header())
	}
	if body, err := io.ReadAll(html.Result().Body); err != nil || !strings.Contains(string(body), "rendered") {
		t.Fatal(string(body), err)
	}
	css := get(base + "/docs/style.css")
	if css.Code != 200 || !strings.Contains(css.Body.String(), "color: red") {
		t.Fatal(css.Code, css.Body.String())
	}
	for _, path := range []string{
		base + "/node_modules/hidden.html",
		base + "/docs/link.css",
		base + "/../docs/index.html",
		base + "/missing.html",
		"/files/99999/docs/index.html",
		"/other/docs/index.html",
	} {
		if w := get(path); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	req := httptest.NewRequest("POST", "http://"+host+base+"/docs/index.html", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
	req = httptest.NewRequest("GET", "http://external"+base+"/docs/index.html", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}

	req = httptest.NewRequest("POST", "http://"+a.host+"/view", strings.NewReader("{}"))
	req.Header.Set("Origin", "http://"+a.host)
	req.Header.Set("X-Folio", "1")
	w = httptest.NewRecorder()
	a.handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var view result
	if err := json.NewDecoder(w.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if view.ServeBase != a.fileBase {
		t.Fatal(view.ServeBase)
	}
}

func TestMarkdownHTMLView(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/guide.md", "# Guide\n\n![img](img/a%20image.png)\n\n| a | b |\n| - | - |\n| 1 | 2 |\n")
	write(t, root, "docs/img/a image.png", "png")
	write(t, root, "plain.txt", "plain\n")
	c := openCatalog(t, root)
	r := runView(t, c, query{Markdown: true})
	var guide, plain int
	for i, d := range r.Docs {
		switch d.Path {
		case "docs/guide.md":
			guide = i
		case "plain.txt":
			plain = i
		}
	}
	md := r.Docs[guide]
	if md.HTML == "" || len(md.Chunks) != 0 || !strings.Contains(md.HTML, "<table>") || !strings.Contains(md.HTML, "/assets/") {
		t.Fatalf("%+v", md)
	}
	if r.Docs[plain].HTML != "" || len(r.Docs[plain].Chunks) == 0 {
		t.Fatalf("plain text was rendered as Markdown: %+v", r.Docs[plain])
	}
	r = runView(t, c, query{Markdown: true, Grep: "Guide"})
	if r.Docs[0].HTML != "" || len(r.Docs[0].Chunks) == 0 {
		t.Fatalf("grep result was rendered as HTML: %+v", r.Docs[0])
	}
}

func TestMarkdownHTMLFallsBackWhenRenderedOutputExceedsLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "large.md", strings.Repeat("## x\n", 120000))
	c := openCatalog(t, root)
	r := runView(t, c, query{Markdown: true})
	if len(r.Docs) != 1 || r.Docs[0].HTML != "" || len(r.Docs[0].Chunks) == 0 {
		t.Fatalf("%+v", r.Docs[0])
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "表示上限") {
		t.Fatal(r.Warnings)
	}
}

func TestMarkdownAssetServing(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/guide.md", "# Guide\n")
	write(t, root, "docs/img/a image.png", "png")
	write(t, root, "node_modules/secret.png", "secret")
	c := openCatalog(t, root)
	r := runView(t, c, query{Markdown: true})
	host := "127.0.0.1:3001"
	a := app{catalog: c, host: host}
	path := "/assets/" + fmt.Sprint(r.Generation) + "/docs/img/a%20image.png"
	req := httptest.NewRequest("GET", "http://"+host+path, nil)
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "png" {
		t.Fatal(w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'none'") || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatal(w.Header())
	}
	for _, path := range []string{
		"/assets/99999/docs/img/a%20image.png",
		"/assets/" + fmt.Sprint(r.Generation) + "/node_modules/secret.png",
	} {
		req = httptest.NewRequest("GET", "http://"+host+path, nil)
		w = httptest.NewRecorder()
		a.handler().ServeHTTP(w, req)
		if w.Code != 404 {
			t.Fatal(path, w.Code)
		}
	}
}

func TestSearch(t *testing.T) {
	q := query{Grep: "設計."}
	c := openCatalog(t, write(t, t.TempDir(), "x", "\t設計.設計.\r\n設計X"))
	d := runView(t, c, q).Docs[0]
	if d.Hits != 2 || !slices.Equal(d.Marks[0], []string{"\t", "設計.", "", "設計.", ""}) {
		t.Fatal(d)
	}
	if _, err := pattern(query{Grep: "[", Regex: true}); err == nil {
		t.Fatal("broken regex accepted")
	}
}

func write(t *testing.T, root, p, s string) string {
	t.Helper()
	name := filepath.Join(root, p)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
	return name
}
func openCatalog(t *testing.T, paths ...string) *catalog {
	t.Helper()
	c, err := source(paths, []string{".git", "node_modules", "my cache"}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.root.Close() })
	return c
}
func runView(t *testing.T, c *catalog, q query) result {
	t.Helper()
	r, err := c.view(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func TestEnumeration(t *testing.T) {
	for _, git := range []bool{false, true} {
		t.Run(fmt.Sprint(git), func(t *testing.T) {
			root := t.TempDir()
			if git {
				write(t, root, ".git/HEAD", "ref: refs/heads/main")
			}
			write(t, root, ".gitignore", "*.out\n")
			write(t, root, "a/.gitignore", "nested\n")
			var ignored string
			for _, p := range []string{"a/node_modules/b/dep", "a/my cache/b/dep", "a/nested", "a/private.out"} {
				ignored = write(t, root, p, "hit")
			}
			write(t, root, "a/.hidden", "hit")
			write(t, root, "a/日本 語", "\tHiT\n")
			write(t, root, "a/binary", "hit\x00")
			write(t, root, "a/empty", "")
			c := openCatalog(t, root)
			r := runView(t, c, query{Cwd: "a", Grep: "hit", Before: 5, After: 5})
			if r.Total != 5 || r.Checked != 5 || len(r.Docs) != 2 || r.Hits != 2 || len(r.Warnings) != 0 || r.Docs[1].Chunks[0].Lines[0] != "\tHiT" {
				t.Fatalf("%+v", r)
			}
			if r := runView(t, c, query{Cwd: "a", Grep: "hit", Case: true}); r.Hits != 1 {
				t.Fatal(r)
			}
			if r := runView(t, openCatalog(t, ignored), query{}); len(r.Docs) != 1 {
				t.Fatal(r)
			}
			// Require the walker itself to reject both directories.
			args, err := enumeration(exploration{Exclude: c.exclude})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("rg", append(args, "--debug")...)
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatal(err)
			}
			for _, dir := range []string{"node_modules", "my cache"} {
				if !strings.Contains(string(out), "ignoring ./a/"+dir+":") {
					t.Errorf("no pruning trace for %s: %s", dir, out)
				}
			}
		})
	}
}

func TestBoundary(t *testing.T) {
	root := t.TempDir()
	target := write(t, root, "日本 語", "source")
	outside := write(t, t.TempDir(), "outside", "secret")
	if err := os.Symlink(root, filepath.Join(root, "cycle")); err != nil {
		t.Fatal(err)
	}
	c := openCatalog(t, root)
	if r := runView(t, c, query{}); len(r.Docs) != 1 {
		t.Fatal(r)
	}
	a := app{catalog: c, host: "127.0.0.1:3001", commands: map[string][]string{"edit": {"code", "--goto", "{path}:{line}:{column}"}}}
	cmd, err := a.command(action{"日本 語", "edit", 42, nil})
	if err != nil || !slices.Equal(cmd.Args, []string{"code", "--goto", target + ":42:1"}) {
		t.Fatal(cmd, err)
	}
	for _, act := range []action{{"../outside", "edit", 1, nil}, {outside, "edit", 1, nil}, {"日本 語", "sh", 1, nil}, {"日本 語", "edit", 0, nil}} {
		if _, err := a.command(act); err == nil {
			t.Error(act)
		}
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	if r := runView(t, c, query{}); len(r.Docs) != 0 || len(r.Warnings) == 0 {
		t.Fatal(r)
	}
	if _, err := a.command(action{"日本 語", "edit", 1, nil}); err == nil {
		t.Fatal("symlink opened")
	}
	for _, tc := range []struct {
		host, origin, header string
		status               int
	}{
		{a.host, "http://" + a.host, "1", 200},
		{"external", "http://" + a.host, "1", 403},
		{a.host, "https://external", "1", 403},
		{a.host, "http://" + a.host, "", 403},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/view", strings.NewReader("{}"))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Folio", tc.header)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Error(tc, w.Code)
		}
	}
}
func TestRefreshAndLimits(t *testing.T) {
	root := t.TempDir()
	c := openCatalog(t, root)
	if r := runView(t, c, query{}); r.Total != 0 {
		t.Fatal(r)
	}
	for i := range fileCount + 1 {
		write(t, root, fmt.Sprint(i), "data")
	}
	if r := runView(t, c, query{}); r.Total != 0 {
		t.Fatal("unexpected rescan")
	}
	r := runView(t, c, query{Refresh: true})
	if r.Total != fileCount+1 || r.Checked != fileCount || r.Limit == "" {
		t.Fatal(r)
	}
	if _, err := c.view(t.Context(), query{Batch: maxFileCount + 1}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("1〜%d", maxFileCount)) {
		t.Fatal(err)
	}
	if r := runView(t, c, query{Batch: maxFileCount}); r.Checked != fileCount+1 || r.Limit != "" {
		t.Fatal(r)
	}
}

func TestSpecificSubtree(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a/cache/dep", "ignored")
	write(t, root, "b/cache/dep", "kept")
	c := openCatalog(t, root)
	c.exclude = []string{"./a/cache"}
	r := runView(t, c, query{})
	if len(r.Docs) != 1 || r.Docs[0].Path != "b/cache/dep" {
		t.Fatal(r)
	}
}

func TestExplicit(t *testing.T) {
	root := t.TempDir()
	x := write(t, root, "sub/x", "x")
	y := write(t, root, "y", "y")
	write(t, root, "sub/z", "z")
	c := openCatalog(t, y, x, y)
	r := runView(t, c, query{Sort: "input"})
	if r.Total != 2 || r.Docs[0].Path != "y" || r.Docs[1].Path != "sub/x" {
		t.Fatal(r)
	}
	empty, err := source([]string{}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer empty.root.Close()
	if r := runView(t, empty, query{}); r.Total != 0 {
		t.Fatal(r)
	}
}

func TestExplorationOptions(t *testing.T) {
	root := t.TempDir()
	p := write(t, root, "a/main.go", "visible")
	write(t, root, ".gitignore", "ignored.go\n")
	write(t, root, "a/ignored.go", "ignored")
	write(t, root, "a/node_modules/x.go", "dependency")
	write(t, root, "a/my cache/x.go", "cached")
	c := openCatalog(t, root)
	q := query{Filter: ".go$", Cwd: "a"}
	first := runView(t, c, q)
	if first.Total != 1 || !slices.Equal(first.Initial.Exclude, c.exclude) {
		t.Fatal(first)
	}
	opts := &exploration{Exclude: []string{"./a/my cache"}, NoIgnore: true}
	q.Exploration = opts
	if r := runView(t, c, q); r.Total != 3 {
		t.Fatal(r)
	}
	write(t, root, "a/new.go", "new")
	q.Exploration = nil
	if r := runView(t, c, q); r.Total != 1 {
		t.Fatal("tab lost cached index", r)
	}
	q.Exploration = opts
	if r := runView(t, c, q); r.Total != 3 {
		t.Fatal("unexpected rescan", r)
	}
	q.Refresh = true
	if r := runView(t, c, q); r.Total != 4 {
		t.Fatal(r)
	}
	a := app{catalog: c, commands: map[string][]string{"edit": {"code", "{path}"}}}
	act := action{Path: "a/ignored.go", Line: 1, Command: "edit"}
	if _, err := a.command(act); err == nil {
		t.Fatal("ignored editor target")
	}
	act.Exploration = opts
	if _, err := a.command(act); err != nil {
		t.Fatal(err)
	}
	q.Exploration = &exploration{}
	if r := runView(t, c, q); r.Total != 4 {
		t.Fatal(r)
	}
	explicit := openCatalog(t, p)
	if _, err := explicit.view(t.Context(), q); err == nil {
		t.Fatal("explicit file scope changed")
	}
	for _, bad := range []string{"../a", "a/*", "/abs", "a//b", ".", "!x", "x\x00"} {
		q.Exploration = &exploration{Exclude: []string{bad}}
		if _, err := c.view(t.Context(), q); err == nil {
			t.Error(bad)
		}
	}
}
