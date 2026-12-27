package view

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// Every page as the system's settings have it: text at twice its size,
// fingers for a pointer, more contrast.

// laidOut is an element as a Tester laid it out. What a Tester tells of an
// element is what shows of it, cut at the window's edges and by what it is in:
// what runs out of the screen looks as if it ended there. So this reads MyGo's
// own tree; TestLaidOut fails where a new MyGo has another.
type laidOut struct {
	text, label string
	role        ui.Role
	box         ui.Rect  // whole, in the window
	from, to    float32  // what is around it shows of it, left to right
	scrolls     bool     // something around it scrolls sideways
	top         float32  // where what scrolls it up and down starts
	tap         bool     // it takes clicks
	disabled    bool     // it, or something around it, is
	clear       bool     // it, or something around it, is not painted at all (Opacity)
	cut         bool     // its text ends in an ellipsis
	middle      bool     // or has it in its middle (TruncateMiddle)
	control     *laidOut // the innermost one around it that takes clicks
	outer       *laidOut // the one around it
	field       bool     // text is edited in it
	id          uint64
	labelledBy  uint64 // the id of the label that gives it its clicks
	textCursor  bool   // the pointer over it is that of a field

	size        float32  // of its text
	ink, ground ui.Color // its text's color, and what is behind it
	fill, line  ui.Color // its own ground and border
	lineWidth   [4]float32
	radius      [4]float32
}

func (e *laidOut) String() string { return fmt.Sprintf("%q %+v", e.text+e.label, e.box) }

// Of MyGo's flags of an element and of what its style sets (ui/element.go).
const (
	uiClickable  = 1 << 0
	uiEditable   = 1 << 2
	uiScrollX    = 1 << 4
	uiScrollY    = 1 << 5
	uiClipX      = 1 << 6
	uiDisabled   = 1 << 9
	uiInvisible  = 1 << 18
	uiMenuButton = 1 << 24
	uiInert      = 1 << 27

	uiSetSize  = 1 << 1
	uiSetColor = 1 << 4
)

// layoutOf returns what tt's window holds, outermost first.
func layoutOf(tt *ui.Tester) []*laidOut {
	color := func(v reflect.Value) ui.Color {
		b := func(i int) uint8 { return uint8(v.Field(i).Uint()) }
		return ui.Color{R: b(0), G: b(1), B: b(2), A: b(3)}
	}
	num := func(v reflect.Value) float32 { return float32(v.Float()) }
	var out []*laidOut
	var walk func(n reflect.Value, in laidOut)
	walk = func(n reflect.Value, in laidOut) {
		n = n.Elem()
		f := n.FieldByName
		flags := f("flags").Uint()
		if f("hidden").Bool() || flags&(uiInvisible|uiInert) != 0 {
			return
		}
		e := in // and what follows is its own
		e.text, e.label, e.role = f("text").String(), f("label").String(), ui.Role(f("role").Uint())
		e.box = ui.Rect{X: num(f("x")), Y: num(f("y")), W: num(f("w")), H: num(f("h"))}
		e.tap = flags&(uiClickable|uiMenuButton) != 0
		e.id, e.labelledBy = f("id").Uint(), 0
		if f("labelledBy").Bool() {
			e.labelledBy = f("nameFrom").FieldByName("id").Uint()
		}
		e.field = flags&uiEditable != 0
		e.textCursor = f("cursor").Uint() == uint64(ui.CursorText)+1
		e.disabled = in.disabled || flags&uiDisabled != 0
		e.clear = in.clear || f("opacitySet").Bool() && f("opacity").Float() == 0
		st := f("st")
		e.cut = !st.IsNil() && st.Elem().FieldByName("truncated").Bool()
		e.middle = f("middle").Bool()
		ts := f("ts")
		if ts.FieldByName("set").Uint()&uiSetColor != 0 {
			e.ink = color(ts.FieldByName("color"))
		}
		if ts.FieldByName("set").Uint()&uiSetSize != 0 {
			e.size = num(ts.FieldByName("size"))
		}
		e.fill, e.line = color(f("bg")), color(f("borderC"))
		if e.fill.A > 0 {
			e.ground = e.fill.Over(in.ground)
			e.ground.A = 255
		}
		for i := range 4 {
			e.lineWidth[i], e.radius[i] = num(f("border").Index(i)), num(f("radius").Index(i))
		}
		out = append(out, &e)

		in = e
		in.outer = &e
		if e.tap {
			in.control = &e
		}
		in.scrolls = in.scrolls || flags&uiScrollX != 0
		if flags&(uiScrollX|uiScrollY|uiClipX) != 0 {
			in.from, in.to = max(e.from, e.box.X), min(e.to, e.box.X+e.box.W)
		}
		if flags&uiScrollY != 0 {
			in.top = max(e.top, e.box.Y)
		}
		for ch := f("first"); !ch.IsNil(); ch = ch.Elem().FieldByName("next") {
			walk(ch, in)
		}
	}
	root := reflect.ValueOf(tt).Elem().FieldByName("rt").Elem().FieldByName("c").FieldByName("root")
	walk(root, laidOut{to: num(root.Elem().FieldByName("w"))})
	return slices.DeleteFunc(out, func(e *laidOut) bool { return e.box.W <= 0 || e.box.H <= 0 })
}

// holds reports whether b is all inside a, but for what positions round off.
func holds(a, b ui.Rect) bool {
	const slack = 0.5
	return b.X >= a.X-slack && b.Y >= a.Y-slack && b.X+b.W <= a.X+a.W+slack && b.Y+b.H <= a.Y+a.H+slack
}

// inNote reports whether e is a text of a notification a finger can swipe, not
// of its buttons: it is cut after two lines, and 「查看详情」 has all of it.
func inNote(e *laidOut) bool { return e.control != nil && e.control.role == ui.RoleGroup }

// overflows says what of the texts and controls of a page is wider than the
// room it has and does not scroll into view, and which control's label does
// not show whole.
func overflows(page []*laidOut) (out []string) {
	const slack = 0.5
	for _, e := range page {
		switch {
		case e.text == "" && !e.tap:
		case !e.scrolls && (e.box.X < e.from-slack || e.box.X+e.box.W > e.to+slack):
			out = append(out, fmt.Sprintf("%v shows from %.0f to %.0f only", e, e.from, e.to))
		case e.text != "" && e.control != nil && e.cut && !inNote(e):
			out = append(out, fmt.Sprintf("%v, in %v, is cut short", e, e.control))
		case e.text != "" && e.control != nil && e.control.role != ui.RoleDialog && !holds(e.control.box, e.box):
			out = append(out, fmt.Sprintf("%v is outside of %v", e, e.control))
		}
	}
	return out
}

// notEnlarged are the texts of a page that kept their size though the system
// asks for twice as large ones: under twice the smallest level's.
func notEnlarged(page []*laidOut) (out []string) {
	const mini, tabBar, code = 11, 11, 10
	for _, e := range page {
		if e.text == "" || e.size >= 2*mini || e.size == tabBar || e.size == code {
			continue // or of a level that keeps its size (env.TextTabBar, env.TextCode)
		}
		if up := e.outer; up != nil && len(e.text) == 2 && e.text == strings.ToUpper(e.text) && up.box.W == up.box.H {
			continue // the region code in 概览's large tile
		}
		if e.control != nil && e.control.box.W == 80 && e.size == 14 {
			continue // MyGo's mobile.SwipeRow has its actions so
		}
		out = append(out, fmt.Sprintf("%v is still of size %v", e, e.size))
	}
	return out
}

// within reports whether a is around e.
func within(e, a *laidOut) bool {
	for e = e.outer; e != nil && e != a; e = e.outer {
	}
	return e != nil
}

// fieldParts are what takes a tap for the text field f: f itself, the label it
// is labelled by, and what has a field's pointer in f's row, which is as far up
// as there is no other field.
func fieldParts(page []*laidOut, f *laidOut) []*laidOut {
	parts := []*laidOut{f}
	for _, e := range page {
		switch {
		case e == f || !e.tap && !e.field:
		case f.labelledBy != 0 && e.id == f.labelledBy:
			parts = append(parts, e)
		case e.textCursor && !e.field:
			// The nearest around e that has fields in it has f and no other.
			for a := e.outer; a != nil; a = a.outer {
				var in []*laidOut
				for _, o := range page {
					if o.field && within(o, a) {
						in = append(in, o)
					}
				}
				if len(in) > 0 {
					if len(in) == 1 && in[0] == f {
						parts = append(parts, e)
					}
					break
				}
			}
		}
	}
	return parts
}

// inOneTarget reports whether e is at a square of side across that parts cover
// all of: their bounds would not do, which have the holes between them too.
func inOneTarget(e *laidOut, parts []*laidOut, side float32) bool {
	const slack = 0.5
	var xs, ys []float32
	for _, p := range parts {
		xs = append(xs, p.box.X, p.box.X+p.box.W, p.box.X+p.box.W-side)
		ys = append(ys, p.box.Y, p.box.Y+p.box.H, p.box.Y+p.box.H-side)
	}
	slices.Sort(xs)
	slices.Sort(ys)
	covered := func(x, y float32) bool {
		return slices.ContainsFunc(parts, func(p *laidOut) bool {
			return x >= p.box.X-slack && x <= p.box.X+p.box.W+slack && y >= p.box.Y-slack && y <= p.box.Y+p.box.H+slack
		})
	}
	for _, x := range xs {
		for _, y := range ys {
			if x > e.box.X+e.box.W+slack || x+side < e.box.X-slack || y > e.box.Y+e.box.H+slack || y+side < e.box.Y-slack {
				continue // not at e
			}
			all := true
			// Every couple of DIPs, which no hole between boxes is under.
			for dx := float32(0); all && dx <= side; dx += 2 {
				for dy := float32(0); all && dy <= side; dy += 2 {
					all = covered(x+dx, y+dy)
				}
			}
			if all {
				return true
			}
		}
	}
	return false
}

// smallTargets are the controls of a page under env.TouchSize one way. A text
// field's row is made of several, which are measured as the one they are.
func smallTargets(page []*laidOut) (out []string) {
	const least = env.TouchSize - 0.01 // what adding positions rounds off
	whole := map[*laidOut]bool{}
	for _, f := range page {
		if !f.field {
			continue
		}
		parts := fieldParts(page, f)
		for _, p := range parts {
			if inOneTarget(p, parts, least) {
				whole[p] = true
			}
		}
	}
	for i, e := range page {
		if !e.tap && !e.field && !touchRoles[e.role] || e.box.W >= least && e.box.H >= least || whole[e] {
			continue
		}
		switch e.role {
		case ui.RoleSplitter:
			continue // dragged, not tapped
		case ui.RoleColumnHeader:
			continue // MyGo's ui.Table has them 32 high, whatever its rows are
		}
		if e.control != nil && e.control.role == ui.RoleColumnHeader {
			continue // the edge that widens a column, dragged
		}
		// A small button may have a target of its own laid over it.
		if slices.ContainsFunc(page[i+1:], func(o *laidOut) bool {
			return o.tap && o.box.W >= least && o.box.H >= least && holds(o.box, e.box)
		}) {
			continue
		}
		out = append(out, fmt.Sprintf("%v is %.1f × %.1f", e, e.box.W, e.box.H))
	}
	return out
}

func contrastOf(a, b ui.Color) float64 {
	light := func(c ui.Color) float64 { // WCAG's relative luminance
		f := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// faint says which texts of a page are under 4.5:1, and which cards have no
// outline, as they have under increased contrast.
func faint(page []*laidOut, k env.TokenSet, cardRadius float32) (out []string) {
	// A card that swipes aside has the outline of the row it is in.
	outlined := func(card *laidOut) bool {
		for e := card; e != nil && e.box.W <= card.box.W+2*k.OutlineWidth+0.5; e = e.outer {
			if e.lineWidth[1] >= k.OutlineWidth && e.line == k.Outline {
				return true
			}
		}
		return false
	}
	for i, e := range page {
		// The buttons under a card that is not swiped aside do not show, and
		// what has no color of its own is painted (env.Delay as it breathes).
		covered := slices.ContainsFunc(page[i+1:], func(o *laidOut) bool { return o.fill.A == 255 && holds(o.box, e.box) })
		if e.text != "" && !e.disabled && e.ink.A > 0 && !covered {
			if r := contrastOf(e.ink.Over(e.ground), e.ground); r < 4.5 {
				out = append(out, fmt.Sprintf("%v, %v on %v, is %.1f:1", e, e.ink, e.ground, r))
			}
		}
		if e.fill == k.Card && slices.Contains(e.radius[:], cardRadius) && !outlined(e) {
			out = append(out, fmt.Sprintf("the card at %+v has no outline", e.box))
		}
	}
	return out
}

// TestLaidOut checks what layoutOf reads of MyGo's elements, and that the
// checks of this file find what is wrong.
func TestLaidOut(t *testing.T) {
	red, white := ui.Hex("#AA0000"), ui.Hex("#FFFFFF")
	k := env.TokenSet{Card: white, Outline: red, OutlineWidth: 1}
	button := func(c *ui.Context, label string) ui.Element {
		b := ui.ButtonBase(c.Key(label)).Shrink(0).Label(label)
		b.Children(func() { ui.Text(c, label).SingleLine().Shrink(1) })
		return b
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Background(white).TextColor(red).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Children(func() { button(c, "fits").Size(100, 44) })
			ui.Row(c).Children(func() { button(c, "too wide").Size(300, 44) })
			ui.ScrollHorizontal(c).Width(200).Shrink(0).Children(func() { button(c, "scrolls").Size(300, 44) })
			ui.Row(c).Children(func() { button(c, "a label that is cut short").Size(60, 44) })
			ui.Box(c).Height(20).Children(func() {
				button(c, "small").Size(60, 20)
			})
			ui.Box(c).Height(44).Children(func() {
				button(c, "covered").Size(60, 20)
				ui.ButtonBase(c.Key("over")).Absolute().Left(0).Top(0).Size(60, 44)
			})
			ui.Box(c).Disabled(true).Children(func() { ui.Text(c, "off").TextColor(white) })
			ui.Text(c, "unreadable").TextColor(ui.Hex("#EEEEEE"))
			ui.Box(c).Size(50, 50).Radius(18).Background(white)
			ui.Box(c).Size(51, 50).Radius(18).Background(white).Border(1, red)
		})
	}, 200, 600)
	page := layoutOf(tt)
	sizes := layoutOf(ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FontSize(26).Children(func() {
			ui.Text(c, "large")
			ui.Text(c, "small print").FontSize(12)
		})
	}, 200, 600))
	for _, tc := range []struct {
		name string
		got  []string
		want []string // what each says
	}{
		{"overflows", overflows(page), []string{`"too wide" {X:0 Y:44 W:300 H:44} shows from 0 to 200`, `"a label that is cut short"`}},
		{"smallTargets", smallTargets(page), []string{`"small"`}},
		{"notEnlarged", notEnlarged(sizes), []string{`"small print"`}},
		{"faint", faint(page, k, 18), []string{`"unreadable"`, "W:50 H:50"}},
	} {
		ok := len(tc.got) == len(tc.want)
		for i := 0; ok && i < len(tc.want); i++ {
			ok = strings.Contains(tc.got[i], tc.want[i])
		}
		if !ok {
			t.Errorf("%s: %q, want of %q", tc.name, tc.got, tc.want)
		}
	}
}

// tall is a window's height that has all of a page in view, scrolled nowhere.
const tall = 4000

// onEveryPage calls check on each page and each section of 设置 of an open
// window.
func onEveryPage(t *testing.T, s *Shell, tt *ui.Tester, check func(where string)) {
	t.Helper()
	for _, p := range append(slices.Clone(phonePages), env.Capture) {
		s.navigate(p, "")
		settlePhone(tt)
		check(string(p))
	}
	for _, tab := range phoneSettingsTabs {
		s.navigate(env.Settings, tab)
		settlePhone(tt)
		check("settings " + tab)
	}
}

// opens keeps of list the states that open something over a page: its forms
// and menus.
func opens(list []snapshot) []snapshot {
	return slices.DeleteFunc(slices.Clone(list), func(sh snapshot) bool {
		return !slices.ContainsFunc([]string{"dialog", "menu", "add", "edit", "import"}, func(s string) bool { return strings.Contains(sh.name, s) })
	})
}

// longDialogs are the shell's dialogs that hold an env.LongText and are not
// among phoneSnapshots.
func longDialogs() []snapshot {
	return slices.DeleteFunc(slices.Clone(shellSnapshots), func(sh snapshot) bool { return sh.name != "dialog-consent-long" })
}

// report fails for each problem once, though it is on many pages.
func report(t *testing.T, seen map[string]bool, where string, problems []string) {
	t.Helper()
	for _, p := range problems {
		if !seen[p] {
			seen[p] = true
			t.Errorf("%s: %s", where, p)
		}
	}
}

// eachSnapshot opens the states of list, with all of a page in view, and calls
// check on each. Under the race detector it only says so: the tests that call it
// look at how the pages are laid out, which that does not change, at several
// times the cost.
func eachSnapshot(t *testing.T, list []snapshot, open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester), check func(where string, tt *ui.Tester)) {
	t.Helper()
	if raceEnabled {
		t.Logf("under the race detector the pages alone are checked, not the %d states opened over them", len(list))
		return
	}
	for _, sh := range list {
		api, s, tt := open(t)
		s.navigate(sh.page, sh.arg)
		tt.Frame()
		if sh.prep != nil {
			sh.prep(t, api, s, tt)
		}
		settlePhone(tt)
		check(sh.name, tt)
	}
}

// TestLargeText: on a 390 wide phone, with text at twice its size, every text
// is as large, nothing of a page runs out of the screen sideways, and the labels of its buttons, menus
// and rows show whole, in both languages.
func TestLargeText(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	enlarged := func(page []*laidOut) []string { return append(overflows(page), notEnlarged(page)...) }
	open := func(t *testing.T, h int) (*fake.Fake, *Shell, *ui.Tester) {
		api, s, tt := newPhoneSketch(t)
		speak(t, api, i18n.Lang()) // which a save of the settings brings back
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		tt.SetSize(390, h)
		return api, s, tt
	}
	mobileLooks(t, func(t *testing.T) {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			t.Run(lang, func(t *testing.T) {
				i18n.SetLang(lang)
				seen := map[string]bool{}
				for _, h := range []int{844, tall} {
					_, s, tt := open(t, h)
					check := func(where string) { report(t, seen, where, enlarged(layoutOf(tt))) }
					onEveryPage(t, s, tt, check)
					s.phoneShowHub()
					settlePhone(tt)
					check("more")
				}
				// The states of the pages: in one look, as the other has only
				// bars of its own, and in the wider language but for two that
				// click what is scrolled out, or named twice, in it.
				// The new version's is Android's alone: the store updates an iPhone's.
				ios := strings.Split(t.Name(), "/")[1] == "ios"
				list := slices.DeleteFunc(slices.Concat(phoneSnapshots, moreSnapshots, longDialogs()), func(sh snapshot) bool {
					if update := sh.name == "dialog-update"; update || !ios {
						return update == ios
					}
					return (lang == i18n.EN) == (sh.name == "stats-proxy" || sh.name == "net-dns")
				})
				eachSnapshot(t, list, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return open(t, tall) },
					func(where string, tt *ui.Tester) {
						page := layoutOf(tt)
						if !ios { // the dialog alone: NEW in the bar behind it is wider than its tab
							_, page = panelOf(tt)
						}
						report(t, seen, where, enlarged(page))
					})
			})
		}
	})
}

// TestTouchTargets: everything a finger taps on a phone and on a tablet is at
// least env.TouchSize each way.
func TestTouchTargets(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		ios := strings.HasSuffix(t.Name(), "ios")
		t.Run("phone", func(t *testing.T) {
			seen := map[string]bool{}
			check := func(where string, tt *ui.Tester) { report(t, seen, where, smallTargets(layoutOf(tt))) }
			open := func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
				api, s, tt := newPhoneSketch(t)
				tt.SetSize(360, tall)
				return api, s, tt
			}
			_, s, tt := open(t)
			onEveryPage(t, s, tt, func(where string) { check(where, tt) })
			s.phoneShowHub()
			settlePhone(tt)
			check("more", tt)
			if ios {
				eachSnapshot(t, opens(phoneSnapshots), open, check)
			}
		})
		for _, w := range []int{1180, 744} {
			t.Run(fmt.Sprint("tablet ", w), func(t *testing.T) {
				seen := map[string]bool{}
				check := func(where string, tt *ui.Tester) { report(t, seen, where, smallTargets(layoutOf(tt))) }
				open := func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, w, tall) }
				_, s, tt := open(t)
				onEveryPage(t, s, tt, func(where string) { check(where, tt) })
				if ios && w == 1180 {
					list := slices.DeleteFunc(opens(snapshots), func(sh snapshot) bool { return sh.desktop })
					eachSnapshot(t, list, open, check)
				}
			})
		}
	})
}

// TestAllPagesHighContrast: under the system's increased contrast every page,
// form and menu of a computer, a tablet and a phone, light and dark, has its
// texts at 4.5:1 at least and its cards outlined.
func TestAllPagesHighContrast(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for _, w := range []struct {
		name string
		form env.Form
		list []snapshot
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"desktop", env.FormDesktop, opens(snapshots), func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
			api, s, tt := newSketch(t)
			tt.SetSize(1180, tall)
			return api, s, tt
		}},
		{"tablet", env.FormTablet, nil, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
			return newTabletSketch(t, 820, tall)
		}},
		{"phone", env.FormPhone, slices.DeleteFunc(opens(phoneSnapshots), func(sh snapshot) bool { return sh.name == "home-large" }), func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
			api, s, tt := newPhoneSketch(t)
			tt.SetSize(390, tall)
			return api, s, tt
		}},
	} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s dark=%v", w.name, dark), func(t *testing.T) {
				prefs := ui.Preferences{HighContrast: true}
				var k env.TokenSet
				var radius float32
				ui.NewTesterWith(envtest.Themed(w.form, func(c *ui.Context) { k, radius = *env.Tokens(c), env.Sizes(c).CardRadius }), 100, 100,
					ui.TesterOptions{Dark: dark, Preferences: prefs})
				if k.OutlineWidth <= 0 {
					t.Fatal("no outlines under increased contrast")
				}
				seen := map[string]bool{}
				check := func(where string, tt *ui.Tester) { report(t, seen, where, faint(layoutOf(tt), k, radius)) }
				open := func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
					api, s, tt := w.open(t)
					tt.SetPreferences(prefs)
					tt.SetDark(dark)
					return api, s, tt
				}
				_, s, tt := open(t)
				onEveryPage(t, s, tt, func(where string) { check(where, tt) })
				eachSnapshot(t, w.list, open, check)
			})
		}
	}
}

// TestAllPagesContrast: without increased contrast too, the texts of a phone's
// pages, forms and menus are at 4.5:1 at least, light and dark.
func TestAllPagesContrast(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			seen := map[string]bool{}
			// With no outline to ask for, faint is of texts alone.
			check := func(where string, tt *ui.Tester) { report(t, seen, where, faint(layoutOf(tt), env.TokenSet{}, 0)) }
			open := func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
				api, s, tt := newPhoneSketch(t)
				tt.SetSize(390, tall)
				tt.SetDark(dark)
				return api, s, tt
			}
			_, s, tt := open(t)
			onEveryPage(t, s, tt, func(where string) { check(where, tt) })
			eachSnapshot(t, slices.Concat(opens(phoneSnapshots), longDialogs()), open, check)
		})
	}
}

// TestLargeAggregateGroups: with enlarged text, what a group of an aggregate's
// preview is and picks at first goes under its name, all in one line down.
func TestLargeAggregateGroups(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	tt.SetPreferences(ui.Preferences{TextScale: 2})
	tt.SetSize(390, tall)
	aggregatePrep("生成配置", "预览")(t, api, s, tt)
	settlePhone(tt)
	lines := map[*laidOut][]*laidOut{} // of a group, by what opens it
	groups := 0
	for _, e := range layoutOf(tt) {
		if e.text == "" || e.control == nil {
			continue
		}
		lines[e.control] = append(lines[e.control], e)
		if !strings.HasPrefix(e.text, "默认：") {
			continue
		}
		groups++
		for _, l := range lines[e.control] {
			if math.Abs(float64(l.box.X-e.box.X)) > 0.5 {
				t.Errorf("%v does not start where %v does", l, e)
			}
		}
	}
	if groups == 0 {
		t.Fatalf("no groups: %q", tt.Texts())
	}
}
