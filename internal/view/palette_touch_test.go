package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// touchSearch is the search of a tablet whose on-screen keyboard
// is up while a field has the focus.
type touchSearch struct {
	s    *Shell
	tt   *ui.Tester
	keys float32 // how high the keyboard is
}

func newTouchSearch(t *testing.T, w, h int, query string) *touchSearch {
	t.Helper()
	_, s, tt := newTabletSketch(t, w, h)
	p := &touchSearch{s, tt, float32(h) / 2}
	s.OpenSearch()
	p.settle()
	tt.Type(query)
	p.settle()
	if !p.up() {
		t.Fatal("no keyboard")
	}
	return p
}

func (p *touchSearch) up() bool { on, _ := p.tt.TextInputActive(); return on }

// settle lets the keyboard come or go, and what follows it.
func (p *touchSearch) settle() {
	for range 4 {
		bottom := float32(20)
		if p.up() {
			bottom = p.keys
		}
		p.tt.SetInsets(24, 0, bottom, 0)
		pass(p.tt, 200*time.Millisecond)
	}
}

// row is the middle of the row that starts with title.
func (p *touchSearch) row(t *testing.T, title string) (x, y float32) {
	t.Helper()
	r, ok := p.tt.AccessByRole(ui.RoleButton, title)
	if !ok {
		t.Fatalf("no row %q: %q", title, p.tt.Texts())
	}
	return r.Bounds.X + r.Bounds.W/2, r.Bounds.Y + r.Bounds.H/2
}

var touchWindows = []struct {
	name string
	w, h int
}{{"tablet", 834, 1194}, {"tablet on its side", 1194, 834}}

// TestPaletteTapWithKeyboard: one tap opens a result while the keyboard is up,
// however long the finger stays, and few or many are found.
func TestPaletteTapWithKeyboard(t *testing.T) {
	for _, w := range touchWindows {
		for _, c := range []struct{ query, row string }{
			{"zzqq", "在「日志」中搜索「zzqq」"}, // these rows alone
			{"日志", "日志"},
			{"", "代理"},
		} {
			t.Run(w.name+"/"+c.query, func(t *testing.T) {
				p := newTouchSearch(t, w.w, w.h, c.query)
				x, y := p.row(t, c.row)
				p.tt.FingerDown(x, y)
				p.settle()
				p.tt.FingerUp(x, y)
				p.settle()
				want := env.Logs
				if c.query == "" {
					want = env.Proxies
				}
				if p.s.pal.open || p.s.Page() != want {
					t.Errorf("open %v, page %s after a tap", p.s.pal.open, p.s.Page())
				}
			})
		}
	}
}

// TestPaletteTapWhileComposing: a tap runs the result it is on, though what an
// input method still composes would find others; a drag sends the keyboard
// away then too.
func TestPaletteTapWhileComposing(t *testing.T) {
	for _, w := range touchWindows {
		for _, c := range []struct{ query, row string }{
			{"zzqq", "在「日志」中搜索「zzqq」"}, // the results fit: a press is one at once
			{"日", "日志"},
		} {
			for _, drag := range []bool{false, true} {
				p := newTouchSearch(t, w.w, w.h, c.query)
				page := p.s.Page()
				p.tt.Compose("nihao", 5)
				p.settle()
				x, y := p.row(t, c.row)
				p.tt.FingerDown(x, y)
				p.settle()
				if drag {
					for i := range 6 {
						p.tt.FingerMove(x, y-10*float32(i+1))
						pass(p.tt, 16*time.Millisecond)
					}
					p.settle()
					if !p.s.pal.open || p.s.Page() != page || p.up() {
						t.Errorf("%s, %q: open %v, page %s, keyboard %v after a drag", w.name, c.query, p.s.pal.open, p.s.Page(), p.up())
					}
					continue
				}
				p.tt.FingerUp(x, y)
				p.settle()
				if p.s.pal.open || p.s.Page() != env.Logs {
					t.Errorf("%s, %q: open %v, page %s after a tap", w.name, c.query, p.s.pal.open, p.s.Page())
				}
				if c.query == "zzqq" && !p.tt.HasText("没有匹配“zzqq”的日志") {
					t.Errorf("%s: searched for something else: %q", w.name, p.tt.Texts())
				}
			}
		}
	}
}

// TestPaletteDragWithKeyboard: a finger that moves on the results opens none.
// Resting on one first it sends the keyboard away as it moves on; at once it
// scrolls them.
func TestPaletteDragWithKeyboard(t *testing.T) {
	for _, w := range touchWindows {
		for _, rest := range []bool{true, false} {
			for _, query := range []string{"zzqq", ""} { // the results fit; they scroll
				p := newTouchSearch(t, w.w, w.h, query)
				page := p.s.Page()
				title := "在「日志」中搜索「zzqq」"
				if query == "" {
					title = "代理"
				}
				x, y := p.row(t, title)
				p.tt.FingerDown(x, y)
				if rest {
					p.settle()
				}
				for i := range 6 {
					p.tt.FingerMove(x, y-10*float32(i+1))
					pass(p.tt, 16*time.Millisecond)
				}
				p.tt.FingerUp(x, y-60)
				p.settle()
				if !p.s.pal.open || p.s.Page() != page {
					t.Errorf("%s, rest %v, %q: open %v, page %s after a drag", w.name, rest, query, p.s.pal.open, p.s.Page())
				}
				if rest && p.up() {
					t.Errorf("%s, %q: the keyboard stays after a drag", w.name, query)
				}
				if !rest && query == "" {
					if _, now := p.row(t, title); now >= y {
						t.Errorf("%s: the results do not scroll", w.name)
					}
				}
			}
		}
	}
}

// TestPaletteStaysInPlace: the search's field stays where it is as more or
// fewer results are found; its panel ends within the window, over a tablet's
// keyboard.
func TestPaletteStaysInPlace(t *testing.T) {
	check := func(t *testing.T, tt *ui.Tester, settle func(), end float32) (heights map[float32]bool) {
		t.Helper()
		settle()
		var at ui.Rect
		heights = map[float32]bool{}
		for i, query := range []string{"", "d", "dns", "zzzz"} {
			if i > 0 {
				tt.Command("selectAll")
				tt.Type(query)
				settle()
			}
			field, ok := tt.AccessByRole(ui.RoleTextField, "全局搜索")
			if !ok {
				t.Fatal("no field")
			}
			panel, _ := tt.AccessByRole(ui.RoleDialog, "")
			if i == 0 {
				at = field.Bounds
			}
			if field.Bounds.X != at.X || field.Bounds.Y != at.Y {
				t.Errorf("%q: the field is at %v, %v before", query, field.Bounds, at)
			}
			if panel.Bounds.H == 0 || panel.Bounds.Y+panel.Bounds.H > end || panel.Bounds.Y < 0 {
				t.Errorf("%q: the panel is at %v, with room to %v", query, panel.Bounds, end)
			}
			heights[panel.Bounds.H] = true
		}
		return heights
	}
	for _, size := range [][2]int{{MinWidth, MinHeight}, {DefaultWidth, DefaultHeight}, {1680, 1400}} {
		_, s, tt := newSketch(t)
		tt.SetTitleBar(ui.TitleBar{Height: 52})
		tt.SetSize(size[0], size[1])
		s.OpenSearch()
		if h := check(t, tt, func() { tt.Frame(); pass(tt, 400*time.Millisecond) }, float32(size[1])); len(h) < 2 {
			t.Errorf("%v: heights %v, nothing is tested", size, h)
		}
	}
	for _, w := range touchWindows {
		p := newTouchSearch(t, w.w, w.h, "")
		check(t, p.tt, p.settle, float32(w.h)-p.keys)
	}
}
