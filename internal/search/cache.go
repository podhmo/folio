package search

import (
	"container/list"
	"regexp"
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
type key struct{ version, pattern string }
type entry struct {
	k       key
	matches []Match
}

func (c *Cache) Matches(src Source, re *regexp.Regexp) []Match {
	k := key{src.Version, re.String()}
	c.mu.Lock()
	if elem := c.byKey[k]; elem != nil {
		c.recent.MoveToFront(elem)
		c.mu.Unlock()
		return elem.Value.(entry).matches
	}
	c.mu.Unlock()

	matches := Find(src.Lines, re)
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
