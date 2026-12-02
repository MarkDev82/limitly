package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"regexp"
	"strings"
)

//go:embed copy/*.json
var copyFS embed.FS

//go:embed page.gohtml
var pageSource string

// defaultSiteURL is where the site lives until it gets its own domain: it is the only place the
// address is written (canonical links, hreflang, the sitemap), so moving is one value and a regeneration.
const defaultSiteURL = "https://limitly-cli.vercel.app"

const (
	installCmd   = `irm https://raw.githubusercontent.com/MarkDev82/limitly/main/install.ps1 | iex`
	goCmd        = `go install github.com/MarkDev82/limitly/cmd/limitly@latest`
	uninstallCmd = `$env:LIMITLY_UNINSTALL=1; irm https://raw.githubusercontent.com/MarkDev82/limitly/main/install.ps1 | iex`
)

type language struct {
	Code   string
	Path   string // the URL path of the page: "/" or "/es/"
	File   string // under the site folder
	Locale string // for Open Graph
	OG     string // the share image, under the site folder
}

// languages: English is the root, other languages live under their code.
var languages = []language{
	{"en", "/", "index.html", "en_US", "og.png"},
	{"es", "/es/", "es/index.html", "es_ES", "og-es.png"},
}

// sections lists the sections after the hero, in order: the navigation and the numbers come from here.
var sections = []string{"providers", "features", "tour", "privacy", "install", "keys", "faq"}

// navSkip are sections that are not in the header (there are too many links for a phone as it is).
var navSkip = map[string]bool{"keys": true}

var features = []string{"find", "limits", "forecast", "tokens", "history", "fit", "input", "colour"}
var faqCount = []int{1, 2, 3, 4, 5, 6}

// tourTab is one tab of the tour: which view of the app it shows and its three bullets. The Usage
// tab shows the very frames of the hero, so the page does not carry them twice (a script copies them).
type tourTab struct {
	ID, View, TabKey string
	Bullets          []string
	Clone            bool
}

var tourTabs = []tourTab{
	{"usage", "usage", "tab.usage", []string{"tour.usage.1", "tour.usage.2", "tour.usage.3"}, true},
	{"tokens", "tokens", "tab.tokens", []string{"tour.tokens.1", "tour.tokens.2", "tour.tokens.3"}, false},
	{"history", "history-7d", "tab.history", []string{"tour.history.1", "tour.history.2", "tour.history.3"}, false},
	{"settings", "settings", "tab.settings", []string{"tour.settings.1", "tour.settings.2", "tour.settings.3"}, false},
}

type tourPanel struct {
	tourTab
	Frames template.HTML
}

type keyRow struct {
	Keys template.HTML
	Key  string
}

var keyRows = []keyRow{
	{`<kbd>tab</kbd> <kbd>←</kbd> <kbd>→</kbd>`, "key.tab"},
	{`<kbd>1</kbd> <kbd>2</kbd> <kbd>3</kbd> <kbd>4</kbd>`, "key.num"},
	{`<kbd>[</kbd> <kbd>]</kbd>`, "key.range"},
	{`<kbd>↑</kbd> <kbd>↓</kbd>`, "key.scroll"},
	{`<kbd>space</kbd> <kbd>enter</kbd>`, "key.space"},
	{`<kbd>r</kbd>`, "key.r"},
	{`<kbd>v</kbd>`, "key.v"},
	{`<kbd>u</kbd>`, "key.u"},
	{`<kbd>q</kbd>`, "key.q"},
}

type cmdRow struct{ Cmd, Key string }

var cmdRows = []cmdRow{
	{"limitly", "cmd.panel"},
	{"limitly --json", "cmd.json"},
	{"limitly --once", "cmd.once"},
	{"limitly update", "cmd.update"},
	{"limitly doctor", "cmd.doctor"},
	{"limitly config", "cmd.config"},
}

type tool struct {
	ID, Name, Tag, Meter string
	Pct                  int
	Reads                string
	NoteKey              string
}

// ReadsHead is the program of the command (it takes the colour of its tool), ReadsTail the rest.
func (t tool) ReadsHead() string { h, _, _ := strings.Cut(t.Reads, " "); return h }
func (t tool) ReadsTail() string { _, r, _ := strings.Cut(t.Reads, " "); return " " + r }

var tools = []tool{
	{"claude", "Claude Code", "claude", "Session (5h)", 43, `claude -p "/usage"`, "prov.claude.note"},
	{"codex", "Codex", "codex", "Weekly", 34, `codex app-server`, "prov.codex.note"},
	{"agy", "Antigravity", "agy", "Gemini · Weekly", 6, `agy -p /usage --output-format json`, "prov.agy.note"},
	{"grok", "Grok", "grok", "Weekly", 18, `grok usage --json`, "prov.grok.note"},
	{"copilot", "GitHub Copilot", "copilot", "Plan (AI credits)", 37, `copilot  (hidden terminal, /usage)`, "prov.copilot.note"},
}

type navItem struct{ ID, Label string }
type alternate struct{ Lang, URL string }

type pageData struct {
	Lang, URL, Path                 string
	Nav                             []navItem
	Alternates                      []alternate
	Providers                       []tool
	InstallCmd, GoCmd, UninstallCmd string
	Other                           language
	OGImage, Locale, AltLocale      string
	JSONLD                          template.JS
	HeroFrames                      template.HTML
	Features                        []string
	Tour                            []tourPanel
	Keys                            []keyRow
	Cmds                            []cmdRow
	FAQ                             []int
}

// framesHTML joins the three sizes of a view (the stylesheet shows the one that fits).
func framesHTML(frames map[string][]byte, view string) (template.HTML, error) {
	var b strings.Builder
	for _, sc := range sizeClasses {
		f, ok := frames["assets/frames/"+sc.name+"/"+view+".frame"]
		if !ok {
			return "", fmt.Errorf("no frame %s/%s", sc.name, view)
		}
		b.Write(bytes.TrimRight(f, "\n"))
	}
	return template.HTML(b.String()), nil
}

// allowedTags are the only tags a copy string may contain.
var tagRe = regexp.MustCompile(`</?([a-zA-Z][a-zA-Z0-9]*)([^>]*)>`)
var allowedTags = map[string]bool{"code": true, "kbd": true, "strong": true, "em": true, "br": true, "a": true, "span": true}

// a span may only carry the colour class of one of the five tools
var spanRe = regexp.MustCompile(`^ class="a-(claude|codex|agy|grok|copilot)"$`)
var hrefRe = regexp.MustCompile(`^ href="(#[a-z0-9-]*|/[^" ]*|https://github\.com/MarkDev82/limitly[^" ]*)"$`)
var strayRe = regexp.MustCompile(`&(?:[a-zA-Z]+|#[0-9]+|#x[0-9a-fA-F]+);`)

type copyText map[string]string

func loadCopy(lang string) (copyText, error) {
	b, err := copyFS.ReadFile("copy/" + lang + ".json")
	if err != nil {
		return nil, err
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("copy/%s.json: %w", lang, err)
	}
	for k, v := range m {
		if err := checkMarkup(v); err != nil {
			return nil, fmt.Errorf("copy/%s.json %q: %w", lang, k, err)
		}
	}
	return m, nil
}

// checkMarkup accepts plain text and the few inline tags of allowedTags; nothing else, so a
// stray "<" or an unknown tag cannot slip into a page.
func checkMarkup(s string) error {
	for _, m := range tagRe.FindAllStringSubmatch(s, -1) {
		name := strings.ToLower(m[1])
		if !allowedTags[name] {
			return fmt.Errorf("tag <%s> is not allowed in copy", name)
		}
		if name == "a" && !strings.HasPrefix(m[0], "</") && !hrefRe.MatchString(m[2]) {
			return fmt.Errorf("a link in copy must be <a href=\"...\"> to this page or the repository, got %q", m[0])
		}
		if name == "span" && !strings.HasPrefix(m[0], "</") && !spanRe.MatchString(m[2]) {
			return fmt.Errorf("a span in copy may only be <span class=\"a-claude\"> (or codex, agy, grok, copilot), got %q", m[0])
		}
		if name != "a" && name != "span" && strings.TrimSpace(m[2]) != "" && !strings.HasPrefix(m[0], "</") {
			return fmt.Errorf("tag <%s> may not have attributes", name)
		}
	}
	rest := tagRe.ReplaceAllString(s, "")
	rest = strayRe.ReplaceAllString(rest, "")
	if strings.ContainsAny(rest, "<>&") {
		return fmt.Errorf("a bare <, > or & in %q: write &lt; &gt; &amp;", s)
	}
	return nil
}

func stripTags(s string) string { return html.UnescapeString(tagRe.ReplaceAllString(s, "")) }

// textBar draws a bar like the app's: a solid fill with eighths of a block, a dotted track.
func textBar(pct, w int) template.HTML {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	partial := []rune(" ▏▎▍▌▋▊▉")
	total := float64(pct) / 100 * float64(w)
	full := int(total)
	idx := int((total-float64(full))*8 + 0.5)
	if idx >= 8 {
		full++
		idx = 0
	}
	if pct > 0 && full == 0 && idx == 0 {
		idx = 1
	}
	fill := strings.Repeat("█", full)
	used := full
	if idx > 0 && full < w {
		fill += string(partial[idx])
		used++
	}
	return template.HTML(`<span class="bar__f">` + fill + `</span><span class="bar__t">` + strings.Repeat("░", w-used) + `</span>`)
}

// buildPages renders every language's page. frames are the generated frame fragments.
func buildPages(siteURL string, frames map[string][]byte) (map[string][]byte, error) {
	siteURL = strings.TrimRight(siteURL, "/")
	out := map[string][]byte{}
	for _, lg := range languages {
		cp, err := loadCopy(lg.Code)
		if err != nil {
			return nil, err
		}
		funcs := template.FuncMap{
			"t": func(k string) (template.HTML, error) {
				v, ok := cp[k]
				if !ok {
					return "", fmt.Errorf("missing copy key %q in %s", k, lg.Code)
				}
				return template.HTML(v), nil
			},
			"txt": func(k string) (string, error) {
				v, ok := cp[k]
				if !ok {
					return "", fmt.Errorf("missing copy key %q in %s", k, lg.Code)
				}
				return stripTags(v), nil
			},
			"frame": func(view, size string) (template.HTML, error) {
				b, ok := frames["assets/frames/"+size+"/"+view+".frame"]
				if !ok {
					return "", fmt.Errorf("no frame %s/%s", size, view)
				}
				return template.HTML(strings.TrimRight(string(b), "\n")), nil
			},
			"bar":  textBar,
			"logo": func() template.HTML { return template.HTML(strings.TrimSpace(symbolSVG)) },
			"num": func(id string) (string, error) {
				for i, s := range sections {
					if s == id {
						return fmt.Sprintf("%02d", i+1), nil
					}
				}
				return "", fmt.Errorf("unknown section %q", id)
			},
		}
		tmpl, err := template.New("page").Funcs(funcs).Parse(pageSource)
		if err != nil {
			return nil, err
		}
		var other language
		for _, o := range languages {
			if o.Code != lg.Code {
				other = o
			}
		}
		d := pageData{Lang: lg.Code, Path: lg.Path, URL: siteURL + lg.Path, Providers: tools,
			Other: other, OGImage: siteURL + "/" + lg.OG, Locale: lg.Locale, AltLocale: other.Locale,
			InstallCmd: installCmd, GoCmd: goCmd, UninstallCmd: uninstallCmd,
			Features: features, Keys: keyRows, Cmds: cmdRows, FAQ: faqCount}
		if d.HeroFrames, err = framesHTML(frames, "usage"); err != nil {
			return nil, err
		}
		for _, t := range tourTabs {
			p := tourPanel{tourTab: t}
			if p.Frames, err = framesHTML(frames, t.View); err != nil {
				return nil, err
			}
			if t.Clone { // the hero already has these frames
				p.Frames = ""
			}
			d.Tour = append(d.Tour, p)
		}
		for _, s := range sections {
			l, ok := cp["nav."+s]
			if !ok {
				return nil, fmt.Errorf("missing copy key nav.%s in %s", s, lg.Code)
			}
			if !navSkip[s] {
				d.Nav = append(d.Nav, navItem{s, stripTags(l)})
			}
		}
		for _, other := range languages {
			d.Alternates = append(d.Alternates, alternate{other.Code, siteURL + other.Path})
		}
		if len(languages) > 1 {
			d.Alternates = append(d.Alternates, alternate{"x-default", siteURL + languages[0].Path})
		}
		ld, err := jsonLD(d, stripTags(cp["meta.description"]))
		if err != nil {
			return nil, err
		}
		d.JSONLD = template.JS(ld)
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, d); err != nil {
			return nil, fmt.Errorf("%s: %w", lg.Code, err)
		}
		out[lg.File] = buf.Bytes()
	}
	nf, err := buildNotFound()
	if err != nil {
		return nil, err
	}
	out["404.html"] = nf
	out["robots.txt"] = robots(siteURL)
	out["sitemap.xml"] = sitemap(siteURL)
	return out, nil
}
