package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

type file struct {
	Path           string
	Size, Modified int64
	Order          int
}
type catalog struct {
	root              *os.Root
	explicit, exclude []string
	mu                sync.Mutex
	recent            []*snapshot
}
type exploration struct {
	Exclude  []string
	NoIgnore bool
}
type snapshot struct {
	options  exploration
	files    []file
	warnings []string
	allowed  map[string]bool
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
	opts := exploration{Exclude: c.exclude}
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
		if !refresh {
			copy(c.recent[1:i+1], c.recent[:i])
			c.recent[0] = prev
			return prev, nil
		}
		c.recent = slices.Delete(c.recent, i, i+1)
		break
	}
	names := c.explicit
	var warnings []string
	if names == nil {
		args, err := enumeration(opts)
		if err != nil {
			return nil, err
		}
		cmd := exec.Command("rg", args...)
		cmd.Dir = c.root.Name()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		data, err := cmd.Output()
		if err != nil {
			if cmd.ProcessState == nil {
				return nil, fmt.Errorf("ripgrep (rg) をインストールしてください: %w", err)
			}
			if stderr.Len() > 0 {
				warnings = append(warnings, stderr.String())
			} else if cmd.ProcessState.ExitCode() != 1 {
				return nil, err
			}
		}
		names = strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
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
		files = append(files, file{p, info.Size(), info.ModTime().UnixNano(), i})
		allowed[p] = true
	}
	idx := &snapshot{options: opts, files: files, warnings: warnings, allowed: allowed}
	c.recent = append([]*snapshot{idx}, c.recent[:min(2, len(c.recent))]...)
	return idx, nil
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

func matches(p string, terms []string) bool {
	p = strings.ToLower(p)
	for _, term := range terms {
		t, neg := strings.CutPrefix(term, "!")
		t, start := strings.CutPrefix(t, "^")
		t, end := strings.CutSuffix(t, "$")
		if t == "" {
			continue
		}
		var ok bool
		switch {
		case start && end:
			ok = p == t
		case start:
			ok = strings.HasPrefix(p, t)
		case end:
			ok = strings.HasSuffix(p, t)
		default:
			rest := p
			ok = true
			for _, r := range t {
				i := strings.IndexRune(rest, r)
				if i < 0 {
					ok = false
					break
				}
				rest = rest[i+utf8.RuneLen(r):]
			}
		}
		if neg == ok {
			return false
		}
	}
	return true
}

func filter(files []file, q query) ([]file, []string) {
	prefix := q.Cwd
	if prefix != "" {
		prefix += "/"
	}
	terms := strings.Fields(strings.ToLower(q.Filter))
	dirs := map[string]bool{}
	var out []file
	for _, f := range files {
		rel, ok := strings.CutPrefix(f.Path, prefix)
		if !ok {
			continue
		}
		if dir, _, nested := strings.Cut(rel, "/"); nested {
			dirs[dir] = true
		}
		if matches(rel, terms) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b file) int {
		if q.Reverse {
			a, b = b, a
		}
		d := 0
		switch q.Sort {
		case "name":
			d = strings.Compare(path.Base(a.Path), path.Base(b.Path))
		case "size":
			d = cmp.Compare(a.Size, b.Size)
		case "time":
			d = cmp.Compare(a.Modified, b.Modified)
		case "input":
			d = cmp.Compare(a.Order, b.Order)
		}
		if d != 0 {
			return d
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, slices.Sorted(maps.Keys(dirs))
}
