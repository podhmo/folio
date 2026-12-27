package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/podhmo/folio/internal/search"
)

type file struct {
	Path           string
	Size, Modified int64
	Order          int
	CommitOrder    int64
}
type catalog struct {
	updates           updates
	thumbnails        thumbnailCache
	root              *os.Root
	explicit, exclude []string
	mu                sync.Mutex
	recent            []*snapshot
	generation        uint64
	cache             search.Cache
}
type exploration struct {
	Exclude  []string
	NoIgnore bool
}
type snapshot struct {
	gitMu      sync.Mutex
	changes    map[string]change
	commits    map[string]int64
	generation uint64
	options    exploration
	files      []file
	warnings   []string
	allowed    map[string]bool
}

// A bare name is recursive. A slash anchors the exclusion at the launch root.
func exclusion(s string) (string, error) {
	s = strings.TrimSuffix(s, "/")
	name := strings.TrimPrefix(s, "./")
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\*?[]{}!\x00\r\n") {
		return "", fmt.Errorf("除外にはディレクトリ名または ./相対パスを指定してください: %q", s)
	}
	if strings.Contains(s, "/") {
		name = "/" + name
	}
	return "!" + name + "/", nil
}

func enumeration(opts exploration) ([]string, error) {
	args := []string{"--no-config", "--files", "--hidden", "--no-require-git", "-0"}
	if opts.NoIgnore {
		args = append(args, "--no-ignore")
	}
	for _, s := range opts.Exclude {
		glob, err := exclusion(s)
		if err != nil {
			return nil, err
		}
		args = append(args, "-g", glob)
	}
	return args, nil
}

func (c *catalog) index(requested *exploration, refresh bool) (*snapshot, error) {
	return c.viewIndex(context.Background(), requested, refresh, nil)
}

// Re-stat only known paths. If membership might change, re-run enumeration
// to apply the same ignore rules and explicit-file restrictions as startup.
func (c *catalog) patchIndex(ctx context.Context, prev *snapshot, paths []string) (*snapshot, error) {
	changed := map[string]file{}
	for _, path := range paths {
		if _, ok := changed[path]; ok {
			continue
		}
		if !prev.allowed[path] {
			return nil, nil
		}
		info, err := c.root.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, nil
		}
		changed[path] = file{Path: path, Size: info.Size(), Modified: info.ModTime().UnixNano()}
	}
	next := &snapshot{options: prev.options, files: prev.files, warnings: prev.warnings, allowed: prev.allowed}
	dirty := false
	for i, f := range prev.files {
		newFile, ok := changed[f.Path]
		if !ok {
			continue
		}
		newFile.Order = f.Order
		if newFile != f {
			if !dirty {
				next.files = slices.Clone(prev.files)
				dirty = true
			}
			next.files[i] = newFile
		}
	}
	prev.gitMu.Lock()
	old := prev.changes
	prev.gitMu.Unlock()
	if old != nil {
		current, err := next.gitChanges(ctx, c.root.Name())
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			dirty = true
		}
		if !maps.Equal(current, old) {
			dirty = true
		}
	}
	if !dirty {
		return prev, nil
	}
	c.generation++
	next.generation = c.generation
	return next, nil
}

func (c *catalog) viewIndex(ctx context.Context, requested *exploration, refresh bool, plan *reloadPlan) (*snapshot, error) {
	opts := exploration{}
	if c.explicit == nil {
		opts.Exclude = c.exclude
	}
	if requested != nil {
		if c.explicit != nil {
			return nil, fmt.Errorf("明示ファイルの探索設定は変更できません")
		}
		opts = *requested
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Keep a few tab configurations hot without retaining an unbounded set of indexes.
	for i, prev := range c.recent {
		if prev.options.NoIgnore != opts.NoIgnore || !slices.Equal(prev.options.Exclude, opts.Exclude) {
			continue
		}
		if refresh && plan != nil {
			updated, err := c.patchIndex(ctx, prev, plan.Paths)
			if err != nil {
				return nil, err
			}
			if updated != nil {
				c.recent[i] = updated
				return updated, nil
			}
		}
		if !refresh {
			copy(c.recent[1:i+1], c.recent[:i])
			c.recent[0] = prev
			return prev, nil
		}
		c.recent = slices.Delete(c.recent, i, i+1)
		break
	}
	names, warnings, err := c.enumerate(ctx, opts)
	if err != nil {
		return nil, err
	}
	var files []file
	allowed := map[string]bool{}
	for i, p := range names {
		if p == "" || allowed[p] {
			continue
		}
		if !fs.ValidPath(p) || !utf8.ValidString(p) {
			warnings = append(warnings, "invalid path: "+p)
			continue
		}
		info, err := c.root.Lstat(p)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		if !info.Mode().IsRegular() {
			warnings = append(warnings, p+": not regular")
			continue
		}
		files = append(files, file{Path: p, Size: info.Size(), Modified: info.ModTime().UnixNano(), Order: i})
		allowed[p] = true
	}
	c.generation++
	idx := &snapshot{generation: c.generation, options: opts, files: files, warnings: warnings, allowed: allowed}
	c.recent = append([]*snapshot{idx}, c.recent[:min(2, len(c.recent))]...)
	return idx, nil
}

// Share traversal rules with discovery without changing paging generations.
func (c *catalog) enumerate(ctx context.Context, opts exploration) ([]string, []string, error) {
	names := c.explicit
	var warnings []string
	if names == nil {
		args, err := enumeration(opts)
		if err != nil {
			return nil, nil, err
		}
		cmd := exec.CommandContext(ctx, "rg", args...)
		cmd.Dir = c.root.Name()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		data, err := cmd.Output()
		if err != nil {
			if cmd.ProcessState == nil {
				return nil, nil, fmt.Errorf("ripgrep (rg) をインストールしてください: %w", err)
			}
			if stderr.Len() > 0 {
				warnings = append(warnings, stderr.String())
			} else if cmd.ProcessState.ExitCode() != 1 {
				return nil, nil, err
			}
		}
		names = strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	}
	return names, warnings, nil
}

func source(paths, exclude []string, fromStdin bool) (*catalog, error) {
	base := "."
	var explicit []string
	if !fromStdin && len(paths) == 1 {
		if info, err := os.Stat(paths[0]); err == nil && info.IsDir() {
			base = paths[0]
			paths = nil
		}
	}
	if paths != nil {
		explicit = []string{}
		for _, p := range paths {
			abs, err := filepath.Abs(p)
			if err != nil {
				return nil, err
			}
			if len(explicit) == 0 {
				base = filepath.Dir(abs)
			}
			for !strings.HasPrefix(abs, strings.TrimSuffix(base, "/")+"/") {
				base = filepath.Dir(base)
			}
			explicit = append(explicit, abs)
		}
		for i, p := range explicit {
			explicit[i], _ = filepath.Rel(base, p)
		}
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(real)
	if err != nil {
		return nil, err
	}
	return &catalog{root: root, explicit: explicit, exclude: exclude}, nil
}
