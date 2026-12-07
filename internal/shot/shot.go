// Package shot renders ANSI text screens to PNG images, with no browser and no tool outside
// the cue binary. The gate of a council job calls it through the hidden command `cue shot`.
//
// Render accepts SGR colour codes and nothing else. Every refusal names a rule and a line
// number, and never the text of the screen.
package shot

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strconv"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Version is the renderer version that `cue shot --probe` prints. Change it when a change
// alters the pixels that Render makes.
const Version = "shot-1"

// Pixel size of one cell.
const (
	CellW = 9
	CellH = 18
)

// MaxInput is the largest input that Render reads.
const MaxInput = 64 << 10

// The rules that Render refuses on. An error from Render starts with "shot: <rule>:".
const (
	RuleSize     = "size"     // the size is not 80x24 or 100x30
	RuleInput    = "input"    // the input is too large
	RuleEscape   = "escape"   // an escape other than SGR
	RuleConceal  = "conceal"  // SGR 8
	RuleContrast = "contrast" // a non-space cell with equal foreground and background
	RuleWidth    = "width"    // a line wider than the screen
	RuleHeight   = "height"   // more lines than the screen
	RuleControl  = "control"  // a control character other than a newline
	RuleGlyph    = "glyph"    // a rune with no glyph and no shape
	RuleFont     = "font"     // the font atlas is missing or damaged
)

// Error is a refusal of Render.
type Error struct {
	Rule string
	Line int    // 1-based; 0 when the rule has no line
	Msg  string // never holds the text of the screen
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("shot: %s: line %d: %s", e.Rule, e.Line, e.Msg)
	}
	return fmt.Sprintf("shot: %s: %s", e.Rule, e.Msg)
}

func refuse(rule string, line int, format string, a ...any) *Error {
	return &Error{Rule: rule, Line: line, Msg: fmt.Sprintf(format, a...)}
}

// ValidSize reports whether cols x rows is a size that Render accepts.
func ValidSize(cols, rows int) bool {
	return (cols == 80 && rows == 24) || (cols == 100 && rows == 30)
}

// cell is one character position of the screen.
type cell struct {
	r         rune // 0 for a blank cell and for the second half of a wide rune
	fg, bg    rgb
	bold      bool
	underline bool
	strike    bool
}

// style is the state that SGR codes change.
type style struct {
	fg, bg    *rgb // nil is the default colour
	bold      bool
	dim       bool
	underline bool
	strike    bool
	reverse   bool
}

// colours returns the effective foreground and background of the style.
func (s style) colours() (fg, bg rgb) {
	fg, bg = defaultFG, defaultBG
	if s.fg != nil {
		fg = *s.fg
	}
	if s.bg != nil {
		bg = *s.bg
	}
	if s.reverse {
		fg, bg = bg, fg
	}
	if s.dim {
		fg = blend(fg, bg, 128)
	}
	return fg, bg
}

// Render draws the ANSI text as a PNG of cols x rows cells. It accepts only 80x24 and 100x30.
func Render(ansiText []byte, cols, rows int) ([]byte, error) {
	if !ValidSize(cols, rows) {
		return nil, refuse(RuleSize, 0, "%dx%d is not 80x24 or 100x30", cols, rows)
	}
	grid, err := parse(ansiText, cols, rows)
	if err != nil {
		return nil, err
	}
	img, err := draw(grid, cols, rows)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// parse reads the text into a grid of rows x cols cells and applies every rule except the
// glyph rule, which draw checks.
func parse(in []byte, cols, rows int) ([][]cell, error) {
	if len(in) > MaxInput {
		return nil, refuse(RuleInput, 0, "the input is larger than %d bytes", MaxInput)
	}
	grid := [][]cell{newRow(cols)}
	line, x := 1, 0
	var st style
	i := 0
	for i < len(in) {
		b := in[i]
		switch {
		case b == 0x1b:
			n, err := readEscape(in[i:], &st, line)
			if err != nil {
				return nil, err
			}
			i += n
			continue
		case b == '\n':
			if i+1 < len(in) {
				if len(grid) >= rows {
					return nil, refuse(RuleHeight, line+1, "more than %d lines", rows)
				}
				grid = append(grid, newRow(cols))
			}
			line++
			x = 0
			i++
			continue
		case b == '\r' && i+1 < len(in) && in[i+1] == '\n':
			i++
			continue
		case b < 0x20 || b == 0x7f:
			return nil, refuse(RuleControl, line, "control character 0x%02x", b)
		}
		r, size := utf8.DecodeRune(in[i:])
		if r == 0xfffd && size == 1 {
			return nil, refuse(RuleControl, line, "invalid UTF-8")
		}
		if r >= 0x80 && r < 0xa0 {
			return nil, refuse(RuleControl, line, "control character U+%04X", r)
		}
		i += size
		w := ansi.StringWidth(string(r))
		if w == 0 {
			return nil, refuse(RuleWidth, line, "zero-width character U+%04X", r)
		}
		if x+w > cols {
			return nil, refuse(RuleWidth, line, "wider than %d columns", cols)
		}
		fg, bg := st.colours()
		c := cell{r: r, fg: fg, bg: bg, bold: st.bold, underline: st.underline, strike: st.strike}
		if r != ' ' && fg == bg {
			return nil, refuse(RuleContrast, line, "a character has the colour of its background")
		}
		row := grid[len(grid)-1]
		row[x] = c
		if w == 2 {
			row[x+1] = cell{fg: fg, bg: bg}
		}
		x += w
	}
	return grid, nil
}

func newRow(cols int) []cell {
	row := make([]cell, cols)
	for i := range row {
		row[i] = cell{fg: defaultFG, bg: defaultBG}
	}
	return row
}

// readEscape reads one escape at the start of b. It accepts only SGR (ESC [ ... m) and
// returns the number of bytes it used.
func readEscape(b []byte, st *style, line int) (int, error) {
	if len(b) < 2 {
		return 0, refuse(RuleEscape, line, "an escape at the end of the input")
	}
	switch b[1] {
	case ']':
		return 0, refuse(RuleEscape, line, "an OSC sequence (title, link, or clipboard)")
	case '[':
	default:
		return 0, refuse(RuleEscape, line, "an escape other than SGR")
	}
	j := 2
	for j < len(b) && j < 2+128 && ((b[j] >= '0' && b[j] <= '9') || b[j] == ';' || b[j] == ':') {
		j++
	}
	if j >= len(b) {
		return 0, refuse(RuleEscape, line, "an unterminated escape")
	}
	if b[j] != 'm' {
		return 0, refuse(RuleEscape, line, "a CSI sequence other than SGR")
	}
	if err := applySGR(string(b[2:j]), st, line); err != nil {
		return 0, err
	}
	return j + 1, nil
}

// applySGR applies the parameters of one SGR sequence.
func applySGR(params string, st *style, line int) error {
	var ps []int
	cur, has := 0, false
	flush := func() error {
		if !has {
			ps = append(ps, 0)
		} else {
			ps = append(ps, cur)
		}
		cur, has = 0, false
		return nil
	}
	for _, c := range params {
		if c == ';' || c == ':' {
			_ = flush()
			continue
		}
		cur = cur*10 + int(c-'0')
		has = true
		if cur > 100000 {
			return refuse(RuleEscape, line, "an SGR parameter that is too large")
		}
	}
	_ = flush()
	for k := 0; k < len(ps); k++ {
		p := ps[k]
		switch {
		case p == 0:
			*st = style{}
		case p == 1:
			st.bold = true
		case p == 2:
			st.dim = true
		case p == 4:
			st.underline = true
		case p == 7:
			st.reverse = true
		case p == 8:
			return refuse(RuleConceal, line, "SGR 8 (conceal)")
		case p == 9:
			st.strike = true
		case p == 22:
			st.bold, st.dim = false, false
		case p == 24:
			st.underline = false
		case p == 27:
			st.reverse = false
		case p == 29:
			st.strike = false
		case p >= 30 && p <= 37:
			c := ansi16[p-30]
			st.fg = &c
		case p >= 90 && p <= 97:
			c := ansi16[p-90+8]
			st.fg = &c
		case p >= 40 && p <= 47:
			c := ansi16[p-40]
			st.bg = &c
		case p >= 100 && p <= 107:
			c := ansi16[p-100+8]
			st.bg = &c
		case p == 39:
			st.fg = nil
		case p == 49:
			st.bg = nil
		case p == 38 || p == 48:
			c, used, ok := extColour(ps[k+1:])
			if !ok {
				return refuse(RuleEscape, line, "an extended colour that is not valid: SGR %s", strconv.Itoa(p))
			}
			if p == 38 {
				st.fg = &c
			} else {
				st.bg = &c
			}
			k += used
		}
	}
	return nil
}

// extColour reads "5;n" or "2;r;g;b" and returns the colour and the parameters it used.
func extColour(ps []int) (rgb, int, bool) {
	if len(ps) >= 2 && ps[0] == 5 && ps[1] >= 0 && ps[1] <= 255 {
		return ansi256(ps[1]), 2, true
	}
	if len(ps) >= 4 && ps[0] == 2 {
		for _, v := range ps[1:4] {
			if v < 0 || v > 255 {
				return rgb{}, 0, false
			}
		}
		return rgb{uint8(ps[1]), uint8(ps[2]), uint8(ps[3])}, 4, true
	}
	return rgb{}, 0, false
}

// Image size in pixels of a screen of cols x rows cells.
func imageRect(cols, rows int) image.Rectangle {
	return image.Rect(0, 0, cols*CellW, rows*CellH)
}
