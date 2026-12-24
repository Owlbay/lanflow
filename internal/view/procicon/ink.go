package procicon

import (
	"bytes"
	"image"
	"image/color"
	"math"

	"github.com/egoist/mygo/ui"
)

// The icons a subscription gives its proxy groups may be of one color that
// is lost on what they are drawn on: the 代理 page and the tray panel give
// such a one a ground.

// Ink is what an icon is painted in: Mono when it is all about one color,
// Color, which does not follow the text's.
type Ink struct {
	Color ui.Color
	Mono  bool
}

// InkOf reads img: Mono when nine tenths of what shows are about one color.
func InkOf(img image.Image) Ink {
	var pix []color.NRGBA
	var r, g, b, weight float64
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 32 {
				continue
			}
			a := float64(c.A)
			r, g, b, weight = r+a*float64(c.R), g+a*float64(c.G), b+a*float64(c.B), weight+a
			pix = append(pix, c)
		}
	}
	if weight == 0 {
		return Ink{}
	}
	mean := ui.Color{R: uint8(r/weight + 0.5), G: uint8(g/weight + 0.5), B: uint8(b/weight + 0.5), A: 255}
	near := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 40 }
	var alike float64
	for _, c := range pix {
		if near(c.R, mean.R) && near(c.G, mean.G) && near(c.B, mean.B) {
			alike += float64(c.A)
		}
	}
	return Ink{Color: mean, Mono: alike >= 0.9*weight}
}

// SVGInk is InkOf an SVG drawn edge pixels a side, in the light and in the
// dark, as it may draw itself differently in each. One that takes the
// text's color shows as text does.
func SVGInk(s *ui.SVG, edge int) (ink [2]Ink) {
	for i := range ink {
		v := s.WithDark(i == 1)
		a, b := v.Image(edge, edge, color.Black), v.Image(edge, edge, color.White)
		if bytes.Equal(a.Pix, b.Pix) {
			ink[i] = InkOf(a)
		}
	}
	return ink
}

// contrast is the WCAG contrast of two opaque colors.
func contrast(a, b ui.Color) float64 {
	lum := func(c ui.Color) float64 {
		lin := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// groundPad is how far an icon's ground reaches around it.
const groundPad = 2

// OnGround draws an icon size on a side with draw. ink is what it is painted
// in, in the light and in the dark. One of a single color with less than 3:1
// against under, what is behind it, is given a rounded ground of the text's
// color.
func OnGround(c *ui.Context, ink [2]Ink, under, text ui.Color, size float32, draw func()) {
	i := 0
	if c.Theme().Dark {
		i = 1
	}
	if !ink[i].Mono || contrast(ink[i].Color, under) >= 3 {
		draw()
		return
	}
	// The ground reaches past the icon without moving what is beside it.
	ui.Box(c).Size(size+2*groundPad, size+2*groundPad).Margin(-groundPad).Center().Shrink(0).
		Radius((size + 2*groundPad) / 4).Background(text).Children(draw) // design-ok: 订阅给的图标，圆角随图标大小
}
