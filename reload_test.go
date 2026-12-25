package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestReloadScope(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/a.md", "text")
	write(t, root, "docs/secret", "secret")
	write(t, root, "a.md", "other")
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	c := openCatalog(t, root)
	for _, cwd := range []string{"docs", "./docs", filepath.Join(c.root.Name(), "docs")} {
		got := c.resolveBatch(cwd, []string{"a.md", "./a.md", "../a.md", "/file", "x/../a.md", "a.md", "./", "", "x\\y"})
		if !slices.Equal(got, []string{"docs/a.md"}) {
			t.Fatalf("%q: %v", cwd, got)
		}
	}
	for _, cwd := range []string{"../", "missing", "escape", t.TempDir()} {
		if got := c.resolveBatch(cwd, []string{"a.md"}); len(got) != 0 {
			t.Fatal(cwd, got)
		}
	}
	if got := c.resolveBatch("", []string{"a.md"}); !slices.Equal(got, []string{"a.md"}) {
		t.Fatal(got)
	}
	a := app{catalog: c, host: "127.0.0.1:2233"}
	handler := a.handler()
	sub := &subscription{accept: eventRequest{Cwd: "docs", Filter: ".md$"}.matcher(nil), pending: map[string]bool{}, wake: make(chan struct{}, 1)}
	c.updates.subs = map[*subscription]bool{sub: true}
	call := func(endpoint, body, token, origin string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://"+a.host+endpoint, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", origin)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want || want == 202 && res.Body.Len() != 0 {
			t.Fatalf("got %d %q", res.Code, res.Body.String())
		}
	}
	body := `{"cwd":"docs","paths":["a.md","a.md","../a.md","secret"]}`
	call("/reload", body, "secret", "", 403)
	c.updates.token = "secret"
	call("/reload", body, "wrong", "", 403)
	call("/reload", body, "secret", "https://example.org", 403)
	call("/action", body, "secret", "", 403)
	call("/events", body, "secret", "", 403)
	call("/reload", body+body, "secret", "", 400)
	call("/reload", `{"paths":[]}`, "secret", "", 400)
	call("/reload", strings.Repeat(" ", 65536)+body, "secret", "", 400)
	tooMany, _ := json.Marshal(map[string][]string{"paths": make([]string, maxReloadPaths+1)})
	call("/reload", string(tooMany), "secret", "", 400)
	call("/reload", `{"cwd":"../","paths":["a.md"]}`, "secret", "", 202)
	if len(sub.pending) != 0 {
		t.Fatal(sub.pending)
	}
	call("/reload", body, "secret", "", 202)
	if !reflect.DeepEqual(sub.pending, map[string]bool{"docs/a.md": true}) || len(sub.wake) != 1 {
		t.Fatal(sub.pending)
	}
}

func TestTargetedView(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a", "x")
	write(t, dir, "b", "xx")
	write(t, dir, "c", "---")
	c := openCatalog(t, dir)
	q := query{Grep: "x", Sort: "size"}
	first := runView(t, c, q)
	write(t, dir, "a", "xxxx")
	write(t, dir, "b", "unrelated")
	write(t, dir, "c", "x")
	q.Refresh = true
	q.Reload = &reloadPlan{Paths: []string{"a", "a", "c"}, Keep: []string{"a", "b"}, Through: -1}
	r := runView(t, c, q)
	out, _ := json.Marshal(r)
	if r.Checked != 3 || r.Total != 3 || len(r.Docs) != 3 || r.Docs[0].Path != "c" || r.Docs[1].Path != "b" || !r.Docs[1].Reuse || r.Docs[2].Path != "a" || r.Hits != 5 || bytes.Contains(out, []byte("unrelated")) || r.Generation == first.Generation {
		t.Fatal(r)
	}
	if next := runView(t, c, q); next.Generation != r.Generation {
		t.Fatal("identical reload invalidated another tab")
	}
	if err := os.Remove(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(write(t, t.TempDir(), "x", "xxxxxx"), filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if next := runView(t, c, q); next.Total != 2 || next.Hits != 1 {
		t.Fatal(next)
	}
}

func TestSubscriptionStops(t *testing.T) {
	c := openCatalog(t, write(t, t.TempDir(), "a.md", "file"))
	req := httptest.NewRequest("POST", "/events", strings.NewReader(`{"Watch":"md"}`))
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	w := &cancelStream{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	c.events(w, req.WithContext(ctx))
	if !w.Flushed || w.Code != http.StatusOK || len(c.updates.subs) != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
}

type cancelStream struct {
	*httptest.ResponseRecorder
	cancel func()
}

func (w *cancelStream) Flush() {
	w.ResponseRecorder.Flush()
	w.cancel()
}
