package main

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var (
	siteOnce  sync.Once
	siteFiles map[string][]byte
	siteErr   error
)

// pages builds the pages in memory, the way the generator does.
func pages(t *testing.T) map[string][]byte {
	t.Helper()
	siteOnce.Do(func() { siteFiles, siteErr = buildSite(defaultSiteURL) })
	if siteErr != nil {
		t.Fatal(siteErr)
	}
	files := siteFiles
	out := map[string][]byte{}
	for _, lg := range languages {
		b, ok := files[lg.File]
		if !ok {
			t.Fatalf("no page for %s", lg.Code)
		}
		out[lg.File] = b
	}
	return out
}

// The closed list of claims: what the site may not say, because it is false or unverified.
func TestCopyAvoidsClaimsThatAreNotTrue(t *testing.T) {
	banned := []string{"5 mb", "blazing", "works on macos", "works on linux", "supports macos", "supports linux", "tmux", "ssh", "no network", "zero network", "never connects"}
	for _, lg := range languages {
		cp, err := loadCopy(lg.Code)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range cp {
			low := strings.ToLower(v)
			for _, b := range banned {
				if strings.Contains(low, b) {
					t.Errorf("%s %q says %q", lg.Code, k, b)
				}
			}
			// "open source" is false: the licence is source available. Only "not open source" may appear.
			for _, phrase := range []string{"open source", "open-source", "código abierto"} {
				for i := 0; ; {
					j := strings.Index(low[i:], phrase)
					if j < 0 {
						break
					}
					at := i + j
					if !(strings.HasSuffix(low[:at], "not ") || strings.HasSuffix(low[:at], "no es ") || strings.HasSuffix(low[:at], "ni ") ||
						strings.HasSuffix(low[:at], "is it ") || strings.HasSuffix(low[:at], "¿es ") ||
						strings.HasSuffix(low[:at], "no ") || strings.HasSuffix(low[:at], "¿es de ")) { // a question about it is fine
						t.Errorf("%s %q calls the project %q", lg.Code, k, phrase)
					}
					i = at + len(phrase)
				}
			}
		}
	}
}

func TestCopyMarkupIsRestricted(t *testing.T) {
	for _, bad := range []string{"<script>x</script>", "<img src=x>", "a < b", "fish & chips", `<a href="https://evil.example/">x</a>`, `<code class="x">y</code>`} {
		if checkMarkup(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, ok := range []string{"plain", "<code>x</code> and <strong>y</strong>", "Claude &amp; GPT", `<a href="https://github.com/MarkDev82/limitly/releases/latest">r</a>`, `<a href="#install">i</a>`} {
		if err := checkMarkup(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

func TestPagesAreSelfContained(t *testing.T) {
	scriptRe := regexp.MustCompile(`<script[^>]*>`)
	hostRe := regexp.MustCompile(`https?://[^"'\s<>)]+`)
	allowedHosts := map[string]bool{"github.com": true, "raw.githubusercontent.com": true, "limitly-cli.vercel.app": true, "schema.org": true}
	for name, b := range pages(t) {
		s := string(b)
		if strings.Contains(s, "style=") || strings.Contains(s, "<style") {
			t.Errorf("%s: inline style (the Content-Security-Policy forbids it)", name)
		}
		for _, sc := range scriptRe.FindAllString(s, -1) {
			if !strings.Contains(sc, `src="/assets/`) && !strings.Contains(sc, `type="application/ld+json"`) {
				t.Errorf("%s: a script that is not a file under /assets: %s", name, sc)
			}
		}
		if regexp.MustCompile(`(?i)\son[a-z]+=`).MatchString(s) {
			t.Errorf("%s: an inline event handler", name)
		}
		for _, raw := range hostRe.FindAllString(s, -1) {
			u, err := url.Parse(raw)
			if err != nil || !allowedHosts[u.Host] {
				t.Errorf("%s: a link to %s, not on the list of hosts the site may mention", name, raw)
			}
		}
		// nothing the browser loads by itself may leave the site
		for _, tag := range regexp.MustCompile(`<(?:link|script|img|source)[^>]*>`).FindAllString(s, -1) {
			if strings.Contains(tag, "rel=\"canonical\"") || strings.Contains(tag, "rel=\"alternate\"") {
				continue
			}
			if m := regexp.MustCompile(`(?:src|href)="(https?:)?//`).FindString(tag); m != "" {
				t.Errorf("%s: a resource is loaded from another origin: %s", name, tag)
			}
		}
	}
}

func TestIDsAreUniqueAndLinksResolve(t *testing.T) {
	idRe := regexp.MustCompile(`\sid="([^"]+)"`)
	hrefRe := regexp.MustCompile(`\s(?:href|src)="([^"]+)"`)
	for name, b := range pages(t) {
		s := string(b)
		ids := map[string]bool{}
		for _, m := range idRe.FindAllStringSubmatch(s, -1) {
			if ids[m[1]] {
				t.Errorf("%s: id %q appears twice", name, m[1])
			}
			ids[m[1]] = true
		}
		for _, m := range hrefRe.FindAllStringSubmatch(s, -1) {
			h := m[1]
			switch {
			case strings.HasPrefix(h, "#"):
				if h != "#" && !ids[h[1:]] {
					t.Errorf("%s: link to #%s has no target", name, h[1:])
				}
			case strings.HasPrefix(h, "/"):
				p := strings.TrimSuffix(strings.SplitN(h, "#", 2)[0], "/")
				if p == "" {
					continue
				}
				full := filepath.Join("../../site", filepath.FromSlash(p))
				if st, err := os.Stat(full); err != nil {
					// a language page is a folder with an index.html that this very run generates
					if _, ok := map[string]bool{"/es": true}[p]; ok {
						continue
					}
					t.Errorf("%s: %s points at nothing (%s)", name, h, full)
				} else if st.IsDir() {
					if _, err := os.Stat(filepath.Join(full, "index.html")); err != nil {
						t.Errorf("%s: %s is a folder without index.html", name, h)
					}
				}
			}
		}
	}
}

func TestHeadingsAreInOrderWithOneH1(t *testing.T) {
	h := regexp.MustCompile(`<h([1-6])[\s>]`)
	for name, b := range pages(t) {
		last, h1 := 0, 0
		for _, m := range h.FindAllStringSubmatch(string(b), -1) {
			n := int(m[1][0] - '0')
			if n == 1 {
				h1++
			}
			if last != 0 && n > last+1 {
				t.Errorf("%s: a heading jumps from h%d to h%d", name, last, n)
			}
			last = n
		}
		if h1 != 1 {
			t.Errorf("%s: %d h1 elements, want exactly one", name, h1)
		}
	}
}

func TestEveryCopyKeyIsUsed(t *testing.T) {
	cp, err := loadCopy("en")
	if err != nil {
		t.Fatal(err)
	}
	src := pageSource + notFoundSource
	if b, err := os.ReadFile("page.go"); err == nil {
		src += string(b)
	}
	for k := range cp {
		if !strings.Contains(src, `"`+k+`"`) {
			// providers.* notes are looked up through a field, not a literal
			if strings.HasPrefix(k, "prov.") || strings.HasPrefix(k, "nav.") || strings.HasPrefix(k, "feat.") || strings.HasPrefix(k, "faq.") {
				continue
			}
			t.Errorf("copy key %q is not used by the page", k)
		}
	}
}
