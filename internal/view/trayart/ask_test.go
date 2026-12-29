package trayart

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// The icon's states as they were before an agent's request had a sign on it:
// stopped, taken over, running alone, failed, and decrypting.
var oldLooks = []struct {
	name string
	look Look
	hash string // of SVG
}{
	{"off", Look{State: Off}, "8c267a293291ba38"},
	{"on", Look{State: On}, "82bb64dfe88f4ad1"},
	{"half", Look{State: Half}, "64a44184975040c9"},
	{"error", Look{State: Error}, "466f3be6adc8b951"},
	{"capture", Look{State: On, Capture: true}, "4fc4cac9bd864d11"},
}

func svgHash(l Look) string {
	sum := sha256.Sum256([]byte(SVG(l, Ink{})))
	return hex.EncodeToString(sum[:8])
}

// TestOldLooksStay: without a request the icon is drawn as ever, to the byte.
func TestOldLooksStay(t *testing.T) {
	for _, o := range oldLooks {
		if got := svgHash(o.look); got != o.hash {
			t.Errorf("%s: %s, was %s", o.name, got, o.hash)
		}
	}
}

// TestAskRing: a request adds a mark of its own to every state, in its own
// place: it takes nothing from what was there, and is a ring, where the dots of
// a failure and of the decryption are full.
func TestAskRing(t *testing.T) {
	for _, o := range oldLooks {
		asks := o.look
		asks.Ask = true
		if asks.Key() == o.look.Key() {
			t.Errorf("%s: the same key with a request", o.name)
		}
		for _, ink := range []Ink{{}, {Dark: true}, {Windows: true}, {Windows: true, Dark: true}} {
			was, is := Render(o.look, ink), Render(asks, ink)
			added := 0
			for y := range 36 {
				for x := range 36 {
					_, _, _, a := was.At(x, y).RGBA()
					_, _, _, b := is.At(x, y).RGBA()
					corner := x < 11 && y > 25
					if a != b && !corner {
						t.Fatalf("%s %+v: changed at %d,%d", o.name, ink, x, y)
					}
					if b > a {
						added++
					}
				}
			}
			alpha := func(x, y int) uint32 { _, _, _, a := is.At(x, y).RGBA(); return a >> 8 }
			// The middle of it, and its left side.
			if added < 20 || alpha(6, 32) > 40 || alpha(3, 32) < 200 {
				t.Errorf("%s %+v: %d pixels, %d in the middle, %d on the side", o.name, ink, added, alpha(6, 32), alpha(3, 32))
			}
		}
	}
}
