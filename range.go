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

// statusError carries the HTTP status a failed read maps to.
type statusError struct {
	status int
	text   string
}

func (e statusError) Error() string { return e.text }

// Only the immutable revision that produced the visible chunks may be extended.
func (c *catalog) readRange(req readRequest) (search.Chunk, error) {
	var none search.Chunk
	if req.Start < 0 || req.End <= req.Start || req.End-req.Start > 2000 {
		return none, statusError{400, "展開範囲が不正です"}
	}
	idx, err := c.index(req.Exploration, false)
	if err != nil || !idx.allowed[req.Path] {
		return none, statusError{403, "許可範囲外です"}
	}
	data, err := c.read(req.Path, 4<<20)
	if err != nil {
		return none, statusError{409, "ファイルを読み直せません。再読み込みしてください"}
	}
	src := search.Parse(data)
	if src.Version != req.Version {
		return none, statusError{409, "原文が更新されました。再読み込みしてください"}
	}
	if req.End > len(src.Lines) {
		return none, statusError{400, "ファイル末尾を超えています"}
	}
	return search.Chunk{LineRange: search.LineRange{Start: req.Start, End: req.End}, Lines: src.Lines[req.Start:req.End]}, nil
}

func (c *catalog) expand(w http.ResponseWriter, r *http.Request) {
	var req readRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "展開範囲が不正です", 400)
		return
	}
	chunk, err := c.readRange(req)
	if failed, ok := err.(statusError); ok {
		http.Error(w, failed.text, failed.status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(chunk)
}
