package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/podhmo/folio/internal/search"
)

// The native UI shows every document in a single read-only buffer. A page maps
// that buffer back to the source: the buffer never holds headings, line numbers
// or gap markers, so a selection can only contain source text.
type page struct {
	docs   []search.Document
	rows   []pageRow
	starts []int // byte offset of each row in text
	text   string
	blocks []pageBlock
	hits   []pageHit
	first  []int // first row of each document, -1 when it has none

	headings []int // index in blocks of each document's heading
}

// pageRow is a line of the buffer. Doc is -1 for the row of an empty page.
type pageRow struct {
	doc, line int // zero-based source line
	run       int // first row of the contiguous source range
	text      string
}

// pageBlock sits before row, or after the last row when below is set.
type pageBlock struct {
	row        int
	below      bool
	doc        int
	heading    bool
	start, end int // omitted source lines
}

const headingHeight, gapHeight = 34, 24

func (b pageBlock) height() float64 {
	if b.heading {
		return headingHeight
	}
	return gapHeight
}

type pageHit struct{ row, start, end int }

func buildPage(docs []search.Document, folded map[string]bool, opened map[string]opening) *page {
	p := &page{docs: docs}
	var text strings.Builder
	for i, d := range docs {
		p.headings = append(p.headings, len(p.blocks))
		p.blocks = append(p.blocks, pageBlock{row: len(p.rows), doc: i, heading: true})
		p.first = append(p.first, -1)
		if folded[d.Path] || len(d.Chunks) == 0 {
			continue
		}
		chunks := d.Chunks
		if o, ok := opened[d.Path]; ok && o.version == d.Version {
			chunks = mergeChunks(d.Chunks, o.chunks)
		}
		p.first[i] = len(p.rows)
		at, run := 0, len(p.rows)
		for _, chunk := range chunks {
			if chunk.Start > at {
				p.blocks = append(p.blocks, pageBlock{row: len(p.rows), doc: i, start: at, end: chunk.Start})
				run = len(p.rows)
			}
			for j, line := range chunk.Lines {
				n := chunk.Start + j
				row := len(p.rows)
				if row > 0 {
					text.WriteByte('\n')
				}
				p.starts = append(p.starts, text.Len())
				p.rows = append(p.rows, pageRow{i, n, run, line})
				// The buffer would break a line at a lone CR.
				text.WriteString(strings.ReplaceAll(line, "\r", " "))
				col := 0
				for k, part := range d.Marks[n] {
					if k%2 == 1 {
						p.hits = append(p.hits, pageHit{row, col, col + len(part)})
					}
					col += len(part)
				}
			}
			at = chunk.End
		}
		if at < d.Count {
			p.blocks = append(p.blocks, pageBlock{row: len(p.rows), doc: i, start: at, end: d.Count})
		}
	}
	if len(p.rows) == 0 {
		p.rows, p.starts = []pageRow{{doc: -1}}, []int{0}
	}
	for i := range p.blocks {
		if b := &p.blocks[i]; b.row == len(p.rows) || p.rows[0].doc < 0 {
			b.row, b.below = len(p.rows)-1, true
		}
	}
	p.text = text.String()
	return p
}

// opening holds the ranges of one file version that the user expanded.
type opening struct {
	version string
	chunks  []search.Chunk
}

// mergeChunks returns the ordered union of ranges of the same source.
func mergeChunks(a, b []search.Chunk) []search.Chunk {
	all := slices.Concat(a, b)
	slices.SortStableFunc(all, func(x, y search.Chunk) int { return x.Start - y.Start })
	var out []search.Chunk
	for _, c := range all {
		if n := len(out); n > 0 && c.Start <= out[n-1].End {
			last := &out[n-1]
			if c.End > last.End {
				last.Lines = append(slices.Clip(last.Lines), c.Lines[last.End-c.Start:]...)
				last.End = c.End
			}
			continue
		}
		out = append(out, c)
	}
	return out
}

// blocksAt returns a copy of the blocks around a row, from top to bottom.
func (p *page) blocksAt(row int) []pageBlock {
	from, _ := slices.BinarySearchFunc(p.blocks, row, func(b pageBlock, row int) int { return b.row - row })
	var out []pageBlock
	for _, b := range p.blocks[from:] {
		if b.row != row {
			break
		}
		out = append(out, b)
	}
	return out
}

// at returns the position of a byte offset of the buffer.
func (p *page) at(offset int) (row, col int) {
	row = max(0, sort.SearchInts(p.starts, offset+1)-1)
	return row, min(offset-p.starts[row], len(p.rows[row].text))
}

// nearest returns the row showing the source line, or the closest one shown.
func (p *page) nearest(path string, line int) int {
	doc := slices.IndexFunc(p.docs, func(d search.Document) bool { return d.Path == path })
	if doc < 0 || p.first[doc] < 0 {
		return -1
	}
	best := p.first[doc]
	for i := best; i < len(p.rows) && p.rows[i].doc == doc; i++ {
		if abs(p.rows[i].line-line) >= abs(p.rows[best].line-line) && i != best {
			break
		}
		best = i
	}
	return best
}

func abs(n int) int { return max(n, -n) }

// excerpt is a contiguous part of one file, as copied.
type excerpt struct {
	path       string
	start, end int // one-based, inclusive
	lines      []string
}

// excerpts splits a selection wherever the file or the line numbers jump.
func (p *page) excerpts(start, end int) []excerpt {
	if p.rows[0].doc < 0 {
		return nil
	}
	first, from := p.at(start)
	last, to := p.at(end)
	var out []excerpt
	for i := first; i <= last; i++ {
		row := p.rows[i]
		a, b := 0, len(row.text)
		if i == first {
			a = from
		}
		if i == last {
			b = to
		}
		name := p.docs[row.doc].Path
		if n := len(out); n == 0 || out[n-1].path != name || out[n-1].end != row.line {
			out = append(out, excerpt{path: name, start: row.line + 1})
		}
		e := &out[len(out)-1]
		e.end = row.line + 1
		e.lines = append(e.lines, row.text[a:b])
	}
	return out
}

var (
	ticks    = regexp.MustCompile("`+")
	language = regexp.MustCompile(`(?i)^[a-z0-9]+$`)
)

func formatExcerpts(parts []excerpt, mode string) string {
	var out []string
	for _, e := range parts {
		pos := fmt.Sprintf("%s:%d", e.path, e.start)
		if e.end != e.start {
			pos += fmt.Sprintf("-%d", e.end)
		}
		text := strings.Join(e.lines, "\n")
		switch mode {
		case "pos":
			out = append(out, pos)
		case "raw":
			out = append(out, text)
		default:
			n := 3
			for _, s := range ticks.FindAllString(text, -1) {
				n = max(n, len(s)+1)
			}
			fence := strings.Repeat("`", n)
			lang := strings.TrimPrefix(path.Ext(e.path), ".")
			if !language.MatchString(lang) {
				lang = ""
			}
			out = append(out, "### "+pos+"\n\n"+fence+lang+"\n"+text+"\n"+fence)
		}
	}
	sep := map[string]string{"pos": "\n", "raw": "\n\n…\n\n", "md": "\n\n"}[mode]
	return strings.Join(out, sep)
}
