package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGitChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=podhmo podhmo", "-c", "user.email=ababjam61+github@gmail.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s %v", args, out, err)
		}
	}
	git("init", "-q")
	dir := filepath.Join(root, "sub dir")
	for _, p := range []string{"old", "clean", "both.go", "removed", "nested/行\n 1.go"} {
		write(t, dir, p, "original\n")
	}
	write(t, root, ".gitignore", "ignored\n")
	git("add", ".")
	c := openCatalog(t, dir)
	if got := runView(t, c, query{Git: "staged"}).Total; got != 5 {
		t.Fatal(got)
	}
	git("commit", "-qm", "fixture")
	git("mv", "sub dir/old", "sub dir/new")
	write(t, dir, "both.go", "staged\n")
	git("add", ".")
	write(t, dir, "both.go", "worktree\n")
	write(t, dir, "nested/行\n 1.go", "modified\n")
	if err := os.Remove(filepath.Join(dir, "removed")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"ignored", "node_modules/a", "new file"} {
		write(t, dir, p, "extra\n")
	}
	write(t, root, "outside", "out\n")
	check := func(q query, want ...string) {
		t.Helper()
		r := runView(t, c, q)
		var got []string
		for _, d := range r.Docs {
			got = append(got, d.Path)
			if d.Change == "" {
				t.Fatal(d.Path)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%+v got %q want %q", q, got, want)
		}
	}
	check(query{Git: "changes", Refresh: true}, "both.go", "nested/行\n 1.go", "new", "new file")
	check(query{Git: "unstaged"}, "both.go", "nested/行\n 1.go")
	check(query{Git: "staged"}, "both.go", "new")
	check(query{Git: "untracked", Exploration: &exploration{Exclude: c.exclude, NoIgnore: true}}, "new file")
	r := runView(t, c, query{Git: "staged", Filter: ".go$", Grep: "worktree"})
	if len(r.Docs) != 1 || r.Docs[0].Change != "ステージ済み＋未ステージ" || r.Hits != 1 {
		t.Fatal(r)
	}
	q := query{Git: "changes", Batch: 1}
	page := runView(t, c, q)
	git("add", ".")
	q.Offset, q.Generation = page.Next, page.Generation
	check(q, "nested/行\n 1.go")
	check(query{Git: "untracked"}, "new file")
	check(query{Git: "untracked", Refresh: true})
	if _, err := c.view(t.Context(), q); err == nil {
		t.Fatal("stale continuation accepted")
	}
	check(query{Git: "staged", Cwd: "nested"}, "nested/行\n 1.go")
	explicit := openCatalog(t, filepath.Join(dir, "new"))
	if got := runView(t, explicit, query{Git: "changes"}); got.Total != 1 || got.Docs[0].Path != "new" {
		t.Fatal(got)
	}
	git("rm", "--cached", "sub dir/clean")
	r = runView(t, c, query{Git: "untracked", Refresh: true, Filter: "^clean$"})
	if len(r.Docs) != 1 || r.Docs[0].Change != "ステージ済み削除＋未追跡" {
		t.Fatal(r)
	}
}

func TestGitCommitOrder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	git := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=podhmo podhmo", "-c", "user.email=ababjam61+github@gmail.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s %v", args, out, err)
		}
	}
	commit := func(path, content string, at int64) {
		t.Helper()
		write(t, root, path, content)
		git(nil, "add", path)
		date := fmt.Sprintf("@%d +0000", at)
		git([]string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, "commit", "-qm", path)
	}
	git(nil, "init", "-q")
	commit("sub/old", "first\n", 1000000000)
	commit("sub/new", "first\n", 1000000000)
	commit("sub/old", "second\n", 1000000000)
	write(t, root, "sub/untracked", "new\n")

	c := openCatalog(t, filepath.Join(root, "sub"))
	r := runView(t, c, query{Sort: "commit"})
	var got []string
	for _, d := range r.Docs {
		got = append(got, d.Path)
	}
	if want := []string{"old", "new", "untracked"}; !slices.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}

	commit("sub/new", "second\n", 1000000000)
	r = runView(t, c, query{Sort: "commit", Refresh: true})
	if len(r.Docs) == 0 || r.Docs[0].Path != "new" {
		t.Fatal(r.Docs)
	}
}

func TestGitOptional(t *testing.T) {
	c := openCatalog(t, write(t, t.TempDir(), "file", "text"))
	t.Setenv("PATH", t.TempDir())
	for _, mode := range []string{"--help", "changes"} {
		if _, err := c.view(t.Context(), query{Git: mode}); err == nil || !strings.Contains(err.Error(), "Git") {
			t.Fatal(err)
		}
	}
	if r := runView(t, c, query{}); r.Total != 1 || r.Docs[0].Change != "" {
		t.Fatal(r)
	}
}
