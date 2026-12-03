package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MarkDev82/limitly/internal/atomicfile"
	"github.com/MarkDev82/limitly/internal/proc"
	"github.com/MarkDev82/limitly/internal/safetext"
)

// rename can be replaced by tests.
var rename = atomicfile.Rename

var exePath = func() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}()

// ExePath is the path of the running executable, fixed when the process started (on
// Windows os.Executable() is not reliable once the file has been renamed).
func ExePath() string { return exePath }

// ErrBusy means another limitly is installing right now.
var ErrBusy = errors.New("another limitly is updating")

// ErrNotSupported means this copy cannot replace itself.
type ErrNotSupported struct{ Reason string }

func (e ErrNotSupported) Error() string { return e.Reason }

// ErrSwapStuck is the double failure of a swap: limitly.exe is missing. Both files are kept.
type ErrSwapStuck struct {
	Old, New, Exe string
	Cause         error
}

func (e *ErrSwapStuck) Error() string {
	return fmt.Sprintf("the update could not be completed and %s is missing: rename %q to %q, or run the installer again (%v)", e.Exe, e.Old, e.Exe, e.Cause)
}

// Options tune Install.
type Options struct {
	AllowDowngrade bool
	Progress       func(done, total int64)
}

// Result describes what Install did.
type Result struct {
	Tag, Path           string
	Already, Downgraded bool
}

func (c *Client) exe() string {
	if c.Exe != "" {
		return c.Exe
	}
	return ExePath()
}

// CanSelfUpdate says whether this copy may replace itself, and why not.
func (c *Client) CanSelfUpdate() (bool, string) {
	if !IsRelease(c.Version) {
		return false, "development build"
	}
	exe := c.exe()
	if exe == "" {
		return false, "cannot locate the executable"
	}
	low := strings.ToLower(filepath.ToSlash(exe))
	if d := os.Getenv("GOBIN"); d != "" && strings.HasPrefix(low, strings.ToLower(filepath.ToSlash(d))+"/") ||
		strings.Contains(low, "/go/bin/") {
		return false, "installed with go install: run go install github.com/MarkDev82/limitly/cmd/limitly@latest"
	}
	for _, m := range []string{"/windowsapps/", "/scoop/", "/chocolatey/", "/cellar/", "/homebrew/", "/node_modules/", "/winget/"} {
		if strings.Contains(low, m) {
			return false, "installed by a package manager (npm, Scoop, winget, Homebrew...): update it with that tool"
		}
	}
	f, err := os.CreateTemp(filepath.Dir(exe), "limitly.update-probe-*")
	if err != nil {
		return false, "no write permission in " + filepath.Dir(exe)
	}
	f.Close()
	os.Remove(f.Name())
	return true, ""
}

func (c *Client) verify(ctx context.Context, exe string) (string, error) {
	if c.Verify != nil {
		return c.Verify(ctx, exe)
	}
	tmp, err := os.MkdirTemp("", "limitly-verify-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"LIMITLY_HOME=" + tmp, "TEMP=" + tmp, "TMP=" + tmp}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	res, err := proc.Run(ctx, 10*time.Second, proc.Cmd{Name: exe, Args: []string{"--version"}, Dir: tmp, Env: env, ReplaceEnv: true, MaxOutput: 64 << 10})
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(res.Stdout))
	if len(f) < 2 || f[0] != "limitly" {
		return "", errors.New("the candidate did not answer --version")
	}
	return f[1], nil
}

// Install downloads tag, checks it, and replaces the running executable.
func (c *Client) Install(ctx context.Context, tag string, o Options) (res Result, err error) {
	exe := c.exe()
	if ok, why := c.CanSelfUpdate(); !ok {
		return res, ErrNotSupported{why}
	}
	if !ValidTag(tag) {
		return res, fmt.Errorf("%q is not a release tag", tag)
	}
	if testing.Testing() && exe == os.Args[0] {
		return res, errors.New("refusing to replace the test binary")
	}
	dir := filepath.Dir(exe)
	unlock, err := lockInstall(dir)
	if err != nil {
		return res, err
	}
	defer unlock()

	cur, verr := c.verify(ctx, exe)
	if verr != nil {
		cur = c.Version
	}
	if !o.AllowDowngrade && !Newer(cur, tag) {
		return Result{Tag: cur, Path: exe, Already: true}, nil
	}
	res.Downgraded = o.AllowDowngrade && Newer(tag, cur)

	asset := AssetName(tag, c.goos(), c.goarch())
	list, err := c.get(ctx, c.url(tag, ChecksumsName), maxChecksums)
	if err != nil {
		return res, err
	}
	want, err := expectedSum(list, asset)
	if err != nil {
		return res, err
	}
	archive, err := c.get(ctx, c.url(tag, asset), maxArchive)
	if err != nil {
		return res, err
	}
	if o.Progress != nil {
		o.Progress(int64(len(archive)), int64(len(archive)))
	}
	if got := sum(archive); got != want {
		return res, fmt.Errorf("Checksum mismatch for %s (expected %s, got %s). Nothing was installed.", asset, want, got)
	}
	cand, err := extractBinary(archive, c.goos(), dir)
	if err != nil {
		return res, err
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(cand)
		}
	}()
	candSum, err := fileSum(cand)
	if err != nil {
		return res, err
	}
	if v, err := c.verify(ctx, cand); err != nil || v != tag {
		return res, fmt.Errorf("the downloaded program does not report %s (%s)", tag, safetext.Clean(fmt.Sprint(v, err), 80))
	}
	if again, err := fileSum(cand); err != nil || again != candSum {
		return res, errors.New("the downloaded program changed while it was being checked")
	}
	if err := swap(exe, cand); err != nil {
		var stuck *ErrSwapStuck
		keep = errors.As(err, &stuck)
		return res, err
	}
	st := ReadState()
	st.Installed, st.Latest = tag, tag
	_ = WriteState(st)
	res.Tag, res.Path = tag, exe
	return res, nil
}

func fileSum(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	return sum(b), nil
}

// ---- lock ------------------------------------------------------------------

const lockName = "limitly.update.lock"

// lockInstall takes a lock file next to the executable (not in the cache: two panels with
// different LIMITLY_HOME run the same exe). A lock whose owner died, or that is older than
// 10 minutes, is stolen by renaming it away first.
func lockInstall(dir string) (func(), error) {
	p := filepath.Join(dir, lockName)
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d %d", os.Getpid(), time.Now().Unix())
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if !lockStale(p) {
			return nil, ErrBusy
		}
		away := fmt.Sprintf("%s.stale-%d-%d", p, os.Getpid(), time.Now().UnixNano())
		if rename(p, away) == nil {
			os.Remove(away)
		}
	}
	return nil, ErrBusy
}

func lockStale(p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	if time.Since(fi.ModTime()) > 10*time.Minute {
		return true
	}
	b, _ := os.ReadFile(p)
	if f := strings.Fields(string(b)); len(f) > 0 {
		if pid, err := strconv.Atoi(f[0]); err == nil && pid > 0 {
			return !proc.Alive(pid)
		}
	}
	return false
}

// Cleanup tidies the executable's folder at start-up: it restores limitly from the newest
// .old when it is missing (an update that failed twice), then removes old files, an orphan
// lock and candidates older than 10 minutes (a neighbour may be mid-install).
func Cleanup(exe string) {
	if exe == "" {
		return
	}
	if _, err := os.Stat(exe); err != nil {
		olds, _ := filepath.Glob(exe + ".old*")
		sort.Slice(olds, func(i, j int) bool {
			a, _ := os.Stat(olds[i])
			b, _ := os.Stat(olds[j])
			return a != nil && b != nil && a.ModTime().After(b.ModTime())
		})
		if len(olds) > 0 && rename(olds[0], exe) == nil {
			olds = olds[1:]
		}
		_ = olds
	}
	if _, err := os.Stat(exe); err != nil {
		return // never delete the only copy
	}
	dir := filepath.Dir(exe)
	olds, _ := filepath.Glob(exe + ".old*")
	for _, f := range olds {
		os.Remove(f)
	}
	cands, _ := filepath.Glob(filepath.Join(dir, "limitly.update-*"))
	for _, f := range cands {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > 10*time.Minute {
			os.Remove(f)
		}
	}
	if l := filepath.Join(dir, lockName); lockStale(l) {
		os.Remove(l)
	}
}
