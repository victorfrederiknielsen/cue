package guard

import (
	"strings"
	"unicode"
)

// foldPath returns the form of a path that the deny lists compare. A macOS volume ignores
// letter case by default, so .ENV and .env name the same file. Each rune becomes the
// lowest rune of its case-folding orbit: S, s, and ſ (long s) all become S, and K, k, and
// the Kelvin sign all become K. The deny lists hold only ASCII names, and the Kelvin sign
// is the only rune that Unicode normalization turns into an ASCII letter, so the fold also
// covers the normalization of the volume.
func foldPath(p string) string {
	return strings.Map(func(r rune) rune {
		low := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < low {
				low = f
			}
		}
		return low
	}, p)
}
