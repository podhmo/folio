package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// Access is serialized by the thumbnail decoder slot. Other folio processes
// can publish concurrently, so disk accounting is a soft limit.
type thumbnailCache struct {
	dir         string
	limit, used int64
	lastScan    time.Time
}

func userThumbnails(limit int64) thumbnailCache {
	base, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(base) || limit <= 0 {
		return thumbnailCache{}
	}
	return thumbnailCache{dir: filepath.Join(base, "folio", "thumbnails"), limit: limit}
}

// Bump the version when the dimensions or rendering policy change.
func thumbnailKey(data []byte) string {
	return fmt.Sprintf("v1-%x.thumb", sha256.Sum256(data))
}

var thumbnailName = regexp.MustCompile(`^v[0-9]+-[0-9a-f]{64}\.thumb$`)

// Bind the cached PNG to its source key to catch corruption and swapped files.
func thumbnailDigest(key string, data []byte) []byte {
	h := sha256.New()
	io.WriteString(h, key)
	h.Write(data)
	return h.Sum(nil)
}

func (c *thumbnailCache) get(key string) []byte {
	if c.limit == 0 {
		return nil
	}
	path := filepath.Join(c.dir, key)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= sha256.Size || st.Size() > min(c.limit, 4<<20) {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	entry := make([]byte, st.Size())
	if _, err = io.ReadFull(f, entry); err != nil {
		return nil
	}
	data := entry[sha256.Size:]
	if !bytes.Equal(entry[:sha256.Size], thumbnailDigest(key, data)) {
		return nil
	}
	now := time.Now()
	os.Chtimes(path, now, now)
	if c.lastScan.IsZero() {
		c.trim(key)
	}
	return data
}

func (c *thumbnailCache) put(key string, data []byte) {
	size := int64(sha256.Size + len(data))
	if size > c.limit || os.MkdirAll(c.dir, 0700) != nil {
		return
	}
	tmp, err := os.CreateTemp(c.dir, ".pending-")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(thumbnailDigest(key, data))
	if err == nil {
		_, err = tmp.Write(data)
	}
	if tmp.Close() != nil || err != nil {
		return
	}
	if os.Rename(tmp.Name(), filepath.Join(c.dir, key)) != nil {
		return
	}
	c.used += max(size, 4096)
	if c.used > c.limit || time.Since(c.lastScan) > time.Minute {
		c.trim(key)
	}
}

func (c *thumbnailCache) trim(keep string) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	var files []os.FileInfo
	c.used = 0
	for _, entry := range entries {
		if !thumbnailName.MatchString(entry.Name()) {
			continue
		}
		st, err := entry.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		c.used += max(st.Size(), 4096)
		if entry.Name() != keep {
			files = append(files, st)
		}
	}
	c.lastScan = time.Now()
	if c.used <= c.limit {
		return
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	// Leave room for more writes without a full scan on each miss.
	for _, st := range files {
		if c.used <= c.limit-c.limit/10 {
			break
		}
		if os.Remove(filepath.Join(c.dir, st.Name())) == nil {
			c.used -= max(st.Size(), 4096)
		}
	}
}
