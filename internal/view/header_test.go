package view

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// subtitleWidth is the width a page header's status text takes uncut.
func subtitleWidth(t *testing.T, s string) float32 {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() { env.Num(c, env.TextCaption, s).SingleLine() })
	}, 2000, 100)
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("cannot measure %q", s)
	}
	return r.W
}

// headerTest shows a page header with every kind of control.
type headerTest struct {
	tt            *ui.Tester
	w             int
	tools         env.Tools
	title, status string
	query         string
	picked        string // the last button or menu item clicked
}

func newHeaderTest(form env.Form, w int) *headerTest {
	h := &headerTest{w: w, title: "连接", status: "14 个活动连接"}
	btn := func(icon, label string) env.Btn {
		return env.Btn{Icon: icon, Label: label, OnClick: func() { h.picked = label }}
	}
	add := btn("plus", "导入")
	h.tools = env.Tools{
		Search:  &env.HeaderSearch{Query: &h.query, Placeholder: "搜索连接"},
		Buttons: []env.Btn{btn("pause", "暂停"), btn("bolt", "全部测速"), btn("trash", "断开全部")},
		More: func(m *ui.Menu) {
			if m.Item("导出…").Chosen() {
				h.picked = "导出…"
			}
		},
		Primary: &add,
	}
	h.tt = ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
		ui.Column(c).Fill().Background(env.Tokens(c).Bg).Children(func() {
			NewKit().Header(c, h.title, h.status, func() { env.HeaderTools(c, h.tools) })
		})
	}), w, 400)
	return h
}

func (h *headerTest) resize(w int) {
	h.w = w
	h.tt.SetSize(w, 400)
	h.tt.Frame()
}

// field is the search field's input, inside its frame.
func (h *headerTest) field() (ui.AccessInfo, bool) {
	for _, a := range h.tt.AccessAll() {
		if a.Search {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

func isButton(a ui.AccessInfo) bool {
	return a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton || a.Role == ui.RolePopUpButton
}

// row returns the first row's controls from left to right, and how wide the
// search field in it is: 0 where it is an icon.
func (h *headerTest) row(t *testing.T) (names []string, search float32) {
	t.Helper()
	var row []ui.AccessInfo
	for _, a := range h.tt.AccessAll() {
		if (isButton(a) && a.Name != i18n.T("清除") || a.Search) && a.Bounds.Y < 40 {
			row = append(row, a)
		}
	}
	slices.SortFunc(row, func(a, b ui.AccessInfo) int { return int(a.Bounds.X - b.Bounds.X) })
	for i, a := range row {
		names = append(names, a.Name)
		if a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > float32(h.w) {
			t.Errorf("%d wide: %q is outside the window: %+v", h.w, a.Name, a.Bounds)
		}
		if i > 0 && row[i-1].Bounds.X+row[i-1].Bounds.W > a.Bounds.X {
			t.Errorf("%d wide: %q lies over %q", h.w, row[i-1].Name, a.Name)
		}
		if !a.Search {
			continue
		}
		// The frame's left edge, from the page's ground on its left, under
		// its icon; its corner is 2 in there.
		im := h.tt.Image()
		x, y := int(a.Bounds.X), int(a.Bounds.Y+a.Bounds.H/2)+8
		for x > 0 && im.RGBAAt(x, y).R > 250 {
			x--
		}
		search = row[i+1].Bounds.X - 8 - float32(x) + 2
	}
	return names, search
}

// The header puts its controls in one order, whatever there is room for: at
// the minimum window the search field is 160 at least or an icon, and what
// does not fit is in ⋯, from the left.
func TestHeaderFoldsTools(t *testing.T) {
	h := newHeaderTest(env.FormDesktop, 1200)
	names, search := h.row(t)
	want := []string{"搜索连接", "暂停", "全部测速", "断开全部", "更多", "导入"}
	if !slices.Equal(names, want) || search < 218 || search > 222 {
		t.Errorf("wide: %v, search %v; want %v, 220", names, search, want)
	}
	const minContent = int(MinWidth - SidebarWidth)
	folded, icon := 0, false
	for w := 1200; w >= 360; w -= 7 {
		h.resize(w)
		names, search := h.row(t)
		if search != 0 && search < env.SearchBoxMin-1 {
			t.Errorf("%d wide: the search field is %v wide", w, search)
		}
		if w >= minContent && w-7 < minContent {
			t.Logf("%d wide: %v, search %v", w, names, search)
			if r, ok := h.tt.Find(h.status); !ok || r.W < subtitleWidth(t, h.status)-0.5 {
				t.Errorf("%d wide: the status is cut: %v", w, r.W)
			}
		}
		rest := slices.Index(want, names[1])
		if !slices.Equal(names[1:], want[rest:]) || names[0] != want[0] {
			t.Errorf("%d wide: %v is not the end of %v", w, names, want)
		}
		if search > 0 {
			if n := rest - 1; n < folded || icon {
				t.Errorf("%d wide: %d buttons in ⋯, %d in a wider window", w, n, folded)
			}
			folded = rest - 1
		} else {
			icon = true
		}
	}
	if folded != 3 || !icon {
		t.Errorf("the narrowest header with a field has %d buttons in ⋯, and an icon in place of the field: %v", folded, icon)
	}
}

// The second row's controls stay inside the window and whole: they take two
// rows where one has no room for both.
func TestHeaderSecondRow(t *testing.T) {
	levels := []string{"全部 128", "警告 12", "错误 3"}
	for _, tc := range []struct {
		form  env.Form
		w     int
		items []string
		scale float32
		rows  int
	}{
		{env.FormDesktop, 1000, levels, 1, 1},
		{env.FormDesktop, 1000, levels, 2, 1},
		{env.FormPhone, 390, []string{"网格", "列表"}, 1, 1},
		{env.FormPhone, 390, levels, 1, 2},
		{env.FormPhone, 390, levels, 1.5, 2},
		{env.FormPhone, 390, levels, 2, 2},
	} {
		h := newHeaderTest(tc.form, tc.w)
		tt := ui.NewTesterWith(envtest.Themed(tc.form, func(c *ui.Context) {
			NewKit().Header(c, h.title, h.status, func() {
				t := h.tools
				t.Left = func() { env.Segment(c, tc.items, 0, nil).Label("级别") }
				t.Right = func() { env.Button(c, env.Btn{Kind: env.Secondary, Label: "按配置顺序", Chevron: true}) }
				env.HeaderTools(c, t)
			})
		}), tc.w, 500, ui.TesterOptions{Preferences: ui.Preferences{TextScale: tc.scale}})
		pad := float32(16)
		if tc.form == env.FormDesktop {
			pad = 24
		}
		left, _ := tt.AccessByRole(ui.RoleRadioGroup, "级别")
		right, _ := tt.AccessByRole(ui.RoleButton, "按配置顺序")
		rows := 1
		if right.Bounds.Y >= left.Bounds.Y+left.Bounds.H {
			rows = 2
		}
		if rows == 2 && right.Bounds.X != left.Bounds.X || rows == 1 && right.Bounds.X+right.Bounds.W < float32(tc.w)-pad-0.1 {
			t.Errorf("%d wide, text ×%v, %q: Right is at %+v in %d rows", tc.w, tc.scale, tc.items, right.Bounds, rows)
		}
		if rows != tc.rows {
			t.Errorf("%d wide, text ×%v, %q: %d rows, want %d", tc.w, tc.scale, tc.items, rows, tc.rows)
		}
		for _, b := range []ui.Rect{left.Bounds, right.Bounds} {
			if b.W < 100 || b.X < pad-0.1 || b.X+b.W > float32(tc.w)-pad+0.1 {
				t.Errorf("%d wide, text ×%v, %q: a control is at %+v", tc.w, tc.scale, tc.items, b)
			}
		}
	}
}

func TestHeaderMenu(t *testing.T) {
	h := newHeaderTest(env.FormDesktop, 520)
	if err := h.tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	items := h.tt.Menu()
	if !slices.Contains(items, "暂停") || items[len(items)-1] != "导出…" {
		t.Fatalf("⋯ has %q", items)
	}
	if err := h.tt.ChooseMenuItem("暂停"); err != nil || h.picked != "暂停" {
		t.Errorf("chose 暂停: %q, %v", h.picked, err)
	}
	h.tools.Buttons, h.tools.More = nil, nil
	h.tt.Frame()
	if names, _ := h.row(t); !slices.Equal(names, []string{"搜索连接", "导入"}) {
		t.Errorf("without buttons: %v", names)
	}
}

// ⌘F goes to the search field, which a narrow header, or a phone's, opens
// under the title.
func TestHeaderSearch(t *testing.T) {
	for _, tc := range []struct {
		form env.Form
		w    int
		open bool
	}{{env.FormDesktop, 1000, true}, {env.FormDesktop, 380, false}, {env.FormPhone, 390, false}} {
		h := newHeaderTest(tc.form, tc.w)
		if _, ok := h.field(); ok != tc.open {
			t.Fatalf("%d wide: a field %v, want %v", tc.w, ok, tc.open)
		}
		if tc.form == env.FormPhone {
			if slices.Contains(h.tt.Texts(), h.title) {
				t.Error("a phone's header has a title of its own")
			}
			want := []string{"搜索连接", "全部测速", "断开全部", "更多", "导入"}
			if names, _ := h.row(t); !slices.Equal(names, want) {
				t.Errorf("a phone's header: %v, want %v", names, want)
			}
		}
		if tc.open {
			h.tt.Key(ui.Cmd, ui.KeyF)
		} else if err := h.tt.Click("搜索连接"); err != nil {
			t.Fatal(err)
		}
		h.tt.Frame()
		f, ok := h.field()
		if !ok || !f.Focused || !tc.open && f.Bounds.Y < 50 {
			t.Errorf("%d wide: the field is %+v, found %v", tc.w, f, ok)
			continue
		}
		h.tt.Type("git")
		if h.query != "git" {
			t.Errorf("%d wide: typed %q", tc.w, h.query)
		}
		if tc.open {
			continue
		}
		// The icon closes an empty field; ⌘F opens it again.
		h.query = ""
		h.tt.Frame()
		b, _ := h.tt.AccessByRole(ui.RoleButton, "搜索连接")
		h.tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		h.tt.Frame()
		if _, ok := h.field(); ok {
			t.Errorf("%d wide: the field did not close", tc.w)
		}
		h.tt.Key(ui.Cmd, ui.KeyF)
		h.tt.Frame()
		if f, ok := h.field(); !ok || !f.Focused {
			t.Errorf("%d wide: ⌘F: the field is %+v, found %v", tc.w, f, ok)
		}
	}
}

// Every button and switch of every page has a name for screen readers.
func TestButtonNames(t *testing.T) {
	check := func(t *testing.T, s *Shell, tt *ui.Tester) {
		for _, p := range []env.Page{env.Overview, env.Proxies, env.Subs, env.Aggregate, env.Conns, env.Capture,
			env.Logs, env.Rules, env.Net, env.Stats, env.Probe, env.Settings} {
			s.navigate(p, "")
			tt.Frame()
			buttons := 0
			for _, a := range tt.AccessAll() {
				if !isButton(a) && a.Role != ui.RoleSwitch {
					continue
				}
				if buttons++; a.Name == "" {
					t.Errorf("%s: no name: %+v", p, a)
				}
			}
			if buttons == 0 {
				t.Errorf("%s: no buttons: %q", p, tt.Texts())
			}
		}
	}
	t.Run("desktop", func(t *testing.T) { _, s, tt := newTest(t); check(t, s, tt) })
	t.Run("phone", func(t *testing.T) { _, s, tt := newPhoneTest(t); check(t, s, tt) })
}

// A button with a list to search, in ⋯ for want of room, opens it out of ⋯,
// which has the focus again after.
func TestHeaderFoldsPick(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		h := newHeaderTest(form, 520)
		exit, items := "东京 001", []env.PickItem{}
		for i := range 30 {
			items = append(items, env.PickItem{Label: fmt.Sprintf("东京 %03d", i+1)})
		}
		h.tools.Buttons[0] = env.Btn{Label: "出口", Chevron: true, Pick: &env.PickOptions{Title: "出口", Items: items, Value: &exit}}
		settle := func() {
			h.tt.Frame()
			pass(h.tt, time.Second)
			h.tt.Frame()
		}
		settle()
		searches := func() bool { _, ok := h.tt.AccessByRole(ui.RoleTextField, i18n.T("搜索")); return ok }
		open := func() {
			t.Helper()
			click(t, h.tt, i18n.T("更多"))
			settle()
			if !slices.Contains(h.tt.Menu(), "出口") {
				t.Fatalf("form %d: ⋯ has %q", form, h.tt.Menu())
			}
			if err := h.tt.ChooseMenuItem("出口"); err != nil {
				t.Fatal(err)
			}
			settle()
			if !searches() || h.tt.Menu() != nil {
				t.Fatalf("form %d: a search %v, the menu %q", form, searches(), h.tt.Menu())
			}
		}
		more := func() (a ui.AccessInfo) {
			for _, a = range h.tt.AccessAll() {
				if isButton(a) && a.Name == i18n.T("更多") {
					return a
				}
			}
			t.Fatalf("form %d: no ⋯", form)
			return a
		}
		open()
		if a, ok := h.tt.AccessByRole(ui.RoleRadio, "东京 001"); !ok || !a.Checked || a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > 520 {
			t.Errorf("form %d: the choice is %v %+v", form, ok, a)
		}
		f, _ := h.tt.AccessByRole(ui.RoleTextField, i18n.T("搜索"))
		if form == env.FormDesktop && !f.Focused {
			t.Error("the search has not the focus")
		}
		h.tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
		h.tt.Type("027")
		settle()
		click(t, h.tt, "东京 027")
		settle()
		if exit != "东京 027" || searches() || !more().Focused {
			t.Errorf("form %d: chose %q; the list is open %v; ⋯ %+v", form, exit, searches(), more())
		}
		open()
		h.tt.Key(0, ui.KeyEscape)
		settle()
		if searches() || exit != "东京 027" || !more().Focused {
			t.Errorf("form %d: Esc: chose %q, the list is open %v", form, exit, searches())
		}
		// ⋯ has its menu as before.
		click(t, h.tt, i18n.T("更多"))
		settle()
		if err := h.tt.ChooseMenuItem("导出…"); err != nil || h.picked != "导出…" || searches() {
			t.Errorf("form %d: 导出…: %q, %v", form, h.picked, err)
		}
		open()
		h.resize(1200)
		settle()
		if !searches() {
			t.Errorf("form %d: the list went as the window got wider", form)
		}
	}
}
