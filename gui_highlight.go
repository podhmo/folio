package main

import (
	"time"

	"github.com/egoist/mygo/ui/editor"
)

// highlighter colors each file of the page in its own language. Every
// contiguous range starts afresh, so a line in the middle of a comment whose
// opening is omitted is colored as code.
type highlighter struct {
	page  func() *page
	seen  *page
	langs []*editor.Language
	ends  []uint64 // state after each row
	done  []bool
}

func (h *highlighter) Edit(old, new editor.Snapshot, changes []editor.Change) {}
func (h *highlighter) Highlight(last int, budget time.Duration) bool          { return true }

func (h *highlighter) Tokens(i int, text string, dst []editor.Token) ([]editor.Token, bool) {
	p := h.page()
	if h.seen != p {
		h.seen, h.langs = p, nil
		for _, d := range p.docs {
			h.langs = append(h.langs, editor.LanguageFor(d.Path))
		}
		h.ends, h.done = make([]uint64, len(p.rows)), make([]bool, len(p.rows))
	}
	if i >= len(p.rows) || p.rows[i].doc < 0 || h.langs[p.rows[i].doc] == nil {
		return dst, true
	}
	tokenizer := h.langs[p.rows[i].doc].Tokenizer
	run := p.rows[i].run
	from := i
	for from > run && !h.done[from-1] {
		from--
	}
	var state uint64
	if from > run {
		state = h.ends[from-1]
	}
	var scratch []editor.Token
	for ; from < i; from++ {
		scratch, state = tokenizer.Tokenize(p.rows[from].text, state, scratch[:0])
		h.ends[from], h.done[from] = state, true
	}
	dst, state = tokenizer.Tokenize(text, state, dst)
	h.ends[i], h.done[i] = state, true
	return dst, true
}
