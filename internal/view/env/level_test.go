package env_test

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"lanflow/internal/view/env"
)

// TestLevelIcons: a level's icon is drawn with lines 1.8 points wide at each
// size, and has a ring only where asked for one.
func TestLevelIcons(t *testing.T) {
	width := regexp.MustCompile(`stroke-width="([0-9.]+)"`)
	for _, level := range []string{"done", "info", "todo", "fail"} {
		for _, size := range []float32{14, 16, 20} {
			for _, ringed := range []bool{false, true} {
				src := env.LevelSource(level, size, ringed)
				m := width.FindStringSubmatch(src)
				if m == nil {
					t.Fatalf("%s: no stroke: %s", level, src)
				}
				w, err := strconv.ParseFloat(m[1], 64)
				if err != nil || math.Abs(w*float64(size)/16-1.8) > 0.01 {
					t.Errorf("%s at %v: a line is %v points wide", level, size, w*float64(size)/16)
				}
				if got := strings.Contains(src, "<circle"); got != ringed || !strings.Contains(src, "<path") {
					t.Errorf("%s ringed=%v: %s", level, ringed, src)
				}
				env.LevelSVG(level, size, ringed) // parses
			}
		}
	}
}
