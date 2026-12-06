//go:build darwin

package trayart

import (
	"image"
	"image/color"
	"os"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type speedGlyph struct {
	w   int          // 1× advance width in pixels
	img *image.Alpha // 1× downsampled coverage (height 18)
}

var (
	speedAtlasOnce sync.Once
	speedAtlas     map[rune]speedGlyph
)

func loadTTCFont(path, fullName string) *sfnt.Font {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	col, err := opentype.ParseCollection(raw)
	if err != nil {
		return nil
	}
	var buf sfnt.Buffer
	for i := 0; i < col.NumFonts(); i++ {
		f, err := col.Font(i)
		if err != nil {
			continue
		}
		if name, err := f.Name(&buf, sfnt.NameIDFull); err == nil && name == fullName {
			return f
		}
	}
	return nil
}

// buildSpeedAtlas rasterizes the fixed character set used by CompactRate at 2×
// supersampling, box-downsamples each glyph to 1× alpha, and drops the font
// face and its ~10 MB HelveticaNeue.ttc backing buffer immediately.
func getSpeedAtlas() map[rune]speedGlyph {
	speedAtlasOnce.Do(func() {
		ft := loadTTCFont("/System/Library/Fonts/HelveticaNeue.ttc", "Helvetica Neue Medium")
		if ft == nil {
			for _, p := range []string{
				"/System/Library/Fonts/Supplemental/Arial Bold.ttf",
				"/System/Library/Fonts/SFNS.ttf",
			} {
				if b, err := os.ReadFile(p); err == nil {
					if parsed, err := opentype.Parse(b); err == nil {
						ft = parsed
						break
					}
				}
			}
		}
		if ft == nil {
			return
		}
		face, err := opentype.NewFace(ft, &opentype.FaceOptions{
			Size:    36,
			DPI:     72,
			Hinting: font.HintingNone,
		})
		if err != nil {
			return
		}
		defer face.Close()

		const charset = "0123456789. BKMG/sT-"
		atlas := make(map[rune]speedGlyph, len(charset))
		for _, r := range charset {
			s := string(r)
			adv, ok := face.GlyphAdvance(r)
			if !ok {
				continue
			}
			hiW := (adv.Ceil() + 2)
			if hiW%2 != 0 {
				hiW++
			}
			if hiW < 2 {
				hiW = 2
			}
			hi := image.NewAlpha(image.Rect(0, 0, hiW, 36))
			d := &font.Drawer{
				Dst:  hi,
				Src:  image.Opaque,
				Face: face,
				Dot:  fixed.Point26_6{X: fixed.I(1), Y: fixed.I(30)},
			}
			d.DrawString(s)
			loW := hiW / 2
			lo := image.NewAlpha(image.Rect(0, 0, loW, 18))
			for y := 0; y < 18; y++ {
				for x := 0; x < loW; x++ {
					a := (int(hi.AlphaAt(x*2, y*2).A) +
						int(hi.AlphaAt(x*2+1, y*2).A) +
						int(hi.AlphaAt(x*2, y*2+1).A) +
						int(hi.AlphaAt(x*2+1, y*2+1).A) + 2) / 4
					if a > 0 {
						lo.SetAlpha(x, y, color.Alpha{A: uint8(a)})
					}
				}
			}
			w1x := (adv.Ceil() + 1) / 2
			if w1x < 1 {
				w1x = 1
			}
			atlas[r] = speedGlyph{w: w1x, img: lo}
		}
		speedAtlas = atlas
	})
	return speedAtlas
}

func drawSpeedLines(dst *image.NRGBA, xOff, speedPx int, lines [2]string, col color.NRGBA) {
	atlas := getSpeedAtlas()
	if len(atlas) == 0 {
		return
	}
	for i, line := range lines {
		if line == "" {
			continue
		}
		totalW := 0
		for _, r := range line {
			if g, ok := atlas[r]; ok {
				totalW += g.w
			}
		}
		x0 := speedPx - 1 - totalW
		if x0 < 1 {
			x0 = 1
		}
		y0 := 0
		if i == 1 {
			y0 = 18
		}
		x := x0
		for _, r := range line {
			g, ok := atlas[r]
			if !ok {
				continue
			}
			b := g.img.Bounds()
			for gy := 0; gy < b.Dy(); gy++ {
				dy := y0 + gy
				if dy >= 36 {
					break
				}
				for gx := 0; gx < b.Dx(); gx++ {
					dx := x + gx
					if dx < 0 || dx >= speedPx {
						continue
					}
					a := int(g.img.AlphaAt(gx, gy).A)
					if a > 0 {
						na := uint8((int(col.A) * a) / 255)
						if existing := dst.NRGBAAt(xOff+dx, dy); na > existing.A {
							c := col
							c.A = na
							dst.SetNRGBA(xOff+dx, dy, c)
						}
					}
				}
			}
			x += g.w
		}
	}
}
