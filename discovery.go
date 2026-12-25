package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fsnotify/fsnotify"
)

// Path conditions apply before grep and Git: a new file can be the first hit.
func (req eventRequest) matcher(explicit []string) func(string) bool {
	prefix := req.Cwd
	if prefix != "" {
		prefix += "/"
	}
	terms := strings.Fields(strings.ToLower(req.Filter))
	selected := map[string]bool{}
	for _, p := range explicit {
		selected[p] = true
	}
	return func(p string) bool {
		rel, ok := strings.CutPrefix(p, prefix)
		return ok && (explicit == nil || selected[p]) && matches(rel, terms)
	}
}

func markdown(p string) bool {
	return slices.Contains([]string{".md", ".markdown"}, strings.ToLower(filepath.Ext(p)))
}

// Unknown paths are only hints. Verify them with rg (or the explicit list)
// once per batch before disclosing any names to the tab.
func (c *catalog) discover(ctx context.Context, opts exploration, known, pending map[string]bool) ([]string, error) {
	var paths []string
	candidates := map[string]bool{}
	for p := range pending {
		st, err := c.root.Lstat(p)
		if known[p] {
			if err != nil || !st.Mode().IsRegular() {
				delete(known, p)
			}
			paths = append(paths, p)
		} else if err == nil && st.Mode().IsRegular() {
			candidates[p] = true
		}
	}
	if len(candidates) > 0 {
		names, _, err := c.enumerate(ctx, opts)
		if err != nil {
			return nil, err
		}
		for _, p := range names {
			if candidates[p] {
				delete(candidates, p)
				known[p] = true
				paths = append(paths, p)
			}
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// A positive ^prefix can exclude entire sibling trees. A fuzzy term
// cannot: even an empty directory could gain a matching descendant.
func (req eventRequest) directoryScope() func(string) bool {
	var prefix string
	for _, term := range strings.Fields(strings.ToLower(req.Filter)) {
		if anchored, ok := strings.CutPrefix(term, "^"); ok {
			prefix = strings.TrimSuffix(anchored, "$")
			break
		}
	}
	return func(p string) bool {
		if p == "." || p == req.Cwd || prefix == "" {
			return true
		}
		rel := strings.ToLower(strings.TrimPrefix(p, req.Cwd+"/")) + "/"
		return strings.HasPrefix(prefix, rel) || strings.HasPrefix(rel, prefix)
	}
}

type treeWatch struct {
	*fsnotify.Watcher
	c        *catalog
	dirs     map[string]bool
	excluded map[string]bool
	descend  func(string) bool
	accept   func(string) bool
}

func (c *catalog) watch(req eventRequest, opts exploration, match func(string) bool) (*treeWatch, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	t := &treeWatch{
		Watcher: w, c: c, dirs: map[string]bool{}, excluded: map[string]bool{},
		descend: req.directoryScope(),
		accept: func(p string) bool {
			return match(p) && (req.Watch != "md" || markdown(p))
		}}
	if c.explicit != nil {
		for _, p := range c.explicit {
			if t.accept(p) {
				if err = t.add(filepath.Dir(p)); err != nil {
					break
				}
			}
		}
	} else {
		for _, s := range opts.Exclude {
			glob, _ := exclusion(s)
			t.excluded[strings.TrimSuffix(strings.TrimPrefix(glob, "!"), "/")] = true
		}
		start := req.Cwd
		if start == "" {
			start = "."
		}
		err = t.walk(start, nil)
	}
	if err != nil {
		w.Close()
		return nil, err
	}
	return t, nil
}

func (t *treeWatch) add(dir string) error {
	if t.dirs[dir] {
		return nil
	}
	if len(t.dirs) >= 256 {
		return fmt.Errorf("監視先が 256 ディレクトリを超えています。対象ディレクトリを移動するか探索設定で除外してください")
	}
	full := filepath.Join(t.c.root.Name(), dir)
	real, err := filepath.EvalSymlinks(full)
	if err == nil && real == full {
		err = t.Add(full)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return fs.SkipDir
	}
	if err != nil || real != full {
		return fmt.Errorf("監視できません: %s", dir)
	}
	t.dirs[dir] = true
	return nil
}

// Register each directory before inspecting its children. Files already
// written before a newly created directory was registered join the same batch.
func (t *treeWatch) walk(start string, pending map[string]bool) error {
	return fs.WalkDir(t.c.root.FS(), start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == start && pending == nil {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if !t.descend(p) || t.excluded["/"+p] || t.excluded[filepath.Base(p)] {
				return fs.SkipDir
			}
			return t.add(p)
		}
		if pending != nil && d.Type().IsRegular() && utf8.ValidString(p) && t.accept(p) {
			pending[p] = true
		}
		return nil
	})
}

func (t *treeWatch) handle(e fsnotify.Event, known, pending map[string]bool) error {
	p, err := filepath.Rel(t.c.root.Name(), e.Name)
	if err != nil || !fs.ValidPath(p) || !utf8.ValidString(p) || e.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) == 0 {
		return nil
	}
	if t.dirs[p] && e.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		for dir := range t.dirs {
			if dir == p || strings.HasPrefix(dir, p+"/") {
				t.Remove(filepath.Join(t.c.root.Name(), dir))
				delete(t.dirs, dir)
			}
		}
		for name := range known {
			if strings.HasPrefix(name, p+"/") && t.accept(name) {
				pending[name] = true
			}
		}
		return nil
	}
	if e.Op&fsnotify.Create != 0 && t.c.explicit == nil {
		if st, err := t.c.root.Lstat(p); err == nil && st.IsDir() {
			return t.walk(p, pending)
		}
	}
	if t.accept(p) && (known[p] || e.Op&(fsnotify.Create|fsnotify.Write) != 0) {
		pending[p] = true
	}
	return nil
}
