package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

var allowedHosts = map[string]bool{
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
}

// get downloads url (at most max bytes). Redirects are followed only to https hosts of
// GitHub's release storage (or, in tests, to the loopback base); Content-Length is not
// trusted, the body is read through a limit.
func (c *Client) get(ctx context.Context, rawURL string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	hc := *c.client()
	baseHost := ""
	if u, err := url.Parse(c.base()); err == nil {
		baseHost = u.Host
	}
	hc.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		if r.URL.Host == baseHost && baseHost != "" && loopback(r.URL) {
			return nil
		}
		if r.URL.Scheme != "https" || !allowedHosts[r.URL.Hostname()] {
			return fmt.Errorf("redirect to %s is not allowed", r.URL.Hostname())
		}
		return nil
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed: status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("download is larger than allowed")
	}
	return b, nil
}

// expectedSum finds the SHA-256 listed for name in a checksums.txt.
func expectedSum(list []byte, name string) (string, error) {
	for _, line := range strings.Split(string(list), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", name)
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
