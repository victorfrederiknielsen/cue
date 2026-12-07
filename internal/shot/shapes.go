package shot

// shapeMask is the alpha of each pixel of one cell, 0 to 255, row by row.
type shapeMask [CellH][CellW]uint8

// boxArms gives, for each box-drawing rune that Render draws, the weight of its four arms in
// the order left, right, up, down: 0 none, 1 light, 2 heavy, 3 double. Rounded corners and
// dashes use the light square forms.
var boxArms = map[rune]string{
	'─': "1100", '━': "2200", '│': "0011", '┃': "0022",
	'┄': "1100", '┅': "2200", '┈': "1100", '┉': "2200", '╌': "1100", '╍': "2200",
	'┆': "0011", '┇': "0022", '┊': "0011", '┋': "0022", '╎': "0011", '╏': "0022",
	'┌': "0101", '┏': "0202", '┐': "1001", '┓': "2002",
	'└': "0110", '┗': "0220", '┘': "1010", '┛': "2020",
	'├': "0111", '┣': "0222", '┤': "1011", '┫': "2022",
	'┬': "1101", '┳': "2202", '┴': "1110", '┻': "2220",
	'┼': "1111", '╋': "2222",
	'╭': "0101", '╮': "1001", '╯': "1010", '╰': "0110",
	'╴': "1000", '╵': "0010", '╶': "0100", '╷': "0001",
	'╸': "2000", '╹': "0020", '╺': "0200", '╻': "0002",
	'═': "3300", '║': "0033",
	'╔': "0303", '╗': "3003", '╚': "0330", '╝': "3030",
	'╠': "0333", '╣': "3033", '╦': "3303", '╩': "3330", '╬': "3333",
}

// marks are the TUI's status marks and arrows that Go Mono has no glyph for. Render draws
// them in code.
var marks = map[rune]bool{
	'●': true, '○': true, '◐': true, '◑': true, '▲': true, '✗': true,
	'⏸': true, '⏎': true, '↳': true, '↗': true,
	'↻': true, '◌': true, '✓': true, '◆': true, '⌫': true,
}

// IsShape reports whether Render draws r in code, not from the atlas.
func IsShape(r rune) bool { return isShape(r) }

func isBraille(r rune) bool { return r >= 0x2800 && r <= 0x28ff }

func isShape(r rune) bool {
	if r >= 0x2580 && r <= 0x259f || isBraille(r) {
		return true
	}
	if _, ok := boxArms[r]; ok {
		return true
	}
	return marks[r]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func fill(m *shapeMask, x0, y0, x1, y1 int, a uint8) {
	for y := max(y0, 0); y <= min(y1, CellH-1); y++ {
		for x := max(x0, 0); x <= min(x1, CellW-1); x++ {
			m[y][x] = a
		}
	}
}

// shapeFor returns the mask of a rune that isShape accepts.
func shapeFor(r rune) *shapeMask {
	m := new(shapeMask)
	switch {
	case r >= 0x2580 && r <= 0x259f:
		blockShape(m, r)
	case isBraille(r):
		brailleShape(m, r)
	case marks[r]:
		markShape(m, r)
	default:
		boxShape(m, boxArms[r])
	}
	return m
}

func weightRows(w byte) []int {
	switch w {
	case '1':
		return []int{9}
	case '2':
		return []int{8, 9, 10}
	case '3':
		return []int{8, 10}
	}
	return nil
}

func weightCols(w byte) []int {
	switch w {
	case '1':
		return []int{4}
	case '2':
		return []int{3, 4, 5}
	case '3':
		return []int{3, 5}
	}
	return nil
}

func halfExtent(w byte) int {
	if w == '2' || w == '3' {
		return 1
	}
	return 0
}

func boxShape(m *shapeMask, arms string) {
	l, r, u, d := arms[0], arms[1], arms[2], arms[3]
	eV := max(halfExtent(u), halfExtent(d))
	eH := max(halfExtent(l), halfExtent(r))
	for _, y := range weightRows(l) {
		fill(m, 0, y, 4+eV, y, 255)
	}
	for _, y := range weightRows(r) {
		fill(m, 4-eV, y, CellW-1, y, 255)
	}
	for _, x := range weightCols(u) {
		fill(m, x, 0, x, 9+eH, 255)
	}
	for _, x := range weightCols(d) {
		fill(m, x, 9-eH, x, CellH-1, 255)
	}
}

func blockShape(m *shapeMask, r rune) {
	switch {
	case r == 0x2580: // upper half
		fill(m, 0, 0, CellW-1, CellH/2-1, 255)
	case r >= 0x2581 && r <= 0x2588: // lower n/8
		n := int(r - 0x2580)
		fill(m, 0, CellH-CellH*n/8, CellW-1, CellH-1, 255)
	case r >= 0x2589 && r <= 0x258f: // left n/8
		n := int(0x2590 - r)
		fill(m, 0, 0, CellW*n/8-1, CellH-1, 255)
	case r == 0x2590: // right half
		fill(m, 4, 0, CellW-1, CellH-1, 255)
	case r >= 0x2591 && r <= 0x2593: // light, medium, dark shade
		fill(m, 0, 0, CellW-1, CellH-1, uint8(64*(r-0x2590)))
	case r == 0x2594: // upper eighth
		fill(m, 0, 0, CellW-1, 1, 255)
	case r == 0x2595: // right eighth
		fill(m, CellW-1, 0, CellW-1, CellH-1, 255)
	default: // quadrants 2596 to 259F
		const ul, ur, ll, lr = 1, 2, 4, 8
		q := map[rune]int{
			0x2596: ll, 0x2597: lr, 0x2598: ul, 0x2599: ul | ll | lr, 0x259a: ul | lr,
			0x259b: ul | ur | ll, 0x259c: ul | ur | lr, 0x259d: ur, 0x259e: ur | ll, 0x259f: ur | ll | lr,
		}[r]
		if q&ul != 0 {
			fill(m, 0, 0, 3, CellH/2-1, 255)
		}
		if q&ur != 0 {
			fill(m, 4, 0, CellW-1, CellH/2-1, 255)
		}
		if q&ll != 0 {
			fill(m, 0, CellH/2, 3, CellH-1, 255)
		}
		if q&lr != 0 {
			fill(m, 4, CellH/2, CellW-1, CellH-1, 255)
		}
	}
}

// brailleShape draws the dots of a braille pattern. Bit n of the offset from U+2800 is dot
// n+1. Each dot is a 2 by 2 block, in two columns and four rows.
func brailleShape(m *shapeMask, r rune) {
	// The dot for each bit: column, row.
	dots := [8][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}}
	cols := [2]int{2, 5}
	rows := [4]int{3, 7, 11, 15}
	for bit, d := range dots {
		if int(r-0x2800)&(1<<bit) != 0 {
			x, y := cols[d[0]], rows[d[1]]
			fill(m, x, y, x+1, y+1, 255)
		}
	}
}

func markShape(m *shapeMask, r rune) {
	px := func(x, y int) { fill(m, x, y, x, y, 255) }
	// Distances use doubled coordinates so the disc is centred on the cell with integers.
	d2 := func(x, y int) int { dx, dy := 2*x-8, 2*y-17; return dx*dx + dy*dy }
	switch r {
	case '●':
		for y := 0; y < CellH; y++ {
			for x := 0; x < CellW; x++ {
				if d2(x, y) <= 49 {
					px(x, y)
				}
			}
		}
	case '○', '◐', '◑':
		for y := 0; y < CellH; y++ {
			for x := 0; x < CellW; x++ {
				v := d2(x, y)
				switch {
				case v <= 49 && v > 25:
					px(x, y)
				case v <= 25 && r == '◐' && x <= 4:
					px(x, y)
				case v <= 25 && r == '◑' && x >= 5:
					px(x, y)
				}
			}
		}
	case '▲':
		for y := 5; y <= 12; y++ {
			k := y - 5
			for x := 0; x < CellW; x++ {
				if dx := 2*x - 8; dx <= k && -dx <= k {
					px(x, y)
				}
			}
		}
	case '✗':
		for k := 0; k <= 6; k++ {
			px(1+k, 6+k)
			px(1+k, 7+k)
			px(7-k, 6+k)
			px(7-k, 7+k)
		}
	case '⏸':
		fill(m, 2, 5, 3, 12, 255)
		fill(m, 5, 5, 6, 12, 255)
	case '⏎':
		fill(m, 6, 5, 6, 11, 255)
		fill(m, 1, 11, 6, 11, 255)
		px(2, 10)
		px(2, 12)
		px(3, 9)
		px(3, 13)
	case '↳':
		fill(m, 2, 4, 2, 11, 255)
		fill(m, 2, 11, 7, 11, 255)
		px(6, 10)
		px(6, 12)
		px(5, 9)
		px(5, 13)
	case '◆':
		for y := 4; y <= 13; y++ {
			for x := 0; x < CellW; x++ {
				if dx, dy := abs(2*x-8), abs(2*y-17); dx+dy <= 9 {
					px(x, y)
				}
			}
		}
	case '◌': // a ring of single dots
		for y := 0; y < CellH; y++ {
			for x := 0; x < CellW; x++ {
				if v := d2(x, y); v <= 49 && v > 25 && (x+y)%2 == 0 {
					px(x, y)
				}
			}
		}
	case '✓':
		for k := 0; k <= 2; k++ {
			px(1+k, 10+k)
			px(1+k, 11+k)
		}
		for k := 0; k <= 5; k++ {
			px(3+k, 12-k)
			px(3+k, 13-k)
		}
	case '↻': // an open ring with an arrowhead at the top right
		for y := 0; y < CellH; y++ {
			for x := 0; x < CellW; x++ {
				if v := d2(x, y); v <= 49 && v > 25 && !(x >= 5 && y <= 7) {
					px(x, y)
				}
			}
		}
		fill(m, 5, 4, 8, 4, 255)
		fill(m, 8, 4, 8, 7, 255)
		px(6, 5)
		px(7, 6)
	case '⌫': // a key that points left, with a cross inside
		fill(m, 4, 5, 8, 5, 255)
		fill(m, 4, 13, 8, 13, 255)
		fill(m, 8, 5, 8, 13, 255)
		for k := 1; k <= 3; k++ {
			px(4-k, 5+k)
			px(4-k, 13-k)
		}
		px(0, 9)
		for k := 0; k <= 2; k++ {
			px(4+k, 8+k)
			px(6-k, 8+k)
		}
	case '↗':
		for k := 0; k <= 6; k++ {
			px(2+k, 12-k)
		}
		fill(m, 4, 6, 8, 6, 255)
		fill(m, 8, 6, 8, 10, 255)
	}
}
