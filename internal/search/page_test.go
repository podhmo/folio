package search

import (
	"math/rand"
	"slices"
	"testing"
)

// Compare concatenated pages with an independent, per-line context mask.
func TestProjectionEquivalence(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for attempt := 0; attempt < 2000; attempt++ {
		n, b, a, budget, limit := 1+rng.Intn(80), rng.Intn(8), rng.Intn(8), 1+rng.Intn(12), 1+rng.Intn(10)
		var all, wantHits, gotHits []Match
		mask := make([]bool, n)
		for i := 0; i < n; i++ {
			if rng.Intn(5) != 0 {
				continue
			}
			for j := 0; j < min(1+rng.Intn(4), limit); j++ {
				all = append(all, Match{i, j, j + 1})
			}
			for j := max(0, i-b); j < min(n, i+a+1); j++ {
				mask[j] = true
			}
		}
		wantHits = slices.Clone(all)
		var want, got []int
		for i, show := range mask {
			if show {
				want = append(want, i)
			}
		}
		pos := Position{}
		for {
			page := Project(n, all[:min(len(all), limit+1)], pos, b, a, budget, limit)
			if len(page.Matches) > limit || page.DenseLine {
				t.Fatal("hit budget", page)
			}
			gotHits = append(gotHits, page.Matches...)
			old := len(got)
			for _, r := range page.Ranges {
				for i := r.Start; i < r.End; i++ {
					got = append(got, i)
				}
			}
			if len(got)-old > budget {
				t.Fatal("line budget")
			}
			if page.Next == nil {
				break
			}
			if page.Next.Line <= pos.Line {
				t.Fatal("no progress")
			}
			pos = *page.Next
			for len(all) > 0 && all[0].Line < pos.Line {
				all = all[1:]
			}
		}
		if !slices.Equal(want, got) || !slices.Equal(wantHits, gotHits) {
			t.Fatalf("trial %d: want %v %v, got %v %v", attempt, want, wantHits, got, gotHits)
		}
	}
}
