package view

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The scales the packages not yet moved to env's tokens and controls keep
// to: the former ones and those of DESIGN.md. A package with a design_test.go
// of its own is checked there, by envtest.CheckDesign, and no longer here. A
// value outside the scales fails TestDesignScales; a line that truly needs
// another says why in a "design-ok:" comment.
var (
	fontScale   = scale(10, 11, 12, 13, 14, 15, 17, 20, 22, 24, 26, 28, 30, 32)
	radiusScale = scale(2, 4, 6, 8, 9, 10, 12, 14, 16, 18, 20, 22, 24, 30, 34, 999)
	gapScale    = scale(0, 1, 2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 32)
	padScale    = scale(0, 1, 2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 32, 40, 48, 64)
	weightScale = scale(400, 500, 600, 700)
	borderScale = scale(0, 1, 1.5, 2, 3)
)

func scale(vs ...float64) map[float64]bool {
	m := make(map[float64]bool, len(vs))
	for _, v := range vs {
		m[v] = true
	}
	return m
}

var (
	reFont   = regexp.MustCompile(`\.FontSize\(([0-9.]+)\)`)
	reRadius = regexp.MustCompile(`\.Radius\(([0-9.]+)\)`)
	reGap    = regexp.MustCompile(`\.Gap\(([0-9.]+)\)`)
	rePad    = regexp.MustCompile(`\.(?:Padding|PaddingX|PaddingY|Margin)\(([0-9., ]+)\)`)
	reWeight = regexp.MustCompile(`\.FontWeight\(([0-9]+)\)`)
	reBorder = regexp.MustCompile(`\.Border\(([0-9.]+),`)
	reColor  = regexp.MustCompile(`ui\.(?:RGB|RGBA|Hex)\(`)
)

// designScoped reports whether the scales hold for path: the desktop's
// files. The phone's follow docs/phone-ui.md until their package is moved,
// the tray icon art is drawn, not laid out, and env/tokens.go is where the
// numbers belong.
func designScoped(path string) bool {
	base, dir := filepath.Base(path), filepath.Dir(path)
	if !strings.HasSuffix(base, ".go") || strings.HasSuffix(base, "_test.go") || strings.Contains(base, "phone") ||
		filepath.ToSlash(path) == "env/tokens.go" || filepath.Base(dir) == "trayart" {
		return false
	}
	if dir == "." {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "design_test.go"))
	return err != nil
}

func TestDesignScales(t *testing.T) {
	var bad []string
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !designScoped(path) {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, "design-ok:") {
				continue
			}
			at := path + ":" + strconv.Itoa(i+1)
			check := func(re *regexp.Regexp, ok map[float64]bool, what string) {
				for _, m := range re.FindAllStringSubmatch(line, -1) {
					for _, v := range strings.Split(m[1], ",") {
						f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
						if err == nil && !ok[f] {
							bad = append(bad, at+": "+what+" "+strings.TrimSpace(v))
						}
					}
				}
			}
			check(reFont, fontScale, "font size")
			check(reRadius, radiusScale, "radius")
			check(reGap, gapScale, "gap")
			check(rePad, padScale, "padding")
			check(reWeight, weightScale, "font weight")
			check(reBorder, borderScale, "border width")
			if reColor.MatchString(line) {
				bad = append(bad, at+": a fixed color (use env.Tokens)")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Errorf("off the scales (or say why in a design-ok: comment):\n%s", strings.Join(bad, "\n"))
	}
}
