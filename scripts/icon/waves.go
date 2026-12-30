package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// The renderer has no filters, so the roundness of the waves and every soft
// shadow are a pile of strokes or outlines, each adding a little.

// The waves, top to bottom: their center lines, and how high they float over
// the plate, which is how far down their shadows fall.
var (
	waveYs    = [3]float64{368, 512, 656}
	waveLifts = [3]float64{34, 26, 19}
)

const (
	waveWidth = 63.0
	waveSwing = 67.5 // of the curve's control points, up and down
)

// look is what the light and the dark icon draw differently.
type look struct {
	tubes      [3][]stop // each wave, from its side away from the light to the lit one
	shade      rgb       // the waves' shadows
	shadeAlpha [3]float64

	plateShade  rgb // the plate's shadow: a wide one and one close to the edge
	wide, tight float64
}

type stop struct {
	at    float64
	color rgb
}

func tubeOf(dark, low, high, lit rgb) []stop {
	return []stop{{0, dark}, {0.30, low}, {0.62, high}, {1, lit}}
}

var (
	lightLook = look{
		tubes: [3][]stop{
			tubeOf(hex(0x0c0c0d), hex(0x232325), hex(0x3e3e41), hex(0x737378)),
			tubeOf(hex(0x2a2a2c), hex(0x4b4b4f), hex(0x6b6b70), hex(0x98989d)),
			tubeOf(hex(0x5c5c60), hex(0x828287), hex(0xa3a3a8), hex(0xc9c9cd)),
		},
		shade: hex(0x161616), shadeAlpha: [3]float64{0.22, 0.19, 0.16},
		plateShade: hex(0x111111), wide: 0.26, tight: 0.10,
	}
	darkLook = look{
		tubes: [3][]stop{
			tubeOf(hex(0x9a9a9f), hex(0xd6d6da), hex(0xf6f6f8), hex(0xffffff)),
			tubeOf(hex(0x808085), hex(0xb9b9be), hex(0xdcdcdf), hex(0xf1f1f3)),
			tubeOf(hex(0x66666b), hex(0x9b9ba0), hex(0xbfbfc3), hex(0xdadadd)),
		},
		shade: hex(0x000000), shadeAlpha: [3]float64{0.32, 0.27, 0.22},
		plateShade: hex(0x000000), wide: 0.34, tight: 0.136,
	}
)

func hex(v uint32) rgb {
	return rgb{float64(v >> 16), float64(v >> 8 & 0xff), float64(v & 0xff)}
}

func (c rgb) String() string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2])))
}

func (c rgb) mix(to rgb, t float64) rgb {
	for i := range c {
		c[i] += (to[i] - c[i]) * t
	}
	return c
}

func colorAt(stops []stop, t float64) rgb {
	for i, s := range stops[1:] {
		if from := stops[i]; t <= s.at {
			return from.color.mix(s.color, (t-from.at)/(s.at-from.at))
		}
	}
	return stops[len(stops)-1].color
}

// waves draws the three from the bottom up, so that each casts its shadow on
// the one below it.
func (l look) waves() string {
	var b strings.Builder
	b.WriteByte('\n')
	for i := len(waveYs) - 1; i >= 0; i-- {
		y, lift, alpha := waveYs[i], waveLifts[i], l.shadeAlpha[i]
		waveShadow(&b, y, waveWidth*0.80, l.shade, lift*0.35, lift, lift*1.9, alpha, 18)
		waveShadow(&b, y, waveWidth*0.82, l.shade, 1, lift*0.32, 6, alpha*0.45, 4)
		tube(&b, y, l.tubes[i])
	}
	return b.String()
}

// pileUp is how much the layers of a shadow add up to, over its alpha.
const pileUp = 1.9

// waveShadow is a soft shadow of a wave, moved by dx and dy: from wide and
// faint to width.
func waveShadow(b *strings.Builder, y, width float64, color rgb, dx, dy, spread, alpha float64, layers int) {
	for i := range layers {
		t := float64(i) / float64(layers-1)
		stroke(b, y, dx, dy, color, width+spread*math.Pow(1-t, 1.6), alpha/float64(layers)*pileUp)
	}
}

// tube is a wave as a round tube lit from the top left: each stroke is narrower
// than the one before and closer to the light.
func tube(b *strings.Builder, y float64, stops []stop) {
	const layers = 22
	for i := range layers {
		t := float64(i) / (layers - 1)
		e := math.Pow(t, 0.85)
		stroke(b, y, -0.06*waveWidth*e, -0.29*waveWidth*e, colorAt(stops, t), waveWidth*(1-0.84*e), 1)
	}
}

// stroke draws the wave whose center line is y, moved by dx and dy.
func stroke(b *strings.Builder, y, dx, dy float64, color rgb, width, opacity float64) {
	y += dy
	up, down := y-waveSwing, y+waveSwing
	fmt.Fprintf(b, `<path d="M%.2f,%.2f C%.2f,%.2f %.2f,%.2f %.2f,%.2f C%.2f,%.2f %.2f,%.2f %.2f,%.2f" fill="none" stroke="%s" stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"`,
		260+dx, y, 345.5+dx, up, 426.5+dx, up, 512+dx, y, 597.5+dx, down, 678.5+dx, down, 764+dx, y, color, width)
	if opacity < 1 {
		fmt.Fprintf(b, ` stroke-opacity="%.3f"`, opacity)
	}
	b.WriteString("/>\n")
}

var (
	// plateOutline is a plate's first path, which has a comma in each point.
	plateOutline = regexp.MustCompile(`<path d="(M924,512 [^"]+)"`)
	point        = regexp.MustCompile(`(-?[\d.]+),(-?[\d.]+)`)
)

// plateShadow is the shadow around the plate of this outline.
func (l look) plateShadow(outline string) string {
	var b strings.Builder
	b.WriteByte('\n')
	outlineShadow(&b, outline, l.plateShade, 20, 36, l.wide, 26)
	outlineShadow(&b, outline, l.plateShade, 3, 5, l.tight, 8)
	return b.String()
}

// outlineShadow piles up the outline, moved down by dy, from spread larger to
// spread smaller, so that it fades about the plate's edge.
func outlineShadow(b *strings.Builder, outline string, color rgb, dy, spread, alpha float64, layers int) {
	const center = size / 2
	for i := range layers {
		t := float64(i) / float64(layers-1)
		k := 1 + spread*(1-2*t)/(plate/2)
		d := point.ReplaceAllStringFunc(outline, func(p string) string {
			m := point.FindStringSubmatch(p)
			return fmt.Sprintf("%.2f,%.2f", center+(number(m[1])-center)*k, center+(number(m[2])-center)*k+dy)
		})
		fmt.Fprintf(b, `<path d="%s" fill="%s" fill-opacity="%.4f"/>`+"\n", d, color, alpha/float64(layers)*pileUp)
	}
}

func number(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		panic(err) // the pattern point lets only numbers through
	}
	return v
}
