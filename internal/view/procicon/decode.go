package procicon

import (
	"bytes"
	"errors"
	"image"
	"image/color"
)

// MaxPixels is the largest picture DecodeImage decodes, about 2048²:
// image bytes say nothing of the picture's size (a few hundred kilobytes
// of PNG can hold 20000×20000 pixels of one colour, gigabytes once
// decoded), so the header is read first and a larger picture refused.
const MaxPixels = 2048 * 2048

// ErrTooLarge is DecodeImage's error for a picture over MaxPixels.
var ErrTooLarge = errors.New("procicon: image too large to decode")

// DecodeImage decodes the image in data (the formats registered with
// package image by the caller's imports), refusing one of more than
// MaxPixels, and scales it down so that its longer edge is at most edge
// pixels (edge <= 0: as it is). Icons shown at 16 DIPs and previews shown
// in a panel need no more than two or three times their size on screen.
// It is safe from any goroutine.
func DecodeImage(data []byte, edge int) (image.Image, error) {
	return DecodeImageMax(data, edge, MaxPixels)
}

// DecodeImageMax is DecodeImage with its own limit of pixels, for
// pictures that are content rather than icons (a photograph in a
// captured response).
func DecodeImageMax(data []byte, edge, maxPixels int) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels || cfg.Height > maxPixels || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return shrink(img, edge), nil
}

// shrink returns img scaled down so that its longer edge is edge pixels,
// box-averaging premultiplied RGBA pixels without per-pixel interface boxing
// on common NRGBA/RGBA images; img itself when it is small enough already.
func shrink(img image.Image, edge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if edge <= 0 || (w <= edge && h <= edge) || w <= 0 || h <= 0 {
		return img
	}
	nw, nh := edge, edge
	if w >= h {
		nh = max(1, h*edge/w)
	} else {
		nw = max(1, w*edge/h)
	}
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	switch src := img.(type) {
	case *image.NRGBA:
		shrinkNRGBA(out, src, b, w, h, nw, nh)
		return out
	case *image.RGBA:
		shrinkRGBA(out, src, b, w, h, nw, nh)
		return out
	}
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+(y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+(x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := img.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			out.Set(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)})
		}
	}
	return out
}

func shrinkNRGBA(out *image.NRGBA, src *image.NRGBA, b image.Rectangle, w, h, nw, nh int) {
	sPix, sStride := src.Pix, src.Stride
	dPix, dStride := out.Pix, out.Stride
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, (y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		dRow := y * dStride
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, (x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				off := sy*sStride + x0*4
				for sx := x0; sx < x1; sx++ {
					sa := uint64(sPix[off+3])
					r += uint64(sPix[off+0]) * sa
					g += uint64(sPix[off+1]) * sa
					bl += uint64(sPix[off+2]) * sa
					a += sa
					n++
					off += 4
				}
			}
			di := dRow + x*4
			if a == 0 {
				continue
			}
			// Unpremultiply averaged channels: (sum(c*a)/n) / (sum(a)/n) = sum(c*a)/sum(a).
			dPix[di+0] = uint8(r / a)
			dPix[di+1] = uint8(g / a)
			dPix[di+2] = uint8(bl / a)
			dPix[di+3] = uint8(a / n)
		}
	}
}

func shrinkRGBA(out *image.NRGBA, src *image.RGBA, b image.Rectangle, w, h, nw, nh int) {
	sPix, sStride := src.Pix, src.Stride
	dPix, dStride := out.Pix, out.Stride
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, (y+1)*h/nh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		dRow := y * dStride
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, (x+1)*w/nw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				off := sy*sStride + x0*4
				for sx := x0; sx < x1; sx++ {
					r += uint64(sPix[off+0])
					g += uint64(sPix[off+1])
					bl += uint64(sPix[off+2])
					a += uint64(sPix[off+3])
					n++
					off += 4
				}
			}
			di := dRow + x*4
			if a == 0 {
				continue
			}
			// Premultiplied channels: unpremultiply by (sum(c)*255)/sum(a).
			dPix[di+0] = uint8(min(255, (r*255)/a))
			dPix[di+1] = uint8(min(255, (g*255)/a))
			dPix[di+2] = uint8(min(255, (bl*255)/a))
			dPix[di+3] = uint8(a / n)
		}
	}
}
