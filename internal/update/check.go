package update

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/safetext"
)

// Repo is the GitHub repository releases are read from.
const Repo = "MarkDev82/limitly"

const defaultBase = "https://github.com"

// Client talks to GitHub and replaces the running executable.
type Client struct {
	Version      string       // running version ("dev" for local builds)
	Base         string       // "" -> LIMITLY_UPDATE_BASE (loopback only) or https://github.com
	HTTP         *http.Client // nil -> default
	Exe          string       // "" -> ExePath()
	GOOS, GOARCH string       // "" -> runtime
	// Verify returns the version a candidate executable reports ("v1.2.3"). nil -> runs `exe --version`.
	Verify func(ctx context.Context, exe string) (string, error)
	Now    func() time.Time
}

// New returns a client for the running version.
func New(version string) *Client { return &Client{Version: version} }

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) goos() string {
	if c.GOOS != "" {
		return c.GOOS
	}
	return runtime.GOOS
}

func (c *Client) goarch() string {
	if c.GOARCH != "" {
		return c.GOARCH
	}
	return runtime.GOARCH
}

func loopback(u *url.URL) bool {
	h := u.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// base is the site releases are read from. LIMITLY_UPDATE_BASE (a test hook) is honoured
// only when it points to the loopback interface; anything else is ignored.
func (c *Client) base() string {
	b := c.Base
	if b == "" {
		b = os.Getenv("LIMITLY_UPDATE_BASE")
	}
	if b != "" {
		if u, err := url.Parse(b); err == nil && loopback(u) && (u.Scheme == "http" || u.Scheme == "https") {
			return strings.TrimRight(b, "/")
		}
	}
	return defaultBase
}

// BaseOverrideIgnored reports whether LIMITLY_UPDATE_BASE is set but not usable.
func BaseOverrideIgnored() bool {
	b := os.Getenv("LIMITLY_UPDATE_BASE")
	if b == "" {
		return false
	}
	c := &Client{}
	return c.base() == defaultBase
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 90 * time.Second}
}

func (c *Client) userAgent() string { return "limitly/" + c.Version }

// Latest returns the newest published release tag.
func (c *Client) Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.base()+"/"+Repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.userAgent())
	hc := *c.client()
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if hc.Timeout == 0 || hc.Timeout > 15*time.Second {
		hc.Timeout = 15 * time.Second
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect:
	case http.StatusNotFound:
		return "", errors.New("no releases published")
	default:
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	tag := path.Base(resp.Header.Get("Location"))
	if !ValidTag(tag) {
		return "", errors.New("unrecognised release location")
	}
	return tag, nil
}

// Check returns the newest release, asking GitHub at most once every CheckEvery across all
// running limitly processes (the answer is kept in update.json). After a failure it does
// not try again for an hour. force ignores both waits.
func (c *Client) Check(ctx context.Context, force bool) (State, error) {
	st := ReadState()
	now := c.now()
	if !force {
		if st.Latest != "" && st.LastError == "" && now.Sub(st.CheckedAt) < CheckEvery {
			return st, nil
		}
		if st.LastError != "" && now.Sub(st.ErrorAt) < time.Hour {
			return st, errors.New(st.LastError)
		}
	}
	tag, err := c.Latest(ctx)
	if err != nil {
		st.LastError, st.ErrorAt = safetext.Clean(err.Error(), 120), now
		_ = WriteState(st)
		return st, errors.New(st.LastError)
	}
	st.CheckedAt, st.Latest, st.LastError, st.ErrorAt = now, tag, "", time.Time{}
	_ = WriteState(st)
	return st, nil
}

// AssetName is the archive of a release for a platform.
func AssetName(tag, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("limitly_%s_%s_%s%s", strings.TrimPrefix(tag, "v"), goos, goarch, ext)
}

// ChecksumsName is the checksum list published with every release.
const ChecksumsName = "checksums.txt"

func (c *Client) url(tag, name string) string {
	return c.base() + "/" + Repo + "/releases/download/" + tag + "/" + name
}
