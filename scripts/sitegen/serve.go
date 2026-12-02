package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// serve previews the site folder on this computer only. It sends the headers that vercel.json
// sends to every path (the Content-Security-Policy above all, so a violation shows up here and
// not on the public site) and answers a missing path with 404.html, like Vercel does.
func serve(addr, dir string) error {
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	headers := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(dir, "vercel.json")); err == nil {
		var cfg struct {
			Headers []struct {
				Source  string `json:"source"`
				Headers []struct{ Key, Value string }
			}
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			return fmt.Errorf("vercel.json: %w", err)
		}
		for _, h := range cfg.Headers {
			if h.Source == "/(.*)" {
				for _, kv := range h.Headers {
					headers[kv.Key] = kv.Value
				}
			}
		}
	}
	files := http.FileServer(http.Dir(dir))
	notFound, _ := os.ReadFile(filepath.Join(dir, "404.html"))
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.Header().Set("Cache-Control", "no-store")
		p := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(r.URL.Path, "/")))
		if st, err := os.Stat(p); err != nil || (st.IsDir() && !fileExists(filepath.Join(p, "index.html"))) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			if notFound != nil {
				w.Write(notFound)
			} else {
				fmt.Fprint(w, "404")
			}
			return
		}
		files.ServeHTTP(w, r)
	})
	fmt.Printf("serving %s at http://%s/ (Ctrl-C to stop)\n", filepath.ToSlash(dir), addr)
	return http.ListenAndServe(addr, h)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
