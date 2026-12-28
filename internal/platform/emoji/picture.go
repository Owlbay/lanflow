package emoji

// picture reports whether RGBA pixels, of an emoji drawn in black, show a
// picture, which has light or color in it, and not the black outline of a box.
// Nothing drawn at all tells nothing: it counts as a picture.
func picture(pix []byte) bool {
	const faint = 16
	drawn := false
	for i := 0; i+3 < len(pix); i += 4 {
		if pix[i] > faint || pix[i+1] > faint || pix[i+2] > faint {
			return true
		}
		drawn = drawn || pix[i+3] > faint
	}
	return !drawn
}
