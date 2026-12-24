package search

// Position is a zero-based cursor in a single revision. CarryEnd is the
// exclusive end of any trailing context requested by a previous page.
type Position struct {
	Line, CarryEnd int
}

type Page struct {
	Ranges    []LineRange
	Matches   []Match
	Next      *Position
	DenseLine bool
}

// Project takes a window of matches starting at pos.Line, including one
// lookahead match. The lookahead contributes leading context but its line
// belongs to the next page. The cursor always advances by complete lines.
func Project(total int, hits []Match, pos Position, before, after, rows, maxHits int) Page {
	ranges := Ranges(total, hits, before, after)
	if pos.CarryEnd > pos.Line {
		if len(ranges) > 0 && ranges[0].Start <= pos.CarryEnd {
			ranges[0] = LineRange{pos.Line, max(pos.CarryEnd, ranges[0].End)}
		} else {
			ranges = append([]LineRange{{pos.Line, pos.CarryEnd}}, ranges...)
		}
	}

	stop := total
	dense := false
	if len(hits) > maxHits {
		stop = hits[maxHits].Line
		// A single line may exceed the mark budget. Show its entire text
		// with bounded highlighting and continue at the following line.
		if hits[0].Line == stop {
			stop++
			dense = true
		}
	}
	var p Page
	end := pos.Line
	for _, r := range ranges {
		r.Start = max(r.Start, pos.Line)
		if r.Start >= stop || rows == 0 {
			break
		}
		r.End = min(r.End, stop, r.Start+rows)
		p.Ranges = append(p.Ranges, r)
		rows -= r.End - r.Start
		end = r.End
	}
	carry := pos.CarryEnd
	for i, h := range hits {
		if h.Line >= end || i == maxHits {
			break
		}
		p.Matches = hits[:i+1]
		carry = max(carry, min(total, h.Line+after+1))
	}
	p.DenseLine = dense && end == stop
	if end < total && (len(hits) > maxHits || (len(ranges) > 0 && end < ranges[len(ranges)-1].End)) {
		p.Next = &Position{Line: end, CarryEnd: carry}
	}
	return p
}
