package emoji

import "testing"

func TestPicture(t *testing.T) {
	blank := make([]byte, 16*4)
	with := func(px ...byte) []byte {
		p := append([]byte(nil), blank...)
		copy(p[20:], px)
		return p
	}
	for _, x := range []struct {
		what string
		pix  []byte
		want bool
	}{
		{"nothing", blank, true},
		{"a black outline", with(0, 0, 0, 255), false},
		{"its soft edge", with(4, 4, 4, 120), false},
		{"red", with(200, 0, 0, 255), true},
		{"white", with(255, 255, 255, 255), true},
	} {
		if got := picture(x.pix); got != x.want {
			t.Errorf("%s is a picture: %v, want %v", x.what, got, x.want)
		}
	}
}
