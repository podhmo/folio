package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPersistentThumbnails(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	img, err := os.ReadFile("docs/sample.png")
	if err != nil {
		t.Fatal(err)
	}
	path := write(t, root, "original.png", string(img))
	write(t, root, "copy.png", string(img))
	request := func(name, want string, cache thumbnailCache) []byte {
		t.Helper()
		c := openCatalog(t, root)
		c.thumbnails = cache
		payload, _ := json.Marshal(map[string]string{"Path": name})
		w := httptest.NewRecorder()
		c.thumbnail(w, httptest.NewRequest("POST", "/thumbnail", bytes.NewReader(payload)))
		if got := w.Header().Get("X-Folio-Thumbnail"); w.Code != 200 || got != want {
			t.Fatalf("%s: %d cache=%q, want %q", name, w.Code, got, want)
		}
		return w.Body.Bytes()
	}
	cache := thumbnailCache{dir: dir, limit: 1 << 20}
	first := request("original.png", "miss", cache)
	if !bytes.Equal(request("copy.png", "hit", cache), first) {
		t.Fatal("cached output changed")
	}
	file := filepath.Join(dir, thumbnailKey(img))
	st, err := os.Stat(file)
	if err != nil || st.Mode().Perm()&0077 != 0 {
		t.Fatal(st, err)
	}
	if err := os.WriteFile(file, bytes.Repeat([]byte{0}, int(st.Size())), 0600); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(request("original.png", "miss", cache), first) {
		t.Fatal("corruption recovery failed")
	}
	request("original.png", "hit", cache)
	request("original.png", "", thumbnailCache{})
	request("original.png", "miss", thumbnailCache{dir: path, limit: 1 << 20})
	// Even a same-size edit with the old modification time must miss.
	when := time.Unix(1234, 0)
	for i := range 2 {
		write(t, root, "original.png", string(img)+string(rune('a'+i)))
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
		request("original.png", "miss", cache)
	}
}

func TestThumbnailEviction(t *testing.T) {
	c := thumbnailCache{dir: t.TempDir(), limit: 3 * 4096}
	write(t, c.dir, "unrelated.thumb", "keep")
	keys := []string{}
	for i := range 4 {
		data := []byte{byte(i)}
		keys = append(keys, thumbnailKey(data))
		c.put(keys[i], data)
		if i < 3 {
			when := time.Unix(int64(i), 0)
			if err := os.Chtimes(filepath.Join(c.dir, keys[i]), when, when); err != nil {
				t.Fatal(err)
			}
		}
		if i == 2 && c.get(keys[0]) == nil {
			t.Fatal("missing entry")
		}
	}
	if c.get(keys[0]) == nil || c.get(keys[3]) == nil || c.get(keys[1]) != nil || c.used > c.limit {
		t.Fatal("unexpected eviction", c.used)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "unrelated.thumb")); err != nil {
		t.Fatal(err)
	}
}
