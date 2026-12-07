package shot

import (
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

// fontFiles holds font.bin, the bitmap atlas of Go Mono and Go Mono Bold that
// `go run .` in gen/ makes. The pattern also matches font.bin.md, so the package builds
// before font.bin exists; Render then refuses with the font rule.
//
//go:embed font.b*
var fontFiles embed.FS

// atlasMagic starts font.bin. The file holds two styles, regular and bold. Each style is a
// big-endian uint32 count, then that many entries sorted by rune: a big-endian uint32 rune
// and CellW*CellH alpha bytes, row by row.
const atlasMagic = "SHOTFNT1"

type glyph [CellW * CellH]uint8

type atlas struct {
	regular, bold map[rune]*glyph
}

var (
	atlasOnce sync.Once
	atlasVal  *atlas
	atlasErr  error
)

// loadAtlas reads the embedded font.bin once.
func loadAtlas() (*atlas, error) {
	atlasOnce.Do(func() {
		b, err := fontFiles.ReadFile("font.bin")
		if err != nil {
			atlasErr = refuse(RuleFont, 0, "internal/shot/font.bin is missing; run the generator in internal/shot/gen")
			return
		}
		atlasVal, err = parseAtlas(b)
		if err != nil {
			atlasVal = nil
			atlasErr = refuse(RuleFont, 0, "font.bin is damaged: %v", err)
		}
	})
	return atlasVal, atlasErr
}

// parseAtlas decodes the bytes of a font.bin.
func parseAtlas(b []byte) (*atlas, error) {
	if len(b) < len(atlasMagic) || string(b[:len(atlasMagic)]) != atlasMagic {
		return nil, errors.New("wrong magic")
	}
	b = b[len(atlasMagic):]
	read := func() (map[rune]*glyph, error) {
		if len(b) < 4 {
			return nil, errors.New("truncated")
		}
		n := int(binary.BigEndian.Uint32(b))
		b = b[4:]
		const entry = 4 + CellW*CellH
		if n < 0 || n > len(b)/entry {
			return nil, errors.New("truncated")
		}
		m := make(map[rune]*glyph, n)
		for i := 0; i < n; i++ {
			r := rune(binary.BigEndian.Uint32(b))
			g := new(glyph)
			copy(g[:], b[4:entry])
			m[r] = g
			b = b[entry:]
		}
		return m, nil
	}
	var a atlas
	var err error
	if a.regular, err = read(); err != nil {
		return nil, err
	}
	if a.bold, err = read(); err != nil {
		return nil, err
	}
	if len(b) != 0 {
		return nil, fmt.Errorf("%d bytes after the last entry", len(b))
	}
	return &a, nil
}

// HasGlyph reports whether Render can draw r: a code-drawn shape or an atlas glyph. It
// returns an error when the atlas is missing and r needs it.
func HasGlyph(r rune) (bool, error) {
	if r == ' ' || isShape(r) {
		return true, nil
	}
	a, err := loadAtlas()
	if err != nil {
		return false, err
	}
	_, ok := a.regular[r]
	return ok, nil
}
