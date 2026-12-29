package env

import (
	"io/fs"
	"path"
	"strings"
	"testing"
)

// TestFlags: every flag that ships can be drawn as it is, and the places
// nodes are most often in have one.
func TestFlags(t *testing.T) {
	files, err := fs.Glob(flagFiles, "flags/*.svg")
	if err != nil || len(files) < 200 {
		t.Fatalf("%d flags, %v", len(files), err)
	}
	for _, f := range files {
		code := strings.ToUpper(strings.TrimSuffix(path.Base(f), ".svg"))
		if s := flagSVGOf(code); s == nil {
			t.Errorf("%s cannot be read", code)
		} else if u := s.Unsupported(); len(u) > 0 {
			t.Errorf("%s has %q, which is not drawn", code, u)
		}
	}
	for _, code := range []string{"HK", "TW", "JP", "KR", "SG", "US", "GB", "DE", "CN"} {
		if flagOf(code) == nil {
			t.Errorf("no flag for %s", code)
		}
		if !HasFlag(strings.ToLower(code)) {
			t.Errorf("HasFlag(%q) is false", strings.ToLower(code))
		}
	}
	for _, code := range []string{"JP", "US", "HK", "TW", "SG", "DE"} {
		s := flagSVGOf(code)
		img := s.Image(flagBitmapSize, flagBitmapSize, nil)
		if b := img.Bounds(); b.Dx() != flagBitmapSize || b.Dy() != flagBitmapSize {
			t.Errorf("%s bitmap bounds = %v, want %dx%d", code, b, flagBitmapSize, flagBitmapSize)
		}
		if a := img.RGBAAt(flagBitmapSize/2, flagBitmapSize/2).A; a != 255 {
			t.Errorf("%s center alpha = %d, want 255", code, a)
		}
		if a := img.RGBAAt(0, 0).A; a != 0 {
			t.Errorf("%s corner alpha = %d, want 0 (circular mask)", code, a)
		}
	}
	for _, code := range []string{"", "–", "XX", "T1", "../flags/us"} {
		if flagOf(code) != nil {
			t.Errorf("a flag for %q", code)
		}
	}
}
