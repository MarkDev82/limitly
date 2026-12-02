// Package safetext cleans strings that come from outside (error messages, process output,
// archive names) before they are shown or saved.
package safetext

import (
	"strings"
	"unicode"
)

// Clean keeps printable characters only (no escape sequences, no line breaks),
// collapses whitespace and cuts the result to max runes.
func Clean(s string, max int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
		case unicode.IsPrint(r):
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	out := []rune(b.String())
	if max > 0 && len(out) > max {
		return string(out[:max-1]) + "…"
	}
	return string(out)
}
