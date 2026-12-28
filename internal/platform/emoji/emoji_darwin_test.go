package emoji

import (
	"runtime"
	"testing"

	"github.com/ebitengine/purego/objc"
)

// TestDraws: flags every device has are pictures; a glyph without color is
// none. Whether there is a flag of Taiwan is up to the machine.
func TestDraws(t *testing.T) {
	if load() == nil {
		t.Fatal("Core Text is not there")
	}
	for _, s := range []string{"🇯🇵", "🇭🇰", "🇺🇸", "😀"} {
		if t.Logf("%s: %v", s, Draws(s)); !Draws(s) {
			t.Errorf("%s is drawn, but is told not to be", s)
		}
	}
	if Draws("☒") {
		t.Error("a black box counts as a picture")
	}
	t.Logf("🇹🇼: %v", Draws("🇹🇼"))
}

// TestAppKitFirst: a font made before AppKit is loaded has the app crash once
// AppKit comes upon it. Nothing else loads it here.
func TestAppKitFirst(t *testing.T) {
	if runtime.GOOS == "ios" {
		t.Skip("an app has UIKit from the start")
	}
	Draws("🇯🇵")
	if objc.GetClass("NSFont") == 0 {
		t.Error("a flag was drawn without AppKit")
	}
}

func BenchmarkDraws(b *testing.B) {
	for b.Loop() {
		draws("🇹🇼")
	}
}
