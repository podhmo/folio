package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

//go:embed web
var assets embed.FS

func main() {
	agent := flag.Bool("agent", false, "accept local folio-reload skill notifications (Linux/macOS)")
	cacheMiB := flag.Int64("thumbnail-cache-mib", 256, "disk budget for image previews in MiB (0 disables disk cache)")
	port := flag.Int("port", 0, "loopback port")
	headless := flag.Bool("no-browser", false, "print URL only")
	serveFiles := flag.Bool("serve-files", false, "serve indexed files for direct browser rendering on a separate loopback port")
	defaults := flag.Bool("default-excludes", true, "skip .git and node_modules directories")
	var exclude []string
	flag.Func("exclude-dir", "prune directory name or ./relative/path (repeatable)", func(s string) error {
		if _, err := exclusion(s); err != nil {
			return err
		}
		exclude = append(exclude, s)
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
	c.updates.token = os.Getenv("FOLIO_RELOAD_TOKEN")
	os.Unsetenv("FOLIO_RELOAD_TOKEN")
	if *cacheMiB < 0 || *cacheMiB > math.MaxInt64>>20 {
		log.Fatal("invalid --thumbnail-cache-mib")
	}
	c.thumbnails = userThumbnails(*cacheMiB << 20)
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
	if *agent {
		stop, err := c.startAgent()
		if err != nil {
			log.Fatal(err)
		}
		defer stop()
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)
		go func() {
			<-signals
			ln.Close()
		}()
	}
	a := app{catalog: c, host: ln.Addr().String(), commands: map[string][]string{"open": {opener, "{path}"}, "edit": edit}}
	if *serveFiles {
		fileLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		a.fileHost = fileLn.Addr().String()
		a.fileBase = "http://" + a.fileHost
		fileServer := http.Server{Handler: a.fileHandler(), ReadHeaderTimeout: 5 * time.Second}
		go func() {
			if err := fileServer.Serve(fileLn); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				log.Print(err)
			}
		}()
		defer fileServer.Close()
	}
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
	if err := server.Serve(ln); !errors.Is(err, net.ErrClosed) {
		log.Fatal(err)
	}
}
