package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDiscoveryScope(t *testing.T) {
	root := t.TempDir()
	c := openCatalog(t, root)
	initial := runView(t, c, query{})
	if initial.Total != 0 {
		t.Fatal(initial)
	}
	write(t, root, ".gitignore", "*.private.md\n")
	first := write(t, root, "docs/first.md", "first")
	second := write(t, root, "docs/second.md", "second")
	write(t, root, "docs/new.private.md", "private")
	write(t, root, "docs/cache/hidden.md", "ignore")
	write(t, root, "other/third.md", "elsewhere")
	outside := write(t, t.TempDir(), "outside.md", "outside")
	if err := os.Symlink(outside, filepath.Join(root, "docs/link.md")); err != nil {
		t.Fatal(err)
	}
	pending := map[string]bool{"docs/link.md": true, "docs/first.md": true, "docs/second.md": true, "docs/cache/hidden.md": true, "docs/new.private.md": true, "docs/missing.md": true}
	opts := exploration{Exclude: []string{"./docs/cache"}}
	known := map[string]bool{}
	got, err := c.discover(t.Context(), opts, known, pending)
	if err != nil || !slices.Equal(got, []string{"docs/first.md", "docs/second.md"}) || len(known) != 2 {
		t.Fatal(got, known, err)
	}
	if again := runView(t, c, query{}); again.Generation != initial.Generation {
		t.Fatal("discovery invalidated the index")
	}
	opts.NoIgnore = true
	got, err = c.discover(t.Context(), opts, map[string]bool{}, pending)
	if err != nil || !slices.Equal(got, []string{"docs/first.md", "docs/new.private.md", "docs/second.md"}) {
		t.Fatal(got, err)
	}
	for _, explicit := range []*catalog{openCatalog(t, first), openCatalog(t, first, second)} {
		match := eventRequest{Filter: ".md$"}.matcher(explicit.explicit)
		if !match("first.md") || match("new.private.md") || match("cache/hidden.md") {
			t.Fatal("explicit paths broadened")
		}
		got, err = explicit.discover(t.Context(), exploration{}, map[string]bool{}, map[string]bool{"first.md": true, "new.private.md": true})
		if err != nil || !slices.Equal(got, []string{"first.md"}) {
			t.Fatal(got, err)
		}
	}
}

func TestWatchScope(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"docs/empty", "docs/cache", "docs/other/cache", "docs/node_modules", "elsewhere"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	c := openCatalog(t, root)
	req := eventRequest{Cwd: "docs", Filter: ".md$ !test", Watch: "md"}
	descend := eventRequest{Cwd: "docs", Filter: "!test ^other/ .md$"}.directoryScope()
	if !descend("docs") || !descend("docs/other/cache") || descend("docs/cache") {
		t.Fatal("anchored directory scope")
	}
	w, err := c.watch(req, exploration{Exclude: []string{"node_modules", "./docs/cache"}}, req.matcher(nil))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if !w.dirs["docs/empty"] || !w.dirs["docs/other/cache"] || w.dirs["docs/cache"] || w.dirs["docs/node_modules"] || w.dirs["elsewhere"] {
		t.Fatal(w.dirs)
	}
	if !w.accept("docs/new.MD") || w.accept("docs/test.md") || w.accept("docs/other.txt") || w.accept("elsewhere/new.md") {
		t.Fatal("watch scope")
	}
}
