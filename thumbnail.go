package main

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxImageBytes = 16 << 20
	maxPixels     = 16_000_000
)

func previewable(data []byte) bool {
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

// Bound concurrent decoding across tabs. The browser owns the visible previews.
var decoding = make(chan struct{}, 1)

func (c *catalog) thumbnail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path        string
		Exploration *exploration
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "画像の要求が不正です", 400)
		return
	}
	idx, err := c.index(req.Exploration, false)
	if err != nil || !idx.allowed[req.Path] {
		http.Error(w, "許可範囲外です", 403)
		return
	}
	select {
	case decoding <- struct{}{}:
		defer func() { <-decoding }()
	case <-r.Context().Done():
		return
	}
	f, err := c.root.Open(req.Path)
	if err != nil {
		http.Error(w, "画像を開けません", 404)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.Error(w, "通常ファイル以外です", 403)
		return
	}
	if st.Size() > maxImageBytes {
		http.Error(w, "画像が 16 MiB を超えています", 413)
		return
	}
	// Decode the exact bytes whose dimensions we checked, even during edits.
	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil || len(data) > maxImageBytes || !previewable(data) {
		http.Error(w, "画像を読み込めません", 415)
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 {
		http.Error(w, "画像の形式を確認できません", 415)
		return
	}
	if cfg.Width > maxPixels/cfg.Height {
		http.Error(w, "画像が 1,600 万画素を超えています", 413)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	var key string
	if c.thumbnails.limit > 0 {
		key = thumbnailKey(data)
		if cached := c.thumbnails.get(key); cached != nil {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Folio-Thumbnail", "hit")
			w.Write(cached)
			return
		}
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		http.Error(w, "画像をデコードできません", 415)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	bounds := src.Bounds()
	scale := min(1.0, 960.0/float64(bounds.Dx()), 600.0/float64(bounds.Dy()))
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Src, nil)
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&out, dst); err != nil {
		http.Error(w, "画像を縮小できません", 500)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if key != "" {
		c.thumbnails.put(key, out.Bytes())
		w.Header().Set("X-Folio-Thumbnail", "miss")
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(out.Bytes())
}
