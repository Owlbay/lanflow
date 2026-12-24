package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// What a walk through the pages in the simulators found (T38).

// systemText is a page in a window whose theme has a system's own size of
// text. MyGo's themes have that of the system the tests run on, a Mac's 13,
// which is a tablet's TextCaption too: what forgets to set a size shows only
// with 17 of iOS and 16 of Android.
type systemText struct {
	pageView
	size float32
}

func (p systemText) View(c *ui.Context) {
	t := *c.Theme()
	t.FontSize = p.size
	c.SetTheme(&t)
	p.pageView.View(c)
}

// TestTableTitlesAreCaptions: the titles of all tables have the size of a
// caption, on a computer and in the looks of an iPad and an Android tablet,
// whatever size the system's text has.
func TestTableTitlesAreCaptions(t *testing.T) {
	// system is the size of the system's text, 0 for the one it runs on.
	check := func(t *testing.T, size, system float32, s *Shell, tt *ui.Tester) {
		for _, p := range []env.Page{env.Subs, env.Conns, env.Rules, env.Capture} {
			if p == env.Capture && !s.captureShown() {
				continue
			}
			if system > 0 {
				s.pages[p] = systemText{s.getPage(p), system}
			}
			s.navigate(p, "")
			tt.Frame()
			pass(tt, time.Second)
			heads := 0
			for _, e := range layoutOf(tt) {
				for o := e.outer; o != nil && e.text != ""; o = o.outer {
					if o.role != ui.RoleColumnHeader {
						continue
					}
					if heads++; e.size != size {
						t.Errorf("%s: the title %s is at %v, want %v", p, e.text, e.size, size)
					}
					break
				}
			}
			if heads < 4 {
				t.Errorf("%s: %d titles of columns", p, heads)
			}
		}
	}
	t.Run("desktop", func(t *testing.T) {
		_, s, tt := newTest(t)
		check(t, 12, 0, s, tt)
	})
	mobileLooks(t, func(t *testing.T) {
		system := float32(17)
		if strings.HasSuffix(t.Name(), "/android") {
			system = 16
		}
		_, s, tt := newTabletTest(t, 1180, 820)
		check(t, 13, system, s, tt)
	})
}
