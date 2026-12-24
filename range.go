package main

import (
	"encoding/json"
	"net/http"

	"github.com/podhmo/folio/internal/search"
)

type readRequest struct {
	Exploration   *exploration
	Path, Version string
	Start, End    int
}

// Only the immutable revision that produced the visible chunks may be extended.
func (c *catalog) expand(w http.ResponseWriter, r *http.Request) {
	var req readRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || req.Start < 0 || req.End <= req.Start || req.End-req.Start > 2000 {
		http.Error(w, "展開範囲が不正です", 400)
		return
	}
	idx, err := c.index(req.Exploration, false)
	if err != nil || !idx.allowed[req.Path] {
		http.Error(w, "許可範囲外です", 403)
		return
	}
	data, err := c.read(req.Path, 4<<20)
	if err != nil {
		http.Error(w, "ファイルを読み直せません。再読み込みしてください", 409)
		return
	}
	src := search.Parse(data)
	if src.Version != req.Version {
		http.Error(w, "原文が更新されました。再読み込みしてください", 409)
		return
	}
	if req.End > len(src.Lines) {
		http.Error(w, "ファイル末尾を超えています", 400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(search.Chunk{LineRange: search.LineRange{Start: req.Start, End: req.End}, Lines: src.Lines[req.Start:req.End]})
}
