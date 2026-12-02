# One-off tool (not part of the build): rebuilds site/assets/fonts and scripts/sitegen/glyphs.json. See README.md.
# Usage: python -I subset_font.py <jb_extract_dir> <frames_dir> <out_repo_dir> <scratch_dir>
import sys, os, glob, json, shutil
from fontTools.ttLib import TTFont
from fontTools import subset

JB, FRAMES, REPO, SCRATCH = sys.argv[1:5]
FONTS = os.path.join(JB, "fonts", "webfonts")
OUT_FONTS = os.path.join(REPO, "site", "assets", "fonts")
OUT_GLYPHS = os.path.join(REPO, "scripts", "sitegen", "glyphs.json")
os.makedirs(OUT_FONTS, exist_ok=True)
os.makedirs(os.path.dirname(OUT_GLYPHS), exist_ok=True)

# --- A. license: no Reserved Font Name clause, so the family name is kept
shutil.copyfile(os.path.join(JB, "OFL.txt"), os.path.join(OUT_FONTS, "OFL.txt"))

# --- B. codepoints
frame_chars = set()
for f in glob.glob(os.path.join(FRAMES, "*.txt")):
    with open(f, encoding="utf-8") as fh:
        frame_chars.update(fh.read())
frame_chars = {c for c in frame_chars if c not in "\r\n\t"}
want = set(frame_chars)
want |= set(range(0x20, 0x7F)) | set(range(0xA0, 0x100))
want |= {0x2013, 0x2014, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2026,
         0x2039, 0x203A, 0x00D7}
want |= set(range(0x2190, 0x2194)) | {0x21B5, 0x21BB, 0x21C5, 0x2713}
want |= set(range(0x2500, 0x2580)) | set(range(0x2580, 0x25A0))
want |= {0x25B8, 0x25D0, 0x26A0, 0x27F3}
want = {ord(c) if isinstance(c, str) else c for c in want}

def cps_as_str(cps):
    return "".join(chr(c) for c in sorted(cps))

def subset_one(src, dst, cps):
    font = TTFont(src)
    have = set(font.getBestCmap().keys())
    missing = sorted(c for c in cps if c not in have)
    opts = subset.Options()
    opts.flavor = "woff2"
    opts.hinting = False
    opts.layout_features = ["kern"]
    opts.name_IDs = ["*"]
    opts.name_languages = ["*"]
    opts.notdef_outline = True
    opts.glyph_names = False
    opts.drop_tables += ["DSIG"]
    s = subset.Subsetter(opts)
    s.populate(unicodes=sorted(c for c in cps if c in have))
    s.subset(font)
    font.flavor = "woff2"
    font.save(dst)
    return missing

missing_report = {}
for weight in ("Regular", "Bold"):
    src = os.path.join(FONTS, f"JetBrainsMono-{weight}.woff2")
    dst = os.path.join(OUT_FONTS, f"JetBrainsMono-{weight}.woff2")
    missing_report[weight] = subset_one(src, dst, want)

# --- C. coverage audit on the full (unsubsetted) static fonts
def load(weight):
    return TTFont(os.path.join(FONTS, f"JetBrainsMono-{weight}.woff2"))

fr = load("Regular"); fb = load("Bold")
upm = fr["head"].unitsPerEm
ascii_adv = fr["hmtx"][fr.getBestCmap()[ord("0")]][0]
cmap_r = fr.getBestCmap(); cmap_b = fb.getBestCmap()

detail = {}; covered = []; uncovered = []
for c in sorted(c for c in frame_chars if ord(c) > 126):
    cp = ord(c)
    rec = {"codepoint": f"U+{cp:04X}"}
    ok = {}
    for label, cmap, f in (("regular", cmap_r, fr), ("bold", cmap_b, fb)):
        g = cmap.get(cp)
        present = g is not None
        adv = f["hmtx"][g][0] if present else None
        ok[label] = present
        rec[label] = present
        rec["advance"] = adv if label == "regular" else rec.get("advance")
    rec["advance_bold"] = fb["hmtx"][cmap_b[cp]][0] if cmap_b.get(cp) else None
    good = (ok["regular"] and ok["bold"]
            and rec["advance"] == ascii_adv and rec["advance_bold"] == ascii_adv)
    (covered if good else uncovered).append(c)
    detail[c] = {"codepoint": rec["codepoint"], "regular": ok["regular"],
                 "bold": ok["bold"], "advance": rec["advance"]}

fam = fr["name"].getDebugName(1)
glyphs = {"font": fam, "unitsPerEm": upm, "advance": ascii_adv,
          "covered": "".join(covered), "uncovered": "".join(uncovered),
          "detail": detail}
with open(OUT_GLYPHS, "w", encoding="utf-8", newline="\n") as fh:
    json.dump(glyphs, fh, indent=2, ensure_ascii=False)
    fh.write("\n")

# --- D. metrics
hh = fr["hhea"]; os2 = fr["OS/2"]
print("UPM", upm, "hhea", hh.ascent, hh.descent, hh.lineGap)
print("OS2 typo", os2.sTypoAscender, os2.sTypoDescender, os2.sTypoLineGap,
      "win", os2.usWinAscent, os2.usWinDescent)
gs = fr["glyf"]
for cp in (0x2502, 0x2500, 0x2588, 0x2581, 0x256D):
    g = fr.getBestCmap()[cp]
    gl = gs[g]; gl.recalcBounds(gs)
    print(f"U+{cp:04X} {g} yMin {gl.yMin} yMax {gl.yMax} h_em {(gl.yMax-gl.yMin)/upm:.4f}")

print("MISSING", {w: [f"U+{c:04X}" for c in m] for w, m in missing_report.items()})
print("COVERED_N", len(covered), "UNCOVERED", [f"U+{ord(c):04X}" for c in uncovered])
print("SIZES", {w: os.path.getsize(os.path.join(OUT_FONTS, f"JetBrainsMono-{w}.woff2")) for w in ("Regular", "Bold")})
