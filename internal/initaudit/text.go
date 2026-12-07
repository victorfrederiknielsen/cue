package initaudit

import (
	"strings"
	"unicode/utf8"
)

// Ticket text is text that a tracker holds and anyone can write: an issue's title or body,
// a PR's title. Before it reaches a screen or an item, CleanText removes the characters
// that change how text looks or reads: C0 and C1 controls, bidi controls, and zero-width
// characters. It caps the text at max runes. The gate library has the same function,
// cleanText, and testdata/clean.json holds the cases that both pass.

// MaxTitle and MaxBody are the caps of a ticket's title and body, in runes.
const (
	MaxTitle = 80
	MaxBody  = 4000
)

// invisible reports whether a rune changes how text reads without being seen.
func invisible(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7f: // C0 controls and DEL
		return true
	case r >= 0x80 && r <= 0x9f: // C1 controls
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c: // bidi
		return true
	case r >= 0x200b && r <= 0x200d, r == 0x2060, r == 0xfeff, r == 0x180e, r == 0x00ad: // zero width, soft hyphen
		return true
	case r == utf8.RuneError:
		return true
	}
	return false
}

// CleanText removes invisible characters and caps s at max runes, with "…" at a cut. A
// title keeps no line breaks: each run of tabs and newlines becomes one space. A body
// keeps its newlines, and a tab becomes a space.
func CleanText(s string, max int, body bool) string {
	var b strings.Builder
	n := 0
	space := false
	for _, r := range s {
		switch {
		case r == '\n' && body:
			space = false
		case r == '\t' || r == '\n' || r == '\r':
			if r == '\r' && body {
				continue
			}
			if space {
				continue
			}
			r, space = ' ', true
		case invisible(r):
			continue
		default:
			space = false
		}
		if n == max {
			return strings.TrimRight(b.String(), " ") + "…"
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
