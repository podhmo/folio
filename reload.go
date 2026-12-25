package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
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
	agent bool
	mu    sync.Mutex
	subs  map[*subscription]bool
}

type subscription struct {
	accept  func(string) bool
	wake    chan struct{}
	pending map[string]bool
}

func (u *updates) publish(paths []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for sub := range u.subs {
		for _, p := range paths {
			if sub.accept(p) {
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
	c.acceptReload(w, r)
}

// The loopback endpoint authenticates with a token, the Unix socket by its
// private parent directory. Both transports enforce the same request limits.
func (c *catalog) acceptReload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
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

// One POST stream per interested tab. Use the same Origin and X-Folio checks
// as /view. Each line is a complete JSON message, including the ready marker.
func (c *catalog) events(w http.ResponseWriter, r *http.Request) {
	var req eventRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "invalid subscription", 400)
		return
	}
	flush := http.NewResponseController(w)
	err := c.follow(r.Context(), req, func(v any) bool {
		w.Header().Set("Content-Type", "application/x-ndjson")
		return json.NewEncoder(w).Encode(v) == nil && flush.Flush() == nil
	})
	if err != nil {
		http.Error(w, err.Error(), 400)
	}
}

// follow sends a ready message, then batches of changed paths, until ctx ends
// or send reports false. It returns an error only before the ready message.
func (c *catalog) follow(ctx context.Context, req eventRequest, send func(v any) bool) error {
	if !slices.Contains([]string{"", "md", "all"}, req.Watch) {
		return errors.New("invalid subscription")
	}
	idx, err := c.index(req.Exploration, false)
	if err != nil {
		return err
	}
	if req.Cwd != "" && !fs.ValidPath(req.Cwd) {
		return errors.New("invalid cwd")
	}
	s := &subscription{accept: req.matcher(c.explicit), wake: make(chan struct{}, 1), pending: map[string]bool{}}
	known := map[string]bool{}
	for path := range idx.allowed {
		if s.accept(path) {
			known[path] = true
		}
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
	var watcher *treeWatch
	if req.Watch != "" {
		watcher, err = c.watch(req, idx.options, s.accept)
		if err != nil {
			return err
		}
		defer watcher.Close()
		changes, failures = watcher.Events, watcher.Errors
	}
	if !send(map[string]bool{"ready": true}) {
		return nil
	}
	pending := map[string]bool{}
	var tick <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-failures:
			return nil
		case e, ok := <-changes:
			if !ok {
				return nil
			}
			if err := watcher.handle(e, known, pending); err != nil {
				send(map[string]string{"error": err.Error()})
				return nil
			}
		case <-s.wake:
			u.mu.Lock()
			maps.Copy(pending, s.pending)
			clear(s.pending)
			u.mu.Unlock()
		case <-tick:
			paths, err := c.discover(ctx, idx.options, known, pending)
			if err != nil {
				return nil
			}
			if len(paths) > 0 && !send(map[string]any{"paths": paths}) {
				return nil
			}
			clear(pending)
			tick = nil
		}
		if tick == nil && len(pending) > 0 {
			tick = time.After(150 * time.Millisecond)
		}
	}
}
