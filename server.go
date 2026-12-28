package main

import (
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type app struct {
	*catalog
	host               string
	commands           map[string][]string
	fileHost, fileBase string
}
type action struct {
	Path, Command string
	Line          int
	Exploration   *exploration
}

func (a *app) command(req action) (*exec.Cmd, error) {
	template := a.commands[req.Command]
	if len(template) == 0 || req.Line < 1 {
		return nil, fs.ErrPermission
	}
	idx, err := a.index(req.Exploration, false)
	if err != nil || !idx.allowed[req.Path] {
		return nil, fs.ErrPermission
	}
	abs := filepath.Join(a.root.Name(), req.Path)
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || real != abs {
		return nil, fs.ErrPermission
	}
	info, err := a.root.Lstat(req.Path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fs.ErrPermission
	}
	replace := strings.NewReplacer("{path}", abs, "{line}", strconv.Itoa(req.Line), "{column}", "1")
	args := []string{}
	for _, s := range template[1:] {
		args = append(args, replace.Replace(s))
	}
	return exec.Command(template[0], args...), nil
}

func (c *catalog) cachedGeneration(generation uint64) *snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, idx := range c.recent {
		if idx.generation == generation {
			return idx
		}
	}
	return nil
}

const assetCSP = "default-src 'none'; script-src 'none'; connect-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; img-src 'self' data:; media-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self' data:"

func (a *app) indexedPath(rest string) (uint64, string, *snapshot, bool) {
	version, path, ok := strings.Cut(rest, "/")
	generation, err := strconv.ParseUint(version, 10, 64)
	if !ok || err != nil || !fs.ValidPath(path) {
		return 0, "", nil, false
	}
	idx := a.cachedGeneration(generation)
	if idx == nil || !idx.allowed[path] {
		return 0, "", nil, false
	}
	return generation, path, idx, true
}

func (a *app) serveIndexedFile(w http.ResponseWriter, r *http.Request, path string) {
	info, err := a.root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	f, err := a.root.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// fileHandler serves only files already permitted by a cached exploration.
// It is intended for a separate loopback listener so rendered HTML is isolated
// from the privileged endpoints of the main application origin.
func (a *app) fileHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.fileHost {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", 405)
			return
		}
		if rest, ok := strings.CutPrefix(r.URL.Path, "/files/"); ok {
			_, path, _, valid := a.indexedPath(rest)
			if !valid {
				http.NotFound(w, r)
				return
			}
			a.serveIndexedFile(w, r, path)
			return
		}
		http.NotFound(w, r)
	})
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(assets, "web")
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
		rest, _ := strings.CutPrefix(r.URL.Path, "/assets/")
		_, path, _, valid := a.indexedPath(rest)
		if !valid {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", assetCSP)
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		a.serveIndexedFile(w, r, path)
	})
	mux.Handle("GET /", http.FileServerFS(web))
	mux.HandleFunc("POST /events", a.events)
	mux.HandleFunc("POST /range", a.expand)
	mux.HandleFunc("POST /thumbnail", a.thumbnail)
	mux.HandleFunc("POST /view", func(w http.ResponseWriter, r *http.Request) {
		var q query
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		result, err := a.view(r.Context(), q)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		result.ServeBase = a.fileBase
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("POST /action", func(w http.ResponseWriter, r *http.Request) {
		var req action
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		cmd, err := a.command(req)
		if err != nil {
			http.Error(w, err.Error(), 403)
			return
		}
		if err := cmd.Start(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		go func() {
			if err := cmd.Wait(); err != nil {
				log.Print(err)
			}
		}()
		w.WriteHeader(204)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https: http:; media-src 'self'; frame-src 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Host == a.host && r.Method == "POST" && r.URL.Path == "/reload" && r.Header.Get("Origin") == "" {
			a.reload(w, r)
			return
		}
		if r.Host != a.host || (r.Method == "POST" && (r.Header.Get("Origin") != "http://"+a.host || r.Header.Get("X-Folio") != "1")) {
			http.Error(w, "forbidden", 403)
			return
		}
		limit := int64(64 << 10)
		// Loaded paths for a multi-page refresh can exceed the usual request limit.
		if r.URL.Path == "/view" {
			limit = 4 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	})
}
