// Package search maps immutable source bytes to visible, numbered excerpts.
package search

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

type Source struct {
	Version string
	Lines   []string
}

func Parse(data []byte) Source {
	digest := sha256.Sum256(data)
	s := Source{Version: hex.EncodeToString(digest[:])}
	if len(data) > 0 {
		s.Lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		for i, line := range s.Lines {
			s.Lines[i] = strings.TrimSuffix(line, "\r")
		}
	}
	return s
}

// Match uses zero-based line numbers and half-open byte offsets within the line.
type Match struct{ Line, Start, End int }
type LineRange struct{ Start, End int }
type Chunk struct {
	LineRange
	Lines []string
}
type Document struct {
	Reuse         bool   `json:",omitempty"`
	Preview       bool   `json:",omitempty"`
	BinaryBytes   int64  `json:",omitempty"`
	Change        string `json:",omitempty"`
	HTML          string `json:",omitempty"`
	Path, Version string
	Count, Hits   int
	Chunks        []Chunk
	Marks         map[int][]string
}

const MaxHits = 50000

// Find stops at one match beyond the limit so callers can flag overflow.
func Find(lines []string, re *regexp.Regexp) []Match {
	var out []Match
	for i, s := range lines {
		for _, h := range re.FindAllStringIndex(s, MaxHits+1-len(out)) {
			out = append(out, Match{i, h[0], h[1]})
		}
		if len(out) > MaxHits {
			break
		}
	}
	return out
}

func Ranges(total int, hits []Match, before, after int) []LineRange {
	var ranges []LineRange
	for _, hit := range hits {
		r := LineRange{max(0, hit.Line-before), min(total, hit.Line+after+1)}
		if n := len(ranges); n > 0 && ranges[n-1].End >= r.Start {
			ranges[n-1].End = r.End
		} else {
			ranges = append(ranges, r)
		}
	}
	return ranges
}

// Excerpt leaves omitted text on the server. The caller supplies sorted matches.
func (s Source) Excerpt(path string, ranges []LineRange, hits []Match) Document {
	d := Document{Path: path, Version: s.Version, Count: len(s.Lines), Hits: len(hits), Marks: map[int][]string{}}
	// A small excerpt must not pin the source's entire line table and backing string.
	partial := len(ranges) != 1 || ranges[0].Start != 0 || ranges[0].End != d.Count
	for _, r := range ranges {
		lines := s.Lines[r.Start:r.End]
		if partial {
			copyLines := make([]string, len(lines))
			for i, line := range lines {
				copyLines[i] = strings.Clone(line)
			}
			lines = copyLines
		}
		d.Chunks = append(d.Chunks, Chunk{r, lines})
	}
	chunk := 0
	for len(hits) > 0 {
		n := hits[0].Line
		for d.Chunks[chunk].End <= n {
			chunk++
		}
		line := d.Chunks[chunk].Lines[n-d.Chunks[chunk].Start]
		last := 0
		var parts []string
		for len(hits) > 0 && hits[0].Line == n {
			h := hits[0]
			parts = append(parts, line[last:h.Start], line[h.Start:h.End])
			last = h.End
			hits = hits[1:]
		}
		d.Marks[n] = append(parts, line[last:])
	}
	return d
}

func (d Document) Size() (lines, bytes int) {
	for _, chunk := range d.Chunks {
		lines += len(chunk.Lines)
		for _, s := range chunk.Lines {
			bytes += len(s) + 1
		}
	}
	return
}
