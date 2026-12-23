package view

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneLooks are the two looks of the phone's UI.
var phoneLooks = []struct {
	name string
	look mobile.Look
}{{"cupertino", mobile.Cupertino}, {"material", mobile.Material}}

// box is the least rectangle around the pixels of r that in takes.
func box(tt *ui.Tester, r ui.Rect, in func(c color.RGBA) bool) ui.Rect {
	img := tt.Image()
	s := float32(img.Bounds().Dx()) / 390
	x0, y0, x1, y1 := int(r.X*s), int(r.Y*s), int((r.X+r.W)*s), int((r.Y+r.H)*s)
	l, t, rr, b := x1, y1, x0, y0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if in(img.RGBAAt(x, y)) {
				l, t, rr, b = min(l, x), min(t, y), max(rr, x+1), max(b, y+1)
			}
		}
	}
	return ui.Rect{X: float32(l) / s, Y: float32(t) / s, W: float32(rr-l) / s, H: float32(b-t) / s}
}

// ground is a pixel filter: those unlike the one at x, y.
func ground(tt *ui.Tester, x, y float32) func(c color.RGBA) bool {
	img := tt.Image()
	s := float32(img.Bounds().Dx()) / 390
	bg := img.RGBAAt(int(x*s), int(y*s))
	return func(c color.RGBA) bool {
		d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
		return d(c.R, bg.R)+d(c.G, bg.G)+d(c.B, bg.B) > 150
	}
}

func red(c color.RGBA) bool { return c.R > 180 && c.G < 100 && c.B < 100 }

// near allows for antialiasing: a pixel at scale 2.
func near(a, b float32) bool { return a-b < 0.6 && b-a < 0.6 }

// badgeAPI has open connections from the first frame, so 活动 has its badge.
type badgeAPI struct{ *fake.Fake }

func (a badgeAPI) Status() model.Status {
	st := a.Fake.Status()
	st.Connections = 14
	return st
}

// TestPhoneTabsStayPut: choosing a tab of the bottom bar moves neither its
// label nor its badge.
func TestPhoneTabsStayPut(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range phoneLooks {
		t.Run(look.name, func(t *testing.T) {
			mobile.SetLook(look.look)
			s := New(badgeAPI{fake.NewInstant()}, Options{Phone: true, Sync: true})
			t.Cleanup(s.Close)
			tt := ui.NewTester(s.View, 390, 844)
			tt.SetInsets(47, 0, 34, 0)
			tt.Frame()
			tabs := []string{i18n.T("首页"), env.Title(env.Proxies), env.Title(env.Subs), i18n.T("活动|标签页"), i18n.T("设置")}
			// The label's bottom and left, the badge's top and right.
			at := func(tab string) (label, badge ui.Rect) {
				info, ok := tt.AccessByRole(ui.RoleTab, tab)
				if !ok {
					t.Fatalf("no tab %q", tab)
				}
				r := info.Bounds
				ink := ground(tt, r.X+3, r.Y+3)
				all := box(tt, r, ink)
				label = box(tt, ui.Rect{X: r.X, Y: all.Y + all.H - 8, W: r.W, H: 8}, ink)
				return label, box(tt, r, red)
			}
			for i, tab := range tabs {
				tapTab(t, tt, tab)
				tt.Frame()
				label, badge := at(tab)
				tapTab(t, tt, tabs[(i+1)%len(tabs)])
				tt.Frame()
				label0, badge0 := at(tab)
				if !near(label.Y+label.H, label0.Y+label0.H) || !near(label.X, label0.X) {
					t.Errorf("%s: the label ends at %v chosen, at %v else", tab, label.Y+label.H, label0.Y+label0.H)
				}
				if badge0.W > 0 && (!near(badge.X, badge0.X) || !near(badge.Y, badge0.Y)) {
					t.Errorf("%s: the badge is at %v,%v chosen, at %v,%v else", tab, badge.X, badge.Y, badge0.X, badge0.Y)
				}
				if tab == tabs[3] && badge0.W <= 0 {
					t.Errorf("%s has no badge", tab)
				}
			}
		})
	}
}

// TestPhoneCurrentCardKeepsSize: a node's card has the same size, and its
// name the same place, as the current one and as another.
func TestPhoneCurrentCardKeepsSize(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range phoneLooks {
		t.Run(look.name, func(t *testing.T) {
			mobile.SetLook(look.look)
			_, s, tt := newPhoneTest(t)
			s.navigate(env.Proxies, "")
			tt.Frame()
			tt.Frame()
			measure := func(name string) (card, title ui.Rect) {
				info, ok := tt.AccessByRole(ui.RoleButton, name)
				if !ok {
					t.Fatalf("no card %q: %q", name, tt.Texts())
				}
				r := info.Bounds
				return r, box(tt, ui.Rect{X: r.X + 9, Y: r.Y + 9, W: r.W / 2, H: 22}, ground(tt, r.X+6, r.Y+r.H/2))
			}
			names := []string{"东京 03", "香港 02", "新加坡 02"} // the current one, beside it, under it
			type at struct{ card, title ui.Rect }
			before := map[string]at{}
			for _, n := range names {
				c, ti := measure(n)
				before[n] = at{c, ti}
			}
			info, _ := tt.AccessByRole(ui.RoleButton, "新加坡 02")
			x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
			tt.FingerDown(x, y)
			tt.FingerUp(x, y)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("当前 新加坡 02") {
				t.Fatalf("新加坡 02 was not chosen: %q", tt.Texts())
			}
			for _, n := range names {
				c, ti := measure(n)
				b := before[n]
				if !near(c.X, b.card.X) || !near(c.Y, b.card.Y) || !near(c.W, b.card.W) || !near(c.H, b.card.H) {
					t.Errorf("%s: the card went from %v to %v", n, b.card, c)
				}
				if !near(ti.X, b.title.X) || !near(ti.Y, b.title.Y) {
					t.Errorf("%s: the name went from %v to %v", n, b.title, ti)
				}
			}
			if a, b := before["东京 03"].card, before["新加坡 02"].card; !near(a.H, b.H) || !near(a.W, b.W) {
				t.Errorf("the current card is %v, the one under it %v", a, b)
			}
		})
	}
}
