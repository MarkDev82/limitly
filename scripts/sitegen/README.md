# sitegen

Writes the files of the website (`site/`) from the app itself. Vercel only serves what is committed:
there is no build step there.

```text
go run ./scripts/sitegen          write site/
go run ./scripts/sitegen -check   fail if site/ is out of date (the tests do the same)
```

## What is generated

- `site/assets/frames/{lg,md,sm}/<view>.frame` (not .html: the host would redirect .html files to a clean URL): the panel drawn by the real code (`tui.DemoFrame`) with
  made-up data, at 90, 64 and 44 columns, as `<pre>` fragments with CSS classes (never `style=""`,
  the site's Content-Security-Policy forbids it) and the clickable regions of the app as `data-regions`.

Frames do not depend on the computer or the day: the clock, the time zone and the settings path are fixed
in `frames.go`, and the version is left out of the header, so releasing needs no site change. When the look
of the app changes, `TestCommittedFramesAreUpToDate` fails until you run the command above and commit.
Do not run it with `RUNEWIDTH_EASTASIAN` set (the generator refuses).

A colour or text attribute the converter does not know makes it fail: add the class to `ansihtml.go`
and to the stylesheet on purpose.

## The font

`site/assets/fonts/JetBrainsMono-{Regular,Bold}.woff2` are subsets of JetBrains Mono 2.304 (SIL Open Font
License 1.1, no Reserved Font Name; the license text is next to them). `glyphs.json` lists the characters the
app draws that the font lacks (`↵ ↻ ⇅ ◐ ⟳`): the converter puts them in a one-cell box so a fallback font cannot
shift the grid. The subset keeps ASCII, Latin-1, common punctuation, arrows, the box-drawing and block blocks
and the characters of the frames, drops hinting and every OpenType feature but `kern`, and writes WOFF2.

To rebuild (needs Python with `fonttools` and `brotli` in a throwaway venv, and the release zip from
https://github.com/JetBrains/JetBrainsMono/releases/tag/v2.304 extracted somewhere):

```text
python -m venv venv && venv/Scripts/python -m pip install fonttools brotli
venv/Scripts/python -I subset_font.py <jb-extract-dir> <frames-dir> <repo> <scratch>
```

`<frames-dir>` holds plain-text frames of every tab and size (`limitly render --demo 90x32 tokens > tokens.txt`, and so on);
the script reads every character in them.

The box-drawing vertical bar is 1.52 em tall and the full block 1.32 em, so lines connect without gaps at a
line-height of about 1.32 em: the stylesheet uses 12px/16px and 15px/20px (line heights that are multiples of
4 px stay whole pixels at 125, 150 and 175 % display scaling).
