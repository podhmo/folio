package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSparseProjection(t *testing.T) {
	root := t.TempDir()
	body := strings.Repeat("func X()\n"+strings.Repeat("omitted text\n", 199), 5)
	for i := range 100 {
		write(t, root, fmt.Sprintf("%03d.go", i), body)
	}
	c := openCatalog(t, root)
	q := query{Grep: "^func ", Regex: true}
	r := runView(t, c, q)
	if r.Hits != 500 || len(r.Docs) != 100 || r.Next != 0 {
		t.Fatal(r.Hits, len(r.Docs), r.Next)
	}
	data, err := json.Marshal(r)
	if err != nil || bytes.Contains(data, []byte("omitted text")) {
		t.Fatal("omitted lines leaked", err)
	}
	t.Logf("100000 source lines, 500 hits, %d JSON bytes", len(data))
	q.After = 1
	q.Reverse = true
	next := runView(t, c, q)
	if next.Docs[0].Path != "099.go" || next.Docs[0].Chunks[0].Lines[1] != "omitted text" {
		t.Fatal("context or sort")
	}
}

func TestExpandVersion(t *testing.T) {
	root := t.TempDir()
	p := write(t, root, "a", "first\nold\nlast")
	c := openCatalog(t, p)
	r := runView(t, c, query{Grep: "first"})
	req := readRequest{Path: "a", Version: r.Docs[0].Version, Start: 1, End: 2}
	call := func(want int) string {
		data, _ := json.Marshal(req)
		w := httptest.NewRecorder()
		c.expand(w, httptest.NewRequest("POST", "/range", bytes.NewReader(data)))
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	if s := call(200); !strings.Contains(s, "old") || strings.Contains(s, "first") {
		t.Fatal(s)
	}
	req.Path = "../a"
	call(403)
	req.Path = "a"
	req.End = 4
	call(400)
	req.End = 2
	write(t, root, "a", "first\nnew\nlast")
	call(409)
	if r := runView(t, c, query{Grep: "new"}); r.Hits != 1 {
		t.Fatal(r)
	}
}

func TestContinue(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"a", "b", "c", "d", "e"} {
		write(t, root, p, p)
	}
	c := openCatalog(t, root)
	q := query{Batch: 2, Grep: "[abde]", Regex: true}
	r := runView(t, c, q)
	if r.Next != 2 || r.Checked != 2 {
		t.Fatal(r)
	}
	q.Generation = r.Generation
	q.Offset = r.Next
	next := runView(t, c, q)
	if next.Checked != 3 || next.Next != 0 || next.Docs[0].Path != "d" || next.Docs[1].Path != "e" {
		t.Fatal(next)
	}
	runView(t, c, query{Refresh: true})
	if _, err := c.view(t.Context(), q); err == nil {
		t.Fatal("mixed index generations")
	}
}

func TestLongFile(t *testing.T) {
	root := t.TempDir()
	write(t, root, "long", strings.Repeat("hidden\n", 32000)+"match")
	c := openCatalog(t, root)
	d := runView(t, c, query{Grep: "match"}).Docs[0]
	if d.Count != 32001 || d.Chunks[0].Start != 32000 {
		t.Fatal(d.Count)
	}
	if r := runView(t, c, query{}); len(r.Docs[0].Chunks[0].Lines) != lineLimit {
		t.Fatal("full text preview")
	}
}

func TestResumeWithinFile(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", strings.Repeat("xx\n", 30005))
	write(t, root, "b", "x")
	c := openCatalog(t, root)
	q := query{Grep: "x", Before: 3, After: 3}
	r := runView(t, c, q)
	if r.Next != 0 || r.Resume == nil || r.Resume.Line != 25000 || r.Checked != 0 || r.Hits != 50000 {
		t.Fatal(r.Next, r.Resume, r.Hits)
	}
	q.Generation = r.Generation
	q.Resume = r.Resume
	next := runView(t, c, q)
	if next.Docs[0].Chunks[0].Start != 25000 || next.Checked != 2 || next.Resume != nil || next.Docs[1].Path != "b" || next.Hits != 10011 {
		t.Fatal(next.Resume, next.Hits)
	}
	write(t, root, "a", strings.Repeat("yy\n", 30005))
	if _, err := c.view(t.Context(), q); err == nil {
		t.Fatal("mixed revisions")
	}
	runView(t, c, query{Refresh: true})
	if _, err := c.view(t.Context(), q); err == nil {
		t.Fatal("mixed generations at offset zero")
	}
}

func TestResumeContext(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", strings.Repeat("context\n", 31000)+"needle\nlast")
	c := openCatalog(t, root)
	q := query{Grep: "needle", Before: 31000, After: 1}
	r := runView(t, c, q)
	if r.Resume == nil || r.Resume.Line != 30000 || r.Hits != 0 {
		t.Fatal(r.Resume, r.Hits)
	}
	q.Resume = r.Resume
	q.Generation = r.Generation
	next := runView(t, c, q)
	if next.Resume != nil || next.Hits != 1 || next.Docs[0].Chunks[0].Start != 30000 || next.Docs[0].Chunks[0].End != 31002 {
		t.Fatal(next.Resume, next.Hits)
	}
}

func TestDenseLine(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", strings.Repeat("x", 50001)+"\nx")
	c := openCatalog(t, root)
	q := query{Grep: "x"}
	r := runView(t, c, q)
	if r.Resume == nil || r.Resume.Line != 1 || r.Hits != 50000 || len(r.Warnings) != 1 || len(r.Docs[0].Chunks[0].Lines[0]) != 50001 {
		t.Fatal(r.Resume, r.Hits)
	}
	q.Resume = r.Resume
	q.Generation = r.Generation
	if next := runView(t, c, q); next.Hits != 1 || next.Resume != nil {
		t.Fatal(next.Hits)
	}
}

func TestBinaryMetadata(t *testing.T) {
	root := t.TempDir()
	movie := write(t, root, "a.mp4", "\x00secret")
	if err := os.Truncate(movie, 1<<32); err != nil {
		t.Fatal(err)
	}
	write(t, root, "b", strings.Repeat("a", probeSize)+"secret\x00")
	write(t, root, "c", "\xffsecret")
	text := strings.Repeat("a", probeSize-1) + "東京"
	write(t, root, "d.png", text)
	write(t, root, "e", "")
	write(t, root, "f", strings.Repeat("f", 1<<20+1))
	c := openCatalog(t, root)
	if data, err := c.read("a.mp4", 1<<20); err != binaryFile(1<<32) || len(data) != probeSize {
		t.Fatal(len(data), err)
	}
	r := runView(t, c, query{Batch: 3})
	if r.Next != 3 || len(r.Docs) != 3 || r.Checked != 3 || len(r.Warnings) != 0 {
		t.Fatal(r)
	}
	for i, size := range []int64{1 << 32, probeSize + 7, 7} {
		d := r.Docs[i]
		if d.BinaryBytes != size || d.Count != 0 || len(d.Chunks) != 0 || d.Version != "" {
			t.Fatal(d)
		}
	}
	if data, err := json.Marshal(r); err != nil || bytes.Contains(data, []byte("secret")) || len(data) > 2048 {
		t.Fatal(len(data), err)
	}
	next := runView(t, c, query{Offset: r.Next, Generation: r.Generation})
	if len(next.Docs) != 2 || next.Docs[0].Chunks[0].Lines[0] != text || next.Docs[1].BinaryBytes != 0 || len(next.Warnings) != 1 {
		t.Fatal(next)
	}
	grep := runView(t, c, query{Grep: "secret"})
	if len(grep.Docs) != 0 || grep.Checked != 5 || len(grep.Warnings) != 1 {
		t.Fatal(grep)
	}
}
