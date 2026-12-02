package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNewerAndIsRelease(t *testing.T) {
	cases := []struct {
		cur, cand string
		want      bool
	}{
		{"v0.4.0", "v0.5.0", true}, {"v0.9.0", "v0.10.0", true}, {"v1.0.0", "v0.99.9", false},
		{"v0.5.0", "v0.5.0", false}, {"dev", "v0.5.0", false}, {"(devel)", "v0.5.0", false}, {"", "v0.5.0", false},
		{"v0.4.1-0.20261202093011-abcdef012345", "v0.5.0", false}, {"v0.4.0", "garbage", false}, {"v0.4.0", "v0.5.0-rc1", false},
	}
	for _, c := range cases {
		if got := Newer(c.cur, c.cand); got != c.want {
			t.Errorf("Newer(%q,%q)=%v", c.cur, c.cand, got)
		}
	}
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("LIMITLY_HOME", t.TempDir())
	t.Setenv("LIMITLY_UPDATE_BASE", "")
}

// fakeGitHub serves a release tag with an archive for the given goos.
type fakeGitHub struct {
	srv     *httptest.Server
	tag     string
	archive []byte
	sums    string
	hits    int
}

func zipOf(files map[string][]byte) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for n, c := range files {
		w, _ := zw.Create(n)
		w.Write(c)
	}
	zw.Close()
	return b.Bytes()
}

func tarOf(files map[string][]byte) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for n, c := range files {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(c)), Typeflag: tar.TypeReg})
		tw.Write(c)
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func newFake(t *testing.T, goos string, archive []byte) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{tag: "v9.9.9", archive: archive}
	asset := AssetName(f.tag, goos, "amd64")
	f.sums = sum(archive) + "  " + asset + "\n"
	mux := http.NewServeMux()
	mux.HandleFunc("/"+Repo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		f.hits++
		http.Redirect(w, r, "/"+Repo+"/releases/tag/"+f.tag, http.StatusFound)
	})
	mux.HandleFunc("/"+Repo+"/releases/download/"+f.tag+"/"+ChecksumsName, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(f.sums)) })
	mux.HandleFunc("/"+Repo+"/releases/download/"+f.tag+"/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(f.archive) })
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func fakeVerify(_ context.Context, exe string) (string, error) {
	b, err := os.ReadFile(exe)
	if err != nil {
		return "", err
	}
	switch {
	case strings.HasPrefix(string(b), "NEW"):
		return "v9.9.9", nil
	case strings.HasPrefix(string(b), "WRONG"):
		return "v1.2.3", nil
	}
	return "v0.4.0", nil
}

func clientFor(t *testing.T, f *fakeGitHub, goos string) (*Client, string) {
	t.Helper()
	dir := t.TempDir()
	name := "limitly"
	if goos == "windows" {
		name = "limitly.exe"
	}
	exe := filepath.Join(dir, name)
	os.WriteFile(exe, []byte("OLD"), 0o755)
	return &Client{Version: "v0.4.0", Base: f.srv.URL, Exe: exe, GOOS: goos, GOARCH: "amd64", Verify: fakeVerify}, exe
}

func TestLatestAndCheckCache(t *testing.T) {
	isolate(t)
	f := newFake(t, "windows", zipOf(map[string][]byte{"limitly.exe": []byte("NEW")}))
	c, _ := clientFor(t, f, "windows")
	if tag, err := c.Latest(context.Background()); err != nil || tag != "v9.9.9" {
		t.Fatalf("%q %v", tag, err)
	}
	f.hits = 0
	for i := 0; i < 3; i++ {
		st, err := c.Check(context.Background(), false)
		if err != nil || st.Latest != "v9.9.9" {
			t.Fatalf("%+v %v", st, err)
		}
	}
	if f.hits != 1 {
		t.Fatalf("asked GitHub %d times, want 1", f.hits)
	}
	c.Check(context.Background(), true)
	if f.hits != 2 {
		t.Fatalf("force should ask again, hits=%d", f.hits)
	}
}

func TestLatestErrors(t *testing.T) {
	isolate(t)
	for name, h := range map[string]http.HandlerFunc{
		"404":     func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"garbage": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/x/releases/tag/nightly", 302) },
	} {
		srv := httptest.NewServer(h)
		c := &Client{Version: "v0.4.0", Base: srv.URL}
		if _, err := c.Latest(context.Background()); err == nil {
			t.Errorf("%s: want an error", name)
		}
		srv.Close()
	}
	// an error is remembered for an hour
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := &Client{Version: "v0.4.0", Base: srv.URL}
	c.Check(context.Background(), false)
	if st := ReadState(); st.LastError == "" {
		t.Fatal("error not recorded")
	}
}

func TestBaseOverrideLoopbackOnly(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:9": "http://127.0.0.1:9", "http://localhost:1": "http://localhost:1",
		"https://evil.example.com": defaultBase, "http://evil.example.com": defaultBase, "ftp://127.0.0.1": defaultBase,
	} {
		t.Setenv("LIMITLY_UPDATE_BASE", in)
		if got := (&Client{}).base(); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
	t.Setenv("LIMITLY_UPDATE_BASE", "https://evil.example.com")
	if !BaseOverrideIgnored() {
		t.Error("an ignored override must be reported")
	}
}

func TestInstallHappyPathWindowsAndTar(t *testing.T) {
	for _, goos := range []string{"windows", "linux"} {
		isolate(t)
		var arc []byte
		if goos == "windows" {
			arc = zipOf(map[string][]byte{"limitly.exe": []byte("NEWBINARY"), "README.md": []byte("x")})
		} else {
			arc = tarOf(map[string][]byte{"limitly": []byte("NEWBINARY"), "LICENSE": []byte("x")})
		}
		f := newFake(t, goos, arc)
		c, exe := clientFor(t, f, goos)
		res, err := c.Install(context.Background(), "v9.9.9", Options{})
		if err != nil || res.Already {
			t.Fatalf("%s: %+v %v", goos, res, err)
		}
		if b, _ := os.ReadFile(exe); string(b) != "NEWBINARY" {
			t.Fatalf("%s: exe is %q", goos, b)
		}
		if st := ReadState(); st.Installed != "v9.9.9" {
			t.Fatalf("state %+v", st)
		}
		Cleanup(exe)
		left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "limitly.update-*"))
		if len(left) != 0 {
			t.Fatalf("temporary files left: %v", left)
		}
	}
}

func TestInstallRejectsBadChecksumAndLeavesExeAlone(t *testing.T) {
	isolate(t)
	f := newFake(t, "windows", zipOf(map[string][]byte{"limitly.exe": []byte("NEW")}))
	f.sums = strings.Repeat("0", 64) + "  " + AssetName(f.tag, "windows", "amd64") + "\n"
	c, exe := clientFor(t, f, "windows")
	before := sum([]byte("OLD"))
	_, err := c.Install(context.Background(), "v9.9.9", Options{})
	if err == nil || !strings.Contains(err.Error(), "Checksum mismatch") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(exe); sum(b) != before {
		t.Fatal("the executable changed")
	}
	if ents, _ := os.ReadDir(filepath.Dir(exe)); len(ents) != 1 {
		t.Fatalf("folder not left as it was: %v", ents)
	}
}

func TestInstallRefusesWrongVersionAndNeedsFlagToDowngrade(t *testing.T) {
	isolate(t)
	f := newFake(t, "windows", zipOf(map[string][]byte{"limitly.exe": []byte("WRONGx")}))
	c, _ := clientFor(t, f, "windows")
	if _, err := c.Install(context.Background(), "v9.9.9", Options{}); err == nil {
		t.Fatal("a candidate reporting another version must not be installed")
	}
	// already current / older: nothing happens unless downgrading is explicit
	c.Version = "v9.9.9"
	c.Verify = func(context.Context, string) (string, error) { return "v9.9.9", nil }
	res, err := c.Install(context.Background(), "v9.9.9", Options{})
	if err != nil || !res.Already {
		t.Fatalf("%+v %v", res, err)
	}
	f2 := newFake(t, "windows", zipOf(map[string][]byte{"limitly.exe": []byte("NEW")}))
	f2.tag = "v9.9.9"
	c2, _ := clientFor(t, f2, "windows")
	c2.Version = "v10.0.0"
	c2.Verify = func(_ context.Context, exe string) (string, error) {
		if b, _ := os.ReadFile(exe); strings.HasPrefix(string(b), "NEW") {
			return "v9.9.9", nil
		}
		return "v10.0.0", nil
	}
	if res, _ := c2.Install(context.Background(), "v9.9.9", Options{}); !res.Already {
		t.Fatal("must not go back without AllowDowngrade")
	}
	res, err = c2.Install(context.Background(), "v9.9.9", Options{AllowDowngrade: true})
	if err != nil || !res.Downgraded {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestLockBusyStaleAndSharedAcrossHomes(t *testing.T) {
	dir := t.TempDir()
	un, err := lockInstall(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockInstall(dir); !errors.Is(err, ErrBusy) {
		t.Fatalf("second lock: %v", err)
	}
	un()
	// a lock left by a dead process is stolen
	os.WriteFile(filepath.Join(dir, lockName), []byte("2147480000 1"), 0o644)
	un, err = lockInstall(dir)
	if err != nil {
		t.Fatalf("stale lock not stolen: %v", err)
	}
	un()
}

func TestCanSelfUpdate(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "limitly.exe")
	os.WriteFile(exe, nil, 0o755)
	if ok, _ := (&Client{Version: "v0.4.0", Exe: exe}).CanSelfUpdate(); !ok {
		t.Error("a release in a writable folder can update")
	}
	for _, v := range []string{"dev", "(devel)", "v0.4.1-0.20261202093011-abcdef012345"} {
		if ok, why := (&Client{Version: v, Exe: exe}).CanSelfUpdate(); ok || why != "development build" {
			t.Errorf("%s: %v %q", v, ok, why)
		}
	}
	gobin := filepath.Join(dir, "go", "bin")
	os.MkdirAll(gobin, 0o755)
	g := filepath.Join(gobin, "limitly.exe")
	os.WriteFile(g, nil, 0o755)
	if ok, why := (&Client{Version: "v0.4.0", Exe: g}).CanSelfUpdate(); ok || !strings.Contains(why, "go install") {
		t.Errorf("go install copy: %v %q", ok, why)
	}
}

func TestExtractLimits(t *testing.T) {
	dir := t.TempDir()
	if _, err := extractBinary(zipOf(map[string][]byte{"../evil.exe": []byte("x"), "x/limitly.exe": []byte("x")}), "windows", dir); err == nil {
		t.Error("only a root entry named limitly.exe is accepted")
	}
	if _, err := extractBinary(zipOf(map[string][]byte{"README.md": []byte("x")}), "windows", dir); err == nil {
		t.Error("no binary must be an error")
	}
	big := bytes.Repeat([]byte{0}, 300<<20)
	if _, err := extractBinary(tarJunkFirst(big), "linux", dir); err == nil {
		t.Error("a compressible non-target entry must hit the unpacked limit")
	}
	p, err := extractBinary(tarOf(map[string][]byte{"limitly": []byte("hello")}), "linux", dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Size() != 5 {
		t.Fatalf("size %d", fi.Size())
	}
}

func TestDownloadLimitsAndRedirects(t *testing.T) {
	isolate(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Header().Set("Transfer-Encoding", "chunked")
			w.Write(bytes.Repeat([]byte("a"), 100))
			w.(http.Flusher).Flush()
			w.Write(bytes.Repeat([]byte("a"), 100))
		case "/away":
			http.Redirect(w, r, "https://evil.example.com/x", 302)
		}
	}))
	defer srv.Close()
	c := &Client{Version: "v0.4.0", Base: srv.URL}
	if _, err := c.get(context.Background(), srv.URL+"/big", 150); err == nil {
		t.Error("chunked body over the cap must fail")
	}
	if _, err := c.get(context.Background(), srv.URL+"/away", 150); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("foreign redirect: %v", err)
	}
}

func TestCleanup(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "limitly.exe")
	write := func(n string, age time.Duration) string {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
		return p
	}
	write("limitly.exe", 0)
	write("limitly.exe.old", time.Hour)
	write("limitly.exe.old-123", time.Hour)
	oldCand := write("limitly.update-99.exe", time.Hour)
	freshCand := write("limitly.update-98.exe", time.Minute)
	other := write("limitly.exe.bak", time.Hour)
	Cleanup(exe)
	for _, gone := range []string{filepath.Join(dir, "limitly.exe.old"), filepath.Join(dir, "limitly.exe.old-123"), oldCand} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s should be gone", gone)
		}
	}
	for _, kept := range []string{freshCand, other, exe} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s should stay", kept)
		}
	}
}

func TestCleanupRestoresAMissingExe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "limitly.exe")
	os.WriteFile(exe+".old", []byte("OLD"), 0o755)
	Cleanup(exe)
	if b, err := os.ReadFile(exe); err != nil || string(b) != "OLD" {
		t.Fatalf("not restored: %v %q", err, b)
	}
}

func TestAssetNamesMatchReleaseScript(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "scripts", "release.ps1"))
	if err != nil {
		t.Skip("release script not available")
	}
	s := string(b)
	for _, want := range []string{"limitly_${ver}_${os}_${arch}", "$name.zip", "$name.tar.gz", "checksums.txt"} {
		if !strings.Contains(s, want) {
			t.Errorf("release.ps1 no longer contains %q: update internal/update/check.go AssetName", want)
		}
	}
	if AssetName("v0.5.0", "windows", "arm64") != "limitly_0.5.0_windows_arm64.zip" || AssetName("v0.5.0", "linux", "amd64") != "limitly_0.5.0_linux_amd64.tar.gz" {
		t.Error("asset names")
	}
	_ = runtime.GOOS
}

func tarJunkFirst(junk []byte) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "junk", Mode: 0o644, Size: int64(len(junk)), Typeflag: tar.TypeReg})
	tw.Write(junk)
	tw.WriteHeader(&tar.Header{Name: "limitly", Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
	tw.Write([]byte("x"))
	tw.Close()
	gz.Close()
	return b.Bytes()
}
