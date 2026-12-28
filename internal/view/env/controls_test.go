package env_test

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// whiteRun returns the middle and the width of the longest run of white in
// row y of im, from x0 to x1: a switch's knob or a segmented control's
// slider, in the light appearance.
func whiteRun(im *image.RGBA, y, x0, x1 int) (mid, width float32) {
	best, from := 0, -1
	for x := x0; x <= x1; x++ {
		px := im.RGBAAt(x, y)
		white := x < x1 && px.R > 250 && px.G > 250 && px.B > 250
		switch {
		case white && from < 0:
			from = x
		case !white && from >= 0:
			if x-from > best {
				best, mid = x-from, float32(from+x)/2
			}
			from = -1
		}
	}
	return mid, float32(best)
}

// switchTest shows one switch, whose state and size the test sets.
type switchTest struct {
	tt     *ui.Tester
	st     env.SwitchState
	taps   int
	builds int
}

func newSwitchTest(form env.Form, size env.SwitchSize, p ui.Preferences) *switchTest {
	s := &switchTest{}
	s.tt = frame(form, false, p, func(c *ui.Context) {
		s.builds++
		ui.Column(c).Padding(20).AlignItems(ui.Start).Children(func() {
			env.Switch(c, size, s.st, "连接", func() { s.taps++ })
		})
	})
	return s
}

func (s *switchTest) info(t *testing.T) ui.AccessInfo {
	t.Helper()
	info, ok := s.tt.AccessByRole(ui.RoleSwitch, "连接")
	if !ok {
		t.Fatalf("no switch: %+v", s.tt.AccessAll())
	}
	return info
}

// knob is where the knob's middle is, from the switch's left, measured near
// the knob's upper edge, clear of the icon on it.
func (s *switchTest) knob(t *testing.T) float32 {
	t.Helper()
	b := s.info(t).Bounds
	mid, w := whiteRun(s.tt.Image(), int(b.Y+b.H/2-b.H/4), int(b.X), int(b.X+b.W))
	if w == 0 {
		t.Fatal("no knob")
	}
	return mid - b.X
}

func TestSwitchStates(t *testing.T) {
	for _, tc := range []struct {
		form      env.Form
		size      env.SwitchSize
		w, h      float32
		off, half float32 // the knob's middle
	}{
		{env.FormDesktop, env.SwitchRow, 38, 23, 11.5, 19},
		{env.FormPhone, env.SwitchRow, 52, 44, 16, 26},
		{env.FormTablet, env.SwitchHero, 78, 46, 23, 39},
	} {
		s := newSwitchTest(tc.form, tc.size, ui.Preferences{})
		for _, st := range []struct {
			state          env.SwitchState
			knob           float32
			checked, mixed bool
			value          string
		}{
			{env.SwitchOff, tc.off, false, false, ""},
			{env.SwitchTurningOn, tc.half, false, true, i18n.T("正在连接")},
			{env.SwitchOn, tc.w - tc.off, true, false, ""},
			{env.SwitchTurningOff, tc.half, false, true, i18n.T("正在断开")},
		} {
			s.st = st.state
			s.tt.Frame()
			s.tt.Advance(time.Second)
			name := fmt.Sprintf("form %d, size %d, state %d", tc.form, tc.size, st.state)
			info := s.info(t)
			if info.Bounds.W != tc.w || info.Bounds.H != tc.h {
				t.Errorf("%s: %v × %v, want %v × %v", name, info.Bounds.W, info.Bounds.H, tc.w, tc.h)
			}
			if info.Checked != st.checked || info.Mixed != st.mixed || info.Value != st.value {
				t.Errorf("%s: checked %v, mixed %v, reads %q", name, info.Checked, info.Mixed, info.Value)
			}
			if got := s.knob(t); got < st.knob-1 || got > st.knob+1 {
				t.Errorf("%s: the knob is at %v, want %v", name, got, st.knob)
			}
			// A click acts in every state: on the way it cancels.
			s.taps = 0
			if err := s.tt.Click("连接"); err != nil || s.taps != 1 {
				t.Errorf("%s: a click tapped %d times, %v", name, s.taps, err)
			}
		}
		s.tt.Key(0, ui.KeyTab)
		s.taps = 0
		s.tt.Key(0, ui.KeySpace)
		if s.taps != 1 {
			t.Errorf("Space tapped %d times", s.taps)
		}
	}
}

// The knob goes the whole way without the view being built, and turns round
// where it is.
func TestSwitchSlides(t *testing.T) {
	s := newSwitchTest(env.FormDesktop, env.SwitchRow, ui.Preferences{})
	s.st = env.SwitchOn
	s.tt.Frame()
	builds := s.builds
	s.tt.Advance(60 * time.Millisecond)
	mid := s.knob(t)
	if mid <= 12.5 || mid >= 25.5 {
		t.Fatalf("the knob is at %v after 60 ms, want it on its way from 11.5 to 26.5", mid)
	}
	if s.builds != builds {
		t.Errorf("the view was built %d times while the knob moved", s.builds-builds)
	}
	s.st = env.SwitchOff
	s.tt.Frame()
	if got := s.knob(t); got < mid-2 || got > mid+2 {
		t.Errorf("turned round, the knob jumped from %v to %v", mid, got)
	}
	s.tt.Advance(time.Second)
	if got := s.knob(t); got < 10.5 || got > 12.5 {
		t.Errorf("the knob rests at %v, want 11.5", got)
	}
	if s.tt.FramePending() {
		t.Error("a switch at rest still asks for frames")
	}
}

// segmentTest shows a segmented control of three segments as wide as each
// other.
type segmentTest struct {
	tt  *ui.Tester
	sel int
}

func newSegmentTest(p ui.Preferences) *segmentTest {
	s := &segmentTest{}
	s.tt = frame(env.FormDesktop, false, p, func(c *ui.Context) {
		ui.Column(c).Padding(20).AlignItems(ui.Start).Children(func() {
			env.Segment(c, []string{"规则", "全局", "直连"}, s.sel, func(i int) { s.sel = i }).Label("模式")
		})
	})
	return s
}

func (s *segmentTest) slider(t *testing.T) float32 {
	t.Helper()
	g, ok := s.tt.AccessByRole(ui.RoleRadioGroup, "模式")
	if !ok {
		t.Fatalf("no segmented control: %+v", s.tt.AccessAll())
	}
	// Above the labels.
	mid, w := whiteRun(s.tt.Image(), int(g.Bounds.Y)+7, int(g.Bounds.X), int(g.Bounds.X+g.Bounds.W))
	if w == 0 {
		t.Fatal("no slider")
	}
	return mid
}

func (s *segmentTest) middle(t *testing.T, label string) float32 {
	t.Helper()
	info, ok := s.tt.AccessByRole(ui.RoleRadio, label)
	if !ok {
		t.Fatalf("no segment %s", label)
	}
	return info.Bounds.X + info.Bounds.W/2
}

func catchHaptics(t *testing.T) *[]env.HapticKind {
	var got []env.HapticKind
	t.Cleanup(env.CatchHaptics(func(k env.HapticKind) { got = append(got, k) }))
	return &got
}

func TestSegmentSlides(t *testing.T) {
	felt := catchHaptics(t)
	s := newSegmentTest(ui.Preferences{})
	first, last := s.middle(t, "规则"), s.middle(t, "直连")
	if got := s.slider(t); got < first-1 || got > first+1 {
		t.Fatalf("the slider is at %v, want %v", got, first)
	}
	click := func(label string) {
		t.Helper()
		if err := s.tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("直连")
	if info, _ := s.tt.AccessByRole(ui.RoleRadio, "直连"); s.sel != 2 || !info.Checked {
		t.Fatalf("chose %d, checked %v", s.sel, info.Checked)
	}
	s.tt.Advance(50 * time.Millisecond)
	mid := s.slider(t)
	if mid < first+5 || mid > last-5 {
		t.Fatalf("after 50 ms the slider is at %v, want it between %v and %v", mid, first, last)
	}
	// Another choice on the way: it turns round from where it is.
	click("规则")
	if got := s.slider(t); got < mid-4 || got > mid+4 {
		t.Errorf("turned round, the slider jumped from %v to %v", mid, got)
	}
	s.tt.Advance(50 * time.Millisecond)
	if got := s.slider(t); got >= mid {
		t.Errorf("the slider went on to %v from %v", got, mid)
	}
	s.tt.Advance(time.Second)
	if got := s.slider(t); got < first-1 || got > first+1 {
		t.Errorf("the slider rests at %v, want %v", got, first)
	}
	if s.tt.FramePending() {
		t.Error("a segmented control at rest still asks for frames")
	}
	if want := []env.HapticKind{env.HapticSelect, env.HapticSelect}; !slices.Equal(*felt, want) {
		t.Errorf("felt %v, want %v", *felt, want)
	}
	// The arrows choose too; choosing what is chosen does nothing.
	click("规则")
	s.tt.Key(0, ui.KeyRight)
	if s.sel != 1 || len(*felt) != 3 {
		t.Errorf("→ chose %d, felt %v", s.sel, *felt)
	}
}

// textWidth is how wide s is, uncut, in a segment.
func textWidth(form env.Form, p ui.Preferences, s string) (w float32) {
	frame(form, false, p, func(c *ui.Context) {
		size, weight := env.TextStyle(c, env.TextSegment)
		w, _ = c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
	})
	return w
}

// lineHigh is how high s is, drawn on one line as in a segment.
func lineHigh(form env.Form, p ui.Preferences, s string) float32 {
	tt := frame(form, false, p, func(c *ui.Context) {
		ui.Row(c).AlignItems(ui.Start).Children(func() { env.OneLine(c, env.Text(c, env.TextSegment, s)) })
	})
	r, _ := tt.Find(s)
	return r.H
}

// Texts of unlike lengths show whole and on one line, in the control's own
// width and in one that they share.
func TestSegmentShowsTexts(t *testing.T) {
	for _, items := range [][]string{
		{"今天", "最近 7 天", "最近 30 天", "全部"}, {"Today", "Last 7 days", "Last 30 days", "All"},
		{"活动 14", "已关闭 3"}, {"Rule", "Global", "Direct"}, {"全部 128", "警告 12", "错误 3"},
	} {
		for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
			for _, scale := range []float32{1, 1.5, 2} {
				for _, fill := range []bool{false, true} {
					pref := ui.Preferences{TextScale: scale}
					tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
						ui.Column(c).Padding(20).AlignItems(ui.Start).Children(func() {
							seg := env.Segment(c, items, 0, nil).Label("范围")
							if fill {
								seg.FillWidth()
							}
						})
					}), 1000, 200, ui.TesterOptions{Preferences: pref})
					name := fmt.Sprintf("%q: form %d, text ×%v, fill %v", items, form, scale, fill)
					sum := float32(6)
					for _, item := range items {
						seg, _ := tt.AccessByRole(ui.RoleRadio, item)
						r, _ := tt.Find(item)
						want, line := textWidth(form, pref, item), lineHigh(form, pref, item)
						sum += want + 28
						if r.W < want-0.1 || r.H > line+0.01 || seg.Bounds.W < want+27.9 {
							t.Errorf("%s: %q is %v × %v in a segment of %v, needs %v × %v", name, item, r.W, r.H, seg.Bounds.W, want, line)
						}
						if share := float32(960-6) / float32(len(items)); fill && (seg.Bounds.W < share-0.1 || seg.Bounds.W > share+0.1) {
							t.Errorf("%s: %q has %v, want an equal share, %v", name, item, seg.Bounds.W, share)
						}
					}
					if g, _ := tt.AccessByRole(ui.RoleRadioGroup, "范围"); !fill && (g.Bounds.W < sum-0.5 || g.Bounds.W > sum+0.5) {
						t.Errorf("%s: %v wide, want %v", name, g.Bounds.W, sum)
					}
				}
			}
		}
	}
}

// Where the texts have no room, the control stays inside it, and cuts the
// longest only; it shows them whole again in a wider window.
func TestSegmentNarrow(t *testing.T) {
	items := []string{"Today", "Last 7 days", "Last 30 days", "All"}
	pref := ui.Preferences{}
	for narrow, button := range map[int]bool{300: false, 360: true} {
		tt := frame(env.FormDesktop, false, pref, func(c *ui.Context) {
			ui.Row(c).Padding(20).Children(func() {
				env.Segment(c, items, 0, nil).Label("范围")
				if button {
					env.Button(c, env.Btn{Label: "Order"}).Shrink(0)
				}
			})
		})
		for _, tc := range []struct {
			window int
			cut    []string
		}{{600, nil}, {narrow, items[1:3]}, {600, nil}} {
			tt.SetSize(tc.window, 100)
			right := float32(tc.window - 20)
			if b, ok := tt.AccessByRole(ui.RoleButton, "Order"); ok {
				if b.Bounds.X+b.Bounds.W > right+0.1 {
					t.Errorf("%d wide: the button after it is at %+v", tc.window, b.Bounds)
				}
				right = b.Bounds.X
			}
			for _, item := range items {
				seg, ok := tt.AccessByRole(ui.RoleRadio, item)
				if !ok || seg.Bounds.X+seg.Bounds.W > right-2.9 {
					t.Errorf("%d wide: %q is at %+v, past %v", tc.window, item, seg.Bounds, right)
				}
				cut := seg.Bounds.W < textWidth(env.FormDesktop, pref, item)+27.9
				if cut != slices.Contains(tc.cut, item) {
					t.Errorf("%d wide, button %v: %q cut: %v, in %v", tc.window, button, item, cut, seg.Bounds.W)
				}
			}
			if tt.FramePending() {
				t.Errorf("%d wide: still asks for frames", tc.window)
			}
		}
	}
}

// In a settings row of a phone, a segmented control too wide for the card
// stays inside it, with every item to be seen and picked: enlarged, after
// scrolling to it where it takes too much room.
func TestSegmentInRow(t *testing.T) {
	kit := view.NewKit()
	const window = 390
	for _, items := range [][]string{
		{"From Subscription", "Managed by Lanflow"}, {"Today", "Last 7 days", "Last 30 days", "All"},
		{"今天", "最近 7 天", "最近 30 天", "全部"}, {"规则", "全局", "直连"},
	} {
		for _, scale := range []float32{1, 1.5, 2} {
			name := fmt.Sprintf("%q, text ×%v", items, scale)
			var pad float32
			picked := -1
			tt := ui.NewTesterWith(envtest.Themed(env.FormPhone, func(c *ui.Context) {
				pad = env.Sizes(c).PagePad
				ui.Column(c).Padding(pad).Children(func() {
					kit.Section(c, "DNS", "", func() {
						kit.Row(c, "设置来源", "", func() {
							env.Segment(c, items, 0, func(i int) { picked = i }).Label("设置来源")
						})
					})
				})
			}), window, 500, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
			// The row's padding is 20 on the left and 16 on the right, the
			// control's own 3.
			left, right := pad+20+3, window-pad-16-3
			for i, item := range items {
				seg, ok := tt.AccessByRole(ui.RoleRadio, item)
				for range 20 {
					if scale == 1 || ok && seg.Bounds.W > 44 && seg.Bounds.X+seg.Bounds.W < right-1 {
						break
					}
					tt.Scroll((left+right)/2, seg.Bounds.Y+22, 20, 0)
					tt.Frame()
					seg, ok = tt.AccessByRole(ui.RoleRadio, item)
				}
				b := seg.Bounds
				if !ok || b.X < left-0.1 || b.X+b.W > right+0.1 {
					t.Errorf("%s: %q is at %+v, not in %v to %v", name, item, b, left, right)
				}
				if r, ok := tt.Find(item); !ok || r.W <= 0 || r.X < b.X || r.X+r.W > b.X+b.W+0.1 || r.Y < b.Y || r.Y+r.H > b.Y+b.H+0.1 {
					t.Errorf("%s: the text of %q is at %+v, its segment at %+v", name, item, r, b)
				}
				if err := tt.Click(item); err != nil || i > 0 && picked != i {
					t.Errorf("%s: clicking %q picked %d: %v", name, item, picked, err)
				}
			}
			if tt.Advance(time.Second); tt.FramePending() {
				t.Errorf("%s: still asks for frames", name)
			}
		}
	}
}

// A banner's and a settings row's text is in the middle of its height where
// that is more than the text needs.
func TestTextCentered(t *testing.T) {
	kit := view.NewKit()
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for name, draw := range map[string]func(c *ui.Context){
			"banner": func(c *ui.Context) { kit.Banner(c, "info", "文字", nil) },
			"banner with a link": func(c *ui.Context) {
				kit.Banner(c, "info", "文字", func() { env.LinkText(c, "查看", "查看") })
			},
			"row":           func(c *ui.Context) { kit.Row(c, "文字", "", nil) },
			"row with text": func(c *ui.Context) { kit.Row(c, "文字", "", func() { env.Text(c, env.TextBody, "7890") }) },
		} {
			var box ui.Rect
			tt := frame(form, false, ui.Preferences{}, func(c *ui.Context) {
				ui.Column(c).Children(func() {
					ui.Column(c).Shrink(0).Draw(func(_ *ui.Painter, r ui.Rect) { box = r }).Children(func() { draw(c) })
				})
			})
			tt.Image() // paint
			r, ok := tt.Find("文字")
			if got, want := r.Y+r.H/2, box.Y+box.H/2; !ok || box.H < 32 || got < want-0.6 || got > want+0.6 {
				t.Errorf("form %d, %s: the text's middle is at %v, of a height of %v", form, name, got, box.H)
			}
		}
	}
}

// A latency's digits stay where they are when it starts to breathe.
func TestDelayStays(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, scale := range []float32{1, 1.5, 2} {
			testing := false
			tt := frame(form, false, ui.Preferences{TextScale: scale}, func(c *ui.Context) {
				ui.Row(c).Padding(20).Children(func() { env.Delay(c, 86, testing) })
			})
			ink := func() image.Rectangle {
				im := tt.Image()
				ground := im.RGBAAt(0, 0)
				var box image.Rectangle
				for y := range im.Rect.Dy() {
					for x := range im.Rect.Dx() {
						if im.RGBAAt(x, y) != ground {
							box = box.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				return box
			}
			still := ink()
			testing = true
			tt.Frame()
			var got image.Rectangle // over a whole breath: the faintest edges go as it fades
			for range 16 {
				tt.Advance(100 * time.Millisecond)
				got = got.Union(ink())
			}
			if still.Empty() || got != still {
				t.Errorf("form %d, text ×%v: breathing, the digits are at %v, before at %v", form, scale, got, still)
			}
		}
	}
}

func TestHaptic(t *testing.T) {
	felt := catchHaptics(t)
	t.Cleanup(func() { env.SetHaptics(true) })
	env.Haptic(env.HapticSuccess)
	env.SetHaptics(false)
	env.Haptic(env.HapticError)
	env.SetHaptics(true)
	env.Haptic(env.HapticError)
	if want := []env.HapticKind{env.HapticSuccess, env.HapticError}; !slices.Equal(*felt, want) {
		t.Errorf("felt %v, want %v", *felt, want)
	}
}

// Where the system asks for less motion, everything is at its end in the
// next frame, and nothing turns.
func TestReduceMotion(t *testing.T) {
	less := ui.Preferences{ReduceMotion: true}
	s := newSwitchTest(env.FormDesktop, env.SwitchRow, less)
	for _, tc := range []struct {
		state env.SwitchState
		knob  float32
	}{{env.SwitchTurningOn, 19}, {env.SwitchOn, 26.5}, {env.SwitchOff, 11.5}} {
		s.st = tc.state
		s.tt.Frame()
		if got := s.knob(t); got < tc.knob-1 || got > tc.knob+1 {
			t.Errorf("state %d: the knob is at %v in the next frame, want %v", tc.state, got, tc.knob)
		}
	}
	g := newSegmentTest(less)
	if err := g.tt.Click("直连"); err != nil {
		t.Fatal(err)
	}
	if got, want := g.slider(t), g.middle(t, "直连"); got < want-1 || got > want+1 {
		t.Errorf("the slider is at %v in the next frame, want %v", got, want)
	}

	still := func(p ui.Preferences) bool {
		tt := frame(env.FormDesktop, false, p, func(c *ui.Context) {
			ui.Row(c).Gap(8).Padding(20).Children(func() {
				env.Spinner(c, 16, "加载中")
				env.Button(c, env.Btn{Label: "导入", Busy: true})
				env.Switch(c, env.SwitchHero, env.SwitchTurningOn, "连接", nil)
				env.StatusDot(c, env.Tokens(c).Accent, true)
				env.Delay(c, 86, true)
			})
		})
		before := slices.Clone(tt.Image().Pix)
		tt.Advance(300 * time.Millisecond)
		return slices.Equal(before, tt.Image().Pix)
	}
	if !still(less) {
		t.Error("something moves although the system asks for less motion")
	}
	if still(ui.Preferences{}) {
		t.Error("nothing moves: the test sees no motion")
	}

	// A button does not shrink under the finger.
	width := func(p ui.Preferences) float32 {
		tt := frame(env.FormDesktop, false, p, func(c *ui.Context) {
			ui.Row(c).Padding(20).Children(func() { env.Button(c, env.Btn{Label: "导入"}) })
		})
		b, _ := tt.AccessByRole(ui.RoleButton, "导入")
		tt.Press(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
		b2, _ := tt.AccessByRole(ui.RoleButton, "导入")
		return b2.Bounds.W / b.Bounds.W
	}
	if w := width(less); w != 1 {
		t.Errorf("pressed, a button is %v as wide with less motion", w)
	}
	if w := width(ui.Preferences{}); w < 0.95 || w > 0.97 {
		t.Errorf("pressed, a button is %v as wide, want 0.96", w)
	}
}

// What turns or breathes only paints.
func TestSpinnerOnlyPaints(t *testing.T) {
	builds := 0
	tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		builds++
		ui.Row(c).Gap(8).Children(func() {
			env.Spinner(c, 16, "加载中")
			env.Delay(c, 86, true)
			env.Button(c, env.Btn{Label: "导入", Busy: true})
		})
	})
	before := builds
	tt.Advance(time.Second)
	if builds != before {
		t.Errorf("the view was built %d times in a second", builds-before)
	}
}

func TestButton(t *testing.T) {
	clicks, last := 0, env.Btn{}
	tt := frame(env.FormPhone, false, ui.Preferences{TextScale: 2}, func(c *ui.Context) {
		ui.Column(c).Padding(20).Gap(8).AlignItems(ui.Start).Children(func() {
			for _, b := range []env.Btn{
				{Label: "导入", Icon: "plus"}, {Label: "更多", Icon: "more", IconOnly: true, Kind: env.Plain},
				{Label: "停止 3/9", Busy: true, Kind: env.Secondary}, {Label: "删除", Kind: env.Danger, Disabled: true},
			} {
				b.OnClick = func() { clicks++; last = b }
				env.Button(c.Key(b.Label), b)
			}
		})
	})
	for _, label := range []string{"导入", "更多", "停止 3/9"} {
		info, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || info.Bounds.H < env.TouchSize || info.Bounds.W < env.TouchSize {
			t.Errorf("%s: found %v, %v", label, ok, info.Bounds)
		}
		clicks = 0
		if err := tt.Click(label); err != nil || clicks != 1 || last.Label != label {
			t.Errorf("%s: %d clicks, the last on %q, %v", label, clicks, last.Label, err)
		}
	}
	if info, _ := tt.AccessByRole(ui.RoleButton, "删除"); !info.Disabled {
		t.Error("删除 is not disabled")
	}
}

// TestSearchPlaceholderWhole: an empty search field is as high as its
// placeholder, whose letters may be of a taller font than the field's own, and
// what is typed in the same letters stays at that height.
func TestSearchPlaceholderWhole(t *testing.T) {
	testSearchPlaceholderWhole(t)
	env.AsAndroid(true, func() { testSearchPlaceholderWhole(t) })
}

func testSearchPlaceholderWhole(t *testing.T) {
	t.Helper()
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, scale := range []float32{1, 1.3, 2} {
			for _, hint := range []string{"Search", "搜索主机", "ホストを検索", "호스트 검색"} {
				query, line := "", float32(0)
				tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
					size, _ := env.TextStyle(c, env.TextBody)
					_, line = c.MeasureText(0, ui.Span{Text: hint, Size: size})
					ui.Column(c).Padding(20).Children(func() { env.SearchBox(c, &query, hint).AutoFocus() })
				}), 400, 200, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
				tt.Frame()
				empty, ok := tt.AccessByRole(ui.RoleTextField, hint)
				if !ok || empty.Bounds.H < line-0.01 {
					t.Errorf("form %v x%v: %q is %v high, the field %v", form, scale, hint, line, empty.Bounds)
				}
				tt.Type(hint)
				tt.Frame()
				if typed, _ := tt.AccessByRole(ui.RoleTextField, hint); typed.Value != hint || max(typed.Bounds.Y-empty.Bounds.Y, empty.Bounds.Y-typed.Bounds.Y, typed.Bounds.H-empty.Bounds.H, empty.Bounds.H-typed.Bounds.H) > 0.01 {
					t.Errorf("form %v x%v: typed in, the field goes from %v to %q %v", form, scale, empty.Bounds, typed.Value, typed.Bounds)
				}
			}
		}
	}
}

func TestSearchBox(t *testing.T) {
	testSearchBox(t)
	env.AsAndroid(true, func() { testSearchBox(t) })
}

func testSearchBox(t *testing.T) {
	t.Helper()
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		query, changes := "", 0
		tt := frame(form, false, ui.Preferences{}, func(c *ui.Context) {
			ui.Row(c).Padding(20).Children(func() {
				if env.SearchBox(c, &query, "搜索主机").Changed() {
					changes++
				}
			})
		})
		if err := tt.Click("搜索主机"); err != nil {
			t.Fatal(err)
		}
		tt.Type("git")
		if query != "git" || changes != 1 {
			t.Fatalf("form %d: typed %q in %d changes", form, query, changes)
		}
		var field ui.AccessInfo
		for _, a := range tt.AccessAll() {
			if a.Search {
				field = a
			}
		}
		if field.Name != "搜索主机" || !field.Focused {
			t.Errorf("form %d: the field is %+v", form, field)
		}
		// The end of the field clears it, on a phone anywhere a finger lands.
		r, _ := tt.Find("搜索主机")
		if form == env.FormPhone {
			tt.ClickAt(r.X+r.W-6, r.Y+6)
		} else {
			tt.ClickAt(r.X+r.W-14-8, r.Y+r.H/2)
		}
		if query != "" || changes != 2 {
			t.Errorf("form %d: cleared to %q, %d changes", form, query, changes)
		}
		tt.Type("x")
		if query != "x" {
			t.Errorf("form %d: the focus left the field: %q", form, query)
		}
		tt.Key(0, ui.KeyEscape)
		if query != "" {
			t.Errorf("form %d: Esc left %q", form, query)
		}
	}
}

// TestSearchBoxLeftComposing: Pinyin that is left as it was composed is
// searched for without the narrow spaces between its syllables.
func TestSearchBoxLeftComposing(t *testing.T) {
	testSearchBoxLeftComposing(t)
	env.AsAndroid(true, func() { testSearchBoxLeftComposing(t) })
}

func testSearchBoxLeftComposing(t *testing.T) {
	t.Helper()
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		query, changes := "", 0
		tt := frame(form, false, ui.Preferences{}, func(c *ui.Context) {
			ui.Column(c).Padding(20).Gap(40).Children(func() {
				if env.SearchBox(c, &query, "搜索主机").Changed() {
					changes++
				}
				env.Input(c, new(string), "").Label("名称")
			})
		})
		if err := tt.Click("搜索主机"); err != nil {
			t.Fatal(err)
		}
		tt.Compose("go\u2006o", 4)
		if query != "" {
			t.Fatalf("form %d: %q while composing", form, query)
		}
		if err := tt.Click("名称"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if f, _ := tt.Access("搜索主机"); query != "goo" || changes != 1 || f.Value != "goo" {
			t.Errorf("form %d: left with %q, showing %q, in %d changes", form, query, f.Value, changes)
		}
	}
}

func TestInputError(t *testing.T) {
	value, err := "abc", ""
	tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		ui.Column(c).Padding(20).Width(300).Children(func() { env.Input(c, &value, err).Label("订阅链接") })
	})
	if e := tt.Click("订阅链接"); e != nil {
		t.Fatal(e)
	}
	err = "请输入以 http:// 或 https:// 开头的订阅链接"
	tt.Frame()
	info, ok := tt.Access("订阅链接")
	if !ok || !info.Invalid || !strings.Contains(info.Description, err) || !info.Focused {
		t.Errorf("the field is %+v", info)
	}
	if !tt.HasText(err) {
		t.Errorf("the reason is not shown: %q", tt.Texts())
	}
	px := tt.Image().RGBAAt(int(info.Bounds.X+info.Bounds.W/2), int(info.Bounds.Y))
	if want := ui.Hex("#E0403F"); px.R != want.R || px.G != want.G || px.B != want.B {
		t.Errorf("the field's edge is %v, want red", px)
	}
}

// Tags and latencies are readable on what they lie on.
func TestToneContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		frame(env.FormDesktop, dark, ui.Preferences{}, func(c *ui.Context) {
			k := env.Tokens(c)
			for _, kind := range []string{"green", "orange", "red", "gray", "accent"} {
				tone := env.ToneOf(c, kind)
				for on, ground := range map[string]ui.Color{"its tag": tone.Soft, "a card": k.Card, "the page": k.Bg} {
					if r := contrastOf(tone.Text, ground); r < 4.5 {
						t.Errorf("dark=%v: %s text on %s is %.2f:1", dark, kind, on, r)
					}
				}
			}
		})
	}
}

// The controls fit their text at twice its size.
func TestControlsLargeText(t *testing.T) {
	tt := ui.NewTesterWith(envtest.Themed(env.FormPhone, func(c *ui.Context) {
		ui.Column(c).Padding(16).Gap(12).Children(func() {
			env.Button(c, env.Btn{Label: "从剪贴板导入", Icon: "plus"})
			env.Segment(c, []string{"规则", "全局", "直连"}, 0, nil).FillWidth()
		})
	}), 390, 844, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 2}})
	for _, s := range []string{"从剪贴板导入", "规则", "全局", "直连"} {
		r, ok := tt.Find(s)
		if !ok || r.X < 0 || r.X+r.W > 390 || r.H < 20 {
			t.Errorf("%s: found %v at %+v", s, ok, r)
		}
	}
}

// A page shown with the plain kit, as in its own tests, has all its header's
// controls.
func TestHeaderToolsPlainKit(t *testing.T) {
	query, right := "", 0
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		env.Basic().Header(c, "连接", "", func() {
			env.HeaderTools(c, env.Tools{
				Search:  &env.HeaderSearch{Query: &query, Placeholder: "搜索"},
				Buttons: []env.Btn{{Label: "暂停"}},
				Primary: &env.Btn{Label: "导入"},
				Left:    func() { env.Segment(c, []string{"列表", "拓扑"}, 0, nil) },
				Right:   func() { env.Button(c, env.Btn{Label: "排序", OnClick: func() { right++ }}) },
			})
		})
	}), 900, 300)
	for _, s := range []string{"暂停", "导入", "拓扑", "排序"} {
		if err := tt.Click(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	if right != 1 {
		t.Errorf("排序 clicked %d times", right)
	}
}

// TestRowButtonsWrap: two buttons at the end of a settings row or of a
// banner on a phone go under each other where they do not fit side by side.
func TestRowButtonsWrap(t *testing.T) {
	kit := view.NewKit()
	labels := []string{"Copy Report", "Open Settings"}
	buttons := func(c *ui.Context) {
		for _, l := range labels {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: l})
		}
	}
	for _, scale := range []float32{1, 2} {
		for _, window := range []int{360, 430} {
			for _, in := range []string{"row", "banner"} {
				var pad float32
				tt := ui.NewTesterWith(envtest.Themed(env.FormPhone, func(c *ui.Context) {
					pad = env.Sizes(c).PagePad
					ui.Column(c).Padding(pad).Children(func() {
						if in == "banner" {
							kit.Banner(c, "warn", "The system proxy points elsewhere.", func() { buttons(c) })
							return
						}
						kit.Section(c, "DNS", "", func() { kit.Row(c, "Diagnostics", "", func() { buttons(c) }) })
					})
				}), window, 700, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
				tt.Frame()
				var last ui.Rect
				for _, l := range labels {
					a, ok := tt.AccessByRole(ui.RoleButton, l)
					b := a.Bounds
					if !ok || b.X < pad+13.9 || b.X+b.W > float32(window)-pad-13.9 {
						t.Errorf("%s, %d wide, text ×%v: %q is at %+v (%v)", in, window, scale, l, b, ok)
					}
					// Stacked in a banner the last one is on top.
					if b.Y < last.Y+last.H && last.Y < b.Y+b.H && b.X < last.X+last.W && last.X < b.X+b.W {
						t.Errorf("%s, %d wide, text ×%v: %q is over the other button", in, window, scale, l)
					}
					last = b
				}
			}
		}
	}
}
