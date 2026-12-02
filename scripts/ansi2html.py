"""ANSI frame -> terminal-looking HTML (monospace <pre>), for screenshots via headless Edge."""
import re, sys, html

src, dst = sys.argv[1], sys.argv[2]
text = open(src, encoding='utf-8').read().rstrip('\n')

PAGE_BG, PAGE_FG = '#0d1117', '#c9d1d9'
ANSI16 = ['#000000', '#cd3131', '#0dbc79', '#e5e510', '#2472c8', '#bc3fbc', '#11a8cd', '#e5e5e5',
          '#666666', '#f14c4c', '#23d18b', '#f5f543', '#3b8eea', '#d670d6', '#29b8db', '#ffffff']

def c256(n):
    if n < 16:
        return ANSI16[n]
    if n < 232:
        n -= 16
        r, g, b = n // 36, (n // 6) % 6, n % 6
        f = lambda v: 0 if v == 0 else 55 + v * 40
        return '#%02x%02x%02x' % (f(r), f(g), f(b))
    v = 8 + (n - 232) * 10
    return '#%02x%02x%02x' % (v, v, v)

sgr = re.compile(r'\x1b\[([0-9;:]*)m')
out_lines = []
maxcols = 0
for line in text.split('\n'):
    fg = bg = None
    bold = faint = rev = False
    spans = []  # (text, fg, bg, bold, faint, rev)
    pos = 0

    def push(t):
        if t:
            spans.append((t, fg, bg, bold, faint, rev))

    for m in sgr.finditer(line):
        push(line[pos:m.start()])
        pos = m.end()
        params = re.split('[;:]', m.group(1)) if m.group(1) else ['0']
        i = 0
        while i < len(params):
            p = int(params[i] or 0)
            if p == 0:
                fg = bg = None
                bold = faint = rev = False
            elif p == 1:
                bold = True
            elif p == 2:
                faint = True
            elif p == 7:
                rev = True
            elif p == 22:
                bold = faint = False
            elif p == 27:
                rev = False
            elif p == 39:
                fg = None
            elif p == 49:
                bg = None
            elif 30 <= p <= 37:
                fg = ANSI16[p - 30]
            elif 90 <= p <= 97:
                fg = ANSI16[p - 90 + 8]
            elif 40 <= p <= 47:
                bg = ANSI16[p - 40]
            elif p in (38, 48):
                if params[i + 1] == '2':
                    r, g, b = (int(x) for x in params[i + 2:i + 5])
                    col = '#%02x%02x%02x' % (r, g, b)
                    i += 4
                else:
                    col = c256(int(params[i + 2]))
                    i += 2
                if p == 38:
                    fg = col
                else:
                    bg = col
            i += 1
    push(line[pos:])
    cols = sum(len(s[0]) for s in spans)
    maxcols = max(maxcols, cols)
    parts = []
    for t, f, b, bo, fa, rv in spans:
        if rv:  # reverse video: swap the effective colours (default fg/bg when unset)
            f, b = (b or PAGE_BG), (f or PAGE_FG)
        style = []
        if f:
            style.append('color:%s' % f)
        if b:
            style.append('background:%s' % b)
        if bo:
            style.append('font-weight:700')
        if fa:
            style.append('opacity:.6')
        e = html.escape(t)
        parts.append('<span style="%s">%s</span>' % (';'.join(style), e) if style else e)
    out_lines.append(''.join(parts))

FS = 15
CW = 9.0
LH = 22
pad = 22
chrome = 38
width = int(maxcols * CW + pad * 2)
height = int(len(out_lines) * LH + pad * 2 + chrome)

page = f'''<!doctype html><meta charset="utf-8"><style>
html,body{{margin:0;background:transparent}}
.win{{box-sizing:border-box;width:{width}px;height:{height}px;background:{PAGE_BG};border-radius:12px;border:1px solid #30363d;overflow:hidden;position:relative}}
.dots{{position:absolute;left:18px;top:14px}}
.dots i{{display:inline-block;width:12px;height:12px;border-radius:50%;margin-right:8px}}
pre{{position:absolute;left:{pad}px;top:{chrome + pad // 2}px;margin:0;color:{PAGE_FG};
font:{FS}px/{LH}px "Cascadia Mono","Cascadia Code",Consolas,"DejaVu Sans Mono",monospace;font-variant-ligatures:none;letter-spacing:0}}
</style>
<div class="win"><div class="dots"><i style="background:#ff5f56"></i><i style="background:#ffbd2e"></i><i style="background:#27c93f"></i></div>
<pre>{chr(10).join(out_lines)}</pre></div>'''
open(dst, 'w', encoding='utf-8').write(page)
print('wrote', dst, width, height)
