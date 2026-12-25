package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"testing"
)

func TestThumbnail(t *testing.T) {
	root := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	write(t, root, "image.bin", b.String())
	b.Reset()
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	write(t, root, "image.jpg", b.String())
	// A GIF logical screen over the pixel limit needs no full-size test bitmap.
	b.Reset()
	if err := gif.Encode(&b, image.NewGray(image.Rect(0, 0, 32, 32)), nil); err != nil {
		t.Fatal(err)
	}
	write(t, root, "image.gif", b.String())
	data := b.Bytes()
	copy(data[6:10], []byte{255, 255, 255, 255})
	write(t, root, "huge.gif", string(data))
	write(t, root, "bad", "\x89PNG\r\n\x1a\n")
	write(t, root, "video", "\x00video")
	write(t, root, "node_modules/hidden", b.String())
	file := write(t, root, "large", "\x89PNG\r\n\x1a\n")
	if err := os.Truncate(file, maxImageBytes+1); err != nil {
		t.Fatal(err)
	}
	c := openCatalog(t, root)
	r := runView(t, c, query{Filter: "^image"})
	if len(r.Docs) != 3 {
		t.Fatal(r)
	}
	for _, d := range r.Docs {
		if !d.Preview {
			t.Fatal(d)
		}
	}
	for path, status := range map[string]int{"image.bin": 200, "image.jpg": 200, "image.gif": 200, "huge.gif": 413, "large": 413, "bad": 415, "video": 415, "node_modules/hidden": 403, "../outside": 403} {
		t.Run(path, func(t *testing.T) {
			data, _ := json.Marshal(map[string]string{"Path": path})
			w := httptest.NewRecorder()
			c.thumbnail(w, httptest.NewRequest("POST", "/thumbnail", bytes.NewReader(data)))
			if w.Code != status {
				t.Fatalf("status %d, want %d", w.Code, status)
			}
			if status != 200 {
				return
			}
			cfg, err := png.DecodeConfig(w.Body)
			if err != nil || w.Header().Get("Content-Type") != "image/png" {
				t.Fatal(err)
			}
			if path == "image.gif" {
				if cfg.Width != 32 || cfg.Height != 32 {
					t.Fatal(cfg)
				}
			} else if cfg.Width != 960 || cfg.Height != 480 {
				t.Fatal(cfg)
			}
		})
	}
}
