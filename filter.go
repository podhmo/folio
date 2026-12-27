package main

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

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
		if q.Sort == "commit" {
			uncommittedA, uncommittedB := 0, 0
			if a.CommitOrder == 0 {
				uncommittedA = 1
			}
			if b.CommitOrder == 0 {
				uncommittedB = 1
			}
			if d := cmp.Compare(uncommittedA, uncommittedB); d != 0 {
				return d
			}
			d := cmp.Compare(a.CommitOrder, b.CommitOrder)
			if q.Reverse {
				d = -d
			}
			if d != 0 {
				return d
			}
			if q.Reverse {
				return strings.Compare(b.Path, a.Path)
			}
			return strings.Compare(a.Path, b.Path)
		}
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
