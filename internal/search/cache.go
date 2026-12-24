package search

import (
	"container/list"
	"regexp"
	"sort"
	"sync"
)

// Cache shares match offsets, never source text, between different projections.
// Eviction bounds both the number of small entries and the total match storage.
type Cache struct {
	mu     sync.Mutex
	recent list.List
	byKey  map[key]*list.Element
	hits   int
}
type key struct {
	version, pattern string
	start            int
}
type entry struct {
	k       key
	matches []Match
}

func (c *Cache) Matches(src Source, re *regexp.Regexp) []Match {
	return c.MatchesFrom(src, re, 0)
}

func (c *Cache) MatchesFrom(src Source, re *regexp.Regexp, start int) []Match {
	k := key{src.Version, re.String(), start}
	c.mu.Lock()
	// Most files fit in one match window. A line budget can split that
	// window many times, so reuse its suffix without another regex scan.
	if start > 0 {
		if elem := c.byKey[key{src.Version, re.String(), 0}]; elem != nil {
			all := elem.Value.(entry).matches
			if len(all) <= MaxHits {
				c.recent.MoveToFront(elem)
				c.mu.Unlock()
				i := sort.Search(len(all), func(i int) bool { return all[i].Line >= start })
				return all[i:]
			}
		}
	}
	if elem := c.byKey[k]; elem != nil {
		c.recent.MoveToFront(elem)
		c.mu.Unlock()
		return elem.Value.(entry).matches
	}
	c.mu.Unlock()

	matches := Find(src.Lines[start:], re)
	for i := range matches {
		matches[i].Line += start
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byKey == nil {
		c.byKey = make(map[key]*list.Element)
	}
	if c.byKey[k] == nil {
		c.byKey[k] = c.recent.PushFront(entry{k, matches})
		c.hits += len(matches)
		for c.recent.Len() > 8192 || c.hits > 500000 {
			old := c.recent.Remove(c.recent.Back()).(entry)
			delete(c.byKey, old.k)
			c.hits -= len(old.matches)
		}
	}
	return matches
}
