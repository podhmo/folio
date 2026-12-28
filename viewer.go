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
	fileCount    = 600
	maxFileCount = 2000
	lineLimit    = 30000
)

type resume struct {
	Path, Version string
	search.Position
}

// A tab can reuse an already rendered prefix on a targeted refresh.
// Keep lists displayed documents. Other previously scanned files had no hits.
type reloadPlan struct {
	Paths, Keep []string
	Through     int // -1 when the previous search completed
	Tail        *resume
}

type query struct {
	Reload                        *reloadPlan
	Resume                        *resume
	Rows                          int
	Offset, Batch, FileMiB        int
	Generation                    uint64
	Exploration                   *exploration
	Cwd, Filter, Sort, Grep, Git  string
	Before, After                 int
	Reverse, Regex, Case, Refresh bool
	Markdown                      bool
}
type result struct {
	Push                 bool
	ServeBase            string
	Resume               *resume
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

const probeSize = 8 << 10

type binaryFile int64

func (binaryFile) Error() string { return "binary / UTF-8 以外" }

// A probe can end in the middle of a valid multi-byte character.
func binaryPrefix(b []byte) bool {
	if bytes.IndexByte(b, 0) >= 0 {
		return true
	}
	if !utf8.Valid(b) {
		i := len(b) - 1
		for i > 0 && !utf8.RuneStart(b[i]) {
			i--
		}
		return utf8.FullRune(b[i:]) || !utf8.Valid(b[:i])
	}
	return false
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
	b, err := io.ReadAll(io.LimitReader(f, probeSize))
	if err != nil {
		return b, err
	}
	if len(b) == probeSize {
		if binaryPrefix(b) {
			return b, binaryFile(st.Size())
		}
		if st.Size() > fileLimit {
			return b, fmt.Errorf("%d MiB 超", fileLimit>>20)
		}
		buf := bytes.NewBuffer(b)
		_, err = buf.ReadFrom(io.LimitReader(f, fileLimit+1-probeSize))
		b = buf.Bytes()
		if err != nil {
			return b, err
		}
	}
	if int64(len(b)) > fileLimit {
		return b, fmt.Errorf("%d MiB 超", fileLimit>>20)
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return b, binaryFile(len(b))
	}
	return b, nil
}

func (c *catalog) view(ctx context.Context, q query) (result, error) {
	r := result{Push: c.updates.agent || c.updates.token != "", Root: c.root.Name(), Docs: []search.Document{}}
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
	idx, err := c.viewIndex(ctx, q.Exploration, q.Refresh, q.Reload)
	if err != nil {
		return r, err
	}
	if q.Batch == 0 {
		q.Batch = fileCount
	}
	if q.FileMiB == 0 {
		q.FileMiB = 1
	}
	if q.Batch < 1 || q.Batch > maxFileCount || q.FileMiB < 1 || q.FileMiB > 4 {
		return r, fmt.Errorf("表示件数は 1〜%d、単体上限は 1〜4 MiB", maxFileCount)
	}
	if q.Rows == 0 {
		q.Rows = lineLimit
	}
	if q.Rows < 1 || q.Rows > lineLimit {
		return r, fmt.Errorf("表示行数は 1〜%d", lineLimit)
	}
	if (q.Offset != 0 || q.Resume != nil) && q.Generation != idx.generation {
		return r, fmt.Errorf("索引が変更されました。再読み込みしてください")
	}
	r.Generation = idx.generation
	if q.Offset == 0 && q.Resume == nil {
		r.Warnings = slices.Clone(idx.warnings)
	}
	candidates := idx.files
	if q.Sort == "commit" {
		order, err := idx.commitOrder(ctx, c.root.Name())
		if err != nil {
			return r, err
		}
		candidates = slices.Clone(idx.files)
		for i, f := range candidates {
			candidates[i].CommitOrder = order[f.Path]
		}
	}
	var changes map[string]change
	if q.Git != "" {
		mask, ok := gitModes[q.Git]
		if !ok {
			return r, fmt.Errorf("不明な Git 条件")
		}
		changes, err = idx.gitChanges(ctx, c.root.Name())
		if err != nil {
			return r, err
		}
		candidates = nil
		for _, f := range idx.files {
			if changes[f.Path]&mask != 0 {
				candidates = append(candidates, f)
			}
		}
	}
	files, dirs := filter(candidates, q)
	r.Total = len(files)
	r.Dirs = dirs
	if q.Offset < 0 || q.Offset > len(files) {
		return r, fmt.Errorf("続行位置が範囲外です")
	}
	if cur := q.Resume; cur != nil && (re == nil || q.Offset >= len(files) || files[q.Offset].Path != cur.Path) {
		return r, fmt.Errorf("続行するファイルが変わりました。再読み込みしてください")
	}
	var reload, keep map[string]bool
	if plan := q.Reload; plan != nil {
		if len(plan.Paths) == 0 || plan.Through < -1 {
			return r, fmt.Errorf("再読み込みの指定が不正です")
		}
		reload, keep = map[string]bool{}, map[string]bool{}
		for _, p := range plan.Paths {
			reload[p] = true
		}
		for _, p := range plan.Keep {
			keep[p] = true
		}
	}
	fileLimit := int64(q.FileMiB) << 20
	scanned, size, lines := 0, 0, 0
	for i := q.Offset; i < len(files); i++ {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		f := files[i]
		var cur *resume
		if i == q.Offset {
			cur = q.Resume
		}
		if len(r.Docs) >= q.Batch {
			r.Limit = fmt.Sprintf("表示 %d ファイル", q.Batch)
			r.Next = i
			break
		}
		if plan := q.Reload; plan != nil && !reload[f.Path] && cur == nil && (keep[f.Path] || plan.Through < 0 || i < plan.Through) {
			if keep[f.Path] {
				r.Docs = append(r.Docs, search.Document{Path: f.Path, Reuse: true, Change: changes[f.Path].label()})
				if plan.Tail != nil && plan.Tail.Path == f.Path {
					r.Resume = plan.Tail
					r.Next = i
					r.Limit = fmt.Sprintf("%s の %d 行目まで", f.Path, plan.Tail.Line)
					break
				}
			}
			r.Checked++
			continue
		}
		cost := f.Size
		if cost > fileLimit {
			cost = probeSize
		}
		if int64(scanned)+cost > scanLimit {
			r.Limit = "読込 64 MiB"
			r.Next = i
			break
		}
		data, err := c.read(f.Path, fileLimit)
		scanned += len(data)
		if cur != nil && err != nil {
			return r, fmt.Errorf("続行できません。再読み込みしてください: %w", err)
		}
		if length, ok := err.(binaryFile); ok {
			if re == nil {
				r.Docs = append(r.Docs, search.Document{
					Path: f.Path, BinaryBytes: int64(length), Change: changes[f.Path].label(),
					Preview: previewable(data),
				})
			}
			r.Checked++
			continue
		}
		if err != nil {
			r.Warnings = append(r.Warnings, f.Path+": "+err.Error())
			continue
		}

		src := search.Parse(data)
		var d search.Document
		var page search.Page
		if q.Markdown && re == nil && isMarkdownPath(f.Path) {
			rendered, renderErr := renderMarkdown(data, f.Path, idx.generation, idx)
			if renderErr != nil {
				r.Warnings = append(r.Warnings, f.Path+": Markdown HTML 変換: "+renderErr.Error())
			} else if len(rendered) > displayLimit {
				r.Warnings = append(r.Warnings, f.Path+": Markdown HTML が表示上限を超えるため原文行を表示します")
			} else if len(rendered) > 0 {
				d = search.Document{
					Path: f.Path, Version: src.Version, Count: len(src.Lines),
					HTML: string(rendered), Change: changes[f.Path].label(),
				}
			}
		}
		if d.Path == "" {
			page = search.Page{Ranges: []search.LineRange{{Start: 0, End: min(q.Rows, len(src.Lines))}}}
			if re != nil {
				var pos search.Position
				if cur != nil {
					if cur.Version != src.Version {
						return r, fmt.Errorf("原文が更新されました。再読み込みしてください")
					}
					pos = cur.Position
					if pos.Line <= 0 || pos.Line >= len(src.Lines) || pos.CarryEnd < 0 || pos.CarryEnd > len(src.Lines) {
						return r, fmt.Errorf("続行位置が範囲外です")
					}
				}
				hits := c.cache.MatchesFrom(src, re, pos.Line)
				if len(hits) == 0 && cur == nil {
					r.Checked++
					continue
				}
				page = search.Project(len(src.Lines), hits, pos, q.Before, q.After, q.Rows, search.MaxHits)
			}
			d = src.Excerpt(f.Path, page.Ranges, page.Matches)
			d.Change = changes[f.Path].label()
		}
		n, b := d.Size()
		if d.HTML != "" {
			n, b = 1, len(d.HTML)
		}
		switch {
		case size+b > displayLimit && len(r.Docs) > 0:
			r.Limit = "表示 4 MiB"
		case lines+n > q.Rows:
			r.Limit = fmt.Sprintf("表示 %d 行", q.Rows)
		case r.Hits+d.Hits > search.MaxHits:
			r.Limit = "表示 50000 一致"
		}
		if r.Limit != "" {
			r.Next = i
			break
		}
		r.Hits += d.Hits
		size += b
		lines += n
		r.Docs = append(r.Docs, d)
		if page.DenseLine {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s:%d 同じ行の強調と件数は先頭 %d 一致まで", f.Path, page.Matches[0].Line+1, search.MaxHits))
		}
		if page.Next != nil {
			r.Resume = &resume{Path: f.Path, Version: src.Version, Position: *page.Next}
			r.Limit = fmt.Sprintf("%s の %d 行目まで", f.Path, page.Next.Line)
			r.Next = i
			break
		}
		r.Checked++
	}
	return r, nil
}
