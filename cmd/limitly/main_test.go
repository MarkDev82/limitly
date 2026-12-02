package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/MarkDev82/limitly/internal/update"
)

func fakeLatest(t *testing.T, tag string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/"+update.Repo+"/releases/tag/"+tag, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestUpdateCommandRouting(t *testing.T) {
	t.Setenv("LIMITLY_HOME", t.TempDir())
	oldVersion, oldFactory := version, newUpdateClient
	defer func() { version, newUpdateClient = oldVersion, oldFactory }()

	exe := filepath.Join(t.TempDir(), "limitly.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	base := fakeLatest(t, "v0.5.0")
	version = "v0.4.0"
	newUpdateClient = func() *update.Client { return &update.Client{Version: version, Base: base, Exe: exe} }

	if got := run([]string{"update", "--check"}); got != 10 {
		t.Errorf("--check with news: exit %d, want 10", got)
	}
	version = "v0.5.0"
	if got := run([]string{"update", "--check"}); got != 0 {
		t.Errorf("--check up to date: exit %d, want 0", got)
	}
	// `update --version X` must reach runUpdate, not print the version and exit 0
	if got := run([]string{"update", "--version", "bogus"}); got != 2 {
		t.Errorf("--version bogus: exit %d, want 2", got)
	}
	if got := run([]string{"update", "--check", "--version", "v0.5.0"}); got != 2 {
		t.Errorf("--check with --version: exit %d, want 2", got)
	}
	version = "dev"
	if got := run([]string{"update"}); got != 1 {
		t.Errorf("dev build: exit %d, want 1", got)
	}
	if got := run([]string{"--version"}); got != 0 {
		t.Errorf("--version: exit %d", got)
	}
}
