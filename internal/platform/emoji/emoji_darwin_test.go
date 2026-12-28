package emoji

import "testing"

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

func BenchmarkDraws(b *testing.B) {
	for b.Loop() {
		draws("🇹🇼")
	}
}
