package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed web
var assets embed.FS

type app struct {
	*catalog
	host     string
	commands map[string][]string
}
type action struct {
	Path, Command string
	Line          int
}

func (a *app) command(req action) (*exec.Cmd, error) {
	template := a.commands[req.Command]
	a.mu.Lock()
	ok := a.allowed[req.Path]
	a.mu.Unlock()
	if !ok || len(template) == 0 || req.Line < 1 {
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

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServerFS(web))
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
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != a.host || (r.Method == "POST" && (r.Header.Get("Origin") != "http://"+a.host || r.Header.Get("X-Folio") != "1")) {
			http.Error(w, "forbidden", 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		mux.ServeHTTP(w, r)
	})
}

func main() {
	port := flag.Int("port", 0, "loopback port")
	headless := flag.Bool("no-browser", false, "print URL only")
	defaults := flag.Bool("default-excludes", true, "skip .git and node_modules directories")
	var exclude []string
	flag.Func("exclude-dir", "prune directory name or ./relative/path (repeatable)", func(s string) error {
		s = strings.TrimSuffix(s, "/")
		name := strings.TrimPrefix(s, "./")
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\*?[]{}!") {
			return fmt.Errorf("expected a literal directory name or ./relative/path")
		}
		if strings.Contains(s, "/") {
			name = "/" + name
		}
		exclude = append(exclude, name)
		return nil
	})
	editor := flag.String("edit", `["code","--goto","{path}:{line}:{column}"]`, "editor argv (JSON)")
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	flag.Parse()
	if *defaults {
		exclude = append(exclude, ".git", "node_modules")
	}
	var args []string
	if flag.NArg() > 0 {
		args = flag.Args()
	}
	fromStdin := len(args) == 1 && args[0] == "-"
	if fromStdin {
		args = []string{}
		scan := bufio.NewScanner(os.Stdin)
		for scan.Scan() {
			if scan.Text() != "" {
				args = append(args, scan.Text())
			}
		}
		if err := scan.Err(); err != nil {
			log.Fatal(err)
		}
	}
	c, err := source(args, exclude, fromStdin)
	if err != nil {
		log.Fatal(err)
	}
	defer c.root.Close()
	if c.explicit == nil {
		if _, err := exec.LookPath("rg"); err != nil {
			log.Fatal("ripgrep (rg) をインストールしてください (brew install ripgrep / apt install ripgrep)")
		}
	}
	var edit []string
	if json.Unmarshal([]byte(*editor), &edit) != nil || len(edit) == 0 {
		log.Fatal("--edit requires a JSON array of arguments")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(*port))
	if err != nil {
		log.Fatal(err)
	}
	a := app{c, ln.Addr().String(), map[string][]string{"open": {opener, "{path}"}, "edit": edit}}
	url := "http://" + a.host + "/"
	fmt.Fprintln(os.Stderr, url)
	if !*headless {
		go func() {
			if err := exec.Command(opener, url).Run(); err != nil {
				log.Print(err)
			}
		}()
	}
	server := http.Server{Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.Serve(ln))
}
