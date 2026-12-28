package env_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestMarkdownHeadings: no heading of a text in Markdown is larger than a
// section's title, on any form, also with large text.
func TestMarkdownHeadings(t *testing.T) {
	const words = "一二三四五六七八"
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, scale := range []float32{1, 1.6} {
			var rows [7]ui.Rect // the section's title, then a heading of each level
			tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
				ui.Column(c).Padding(10).Gap(10).AlignItems(ui.Start).Children(func() {
					for i := range rows {
						ui.Column(c.Key(i)).Width(600).Draw(func(_ *ui.Painter, r ui.Rect) { rows[i] = r }).Children(func() {
							if i == 0 {
								env.Text(c, env.TextSection, words)
								return
							}
							env.Markdown(c, strings.Repeat("#", i)+" "+words, nil)
						})
					}
				})
			}), 700, 900, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
			img := tt.Image()
			// wide is how far into its row the words are drawn.
			wide := func(r ui.Rect) (to int) {
				ground := colorAt(img, r.X+r.W-2, r.Y+1)
				for x := 0; x < int(r.W); x++ {
					for y := 0; y < int(r.H); y++ {
						// A heading may have a line under it: letters do not
						// reach across the row.
						if p := colorAt(img, r.X+float32(x), r.Y+float32(y)); p != ground && colorAt(img, r.X+r.W-2, r.Y+float32(y)) == ground {
							to = x
						}
					}
				}
				return to
			}
			section := wide(rows[0])
			t.Log(form, scale, rows[0], section, wide(rows[1]), wide(rows[2]), wide(rows[4]))
			if section < 80 {
				t.Fatalf("form %v x%v: the section's title is %d wide", form, scale, section)
			}
			for i := 1; i < len(rows); i++ {
				if w := wide(rows[i]); w > section+2 || w < section*2/3 {
					t.Errorf("form %v x%v: heading %d is %d wide, a section's title %d", form, scale, i, w, section)
				}
			}
		}
	}
}
