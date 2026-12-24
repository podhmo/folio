package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	fileLimit    = 1 << 20
	displayLimit = 4 << 20
	scanLimit    = 64 << 20
	fileCount    = 200
	lineLimit    = 30000
	hitLimit     = 50000
)

type query struct {
	Exploration                   *exploration
	Cwd, Filter, Sort, Grep       string
	Before, After                 int
	Reverse, Regex, Case, Refresh bool
}
type interval struct{ Start, End int }
type document struct {
	Path   string
	Lines  []string
	Ranges []interval
	// Alternating plain and matched text, indexed by original zero-based line.
	Marks map[int][]string
	Hits  int
}
type result struct {
	Initial              *exploration
	Root                 string
	Dirs, Warnings       []string
	Docs                 []document
	Total, Checked, Hits int
	Limit                string
}

func pattern(q query) (*regexp.Regexp, error) {
	if q.Grep == "" {
		return nil, nil
	}
	s := q.Grep
	if !q.Regex {
		s = regexp.QuoteMeta(s)
	}
	if !q.Case {
		s = "(?i)" + s
	}
	return regexp.Compile(s)
}

// Ranges are half-open. Empty files still get a header in full view.
func search(p string, data []byte, re *regexp.Regexp, q query) document {
	d := document{Path: p, Marks: map[int][]string{}, Lines: []string{}}
	if len(data) > 0 {
		d.Lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	for i, s := range d.Lines {
		s = strings.TrimSuffix(s, "\r")
		d.Lines[i] = s
		if re == nil {
			continue
		}
		hits := re.FindAllStringIndex(s, hitLimit+1-d.Hits)
		if len(hits) == 0 {
			continue
		}
		d.Hits += len(hits)
		if d.Hits > hitLimit {
			return d
		}
		parts := make([]string, 0, len(hits)*2+1)
		last := 0
		for _, h := range hits {
			parts = append(parts, s[last:h[0]], s[h[0]:h[1]])
			last = h[1]
		}
		d.Marks[i] = append(parts, s[last:])
		r := interval{max(0, i-q.Before), min(len(d.Lines), i+q.After+1)}
		if n := len(d.Ranges); n > 0 && d.Ranges[n-1].End >= r.Start {
			d.Ranges[n-1].End = r.End
		} else {
			d.Ranges = append(d.Ranges, r)
		}
	}
	if re == nil {
		d.Ranges = []interval{{0, len(d.Lines)}}
	}
	return d
}

func (c *catalog) read(p string) ([]byte, error) {
	f, err := c.root.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("通常ファイル以外")
	}
	b, err := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > fileLimit {
		return nil, fmt.Errorf("1 MiB 超")
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return b, fmt.Errorf("binary / UTF-8 以外")
	}
	return b, nil
}

func (c *catalog) view(ctx context.Context, q query) (result, error) {
	r := result{Root: c.root.Name(), Docs: []document{}}
	if min(q.Before, q.After) < 0 || max(q.Before, q.After) > 1000000 {
		return r, fmt.Errorf("前後行は 0〜1000000")
	}
	re, err := pattern(q)
	if err != nil {
		return r, err
	}
	if c.explicit == nil {
		r.Initial = &exploration{Exclude: c.exclude}
	}
	idx, err := c.index(q.Exploration, q.Refresh)
	if err != nil {
		return r, err
	}
	r.Warnings = slices.Clone(idx.warnings)
	files, dirs := filter(idx.files, q)
	r.Total = len(files)
	r.Dirs = dirs
	scanned, size, lines := 0, 0, 0
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if len(r.Docs) >= fileCount {
			r.Limit = "表示 200 ファイル"
			break
		}
		if f.Size > fileLimit {
			r.Warnings = append(r.Warnings, f.Path+": 1 MiB 超")
			continue
		}
		if scanned+int(f.Size) > scanLimit {
			r.Limit = "読込 64 MiB"
			break
		}
		data, err := c.read(f.Path)
		scanned += len(data)
		if err != nil {
			r.Warnings = append(r.Warnings, f.Path+": "+err.Error())
			continue
		}
		d := search(f.Path, data, re, q)
		if d.Ranges == nil && d.Hits == 0 {
			r.Checked++
			continue
		}
		if len(d.Lines) > lineLimit || d.Hits > hitLimit {
			r.Warnings = append(r.Warnings, f.Path+": 30000 行または 50000 一致超")
			continue
		}
		switch {
		case size+len(data) > displayLimit:
			r.Limit = "表示 4 MiB"
		case lines+len(d.Lines) > lineLimit:
			r.Limit = "表示 30000 行"
		case r.Hits+d.Hits > hitLimit:
			r.Limit = "表示 50000 一致"
		}
		if r.Limit != "" {
			break
		}
		r.Checked++
		r.Hits += d.Hits
		size += len(data)
		lines += len(d.Lines)
		r.Docs = append(r.Docs, d)
	}
	return r, nil
}
