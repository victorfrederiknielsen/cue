package shot

import "image"

// draw paints the grid into an image. It checks the glyph rule on the way.
func draw(grid [][]cell, cols, rows int) (*image.RGBA, error) {
	img := image.NewRGBA(imageRect(cols, rows))
	// Paint every cell, also the rows that the text does not reach.
	for cy := 0; cy < rows; cy++ {
		for cx := 0; cx < cols; cx++ {
			c := cell{fg: defaultFG, bg: defaultBG}
			if cy < len(grid) {
				c = grid[cy][cx]
			}
			fillCell(img, cx, cy, c.bg)
		}
	}
	var at *atlas
	for cy, row := range grid {
		for cx, c := range row {
			if c.r == 0 || c.r == ' ' {
				if c.underline {
					line(img, cx, cy, CellH-2, c.fg)
				}
				if c.strike {
					line(img, cx, cy, CellH/2, c.fg)
				}
				continue
			}
			if isShape(c.r) {
				paint(img, cx, cy, c, func(x, y int) uint8 { return shapeFor(c.r)[y][x] })
				continue
			}
			if at == nil {
				var err error
				if at, err = loadAtlas(); err != nil {
					return nil, err
				}
			}
			g, ok := at.regular[c.r]
			if c.bold {
				if bg, ok2 := at.bold[c.r]; ok2 {
					g, ok = bg, true
				}
			}
			if !ok {
				return nil, refuse(RuleGlyph, cy+1, "the renderer has no glyph for U+%04X", c.r)
			}
			paint(img, cx, cy, c, func(x, y int) uint8 { return g[y*CellW+x] })
			if c.underline {
				line(img, cx, cy, CellH-2, c.fg)
			}
			if c.strike {
				line(img, cx, cy, CellH/2, c.fg)
			}
		}
	}
	return img, nil
}

func fillCell(img *image.RGBA, cx, cy int, c rgb) {
	p := c.rgba()
	for y := 0; y < CellH; y++ {
		for x := 0; x < CellW; x++ {
			img.SetRGBA(cx*CellW+x, cy*CellH+y, p)
		}
	}
}

// line draws a one-pixel line across a cell at row y.
func line(img *image.RGBA, cx, cy, y int, c rgb) {
	p := c.rgba()
	for x := 0; x < CellW; x++ {
		img.SetRGBA(cx*CellW+x, cy*CellH+y, p)
	}
}

// paint blends the foreground over the background of cell c with the alpha that a(x, y) gives.
func paint(img *image.RGBA, cx, cy int, c cell, a func(x, y int) uint8) {
	for y := 0; y < CellH; y++ {
		for x := 0; x < CellW; x++ {
			if v := a(x, y); v != 0 {
				img.SetRGBA(cx*CellW+x, cy*CellH+y, blend(c.fg, c.bg, int(v)).rgba())
			}
		}
	}
}
