package shot

import "image/color"

// rgb is an opaque colour.
type rgb struct{ r, g, b uint8 }

func (c rgb) rgba() color.RGBA { return color.RGBA{c.r, c.g, c.b, 255} }

// The default colours: the background is fixed and dark.
var (
	defaultFG = rgb{0xd4, 0xd4, 0xd4}
	defaultBG = rgb{0x1e, 0x1e, 0x1e}
)

// ansi16 is the fixed table of the 16 ANSI colours.
var ansi16 = [16]rgb{
	{0x2e, 0x34, 0x36}, {0xcc, 0x00, 0x00}, {0x4e, 0x9a, 0x06}, {0xc4, 0xa0, 0x00},
	{0x34, 0x65, 0xa4}, {0x75, 0x50, 0x7b}, {0x06, 0x98, 0x9a}, {0xd3, 0xd7, 0xcf},
	{0x55, 0x57, 0x53}, {0xef, 0x29, 0x29}, {0x8a, 0xe2, 0x34}, {0xfc, 0xe9, 0x4f},
	{0x72, 0x9f, 0xcf}, {0xad, 0x7f, 0xa8}, {0x34, 0xe2, 0xe2}, {0xee, 0xee, 0xec},
}

// ansi256 maps a 256-colour index: 0-15 the table, 16-231 the 6x6x6 cube, 232-255 the grey ramp.
func ansi256(n int) rgb {
	switch {
	case n < 16:
		return ansi16[n]
	case n < 232:
		levels := [6]uint8{0, 95, 135, 175, 215, 255}
		n -= 16
		return rgb{levels[n/36], levels[n/6%6], levels[n%6]}
	default:
		v := uint8(8 + 10*(n-232))
		return rgb{v, v, v}
	}
}

// blend returns fg over bg with the alpha a (0 to 255). It uses integers only, so no CPU
// can round it differently.
func blend(fg, bg rgb, a int) rgb {
	mix := func(f, b uint8) uint8 {
		return uint8((int(f)*a + int(b)*(255-a) + 127) / 255)
	}
	return rgb{mix(fg.r, bg.r), mix(fg.g, bg.g), mix(fg.b, bg.b)}
}
