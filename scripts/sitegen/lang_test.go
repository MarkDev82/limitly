package main

import (
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every language has exactly the same keys, and every string passes the same checks.
func TestLanguagesHaveTheSameCopy(t *testing.T) {
	base, err := loadCopy(languages[0].Code)
	if err != nil {
		t.Fatal(err)
	}
	for _, lg := range languages[1:] {
		cp, err := loadCopy(lg.Code)
		if err != nil {
			t.Fatal(err)
		}
		for k := range base {
			if v, ok := cp[k]; !ok || strings.TrimSpace(v) == "" {
				t.Errorf("%s lacks %q", lg.Code, k)
			}
		}
		for k := range cp {
			if _, ok := base[k]; !ok {
				t.Errorf("%s has %q, which %s does not", lg.Code, k, languages[0].Code)
			}
		}
	}
}

// Both pages have the same sections, in the same order, with the same ids; and each points at the other.
func TestLanguagePagesMatch(t *testing.T) {
	idRe := regexp.MustCompile(`\sid="([^"]+)"`)
	ps := pages(t)
	var ref []string
	for i, lg := range languages {
		page := string(ps[lg.File])
		var ids []string
		for _, m := range idRe.FindAllStringSubmatch(page, -1) {
			ids = append(ids, m[1])
		}
		if i == 0 {
			ref = ids
		} else if strings.Join(ids, ",") != strings.Join(ref, ",") {
			t.Errorf("%s: ids differ from %s:\n%v\n%v", lg.Code, languages[0].Code, ids, ref)
		}
		if !strings.Contains(page, `<html lang="`+lg.Code+`">`) {
			t.Errorf("%s: wrong lang attribute", lg.Code)
		}
		for _, o := range languages {
			if !strings.Contains(page, `hreflang="`+o.Code+`" href="`+defaultSiteURL+o.Path+`"`) {
				t.Errorf("%s: no alternate link to %s at the address of the site", lg.Code, o.Code)
			}
		}
		if !strings.Contains(page, `rel="canonical" href="`+defaultSiteURL+lg.Path+`"`) {
			t.Errorf("%s: wrong canonical link", lg.Code)
		}
		if !strings.Contains(page, `property="og:image" content="`+defaultSiteURL+"/"+lg.OG+`"`) {
			t.Errorf("%s: wrong share image", lg.Code)
		}
	}
}

func TestSitemapRobotsAnd404(t *testing.T) {
	files, err := buildSite(defaultSiteURL)
	if err != nil {
		t.Fatal(err)
	}
	sm := string(files["sitemap.xml"])
	for _, lg := range languages {
		if !strings.Contains(sm, "<loc>"+defaultSiteURL+lg.Path+"</loc>") {
			t.Errorf("sitemap lacks %s", lg.Path)
		}
	}
	if !strings.Contains(string(files["robots.txt"]), "Sitemap: "+defaultSiteURL+"/sitemap.xml") {
		t.Error("robots.txt does not point at the sitemap")
	}
	nf := string(files["404.html"])
	if !strings.Contains(nf, "noindex") || !strings.Contains(nf, `href="/"`) {
		t.Error("the 404 page must be noindex and link home")
	}
}

// Moving to another domain is one value.
func TestSiteURLIsTheOnlyAddress(t *testing.T) {
	files, err := buildSite("https://example.org/")
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if strings.HasPrefix(name, "assets/") {
			continue
		}
		if strings.Contains(string(b), "limitly-cli.vercel.app") {
			t.Errorf("%s still names the default address", name)
		}
	}
}

// The share images and the icon are committed (scripts/site.ps1 makes them) with the sizes the tags promise.
func TestShareImagesHaveTheirSizes(t *testing.T) {
	want := map[string][2]int{"og.png": {1200, 630}, "og-es.png": {1200, 630}, "apple-touch-icon.png": {180, 180}}
	for name, wh := range want {
		f, err := os.Open(filepath.Join("../../site", name))
		if err != nil {
			t.Errorf("%s: %v (run scripts/site.ps1)", name, err)
			continue
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != wh[0] || cfg.Height != wh[1] {
			t.Errorf("%s: %v %dx%d, want %dx%d", name, err, cfg.Width, cfg.Height, wh[0], wh[1])
		}
	}
}
