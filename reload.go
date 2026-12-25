package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const maxReloadPaths = 1000

// The token authorizes notifications only. Never return path-specific results.
type updates struct {
	token string
	mu    sync.Mutex
	subs  map[*subscription]bool
}

type subscription struct {
	allowed map[string]bool
	wake    chan struct{}
	pending map[string]bool
}

func (u *updates) publish(paths []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for sub := range u.subs {
		for _, p := range paths {
			if sub.allowed[p] {
				sub.pending[p] = true
			}
		}
		if len(sub.pending) > 0 {
			select {
			case sub.wake <- struct{}{}:
			default:
			}
		}
	}
}

func (c *catalog) reload(w http.ResponseWriter, r *http.Request) {
	token := c.updates.token
	if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
		http.Error(w, "forbidden", 403)
		return
	}
	var batch struct {
		Cwd   string
		Paths []string
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&batch) != nil || dec.Decode(new(any)) != io.EOF || len(batch.Paths) < 1 || len(batch.Paths) > maxReloadPaths {
		http.Error(w, "invalid batch", 400)
		return
	}
	if paths := c.resolveBatch(batch.Cwd, batch.Paths); len(paths) > 0 {
		c.updates.publish(paths)
	}
	w.WriteHeader(202)
}

func (c *catalog) resolveBatch(cwd string, paths []string) []string {
	root := c.root.Name()
	if cwd == "" {
		cwd = "."
	}
	if slices.Contains(strings.Split(filepath.ToSlash(cwd), "/"), "..") {
		return nil
	}
	if !filepath.IsAbs(cwd) {
		cwd = filepath.Join(root, cwd)
	}
	cwd = filepath.Clean(cwd)
	base, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(base) {
		return nil
	}
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil || real != cwd {
		return nil
	}
	seen := map[string]bool{}
	for _, p := range paths {
		p = strings.TrimPrefix(p, "./")
		if !fs.ValidPath(p) || p == "." || strings.ContainsAny(p, "\\\x00") || filepath.IsAbs(p) {
			continue
		}
		path := filepath.ToSlash(filepath.Join(base, p))
		// An absent file may be a deletion. Only previously authorized names
		// can reach a subscriber. A replacement symlink must not be followed.
		st, err := c.root.Lstat(path)
		if err == nil && st.Mode().IsRegular() || errors.Is(err, fs.ErrNotExist) {
			seen[path] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

type eventRequest struct {
	Exploration        *exploration
	Cwd, Filter, Watch string
}

// Watch parents so atomic replacement and recreation of an indexed file work.
func (c *catalog) watch(mode string, allowed map[string]bool) (*fsnotify.Watcher, map[string]bool, error) {
	paths := map[string]bool{}
	dirs := map[string]bool{}
	for p := range allowed {
		if mode == "md" && !slices.Contains([]string{".md", ".markdown"}, strings.ToLower(filepath.Ext(p))) {
			continue
		}
		paths[p] = true
		dirs[filepath.Dir(p)] = true
	}
	if len(dirs) > 256 {
		return nil, nil, fmt.Errorf("監視先が 256 ディレクトリを超えています。パスを絞ってください")
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, nil, err
	}
	for dir := range dirs {
		full := filepath.Join(c.root.Name(), dir)
		real, err := filepath.EvalSymlinks(full)
		if err != nil || real != full || watcher.Add(full) != nil {
			watcher.Close()
			return nil, nil, fmt.Errorf("監視できません: %s", dir)
		}
	}
	return watcher, paths, nil
}

// One POST stream per interested tab. Use the same Origin and X-Folio checks
// as /view. Each line is a complete JSON message, including the ready marker.
func (c *catalog) events(w http.ResponseWriter, r *http.Request) {
	var req eventRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || !slices.Contains([]string{"", "md", "all"}, req.Watch) {
		http.Error(w, "invalid subscription", 400)
		return
	}
	idx, err := c.index(req.Exploration, false)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s := &subscription{allowed: map[string]bool{}, wake: make(chan struct{}, 1), pending: map[string]bool{}}
	files, _ := filter(idx.files, query{Cwd: req.Cwd, Filter: req.Filter})
	for _, f := range files {
		s.allowed[f.Path] = true
	}
	u := &c.updates
	u.mu.Lock()
	if u.subs == nil {
		u.subs = map[*subscription]bool{}
	}
	u.subs[s] = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); delete(u.subs, s); u.mu.Unlock() }()
	var changes <-chan fsnotify.Event
	var failures <-chan error
	var watched map[string]bool
	if req.Watch != "" {
		watcher, paths, err := c.watch(req.Watch, s.allowed)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		defer watcher.Close()
		changes, failures, watched = watcher.Events, watcher.Errors, paths
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	flush := http.NewResponseController(w)
	send := func(v any) bool { return json.NewEncoder(w).Encode(v) == nil && flush.Flush() == nil }
	if !send(map[string]bool{"ready": true}) {
		return
	}
	pending := map[string]bool{}
	var tick <-chan time.Time
	for {
		select {
		case <-r.Context().Done():
			return
		case <-failures:
			return
		case e, ok := <-changes:
			if !ok {
				return
			}
			path, err := filepath.Rel(c.root.Name(), e.Name)
			if err != nil || !watched[path] || e.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) == 0 {
				continue
			}
			pending[path] = true
		case <-s.wake:
			u.mu.Lock()
			maps.Copy(pending, s.pending)
			clear(s.pending)
			u.mu.Unlock()
		case <-tick:
			if !send(map[string]any{"paths": slices.Sorted(maps.Keys(pending))}) {
				return
			}
			clear(pending)
			tick = nil
		}
		if tick == nil && len(pending) > 0 {
			tick = time.After(150 * time.Millisecond)
		}
	}
}
