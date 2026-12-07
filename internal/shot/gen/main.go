// Command gen makes internal/shot/font.bin, the bitmap atlas of Go Mono and Go Mono Bold.
// It lives in its own module, so cue's go.mod needs no golang.org/x/image.
//
// Run it in this folder:
//
//	go mod tidy
//	go run . -out ../font.bin
//
// With -check it writes nothing and exits 1 when the file differs from its output.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The cell and the face. 15 px Go Mono has an advance of 9 px.
const (
	cellW    = 9
	cellH    = 18
	fontSize = 15
	baseline = 14
	magic    = "SHOTFNT1"
)

// isShape mirrors internal/shot: runes that Render draws in code need no atlas glyph.
func isShape(r rune) bool {
	if r >= 0x2500 && r <= 0x259f {
		return true
	}
	return strings.ContainsRune("●○◐◑▲✗⏸⏎↳↗", r)
}

func main() {
	out := flag.String("out", "../font.bin", "the file to write")
	check := flag.Bool("check", false, "compare with the file instead of writing it")
	tui := flag.String("tui", "../../tui", "the folder whose .go files give the runes to include")
	flag.Parse()

	runes, err := runeSet(*tui)
	if err != nil {
		fatal(err)
	}
	var buf bytes.Buffer
	buf.WriteString(magic)
	for _, data := range [][]byte{gomono.TTF, gomonobold.TTF} {
		if err := writeStyle(&buf, data, runes); err != nil {
			fatal(err)
		}
	}
	if *check {
		have, err := os.ReadFile(*out)
		if err != nil {
			fatal(err)
		}
		if !bytes.Equal(have, buf.Bytes()) {
			fatal(fmt.Errorf("%s differs from the generator output; run: go run . -out %s", *out, *out))
		}
		return
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "gen:", err)
	os.Exit(1)
}

// runeSet returns the sorted runes to include: printable ASCII, and every other rune in the
// .go files of the TUI folder that Render does not draw in code.
func runeSet(tuiDir string) ([]rune, error) {
	set := map[rune]bool{}
	for r := rune(0x20); r <= 0x7e; r++ {
		set[r] = true
	}
	files, err := filepath.Glob(filepath.Join(tuiDir, "*.go"))
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("no .go files in %s", tuiDir)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, r := range string(b) {
			if r > 0x7e && r != 0xfffd && !isShape(r) {
				set[r] = true
			}
		}
	}
	runes := make([]rune, 0, len(set))
	for r := range set {
		runes = append(runes, r)
	}
	sort.Slice(runes, func(i, j int) bool { return runes[i] < runes[j] })
	return runes, nil
}

// writeStyle appends one style: a count, then each rune with its alpha bitmap. It skips a
// rune that the font lacks and says so on stderr.
func writeStyle(buf *bytes.Buffer, ttf []byte, runes []rune) error {
	f, err := opentype.Parse(ttf)
	if err != nil {
		return err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: fontSize, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return err
	}
	defer face.Close()
	var sb sfnt.Buffer
	var entries bytes.Buffer
	n := 0
	for _, r := range runes {
		if idx, err := f.GlyphIndex(&sb, r); err != nil || idx == 0 {
			fmt.Fprintf(os.Stderr, "gen: Go Mono has no glyph for U+%04X\n", r)
			continue
		}
		img := image.NewAlpha(image.Rect(0, 0, cellW, cellH))
		d := font.Drawer{Dst: img, Src: image.Opaque, Face: face, Dot: fixed.P(0, baseline)}
		d.DrawString(string(r))
		var u [4]byte
		binary.BigEndian.PutUint32(u[:], uint32(r))
		entries.Write(u[:])
		entries.Write(img.Pix)
		n++
	}
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], uint32(n))
	buf.Write(c[:])
	buf.Write(entries.Bytes())
	return nil
}
