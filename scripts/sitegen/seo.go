package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"strings"
)

//go:embed notfound.gohtml
var notFoundSource string

// logoSVG is the horizontal logo (the brand kit in docs/logo, as inline SVG without ids).
//
//go:embed logo.svg
var logoSVG string

// symbolSVG is the symbol alone, for the header and the 404 page.
//
//go:embed symbol.svg
var symbolSVG string

// jsonLD is the structured data of the page: what the software is, for search engines.
func jsonLD(d pageData, description string) (string, error) {
	doc := map[string]any{
		"@context":            "https://schema.org",
		"@type":               "SoftwareApplication",
		"name":                "limitly",
		"description":         description,
		"url":                 d.URL,
		"inLanguage":          d.Lang,
		"applicationCategory": "DeveloperApplication",
		"operatingSystem":     "Windows",
		"isAccessibleForFree": true,
		"offers":              map[string]any{"@type": "Offer", "price": "0", "priceCurrency": "USD"},
		"license":             "https://github.com/MarkDev82/limitly/blob/main/LICENSE",
		"downloadUrl":         "https://github.com/MarkDev82/limitly/releases/latest",
	}
	b, err := json.Marshal(doc)
	return string(b), err
}

func robots(siteURL string) []byte {
	return []byte("User-agent: *\nAllow: /\n\nSitemap: " + siteURL + "/sitemap.xml\n")
}

func sitemap(siteURL string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")
	for _, lg := range languages {
		b.WriteString("  <url>\n    <loc>" + siteURL + lg.Path + "</loc>\n")
		for _, o := range languages {
			b.WriteString(`    <xhtml:link rel="alternate" hreflang="` + o.Code + `" href="` + siteURL + o.Path + `"/>` + "\n")
		}
		b.WriteString(`    <xhtml:link rel="alternate" hreflang="x-default" href="` + siteURL + languages[0].Path + `"/>` + "\n")
		b.WriteString("  </url>\n")
	}
	b.WriteString("</urlset>\n")
	return []byte(b.String())
}

// buildNotFound draws 404.html: a terminal that does not know the command, in both languages
// (Vercel serves one 404 page for every path).
func buildNotFound() ([]byte, error) {
	cps := map[string]copyText{}
	for _, lg := range languages {
		c, err := loadCopy(lg.Code)
		if err != nil {
			return nil, err
		}
		cps[lg.Code] = c
	}
	funcs := template.FuncMap{
		"logo": func() template.HTML { return template.HTML(strings.TrimSpace(symbolSVG)) },
		"tl": func(lang, k string) (string, error) {
			v, ok := cps[lang][k]
			if !ok {
				return "", fmt.Errorf("missing copy key %q in %s", k, lang)
			}
			return stripTags(v), nil
		},
	}
	tmpl, err := template.New("404").Funcs(funcs).Parse(notFoundSource)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
