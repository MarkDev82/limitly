// Command fakegithub serves a dist folder the way github.com serves releases, so the
// updater can be tested end to end without the network:
//
//	fakegithub -dist dist -tag v0.5.0 [-addr 127.0.0.1:0]
//
// It prints "listening http://127.0.0.1:PORT" and serves
// /MarkDev82/limitly/releases/latest (a redirect to the tag page) and
// /MarkDev82/limitly/releases/download/<tag>/<file>.
package main

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func main() {
	dist := flag.String("dist", "dist", "folder with the release files")
	tag := flag.String("tag", "", "tag served as the latest release (v1.2.3)")
	addr := flag.String("addr", "127.0.0.1:0", "listen address (loopback only)")
	flag.Parse()
	if *tag == "" {
		fmt.Fprintln(os.Stderr, "fakegithub: -tag is required")
		os.Exit(2)
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
		fmt.Fprintln(os.Stderr, "fakegithub: -addr must be on the loopback interface")
		os.Exit(2)
	}
	const repo = "/MarkDev82/limitly/releases/"
	mux := http.NewServeMux()
	mux.HandleFunc(repo+"latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, repo+"tag/"+*tag, http.StatusFound)
	})
	mux.HandleFunc(repo+"download/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, repo+"download/")
		t, name := path.Split(rest)
		if strings.TrimSuffix(t, "/") != *tag || name == "" || name != filepath.Base(name) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(*dist, name))
	})
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakegithub:", err)
		os.Exit(1)
	}
	fmt.Printf("listening http://%s\n", ln.Addr())
	_ = os.Stdout.Sync()
	_ = http.Serve(ln, mux)
}
