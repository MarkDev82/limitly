package main

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// writeImagePages writes the small HTML pages that scripts/site.ps1 photographs with headless
// Edge: the share image of each language (1200x630) and the icon for iOS (180x180). They are
// working files in a folder of the caller's choice, never part of the site; they load the
// site's own stylesheet and font, so the images look like the page.
func writeImagePages(dir, siteDir string, frames map[string][]byte) error {
	abs, err := filepath.Abs(siteDir)
	if err != nil {
		return err
	}
	base := (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(abs) + "/"}).String()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, lg := range languages {
		cp, err := loadCopy(lg.Code)
		if err != nil {
			return err
		}
		usage, ok := frames["assets/frames/lg/usage.frame"]
		if !ok {
			return fmt.Errorf("no frame lg/usage")
		}
		page := fmt.Sprintf(ogTemplate, base,
			html.EscapeString(stripTags(cp["hero.h1"])),
			html.EscapeString(stripTags(cp["hero.h1sub"])),
			html.EscapeString(stripTags(cp["hero.eyebrow"])),
			strings.TrimRight(string(usage), "\n"))
		name := "og.html"
		if lg.Code != "en" {
			name = "og-" + lg.Code + ".html"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(page), 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "icon.html"), []byte(iconPage), 0o644)
}

// ogTemplate has four verbs: the site folder as a URL (twice), the headline, the tagline, the
// eyebrow, and the frame. Inline styles are fine here: the page is never served.
const ogTemplate = `<!doctype html><meta charset="utf-8">
<link rel="stylesheet" href="%sassets/site.css">
<style>
html,body{margin:0;width:1200px;height:630px;overflow:hidden;background:#161616}
.card{position:relative;width:1200px;height:630px;background:#161616}
.card .strip{position:absolute;inset:0 0 auto 0;height:8px}
.left{position:absolute;left:64px;top:72px;width:470px;color:#eaecf0}
.brandrow{display:flex;align-items:center;gap:14px;font:700 34px/1 "JetBrains Mono",monospace}
.big{margin:70px 0 0;font:700 72px/1.04 "JetBrains Mono",monospace;letter-spacing:-0.03em;color:#eaecf0}
.sub{margin:26px 0 0;font:400 23px/1.45 "JetBrains Mono",monospace;color:#a3a3a3;max-width:420px}
.eye{position:absolute;left:64px;bottom:44px;width:430px;margin:0;font:400 18px/1.55 "JetBrains Mono",monospace;color:#818181}
.eye i{display:inline-block;width:9px;height:9px;border-radius:50%%;margin-right:7px}
.win{position:absolute;left:516px;top:64px;width:684px;height:620px;border:1px solid #404040;border-right:0;border-radius:12px 0 0 12px;background:#191919;overflow:hidden}
.win .term__bar{height:36px}
.win .term__body{padding:14px 16px}
</style>
<div class="card">
 <div class="strip"><i class="s-claude"></i><i class="s-codex"></i><i class="s-agy"></i><i class="s-grok"></i><i class="s-copilot"></i></div>
 <div class="left">
  <div class="brandrow"><svg viewBox="0 0 24 24" width="40" height="40"><circle cx="12" cy="12" r="9" fill="none" stroke="#eaecf0" stroke-width="2"/><path d="M12 3a9 9 0 0 0 0 18z" fill="#eaecf0"/></svg>limitly</div>
  <p class="big">%s</p>
  <p class="sub">%s</p>
 </div>
 <p class="eye"><i class="s-claude"></i><i class="s-codex"></i><i class="s-agy"></i><i class="s-grok"></i><i class="s-copilot"></i>%s</p>
 <div class="win"><div class="term__bar"><span class="term__dots"><i></i><i></i><i></i></span><span class="term__title">PowerShell</span></div>
  <div class="term__body"><div class="term__in" style="--fs:12px;--lh:16px;--gap:3px"><p class="term__prompt"><span class="k-soft">PS C:\Users\you&gt;</span> limitly</p>%s</div></div></div>
</div>`

const iconPage = `<!doctype html><meta charset="utf-8">
<style>html,body{margin:0;width:180px;height:180px;overflow:hidden;background:#191919}</style>
<svg viewBox="0 0 32 32" width="180" height="180"><rect width="32" height="32" fill="#191919"/><circle cx="16" cy="16" r="9" fill="none" stroke="#eaecf0" stroke-width="2.4"/><path d="M16 7a9 9 0 0 0 0 18z" fill="#eaecf0"/></svg>`
