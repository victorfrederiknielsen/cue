package shot

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	stddraw "image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// haveFont reports whether font.bin is present. The glyph tests skip without it: a person
// generates it with the generator in gen/.
func haveFont(t *testing.T) bool {
	t.Helper()
	if _, err := loadAtlas(); err != nil {
		t.Skipf("font.bin is not generated yet: %v", err)
		return false
	}
	return true
}

func decode(t *testing.T, b []byte) *image.RGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	out := image.NewRGBA(img.Bounds())
	stddraw.Draw(out, out.Bounds(), img, image.Point{}, stddraw.Src)
	return out
}

func pixel(img *image.RGBA, x, y int) rgb {
	c := img.RGBAAt(x, y)
	return rgb{c.R, c.G, c.B}
}

func TestRenderBlankScreens(t *testing.T) {
	for _, s := range []struct{ cols, rows int }{{80, 24}, {100, 30}} {
		b1, err := Render(nil, s.cols, s.rows)
		if err != nil {
			t.Fatal(err)
		}
		b2, _ := Render(nil, s.cols, s.rows)
		if !bytes.Equal(b1, b2) {
			t.Errorf("%dx%d: two renders differ", s.cols, s.rows)
		}
		img := decode(t, b1)
		if got := img.Bounds().Size(); got.X != s.cols*CellW || got.Y != s.rows*CellH {
			t.Errorf("%dx%d: image is %v", s.cols, s.rows, got)
		}
		if pixel(img, 3, 3) != defaultBG {
			t.Errorf("the background is not the fixed colour")
		}
	}
}

func TestRenderSizes(t *testing.T) {
	for _, s := range []struct{ cols, rows int }{{80, 25}, {100, 24}, {0, 0}, {120, 40}} {
		_, err := Render(nil, s.cols, s.rows)
		expectRule(t, err, RuleSize)
	}
}

func expectRule(t *testing.T, err error, rule string) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want a %s refusal, got %v", rule, err)
	}
	if e.Rule != rule {
		t.Fatalf("want rule %s, got %v", rule, err)
	}
	if !strings.HasPrefix(e.Error(), "shot: "+rule+":") {
		t.Errorf("the error does not start with the rule: %q", e.Error())
	}
	return e
}

func TestRenderRefusals(t *testing.T) {
	secret := "SECRETWORD"
	long := strings.Repeat("x", 81)
	many := strings.Repeat("\n", 24) + "last"
	cases := []struct {
		name, in, rule string
		line           int
	}{
		{"OSC 8 link", "a\n\x1b]8;;https://x.example\x07" + secret + "\x1b]8;;\x07", RuleEscape, 2},
		{"OSC 52 clipboard", "\x1b]52;c;" + secret + "\x07", RuleEscape, 1},
		{"title set", "\x1b]0;" + secret + "\x07", RuleEscape, 1},
		{"unterminated OSC", "\x1b]0;" + secret, RuleEscape, 1},
		{"cursor move", "\x1b[2;3H" + secret, RuleEscape, 1},
		{"private mode", "\x1b[?25l", RuleEscape, 1},
		{"erase", "\x1b[2J", RuleEscape, 1},
		{"unterminated CSI", "\x1b[31", RuleEscape, 1},
		{"lone escape", "x\x1b", RuleEscape, 1},
		{"charset escape", "\x1b(B", RuleEscape, 1},
		{"conceal", "\x1b[8m" + secret, RuleConceal, 1},
		{"conceal in a list", "ok\n\x1b[1;8m" + secret, RuleConceal, 2},
		{"same colour", "\x1b[31;41m" + secret, RuleContrast, 1},
		{"same colour 256", "\x1b[38;5;196;48;5;196mx", RuleContrast, 1},
		{"same colour true", "\x1b[38;2;1;2;3;48;2;1;2;3mx", RuleContrast, 1},
		{"reverse makes them equal", "\x1b[30;40;7mx", RuleContrast, 1},
		{"wide line", long, RuleWidth, 1},
		{"wide line 2", "short\n" + long, RuleWidth, 2},
		{"wide rune at the edge", strings.Repeat("x", 79) + "世", RuleWidth, 1},
		{"too many lines", many, RuleHeight, 25},
		{"tab", "a\tb", RuleControl, 1},
		{"bell", "\x07", RuleControl, 1},
		{"lone CR", "a\rb", RuleControl, 1},
		{"bad UTF-8", "a\xffb", RuleControl, 1},
		{"bad extended colour", "\x1b[38;5;300mx", RuleEscape, 1},
		{"short extended colour", "\x1b[38;2;1;2m", RuleEscape, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Render([]byte(c.in), 80, 24)
			e := expectRule(t, err, c.rule)
			if e.Line != c.line {
				t.Errorf("line = %d, want %d (%v)", e.Line, c.line, e)
			}
			if strings.Contains(e.Error(), secret) {
				t.Errorf("the error holds the text of the screen: %q", e.Error())
			}
		})
	}
}

func TestRenderInputLimit(t *testing.T) {
	_, err := Render(bytes.Repeat([]byte(" "), MaxInput+1), 80, 24)
	expectRule(t, err, RuleInput)
}

func TestRenderTwentyFourLinesFit(t *testing.T) {
	in := strings.Repeat("\n", 23) // 24 lines; a trailing newline adds none
	if _, err := Render([]byte(in+"\n"), 80, 24); err != nil {
		t.Fatalf("24 lines: %v", err)
	}
	if _, err := Render([]byte(strings.Repeat(" ", 80)), 80, 24); err != nil {
		t.Fatalf("80 columns: %v", err)
	}
}

// shapesScreen has only code-drawn shapes and colours, so it needs no font.
const shapesScreen = "\x1b[31m●\x1b[0m \x1b[32m○\x1b[0m \x1b[33m◐\x1b[0m \x1b[34m◑\x1b[0m \x1b[1;35m▲\x1b[0m ✗ ⏸ ⏎ ↳ ↗\n" +
	"┌──┬──┐\n│  │  │\n├──┼──┤\n└──┴──┘ ╭─╮ ╰─╯ ═║╬ ▀▄█▌▐░▒▓ ▖▗▘▙▚▛▜▝▞▟\n" +
	"\x1b[48;5;24m   \x1b[48;2;200;10;10m   \x1b[0m\x1b[4m   \x1b[0m\x1b[9m   \x1b[0m\x1b[7m   \x1b[0m\x1b[2;36m●\x1b[0m\n"

func TestRenderShapes(t *testing.T) {
	b, err := Render([]byte(shapesScreen), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := Render([]byte(shapesScreen), 80, 24)
	if !bytes.Equal(b, b2) {
		t.Fatal("two renders differ")
	}
	if len(b) > 64<<10 {
		t.Errorf("the PNG has %d bytes, over 64 KB", len(b))
	}
	img := decode(t, b)
	// The centre of the first cell is the red disc; the corner is the background.
	if got := pixel(img, 4, 9); got != ansi16[1] {
		t.Errorf("disc centre = %v, want %v", got, ansi16[1])
	}
	if got := pixel(img, 0, 0); got != defaultBG {
		t.Errorf("disc corner = %v, want the background", got)
	}
	// Line 6 (row 5) has a 256-colour background of index 24 and a true-colour background.
	y := 5*CellH + 2
	if got := pixel(img, 1, y); got != ansi256(24) {
		t.Errorf("256-colour background = %v, want %v", got, ansi256(24))
	}
	if got := pixel(img, 3*CellW+1, y); got != (rgb{200, 10, 10}) {
		t.Errorf("true-colour background = %v", got)
	}
	// A reversed space has the foreground as its background.
	if got := pixel(img, 12*CellW+1, y); got != defaultFG {
		t.Errorf("reversed cell = %v, want %v", got, defaultFG)
	}
	// The dim cyan disc is a blend, not the pure colour.
	dim := blend(ansi16[6], defaultBG, 128)
	if got := pixel(img, 15*CellW+4, 5*CellH+9); got != dim {
		t.Errorf("dim disc = %v, want %v", got, dim)
	}
}

func TestRenderPNGChunks(t *testing.T) {
	b, err := Render([]byte(shapesScreen), 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if string(b[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatal("bad signature")
	}
	var names []string
	for p := 8; p < len(b); {
		n := int(binary.BigEndian.Uint32(b[p:]))
		name := string(b[p+4 : p+8])
		if len(names) == 0 {
			if w, h := binary.BigEndian.Uint32(b[p+8:]), binary.BigEndian.Uint32(b[p+12:]); w != 900 || h != 540 {
				t.Errorf("IHDR is %dx%d", w, h)
			}
		}
		if len(names) == 0 || names[len(names)-1] != name {
			names = append(names, name)
		}
		p += 12 + n
	}
	if got := strings.Join(names, ","); got != "IHDR,IDAT,IEND" {
		t.Errorf("chunks = %s", got)
	}
}

func TestDimBlendIsInteger(t *testing.T) {
	// 0xd4 over 0x1e at alpha 128: (212*128 + 30*127 + 127) / 255 = 121.
	if got := blend(defaultFG, defaultBG, 128); got.r != 121 {
		t.Errorf("blend red = %d, want 121", got.r)
	}
	if got := blend(rgb{255, 255, 255}, rgb{0, 0, 0}, 255); got != (rgb{255, 255, 255}) {
		t.Errorf("full alpha = %v", got)
	}
	if got := blend(rgb{255, 255, 255}, rgb{0, 0, 0}, 0); got != (rgb{}) {
		t.Errorf("zero alpha = %v", got)
	}
}

func TestANSI256(t *testing.T) {
	cases := map[int]rgb{
		0: ansi16[0], 15: ansi16[15], 16: {0, 0, 0}, 21: {0, 0, 255}, 196: {255, 0, 0},
		231: {255, 255, 255}, 232: {8, 8, 8}, 255: {238, 238, 238},
	}
	for n, want := range cases {
		if got := ansi256(n); got != want {
			t.Errorf("ansi256(%d) = %v, want %v", n, got, want)
		}
	}
}

func TestBoxArmsAreWellFormed(t *testing.T) {
	for r, arms := range boxArms {
		if len(arms) != 4 || strings.Trim(arms, "0123") != "" {
			t.Errorf("U+%04X has arms %q", r, arms)
		}
		m := shapeFor(r)
		any := false
		for y := range m {
			for x := range m[y] {
				if m[y][x] != 0 {
					any = true
				}
			}
		}
		if !any {
			t.Errorf("U+%04X draws nothing", r)
		}
	}
	for r := rune(0x2580); r <= 0x259f; r++ {
		if !isShape(r) {
			t.Errorf("U+%04X is not a shape", r)
		}
		m := shapeFor(r)
		var sum int
		for y := range m {
			for x := range m[y] {
				sum += int(m[y][x])
			}
		}
		if sum == 0 {
			t.Errorf("U+%04X draws nothing", r)
		}
	}
	for r := range marks {
		m := shapeFor(r)
		var sum int
		for y := range m {
			for x := range m[y] {
				sum += int(m[y][x])
			}
		}
		if sum == 0 {
			t.Errorf("mark U+%04X draws nothing", r)
		}
	}
}

func TestBrailleShapes(t *testing.T) {
	for r := rune(0x2801); r <= 0x28ff; r++ {
		if !isShape(r) {
			t.Fatalf("U+%04X is not a shape", r)
		}
		m := shapeFor(r)
		var sum int
		for y := range m {
			for x := range m[y] {
				sum += int(m[y][x])
			}
		}
		if sum == 0 {
			t.Errorf("U+%04X draws nothing", r)
		}
	}
	if m := shapeFor(0x2800); m[3][2] != 0 {
		t.Error("the blank pattern draws a dot")
	}
	if m := shapeFor(0x2801); m[3][2] == 0 {
		t.Error("dot 1 is missing")
	}
}

func TestBoxJoins(t *testing.T) {
	m := shapeFor('┼')
	if m[9][0] == 0 || m[9][8] == 0 || m[0][4] == 0 || m[17][4] == 0 {
		t.Error("a cross does not reach the four edges")
	}
	m = shapeFor('─')
	if m[9][0] == 0 || m[9][8] == 0 || m[0][4] != 0 {
		t.Error("a light line does not span the cell")
	}
}

func atlasBytes(regular, bold map[rune]byte) []byte {
	var b bytes.Buffer
	b.WriteString(atlasMagic)
	for _, m := range []map[rune]byte{regular, bold} {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(m)))
		b.Write(n[:])
		for r, fillByte := range m {
			var u [4]byte
			binary.BigEndian.PutUint32(u[:], uint32(r))
			b.Write(u[:])
			b.Write(bytes.Repeat([]byte{fillByte}, CellW*CellH))
		}
	}
	return b.Bytes()
}

func TestParseAtlas(t *testing.T) {
	a, err := parseAtlas(atlasBytes(map[rune]byte{'a': 7}, map[rune]byte{'a': 9, 'b': 1}))
	if err != nil {
		t.Fatal(err)
	}
	if a.regular['a'][0] != 7 || a.bold['a'][CellW*CellH-1] != 9 || len(a.bold) != 2 {
		t.Errorf("atlas = %+v", a)
	}
	good := atlasBytes(map[rune]byte{'a': 7}, nil)
	bad := map[string][]byte{
		"magic":     append([]byte("XXXXXXXX"), good[8:]...),
		"truncated": good[:len(good)-1],
		"extra":     append(append([]byte{}, good...), 0),
		"empty":     nil,
		"count":     append([]byte(atlasMagic), 0xff, 0xff, 0xff, 0xff),
	}
	for name, b := range bad {
		if _, err := parseAtlas(b); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestRenderWithoutFont(t *testing.T) {
	if _, err := loadAtlas(); err == nil {
		t.Skip("font.bin is present")
	}
	_, err := Render([]byte("hello"), 80, 24)
	e := expectRule(t, err, RuleFont)
	if !strings.Contains(e.Msg, "generator") {
		t.Errorf("the error does not say how to fix it: %v", e)
	}
	// A screen of shapes and spaces still renders.
	if _, err := Render([]byte("┌─┐"), 80, 24); err != nil {
		t.Errorf("shapes: %v", err)
	}
}

func TestGlyphRefusal(t *testing.T) {
	haveFont(t)
	_, err := Render([]byte("ok\n⏹"), 80, 24) // U+23F9 has no glyph and no shape
	e := expectRule(t, err, RuleGlyph)
	if e.Line != 2 || !strings.Contains(e.Msg, "U+23F9") {
		t.Errorf("error = %v", e)
	}
	if ok, err := HasGlyph('a'); err != nil || !ok {
		t.Errorf("HasGlyph(a) = %v, %v", ok, err)
	}
}

// TestTUIRunesHaveGlyphs checks that every non-ASCII rune in the TUI source has a glyph or a
// shape, so a TUI screen never fails on the glyph rule.
func TestTUIRunesHaveGlyphs(t *testing.T) {
	files, err := filepath.Glob("../tui/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no TUI files: %v", err)
	}
	runes := map[rune]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range string(b) {
			if r > 0x7e && r != 0xfffd && !isShape(r) {
				runes[r] = true
			}
		}
	}
	haveFont(t)
	for r := range runes {
		if ok, err := HasGlyph(r); err != nil || !ok {
			t.Errorf("U+%04X (%c) has no glyph and no shape", r, r)
		}
	}
}

// goldenScreen is a text screen at both sizes. Its hashes need font.bin.
const goldenScreen = "\x1b[1mcue\x1b[0m  jobs  runs\n\x1b[2mdim text\x1b[0m \x1b[31mred\x1b[0m \x1b[7mreverse\x1b[0m\n" +
	"● running  ○ idle  ✗ failed  ⏸ held  ▲ warn  → next  … more  · dot\n┌────┐\n│box │\n└────┘\n"

func TestGoldenPixels(t *testing.T) {
	haveFont(t)
	got := ""
	for _, s := range []struct{ cols, rows int }{{80, 24}, {100, 30}} {
		b, err := Render([]byte(goldenScreen), s.cols, s.rows)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(decode(t, b).Pix)
		got += hex.EncodeToString(sum[:]) + "\n"
	}
	path := filepath.Join("testdata", "golden.sha256")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Skip("no golden hashes yet; run UPDATE_GOLDEN=1 go test ./internal/shot")
	}
	if string(want) != got {
		t.Errorf("pixels changed\nwant:\n%sgot:\n%s", want, got)
	}
}
