//go:build linux || darwin

package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// The helper derives the same name from its physical cwd and each ancestor.
// A fixed, short path also works when the two shells have different TMPDIRs.
func (c *catalog) startAgent() (func(), error) {
	dir := fmt.Sprintf("/tmp/folio-%d", os.Geteuid())
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		return nil, err
	}
	if int(st.Uid) != os.Geteuid() || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&077 != 0 {
		return nil, fmt.Errorf("unsafe agent directory %s: expected private directory owned by current user", dir)
	}

	key := sha256.Sum256([]byte(c.root.Name()))
	base := filepath.Join(dir, fmt.Sprintf("%x", key[:16]))
	// Hold the lock until the listener is closed. After an unclean exit the
	// kernel releases it, so the next owner can safely unlink the stale socket.
	lock, err := os.OpenFile(base+".lock", os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.New("folio --agent already running for this root")
		}
		return nil, err
	}
	socket := base + ".sock"
	if info, err := os.Lstat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(socket); err != nil {
			lock.Close()
			return nil, err
		}
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		lock.Close()
		return nil, err
	}
	c.updates.agent = true
	server := &http.Server{
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/reload" || r.Header.Get("Origin") != "" {
				http.NotFound(w, r)
				return
			}
			c.acceptReload(w, r)
		}),
	}
	go func() {
		if err := server.Serve(ln); !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Printf("agent notification listener stopped: %v", err)
		}
	}()
	return func() {
		ln.Close()
		server.Close()
		lock.Close()
	}, nil
}
