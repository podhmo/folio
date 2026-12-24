package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/podhmo/folio/internal/search"
)

// Hold source bytes and hit density constant, varying how many files must open.
func BenchmarkReader(b *testing.B) {
	for _, count := range []int{1, 200} {
		b.Run(fmt.Sprintf("%dfiles", count), func(b *testing.B) {
			root := b.TempDir()
			block := "func X\n" + strings.Repeat("// text\n", 99)
			for i := range count {
				body := fmt.Sprintf("%04d\n", i) + strings.Repeat(block, 1000/count)
				if err := os.WriteFile(fmt.Sprintf("%s/%04d.go", root, i), []byte(body), 0600); err != nil {
					b.Fatal(err)
				}
			}
			c, err := source([]string{root}, nil, false)
			if err != nil {
				b.Fatal(err)
			}
			defer c.root.Close()
			idx, err := c.index(nil, false)
			if err != nil {
				b.Fatal(err)
			}
			var data [][]byte
			var sources []search.Source
			for _, f := range idx.files {
				raw, err := c.read(f.Path, 1<<20)
				if err != nil {
					b.Fatal(err)
				}
				data = append(data, raw)
				sources = append(sources, search.Parse(raw))
			}
			re := regexp.MustCompile("^func ")
			q := query{Grep: re.String(), Regex: true, Case: true, Before: 1, After: 1}
			r, err := c.view(b.Context(), q)
			if err != nil || r.Hits != 1000 {
				b.Fatal(r.Hits, err)
			}
			b.Run("read", func(b *testing.B) {
				for b.Loop() {
					for _, f := range idx.files {
						if _, err := c.read(f.Path, 1<<20); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
			b.Run("hash", func(b *testing.B) {
				for b.Loop() {
					for _, raw := range data {
						sha256.Sum256(raw)
					}
				}
			})
			b.Run("parseWithHash", func(b *testing.B) {
				for b.Loop() {
					for _, raw := range data {
						search.Parse(raw)
					}
				}
			})
			b.Run("find", func(b *testing.B) {
				for b.Loop() {
					for _, src := range sources {
						search.Find(src.Lines, re)
					}
				}
			})
			b.Run("cache", func(b *testing.B) {
				for b.Loop() {
					for _, src := range sources {
						c.cache.Matches(src, re)
					}
				}
			})
			b.Run("context", func(b *testing.B) {
				for b.Loop() {
					q.After = 3 - q.After
					if _, err := c.view(b.Context(), q); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("json", func(b *testing.B) {
				for b.Loop() {
					if _, err := json.Marshal(r); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}
