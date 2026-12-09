package view

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The scales of DESIGN.md: a desktop page's font sizes, corner
// radii, gaps and paddings take only these values, so that the pages stay
// of one family. A value outside them fails TestDesignScales; a line that
// truly needs another says why in a "design-ok:" comment.
var (
	fontScale   = scale(10, 11, 12, 13, 15, 17, 20, 22)
	radiusScale = scale(2, 4, 6, 8, 10, 12, 999)
	gapScale    = scale(0, 1, 2, 4, 6, 8, 10, 12, 16, 20, 24, 32)
	padScale    = scale(0, 1, 2, 4, 6, 8, 10, 12, 16, 20, 24, 32, 40, 48, 64)
	weightScale = scale(500, 600)
	borderScale = scale(0, 1, 1.5)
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

// designScoped reports whether DESIGN.md's scales hold for path: the
// desktop pages. The phone's pages follow docs/phone-ui.md (Material 3 and
// iOS sizes), and the tray icon art is drawn, not laid out.
func designScoped(path string) bool {
	base := filepath.Base(path)
	return strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, "_test.go") &&
		!strings.Contains(base, "phone") && !strings.Contains(filepath.ToSlash(path), "/trayart/")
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
				bad = append(bad, at+": a fixed color (use the theme's, or env.RouteColors)")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Errorf("off the scales of DESIGN.md (or say why in a design-ok: comment):\n%s", strings.Join(bad, "\n"))
	}
}
