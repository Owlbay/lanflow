package view

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneStatsProbeOnScreen: the buttons of 统计 and 检测 stay on a
// phone's screen.
func TestPhoneStatsProbeOnScreen(t *testing.T) { mobileLooks(t, testPhoneStatsProbeOnScreen) }

func testPhoneStatsProbeOnScreen(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	for p, texts := range map[env.Page][]string{env.Probe: {"开始检测"}, env.Stats: {"导出…", "更多"}} {
		s.navigate(p, "")
		tt.Frame()
		for _, text := range texts {
			r, ok := tt.Find(i18n.T(text))
			if a, found := tt.AccessByRole(ui.RoleMenuButton, i18n.T(text)); found {
				r, ok = a.Bounds, true
			}
			if !ok {
				t.Fatalf("no %q; texts %q", text, tt.Texts())
			}
			if r.X < 0 || r.X+r.W > 390 {
				t.Errorf("%q runs off the screen: %+v", text, r)
			}
		}
	}
}

// TestPhoneStatsLargeText: at twice the text size the ranges keep their
// words whole and the page does not run off the screen.
func TestPhoneStatsLargeText(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{360, 390} {
			t.Run(fmt.Sprintf("%s-%d", lang, w), func(t *testing.T) {
				i18n.SetLang(lang)
				_, s, tt := newPhoneTest(t)
				tt.SetSize(w, 2400)
				tt.SetPreferences(ui.Preferences{TextScale: 2})
				s.navigate(env.Stats, "")
				settleFrames(tt)
				one, ok := tt.Find(i18n.T("今天"))
				if !ok {
					t.Fatalf("no range: %q", tt.Texts())
				}
				// The ranges scroll sideways: every one is found, shown or not.
				for _, k := range []string{"本周|短", "本月|短", "全部"} {
					if r, ok := tt.Find(i18n.T(k)); !ok {
						t.Errorf("no range %q: %q", i18n.T(k), tt.Texts())
					} else if r.H > one.H+0.5 {
						t.Errorf("%q wraps: %+v beside %+v", i18n.T(k), r, one)
					}
				}
				for _, k := range []string{"下载", "上传", "请求", "设备|数量"} {
					if r, ok := tt.Find(i18n.T(k)); !ok || r.X+r.W > float32(w) {
						t.Errorf("card %q: %v %+v", i18n.T(k), ok, r)
					}
				}
			})
		}
	}
}

// TestStatsDimensionsScroll: with enlarged text the dimensions that do not fit
// scroll sideways, each whole, and the arrow at the end says there are more,
// on a phone and on a tablet.
func TestStatsDimensionsScroll(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	for _, w := range []int{390, 744} {
		_, s, tt := newTabletSketch(t, w, 2400)
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		s.navigate(env.Stats, "")
		settleFrames(tt)
		// arrows are the chevrons at the two ends of the strip.
		arrows := func() (left, right bool, last *laidOut) {
			var strip *laidOut
			for _, e := range layoutOf(tt) {
				switch {
				case e.label == i18n.T("统计维度"):
					strip = e
				case strip == nil:
				case e.text == i18n.T("入站") && last == nil:
					last = e
				case e.box.W == 12 && e.box.Y >= strip.box.Y && e.box.Y < strip.box.Y+strip.box.H:
					left = left || e.box.X == strip.box.X+4
					right = right || e.box.X+e.box.W == strip.box.X+strip.box.W-4
				}
			}
			if strip == nil || last == nil || strip.box.X+strip.box.W > float32(w) {
				t.Fatalf("%d wide: the dimensions %v, the last %v", w, strip, last)
			}
			return left, right, last
		}
		if left, right, last := arrows(); left || !right || !last.scrolls || last.cut {
			t.Errorf("%d wide, at the start: arrows %v %v, the last %v, scrolls %v, cut %v", w, left, right, last, last.scrolls, last.cut)
		}
		f, _ := tt.AccessByRole(ui.RoleRadio, i18n.T("设备"))
		tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
		tt.Key(0, ui.KeyLeft) // round to the last
		settleFrames(tt)
		pass(tt, time.Second)
		tt.Frame()
		if left, right, _ := arrows(); !left || right {
			t.Errorf("%d wide, at the end: arrows %v %v", w, left, right)
		}
	}
}

// TestPhoneStatsLargeTextRows: with enlarged text a row's name and detail
// have the width of the row, not a column of one letter, and the legend's
// shares are whole beside long names.
func TestPhoneStatsLargeTextRows(t *testing.T) {
	share := regexp.MustCompile(`^\d+%$`) // which ones there are changes with the hour
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, scale := range []float32{1.3, 1.5, 2} {
			t.Run(fmt.Sprintf("%s-%v", lang, scale), func(t *testing.T) {
				i18n.SetLang(lang)
				s := New(manyRoutesAPI{fake.NewInstant()}, Options{Mobile: true, Sync: true})
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, 390, 3200)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				s.navigate(env.Stats, "")
				settleFrames(tt)
				// A line is under 1.6 of the caption's 13 points.
				line := 13 * 1.6 * scale
				whole := func(text string, lines float32) {
					t.Helper()
					r, ok := tt.Find(text)
					if !ok || r.W < 60 || r.H < 1 || r.H > lines*line {
						t.Errorf("%q: %v %+v", text, ok, r)
					}
				}
				whole("127.0.0.1", 1.5)
				click(t, tt, i18n.T("进程"))
				settleFrames(tt)
				whole("/Applications/Google Chrome.app", 4)
				bars, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("流量"))
				if !ok {
					t.Fatalf("no chart: %q", tt.Texts())
				}
				shares := 0
				for _, e := range layoutOf(tt) {
					if e.box.Y < bars.Bounds.Y && share.MatchString(e.text) { // the legend's, not the rows'
						// Room for 100%, never cut to "1…".
						if r := e.box; r.W < 13*scale*3-0.5 && r.X < 390 {
							t.Errorf("share %q is cut: %+v", e.text, r)
						}
						shares++
					}
				}
				if shares == 0 {
					t.Fatalf("no shares: %q", tt.Texts())
				}
			})
		}
	}
}

// TestPhoneStatsProcessNames: a program's name is never cut for its path,
// and enlarged text keeps its icon beside it.
func TestPhoneStatsProcessNames(t *testing.T) {
	for _, w := range []int{360, 390} {
		for _, scale := range []float32{1, 1.3, 2} {
			t.Run(fmt.Sprintf("%d-%v", w, scale), func(t *testing.T) {
				_, s, tt := newPhoneSketch(t)
				tt.SetSize(w, 3200)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				s.navigate(env.Stats, "")
				settleFrames(tt)
				click(t, tt, i18n.T("进程"))
				settleFrames(tt)
				for _, name := range []string{"Google Chrome", "Safari", "Spotify", "Telegram"} {
					var full float32
					ui.NewTester(func(c *ui.Context) {
						full, _ = c.MeasureText(0, ui.Span{Text: name, Size: 17 * scale, Weight: 500})
					}, 100, 100).Frame()
					// Find would find the row, labeled the same.
					text, ok := tt.AccessByRole(ui.RoleText, name)
					r := text.Bounds
					if !ok || r.W < full-0.5 {
						t.Errorf("%q: %v %+v, want %v wide", name, ok, r, full)
					}
					row, ok := tt.AccessByRole(ui.RoleGroup, name)
					if !ok {
						t.Fatalf("no row %q", name)
					}
					// The row's padding, then the icon and its gap.
					if dx, dy := r.X-row.Bounds.X, r.Y-row.Bounds.Y; dx < 16+16+10-0.5 || dy > 12+4 {
						t.Errorf("%q is not beside its icon: %+v in %+v", name, r, row.Bounds)
					}
				}
			})
		}
	}
}

// TestPhoneStatsClearBesideToday: the cross that lets go of today's bar is
// beside 按小时查看今天, not under it, however large the text; on its very line
// where the text is enlarged.
func TestPhoneStatsClearBesideToday(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{360, 390} {
			for _, scale := range []float32{1, 1.3, 1.5, 2} {
				t.Run(fmt.Sprintf("%s-%d-%v", lang, w, scale), func(t *testing.T) {
					i18n.SetLang(lang)
					_, s, tt := newPhoneSketch(t)
					tt.SetSize(w, 3200)
					tt.SetPreferences(ui.Preferences{TextScale: scale})
					s.navigate(env.Stats, "")
					settleFrames(tt)
					click(t, tt, i18n.T("本月|短"))
					settleFrames(tt)
					p, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("最近 30 天"))
					if !ok {
						t.Fatalf("no chart: %q", tt.Texts())
					}
					tapAt(tt, ui.Rect{X: p.Bounds.X + p.Bounds.W - 4, Y: p.Bounds.Y, W: 2, H: p.Bounds.H})
					settleFrames(tt)
					today, ok1 := tt.Access(i18n.T("按小时查看今天"))
					cross, ok2 := tt.Access(i18n.T("清除选择"))
					if !ok1 || !ok2 {
						t.Fatalf("today not chosen: %q", tt.Texts())
					}
					a, b := today.Bounds, cross.Bounds
					// At the usual size the link is on the last line of the
					// reading, the cross beside them both.
					off := b.H / 2
					if scale > 1 {
						off = 1
					}
					if d := a.Y + a.H/2 - b.Y - b.H/2; d > off || d < -off || b.X < a.X+a.W || b.X+b.W > float32(w) {
						t.Errorf("the cross %+v is not beside %+v", b, a)
					}
				})
			}
		}
	}
}

// TestPhoneStatsChartStaysPut: holding or tapping a bar, an empty one too,
// does not move the bars from under the finger.
func TestPhoneStatsChartStaysPut(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, scale := range []float32{1, 2} {
			t.Run(fmt.Sprintf("%s-%v", lang, scale), func(t *testing.T) {
				i18n.SetLang(lang)
				s := New(manyRoutesAPI{fake.NewInstant()}, Options{Mobile: true, Sync: true})
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, 390, 3200)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				s.navigate(env.Stats, "")
				settleFrames(tt)
				click(t, tt, i18n.T("本月|短"))
				settleFrames(tt)
				chart := func() ui.Rect {
					a, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("最近 30 天"))
					if !ok {
						t.Fatalf("no chart: %q", tt.Texts())
					}
					return a.Bounds
				}
				// The readings laid out, the one holding the place included.
				readings := func() (n int) {
					for _, x := range tt.Texts() {
						if strings.Contains(x, "↓") {
							n++
						}
					}
					return n
				}
				p, none := chart(), readings()
				for _, x := range []float32{p.X + 2, p.X + p.W - 2} {
					for _, y := range []float32{p.Y + 3, p.Y + p.H - 3} {
						tt.FingerDown(x, y)
						settleFrames(tt)
						if readings() != none+1 {
							t.Errorf("holding %v,%v reads nothing: %q", x, y, tt.Texts())
						}
						if now := chart(); now != p {
							t.Errorf("holding %v,%v moved the bars from %+v to %+v", x, y, p, now)
						}
						tt.FingerUp(x, y)
						settleFrames(tt)
						if now := chart(); now != p {
							t.Errorf("tapping %v,%v moved the bars from %+v to %+v", x, y, p, now)
						}
					}
				}
			})
		}
	}
}

// TestStatsResetAsksWithCancel: 重置统计 asks first, and Enter there is
// 取消.
func TestStatsResetAsksWithCancel(t *testing.T) {
	api := fake.NewInstant()
	s := New(api, Options{Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.navigate(env.Stats, "")
	settleFrames(tt)
	click(t, tt, i18n.T("更多"))
	settleFrames(tt)
	click(t, tt, i18n.T("重置统计"))
	settleFrames(tt)
	if !tt.HasText(i18n.T("重置统计？")) {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	settleFrames(tt)
	if tt.HasText(i18n.T("重置统计？")) {
		t.Fatal("Enter left the confirmation open")
	}
	if tot := api.TrafficStats(model.StatsToday).Totals; tot.Upload+tot.Download == 0 {
		t.Error("Enter reset the statistics")
	}
}

// TestPhoneStatsRowFigures: on a 360 wide phone the figures of a row of 进程
// that has no room for them beside its name end at the row's end.
func TestPhoneStatsRowFigures(t *testing.T) {
	for _, order := range []string{"按上传排序", "按最近活动排序"} {
		_, s, tt := newPhoneSketch(t)
		tt.SetSize(360, 2400)
		s.navigate(env.Stats, "")
		settleFrames(tt)
		click(t, tt, i18n.T("更多"))
		settleFrames(tt)
		click(t, tt, i18n.T(order))
		settleFrames(tt)
		click(t, tt, i18n.T("进程"))
		settleFrames(tt)
		rows, list := 0, float32(0)
		for _, r := range tt.AccessAll() { // the legend over the list has shares too
			if r.Role == ui.RoleGroup && r.Name == "Google Chrome" {
				list = r.Bounds.Y
			}
		}
		for _, a := range tt.AccessAll() {
			if !strings.HasSuffix(a.Name, "%") || a.Bounds.H == 0 || a.Bounds.Y < list {
				continue
			}
			rows++
			if end := a.Bounds.X + a.Bounds.W; end < 360-16-20-1 || end > 360-16-16+1 {
				t.Errorf("%s: %q ends at %v: %+v", order, a.Name, end, a.Bounds)
			}
		}
		if rows < 3 {
			t.Fatalf("%s: %d shares: %q", order, rows, tt.Texts())
		}
	}
}
