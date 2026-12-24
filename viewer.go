package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/podhmo/folio/internal/search"
)

const (
	displayLimit = 4 << 20
	scanLimit    = 64 << 20
	fileCount    = 200
	lineLimit    = 30000
)

type query struct {
	Offset, Batch, FileMiB        int
	Generation                    uint64
	Exploration                   *exploration
	Cwd, Filter, Sort, Grep       string
	Before, After                 int
	Reverse, Regex, Case, Refresh bool
}
type result struct {
	Next                 int
	Generation           uint64
	Initial              *exploration
	Root                 string
	Dirs, Warnings       []string
	Docs                 []search.Document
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

func (c *catalog) read(p string, fileLimit int64) ([]byte, error) {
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
	if int64(len(b)) > fileLimit {
		return nil, fmt.Errorf("%d MiB 超", fileLimit>>20)
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return b, fmt.Errorf("binary / UTF-8 以外")
	}
	return b, nil
}

func (c *catalog) view(ctx context.Context, q query) (result, error) {
	r := result{Root: c.root.Name(), Docs: []search.Document{}}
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
	if q.Batch == 0 {
		q.Batch = fileCount
	}
	if q.FileMiB == 0 {
		q.FileMiB = 1
	}
	if q.Batch < 1 || q.Batch > 1000 || q.FileMiB < 1 || q.FileMiB > 4 {
		return r, fmt.Errorf("表示件数は 1〜1000、単体上限は 1〜4 MiB")
	}
	if q.Offset != 0 && q.Generation != idx.generation {
		return r, fmt.Errorf("索引が変更されました。再読み込みしてください")
	}
	r.Generation = idx.generation
	if q.Offset == 0 {
		r.Warnings = slices.Clone(idx.warnings)
	}
	files, dirs := filter(idx.files, q)
	r.Total = len(files)
	r.Dirs = dirs
	if q.Offset < 0 || q.Offset > len(files) {
		return r, fmt.Errorf("続行位置が範囲外です")
	}
	fileLimit := int64(q.FileMiB) << 20
	scanned, size, lines := 0, 0, 0
	for i := q.Offset; i < len(files); i++ {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		f := files[i]
		if len(r.Docs) >= q.Batch {
			r.Limit = fmt.Sprintf("表示 %d ファイル", q.Batch)
			r.Next = i
			break
		}
		if f.Size > fileLimit {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s: %d MiB 超", f.Path, q.FileMiB))
			continue
		}
		if scanned+int(f.Size) > scanLimit {
			r.Limit = "読込 64 MiB"
			r.Next = i
			break
		}
		data, err := c.read(f.Path, fileLimit)
		scanned += len(data)
		if err != nil {
			r.Warnings = append(r.Warnings, f.Path+": "+err.Error())
			continue
		}

		src := search.Parse(data)
		var hits []search.Match
		ranges := []search.LineRange{{Start: 0, End: min(lineLimit, len(src.Lines))}}
		if re != nil {
			hits = c.cache.Matches(src, re)
			if len(hits) == 0 {
				r.Checked++
				continue
			}
			if len(hits) > search.MaxHits {
				r.Warnings = append(r.Warnings, f.Path+": 50000 一致超")
				continue
			}
			ranges = search.Ranges(len(src.Lines), hits, q.Before, q.After)
		}
		d := src.Excerpt(f.Path, ranges, hits)
		n, b := d.Size()
		if n > lineLimit {
			r.Warnings = append(r.Warnings, f.Path+": 検索結果が 30000 行超。前後行を減らしてください")
			continue
		}
		switch {
		case size+b > displayLimit && len(r.Docs) > 0:
			r.Limit = "表示 4 MiB"
		case lines+n > lineLimit:
			r.Limit = "表示 30000 行"
		case r.Hits+d.Hits > search.MaxHits:
			r.Limit = "表示 50000 一致"
		}
		if r.Limit != "" {
			r.Next = i
			break
		}
		r.Checked++
		r.Hits += d.Hits
		size += b
		lines += n
		r.Docs = append(r.Docs, d)
	}
	return r, nil
}
