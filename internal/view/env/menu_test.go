package env_test

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// menuTest is a window of a button with a menu, at its top or its bottom, on
// red, so that what covers it shows by its green.
type menuTest struct {
	tt     *ui.Tester
	more   ui.Handle
	picked string
	focus  bool // whether the button has the focus
}

func newMenuTest(form env.Form, dark, low bool, p ui.Preferences) *menuTest {
	m := &menuTest{}
	m.tt = ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
		page := ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(ui.RGB(255, 0, 0))
		if low {
			page.Justify(ui.End)
		}
		page.Children(func() {
			b := env.Button(c, env.Btn{Kind: env.Secondary, Icon: "more", IconOnly: true, Label: "更多"}).Bind(&m.more)
			env.Menu(c, b, func(menu *ui.Menu) {
				for _, s := range []string{"编辑…", "复制链接", "停用"} {
					if menu.Item(s).Disabled(s == "停用").Chosen() {
						m.picked = s
					}
				}
				if env.DeleteItem(menu, "删除").Chosen() {
					m.picked = "删除"
				}
			})
			m.focus = m.more.Focused(c)
		})
	}), 400, 400, ui.TesterOptions{Dark: dark, Preferences: p})
	return m
}

func (m *menuTest) bounds(t *testing.T, r ui.Role, name string) ui.Rect {
	t.Helper()
	a, ok := m.tt.AccessByRole(r, name)
	if !ok {
		t.Fatalf("no %v %q: %+v", r, name, m.tt.AccessAll())
	}
	return a.Bounds
}

func (m *menuTest) menu() (ui.Rect, bool) {
	for _, a := range m.tt.AccessAll() {
		if a.Role == ui.RoleMenu {
			return a.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// covered returns the first and last rows of im that something covers at x.
func covered(im *image.RGBA, x, y0, y1 int) (top, bottom int) {
	top = -1
	for y := y0; y < y1; y++ {
		if im.RGBAAt(x, y).G > 20 {
			if top < 0 {
				top = y
			}
			bottom = y
		}
	}
	return top, bottom
}

// menusReachUnavailable is MyGo's: whether the keys move onto an item that
// cannot be chosen too. They do on Windows, as in its own menus.
//
//go:linkname menusReachUnavailable github.com/egoist/mygo/ui.menusReachUnavailable
var menusReachUnavailable bool

func TestMenuKeyboard(t *testing.T) {
	defer func(was bool) { menusReachUnavailable = was }(menusReachUnavailable)
	for _, windows := range []bool{false, true} {
		t.Run(map[bool]string{false: "macOS and Linux", true: "Windows"}[windows], func(t *testing.T) {
			menusReachUnavailable = windows
			testMenuKeyboard(t, windows)
		})
	}
}

func testMenuKeyboard(t *testing.T, windows bool) {
	m := newMenuTest(env.FormDesktop, false, false, ui.Preferences{})
	tt := m.tt
	tt.Key(0, ui.KeyTab)
	if !m.focus {
		t.Fatal("Tab does not reach the button")
	}
	open := func() {
		t.Helper()
		m.picked = ""
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if got := tt.Menu(); !slices.Equal(got, []string{"编辑…", "复制链接", "停用", "-", "删除"}) {
			t.Fatalf("Enter on the button shows %q", got)
		}
		if m.focus {
			t.Fatal("the menu leaves the focus on the button")
		}
	}
	// Opened by the keyboard it starts on its first item; ↓ passes over the
	// disabled one, or stops at it, and round.
	type choice struct {
		keys []ui.Key
		want string
	}
	choices := []choice{
		{nil, "编辑…"},
		{[]ui.Key{ui.KeyDown}, "复制链接"},
		{[]ui.Key{ui.KeyDown, ui.KeyDown}, "删除"},
		{[]ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyDown}, "编辑…"},
		{[]ui.Key{ui.KeyUp}, "删除"},
		{[]ui.Key{ui.KeyUp, ui.KeyUp}, "复制链接"},
	}
	if windows {
		choices = []choice{
			{nil, "编辑…"},
			{[]ui.Key{ui.KeyDown}, "复制链接"},
			{[]ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyDown}, "删除"},
			{[]ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyDown, ui.KeyDown}, "编辑…"},
			{[]ui.Key{ui.KeyUp}, "删除"},
			{[]ui.Key{ui.KeyUp, ui.KeyUp, ui.KeyUp}, "复制链接"},
		}
		// At the disabled one Enter chooses nothing, and the menu stays.
		open()
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if m.picked != "" || tt.Menu() == nil {
			t.Errorf("Enter on 停用 chose %q, menu %q", m.picked, tt.Menu())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	for _, tc := range choices {
		open()
		for _, k := range tc.keys {
			tt.Key(0, k)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if m.picked != tc.want {
			t.Errorf("after %v Enter chose %q, want %q", tc.keys, m.picked, tc.want)
		}
		if tt.Menu() != nil || !m.focus {
			t.Errorf("after choosing: menu %q, focus on the button %v", tt.Menu(), m.focus)
		}
	}
	open()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.picked != "" || tt.Menu() != nil || !m.focus {
		t.Errorf("after Esc: chose %q, menu %q, focus on the button %v", m.picked, tt.Menu(), m.focus)
	}
}

func TestMenuPlace(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, low := range []bool{false, true} {
			m := newMenuTest(form, false, low, ui.Preferences{})
			if err := m.tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			m.tt.Advance(time.Second)
			menu, ok := m.menu()
			b := m.bounds(t, ui.RoleMenuButton, "更多")
			if !ok || low != (menu.Y+menu.H <= b.Y) || !low != (menu.Y >= b.Y+b.H) || menu.Y < 0 || menu.Y+menu.H > 400 {
				t.Errorf("form %d, low %v: the menu is at %+v, the button at %+v", form, low, menu, b)
			}
			want := map[env.Form]float32{env.FormDesktop: 34, env.FormTablet: 44, env.FormPhone: 44}[form]
			if it := m.bounds(t, ui.RoleMenuItem, "编辑…"); it.H != want {
				t.Errorf("form %d: an item is %v high, want %v", form, it.H, want)
			}
		}
	}
}

// A menu grows out of its button: the edge next to it stays while the far
// one moves out, and the other way round where it opens upward.
func TestMenuGrows(t *testing.T) {
	for _, low := range []bool{false, true} {
		m := newMenuTest(env.FormDesktop, false, low, ui.Preferences{})
		if err := m.tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		menu, _ := m.menu()
		b := m.bounds(t, ui.RoleMenuButton, "更多")
		y0, y1 := int(b.Y+b.H)+2, 400
		if low {
			y0, y1 = 0, int(b.Y)-2
		}
		x := int(menu.X) + 30
		m.tt.Advance(30 * time.Millisecond)
		top, bottom := covered(m.tt.Image(), x, y0, y1)
		m.tt.Advance(time.Second)
		endTop, endBottom := covered(m.tt.Image(), x, y0, y1)
		near, far := top-endTop, endBottom-bottom
		if low {
			near, far = far, near
		}
		if near < -1 || near > 1 || far < 3 {
			t.Errorf("low %v: 30 ms in it covers rows %d to %d, in the end %d to %d", low, top, bottom, endTop, endBottom)
		}
	}
}

func TestMenuReduceMotion(t *testing.T) {
	m := newMenuTest(env.FormDesktop, false, false, ui.Preferences{ReduceMotion: true})
	if err := m.tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	menu, _ := m.menu()
	b := m.bounds(t, ui.RoleMenuButton, "更多")
	at := func() (int, int) { return covered(m.tt.Image(), int(menu.X)+30, int(b.Y+b.H)+2, 400) }
	m.tt.Advance(40 * time.Millisecond) // it fades in where it belongs
	top, bottom := at()
	m.tt.Advance(time.Second)
	if endTop, endBottom := at(); top != endTop || bottom != endBottom {
		t.Errorf("the menu moves from %d–%d to %d–%d", top, bottom, endTop, endBottom)
	}
}

// The parts of a menu MyGo colors by itself stay legible on the item pointed
// at, and the theme is as it was after a menu.
func TestMenuColors(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var before, after ui.Theme
		value := "按延迟"
		tt := frame(env.FormDesktop, dark, ui.Preferences{}, func(c *ui.Context) {
			before = *c.Theme()
			env.Select(c, "排序", &value, []string{"按配置顺序", "按延迟"})
			after = *c.Theme()
		})
		if err := tt.Click("排序"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyDown)
		tt.Advance(time.Second)
		if before != after {
			t.Error("the menu left its colors in the theme")
		}
		a, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "按延迟")
		if !ok || !a.Checked {
			t.Fatalf("the choice is not ticked: %+v", tt.AccessAll())
		}
		b := a.Bounds
		im := tt.Image()
		ground := im.RGBAAt(int(b.X+b.W)-6, int(b.Y+b.H/2))
		best := 0
		for y := int(b.Y) + 4; y < int(b.Y+b.H)-4; y++ {
			for x := int(b.X) + 12; x < int(b.X)+28; x++ { // the tick
				best = max(best, abs(int(im.RGBAAt(x, y).R)-int(ground.R)))
			}
		}
		if best < 120 {
			t.Errorf("dark %v: the tick differs from the item's ground by %d", dark, best)
		}
	}
}

// TestMenuFloats: in the dark a menu is not the color of the card under it,
// nor is a dialog.
func TestMenuFloats(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		var k env.TokenSet
		value := "一"
		var button ui.Handle
		tt := frame(form, true, ui.Preferences{ReduceMotion: true}, func(c *ui.Context) {
			k = *env.Tokens(c)
			env.Card(c).Fill().Padding(20).AlignItems(ui.Start).Children(func() {
				env.Select(c, "排序", &value, []string{"一", "二", "三"}).Bind(&button)
			})
		})
		if err := tt.Click("排序"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		a, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "三")
		if !ok {
			t.Fatalf("no menu: %+v", tt.AccessAll())
		}
		px := tt.Image().RGBAAt(int(a.Bounds.X+a.Bounds.W)-6, int(a.Bounds.Y+a.Bounds.H/2))
		got := ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}
		if got != k.Float || got == k.Card {
			t.Errorf("form %d: the menu is %v, want %v, not the card's %v", form, got, k.Float, k.Card)
		}
	}
}

func abs(v int) int { return max(v, -v) }

func TestSelect(t *testing.T) {
	value, changes := "按配置顺序", 0
	tt := frame(env.FormPhone, false, ui.Preferences{}, func(c *ui.Context) {
		if env.Select(c, "排序", &value, []string{"按配置顺序", "按延迟", "按名称"}).Changed() {
			changes++
		}
	})
	for _, want := range []struct {
		pick    string
		changes int
	}{{"按延迟", 1}, {"按延迟", 1}, {"按名称", 2}} {
		if err := tt.Click("排序"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(want.pick); err != nil {
			t.Fatal(err)
		}
		if value != want.pick || changes != want.changes || !tt.HasText(want.pick) {
			t.Errorf("chose %q: value %q, %d changes, texts %q", want.pick, value, changes, tt.Texts())
		}
	}
}

func TestContextMenu(t *testing.T) {
	picked := ""
	tt := frame(env.FormPhone, false, ui.Preferences{}, func(c *ui.Context) {
		row := ui.Row(c).Padding(20).Children(func() { ui.Text(c, "机场") })
		env.ContextMenu(c, row, func(m *ui.Menu) {
			if m.Item("编辑…").Chosen() {
				picked = "编辑…"
			}
		})
	})
	pos, _ := tt.Find("机场")
	x, y := pos.X+5, pos.Y+5
	tt.FingerDown(x, y)
	tt.Advance(time.Second)
	tt.FingerUp(x, y)
	if err := tt.ChooseMenuItem("编辑…"); err != nil || picked != "编辑…" {
		t.Errorf("a long press: %v, chose %q", err, picked)
	}
	if err := tt.RightClick("机场"); err != nil || len(tt.Menu()) != 1 {
		t.Errorf("a secondary click: %v, menu %q", err, tt.Menu())
	}
}

// menuPage is a page with a menu button over rows, each a button with a context
// menu of its own.
type menuPage struct {
	tt      *ui.Tester
	form    env.Form
	clicked []string
}

func newMenuPage(form env.Form) *menuPage {
	p := &menuPage{form: form}
	p.tt = ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Gap(12).Children(func() {
			env.Menu(c, env.Button(c, env.Btn{Kind: env.Secondary, Label: "更多"}).AlignSelf(ui.Start), func(m *ui.Menu) {
				env.Item(m, "刷新")
			})
			ui.Scroll(c).Grow(1).Children(func() { // where a finger waits before it presses
				ui.Column(c).Padding(200, 0, 0, 0).Children(func() {
					for _, name := range []string{"东京", "香港"} {
						row := ui.ButtonBase(c.Key(name)).Label(name).Height(60).FillWidth().OnClick(func() { p.clicked = append(p.clicked, name) })
						row.Children(func() { ui.Text(c, name) })
						env.ContextMenu(c, row, func(m *ui.Menu) { env.Item(m, "测速 "+name) })
					}
				})
			})
		})
	}), 400, 600, ui.TesterOptions{})
	return p
}

func (p *menuPage) settle() {
	p.tt.Frame()
	p.tt.Advance(time.Second)
	p.tt.Frame()
}

// press presses the middle of what is called name, with a finger or the mouse.
func (p *menuPage) press(t *testing.T, r ui.Role, name string) {
	t.Helper()
	a, ok := p.tt.AccessByRole(r, name)
	if !ok {
		t.Fatalf("form %v: no %v %q: %+v", p.form, r, name, p.tt.AccessAll())
	}
	x, y := a.Bounds.X+a.Bounds.W-10, a.Bounds.Y+a.Bounds.H/2
	if p.form == env.FormDesktop {
		p.tt.ClickAt(x, y)
	} else {
		p.tt.FingerDown(x, y)
		p.tt.Advance(60 * time.Millisecond)
		p.tt.FingerUp(x, y)
	}
	p.settle()
}

// TestMenuOutside: a press beside a menu closes it and does nothing to what is
// there; one on its button closes it, too, and the next one there counts. A
// screen reader hears of nothing but the menu.
func TestMenuOutside(t *testing.T) {
	for _, form := range dialogForms {
		p := newMenuPage(form)
		tt := p.tt
		reads := func() (all []string) {
			for _, a := range tt.AccessAll() {
				if a.Role != ui.RoleMenu && a.Role != ui.RoleMenuItem {
					all = append(all, fmt.Sprintln(a.Role, a.Name))
				}
			}
			return all
		}
		p.settle()
		before := reads()
		for _, how := range []string{"button", "row"} {
			open := func() {
				t.Helper()
				if how == "button" {
					p.press(t, ui.RoleMenuButton, "更多")
				} else if err := tt.RightClick("东京"); err != nil {
					t.Fatal(err)
				}
				p.settle()
				if tt.Menu() == nil {
					t.Fatalf("form %v, %s: no menu", form, how)
				}
			}
			open()
			if now := reads(); !slices.Equal(now, before) {
				t.Errorf("form %v, %s: beside the menu a screen reader finds %q, without it %q", form, how, now, before)
			}
			p.press(t, ui.RoleButton, "香港")
			if tt.Menu() != nil || len(p.clicked) != 0 {
				t.Errorf("form %v, %s: a press beside the menu: menu %q, clicked %q", form, how, tt.Menu(), p.clicked)
			}
			if a, _ := tt.AccessByRole(ui.RoleMenuButton, "更多"); how == "button" && !a.Focused {
				t.Errorf("form %v: the focus does not go back to the button", form)
			}
			open()
			p.press(t, ui.RoleMenuButton, "更多")
			if tt.Menu() != nil {
				t.Errorf("form %v, %s: a press on the button leaves %q", form, how, tt.Menu())
			}
			p.press(t, ui.RoleButton, "香港")
			if !slices.Equal(p.clicked, []string{"香港"}) {
				t.Errorf("form %v, %s: with the menu closed a press clicks %q", form, how, p.clicked)
			}
			p.clicked = nil
		}
	}
}

// TestMenuSecondary: the secondary button on another row, or on the same one,
// has the menu of that take the place of the one that is open, whose way of
// closing it then has.
func TestMenuSecondary(t *testing.T) {
	for _, form := range dialogForms {
		p := newMenuPage(form)
		p.press(t, ui.RoleMenuButton, "更多")
		for _, name := range []string{"东京", "香港", "香港"} {
			row, ok := p.tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("form %v: no row %q", form, name)
			}
			p.tt.RightClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
			p.settle()
			if got := p.tt.Menu(); !slices.Equal(got, []string{"测速 " + name}) {
				t.Errorf("form %v: the secondary button on %s shows %q", form, name, got)
			}
		}
		p.press(t, ui.RoleButton, "东京")
		if p.tt.Menu() != nil || len(p.clicked) != 0 {
			t.Errorf("form %v: a press beside it: menu %q, clicked %q", form, p.tt.Menu(), p.clicked)
		}
	}
}

// TestMenuMore: a menu longer than the window has room for shows half of its
// next item or more, or fades its last whole one in sight, however the items
// fall at its edge, until it is scrolled to its end. One that fits shows every item alike.
func TestMenuMore(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, dark := range []bool{false, true} {
			for _, h := range []int{200, 206, 214, 222, 230, 238, 390, 900} {
				var more ui.Handle
				tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
					ui.Column(c).Fill().Padding(8).AlignItems(ui.Start).Children(func() {
						b := env.Button(c, env.Btn{Kind: env.Secondary, Icon: "more", IconOnly: true, Label: "更多"}).Bind(&more)
						env.Menu(c, b, func(menu *ui.Menu) {
							for i := range 12 {
								env.Item(menu, "复制链接 "+string(rune('A'+i))).Chosen()
							}
						})
					})
				}), 400, h, ui.TesterOptions{Dark: dark})
				if err := tt.Click("更多"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
				tt.Frame()
				// ink is how far the text of the first and of the last whole item
				// in sight stands out from the panel; next is how much shows below
				// that one, of an item's height.
				ink := func() (first, last int, next float32) {
					t.Helper()
					var panel ui.Rect
					var items []ui.Rect
					for _, a := range tt.AccessAll() {
						switch a.Role {
						case ui.RoleMenu:
							panel = a.Bounds
						case ui.RoleMenuItem:
							if a.Bounds.H >= env.TouchSize-0.5 || form == env.FormDesktop && a.Bounds.H >= 33.5 {
								items = append(items, a.Bounds)
							}
						}
					}
					if len(items) < 2 {
						t.Fatalf("items %v in %v", items, panel)
					}
					im := tt.Image()
					of := func(r ui.Rect) (far int) {
						ground := int(im.RGBAAt(int(r.X)+3, int(r.Y+r.H/2)).G)
						for y := int(r.Y) + 4; y < int(r.Y+r.H)-4; y++ {
							for x := int(r.X) + 8; x < int(r.X)+90; x++ {
								d := int(im.RGBAAt(x, y).G) - ground
								far = max(far, d, -d)
							}
						}
						return far
					}
					end := items[len(items)-1]
					return of(items[0]), of(end), (panel.Y + panel.H - end.Y - end.H) / end.H
				}
				first, last, next := ink()
				if fits := h == 900; !fits && last > first*8/10 && next < 0.5 || fits && last < first*95/100 {
					t.Errorf("form %v, dark %v, %d high: the last item in sight stands out by %d, the first by %d, %v of the next shows", form, dark, h, last, first, next)
				}
				if h == 900 {
					continue
				}
				tt.Scroll(60, float32(h)-60, 0, 2000)
				tt.Advance(time.Second)
				tt.Frame()
				if first, last, _ := ink(); last < first*95/100 {
					t.Errorf("form %v, dark %v, %d high, scrolled to the end: the last item stands out by %d, the first by %d", form, dark, h, last, first)
				}
			}
		}
	}
}

// TestMenuWidth: a menu of short items is wide enough to point at, and one of
// long ones no wider than 280: they wrap.
func TestMenuWidth(t *testing.T) {
	for form, least := range map[env.Form]float32{env.FormDesktop: 176, env.FormTablet: 200, env.FormPhone: 200} {
		for label, want := range map[string]float32{"更新": least, strings.Repeat("香港 IEPL 专线 高级 05 倍率 1.5 长名称 ", 3): 280} {
			m := &menuTest{tt: frame(form, false, ui.Preferences{}, func(c *ui.Context) {
				env.Menu(c, env.Button(c, env.Btn{Label: "更多"}), func(m *ui.Menu) { env.Item(m, label) })
			})}
			if err := m.tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			m.tt.Advance(time.Second)
			if r, _ := m.menu(); r.W != want {
				t.Errorf("form %v, %q: the menu is %v wide, want %v", form, label, r.W, want)
			}
			if text, ok := m.tt.Find(label); !ok || (text.H > 50) != (want == 280) {
				t.Errorf("form %v, %q: the text is at %+v, does not wrap or does without need", form, label, text)
			}
		}
	}
}

// TestMenuText: a text at a menu's top is read whole, in gray, and neither the
// keys nor a click choose it.
func TestMenuText(t *testing.T) {
	defer func(was bool) { menusReachUnavailable = was }(menusReachUnavailable)
	menusReachUnavailable = false
	const details = "1,204 个连接 · 上传 120 MB · 下载 3.4 GB · 最近 12 分钟前"
	for _, form := range dialogForms {
		var k env.TokenSet
		picked := ""
		m := &menuTest{tt: frame(form, false, ui.Preferences{}, func(c *ui.Context) {
			k = *env.Tokens(c)
			env.Menu(c, env.Button(c, env.Btn{Label: "更多"}), func(m *ui.Menu) {
				env.MenuText(m, details)
				if env.Item(m, "复制名称").Chosen() {
					picked = "复制名称"
				}
			})
		})}
		tt := m.tt
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyEnter)
		tt.Advance(time.Second)
		a := m.bounds(t, ui.RoleMenuItem, details)
		if info, _ := tt.AccessByRole(ui.RoleMenuItem, details); !info.Disabled {
			t.Errorf("form %v: it reads as an item to choose", form)
		}
		if text, ok := tt.Find(details); !ok || text.H < 30 || text.H > a.H || !hasColor(tt, text, k.Muted) || hasColor(tt, text, k.Text) {
			t.Errorf("form %v: the text is at %+v in %+v, gray %v", form, text, a, hasColor(tt, text, k.Muted))
		}
		tt.ClickAt(a.X+a.W/2, a.Y+a.H/2)
		tt.Frame()
		if tt.Menu() == nil {
			t.Errorf("form %v: a click on it closes the menu", form)
		}
		tt.Key(0, ui.KeyUp)
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if picked != "复制名称" {
			t.Errorf("form %v: the keys choose %q", form, picked)
		}
	}
}

// TestMenuBackGesture: Android takes the finger that lands beside an open menu,
// or list, for its back gesture. That closes the menu alone: the page and the
// dialog under it stay, until the next one. The back key after a plain press
// beside a menu is not lost, nor is the one after a gesture that was given up.
func TestMenuBackGesture(t *testing.T) {
	type page struct {
		tt     *ui.Tester
		dialog bool
		backs  int
	}
	nodes := pickNodes(12)
	var move float32 // of the finger from event to event, before the system takes it
	open := func(form env.Form, in bool) *page {
		p, chosen := &page{dialog: in}, ""
		controls := func(c *ui.Context) {
			env.Menu(c, env.Button(c, env.Btn{Kind: env.Secondary, Label: "排序"}), func(m *ui.Menu) { env.Item(m, "按延迟") })
			if form != env.FormPhone { // a sheet there, which is a dialog
				env.Pick(c, env.Button(c.Key("pick"), env.Btn{Kind: env.Secondary, Label: "出口"}), env.PickOptions{Title: pickTitle, Items: nodes, Value: &chosen})
			}
		}
		w, h := windowOf(form)
		p.tt = ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
			ui.Column(c).Fill().Padding(120, 40).AlignItems(ui.Start).Children(func() {
				if !in {
					controls(c)
				}
			})
			if p.dialog {
				env.Dialog(c, &p.dialog, env.DialogOptions{Title: "表单", OK: &env.Btn{Label: "保存"}}, func() { controls(c) }, nil)
			}
			if env.BackShortcut(c, true) {
				p.backs++
			}
		}), w, h, ui.TesterOptions{})
		return p
	}
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		for _, in := range []bool{false, true} {
			for _, what := range []string{"排序", "出口"} {
				if form == env.FormPhone && what == "出口" {
					continue
				}
				name := fmt.Sprintf("form %v, in a dialog %v, %s", form, in, what)
				p := open(form, in)
				settle := func() {
					p.tt.Frame()
					p.tt.Advance(time.Second)
					p.tt.Frame()
				}
				shows := func() bool { return p.tt.Menu() != nil || p.tt.HasText("东京 001") }
				press := func() {
					t.Helper()
					for _, r := range []ui.Role{ui.RoleMenuButton, ui.RolePopUpButton} {
						if a, ok := p.tt.AccessByRole(r, what); ok {
							p.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
						}
					}
					settle()
					if !shows() {
						t.Fatalf("%s: does not open", name)
					}
				}
				gesture := func() { // as far as the system has it
					p.tt.FingerDown(2, 300)
					for x := range 4 {
						p.tt.Advance(16 * time.Millisecond)
						p.tt.FingerMove(2+float32(x)*move, 300)
					}
					p.tt.FingerCancel()
					settle()
				}
				back := func() {
					p.tt.Key(0, ui.KeyEscape)
					p.tt.Key(0, ui.KeyBack)
					settle()
				}
				went := func() bool { return p.backs > 0 || p.dialog != in }
				again := func() {
					p.dialog, p.backs = in, 0
					settle()
				}
				settle()
				// Escape comes first; whoever has it keeps the other from coming.
				for i, k := range []ui.Key{ui.KeyEscape, ui.KeyBack, ui.KeyEscape, ui.KeyBack} {
					move = float32(i/2) * 10
					press()
					gesture()
					if shows() || went() {
						t.Fatalf("%s: the finger alone: open %v, went %v", name, shows(), went())
					}
					p.tt.Key(0, k)
					settle()
					if went() {
						t.Errorf("%s: the gesture that closed it goes back as well (key %v, moved by %v)", name, k, move)
						again()
					}
					gesture()
					back()
					if !went() {
						t.Errorf("%s: the next gesture does not go back", name)
					}
					again()
				}
				press()
				p.tt.FingerDown(2, 300)
				p.tt.Advance(60 * time.Millisecond)
				p.tt.FingerUp(2, 300)
				settle()
				if shows() || went() {
					t.Fatalf("%s: a press beside it: open %v, went %v", name, shows(), went())
				}
				back()
				if !went() {
					t.Errorf("%s: the back key after a press beside it is lost", name)
				}
				again()
				press()
				gesture() // and given up
				p.tt.FingerDown(200, 700)
				p.tt.FingerUp(200, 700)
				settle()
				again() // the press may be beside the dialog
				back()
				if !went() {
					t.Errorf("%s: the back key after a gesture that was given up is lost", name)
				}
			}
		}
	}
}
