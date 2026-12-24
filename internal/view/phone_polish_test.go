package view

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// shownText is the first element of the window that shows text, nil for none.
func shownText(tt *ui.Tester, text string) *laidOut {
	for _, e := range layoutOf(tt) {
		if e.text == text {
			return e
		}
	}
	return nil
}

// TestPhoneStatsSearch: 统计's search, tapped, goes to the top of the page
// under the ranges and stays there as the keyboard comes, as what it finds
// gets few or none, and as it is left; what it finds shows over the keyboard.
// Scrolled back, the page ends where its rows do.
func TestPhoneStatsSearch(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		s.navigate(env.Stats, "")
		settlePhone(tt)
		field := func() ui.Rect {
			t.Helper()
			for _, a := range tt.AccessAll() {
				if a.Search {
					return a.Bounds
				}
			}
			t.Fatalf("no search: %q", tt.Texts())
			return ui.Rect{}
		}
		tapAt(tt, field())
		settlePhone(tt)
		ranges, _ := tt.AccessByRole(ui.RoleRadioGroup, i18n.T("时间范围"))
		top := field().Y
		if gap := top - ranges.Bounds.Y - ranges.Bounds.H; gap < 0 || gap > 30 {
			t.Fatalf("the search is %v under the ranges", gap)
		}
		const keys = 336
		stays := func(when string) {
			t.Helper()
			settlePhone(tt)
			if y := field().Y; math.Abs(float64(y-top)) > 0.5 {
				t.Errorf("%s: the search went from %v to %v", when, top, y)
			}
		}
		tt.SetInsets(47, 0, keys, 0)
		stays("with the keyboard")
		tt.Type("192")
		stays("with some rows")
		if r := shownText(tt, "192.168.1.8"); r == nil || r.box.Y+r.box.H > 844-keys || r.box.Y < top {
			t.Errorf("what it finds is at %v", r)
		}
		tt.Type("zz")
		stays("with none")
		if r := shownText(tt, i18n.Tf("没有匹配“%s”的项目", "192zz")); r == nil || r.box.Y+r.box.H > 844-keys {
			t.Errorf("that it finds none is at %v", r)
		}
		for range 2 {
			tt.Key(0, ui.KeyBackspace)
		}
		tt.Scroll(195, 300, 0, 500)
		stays("scrolled down over the keyboard")
		tt.SetInsets(47, 0, 34, 0)
		tapAt(tt, ui.Rect{X: 200, Y: 72, W: 2, H: 2}) // the title bar
		stays("left")
		for _, a := range tt.AccessAll() {
			if a.Search && a.Focused {
				t.Fatal("the field still has the focus")
			}
		}
		end := func() float32 { r := shownText(tt, "192.168.1.8"); return r.box.Y + r.box.H }
		tt.Scroll(195, 400, 0, 500)
		stays("scrolled down, where nothing is")
		tt.Scroll(195, 400, 0, -120)
		settlePhone(tt)
		if y := field().Y; math.Abs(float64(y-top-120)) > 0.5 {
			t.Errorf("scrolled up by 120 the search went from %v to %v", top, y)
		}
		tt.Scroll(195, 400, 0, -2000)
		settlePhone(tt)
		tt.Scroll(195, 400, 0, 4000)
		settlePhone(tt)
		bar, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
		if e := end(); e > bar.Bounds.Y || e < bar.Bounds.Y-150 {
			t.Errorf("at the page's end its last row ends at %v, the bar starts at %v", e, bar.Bounds.Y)
		}
	})
}

// TestPhoneStatsSearchLeftComposing: 统计's search, left while Pinyin is
// composed in it, finds what was typed and stays where it is, though that is
// when the rows get few.
func TestPhoneStatsSearchLeftComposing(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, x := range []struct{ typed, finds string }{{"go\u2006o", "google.com"}, {"zz\u2006z", i18n.Tf("没有匹配“%s”的项目", "zzz")}} {
			_, s, tt := newPhoneSketch(t)
			s.navigate(env.Stats, "")
			settlePhone(tt)
			click(t, tt, i18n.T("域名"))
			settlePhone(tt)
			field := func() (f ui.AccessInfo) {
				t.Helper()
				for _, a := range tt.AccessAll() {
					if a.Search {
						return a
					}
				}
				t.Fatalf("no search: %q", tt.Texts())
				return f
			}
			tapAt(tt, field().Bounds)
			tt.SetInsets(47, 0, 336, 0)
			settlePhone(tt)
			top := field().Bounds.Y
			tt.Compose(x.typed, 4)
			settlePhone(tt)
			if y := field().Bounds.Y; y != top || !field().Focused {
				t.Fatalf("composing, the search went from %v to %v", top, y)
			}
			tt.FingerDown(200, 72) // the title bar
			tt.SetInsets(47, 0, 34, 0)
			tt.FingerUp(200, 72)
			settlePhone(tt)
			if f := field(); f.Focused || math.Abs(float64(f.Bounds.Y-top)) > 0.5 {
				t.Errorf("%q: left, the search went from %v to %v", x.typed, top, f.Bounds.Y)
			}
			if r := shownText(tt, x.finds); r == nil || r.box.Y < top {
				t.Errorf("%q: %q is at %v", x.typed, x.finds, r)
			}
		}
	})
}

// TestPhoneToastSideways: on a phone on its side a notification lies between
// the camera and the corners, as wide as the page's content and the bar.
// Upright it stays 12 from the sides.
func TestPhoneToastSideways(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, x := range []struct {
		look                       mobile.Look
		w, h                       int
		top, right, down, left     float32
		wantX, wantW, wantBarSides float32
	}{
		{mobile.Cupertino, 844, 390, 0, 59, 21, 59, 75, 844 - 2*75, 0},
		{mobile.Material, 780, 360, 24, 48, 0, 40, 56, 780 - 56 - 64, 0},
		{mobile.Cupertino, 390, 844, 47, 0, 34, 0, 12, 390 - 24, 4},
	} {
		mobile.SetLook(x.look)
		_, s, tt := newPhoneSketch(t)
		tt.SetInsets(x.top, x.right, x.down, x.left)
		tt.SetSize(x.w, x.h)
		s.navigate(env.Subs, "")
		showNote(s, tt, env.Note{Title: "已删除"})
		text := shownText(tt, "已删除")
		if text == nil {
			t.Fatalf("no notification: %q", tt.Texts())
		}
		toast := text.outer
		for toast.fill.A == 0 {
			toast = toast.outer
		}
		if b := toast.box; b.X != x.wantX || b.W != x.wantW {
			t.Errorf("%dx%d: the notification is at %+v, want from %v, %v wide", x.w, x.h, b, x.wantX, x.wantW)
		}
		bar, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
		if x.look == mobile.Cupertino && bar.Bounds.X != x.wantX+x.wantBarSides {
			t.Errorf("%dx%d: the bar starts at %v", x.w, x.h, bar.Bounds.X)
		}
	}
}

// TestPhonePageTops: the first block of every page, and of what it pushes,
// starts as far under the title.
func TestPhonePageTops(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		check := func(name string) {
			t.Helper()
			settlePhone(tt)
			title, ok := tt.AccessByRole(ui.RoleHeading, s.phoneTitle())
			if !ok {
				t.Fatalf("%s: no title: %q", name, tt.Texts())
			}
			// The status bar, and the bar, as high as its buttons or a line of
			// its title, with its own room above and below.
			size := float32(32)
			if s.phonePushed() {
				size = phonePushedTitle
			}
			want := 47 + 4 + max(44, linesHeight(t, s.phoneTitle(), size, 1000)) + 12
			first := &laidOut{box: ui.Rect{Y: 844}} // each has a ground of its own
			for _, e := range layoutOf(tt) {
				if e.box.Y < e.top-0.5 {
					continue // scrolled out of its list, as 日志 opens at its end
				}
				if e.fill.A > 0 && e.box.Y > title.Bounds.Y+title.Bounds.H && e.box.Y < first.box.Y {
					first = e
				}
			}
			if math.Abs(float64(first.box.Y-want)) > 0.5 {
				t.Errorf("%s starts at %v, want %v: %v", name, first.box.Y, want, first)
			}
		}
		for _, p := range append(phonePages, env.Settings) {
			if p == env.Aggregate {
				continue // there is none: its middle says so
			}
			s.navigate(p, "")
			check(string(p))
			if p == env.Logs { // wherever its lines are under what is above them
				for range 30 {
					tt.Scroll(195, 500, 0, -8)
					check("logs, scrolled")
				}
			}
		}
		s.phoneShowHub()
		check("more")
		for name, open := range map[string]func(){
			"conns detail": func() {
				s.navigate(env.Conns, "")
				settlePhone(tt)
				for _, txt := range tt.Texts() {
					if strings.HasSuffix(txt, ":443") {
						click(t, tt, txt)
						return
					}
				}
			},
			"probe exits":     func() { s.navigate(env.Probe, ""); settlePhone(tt); click(t, tt, i18n.T("出口")) },
			"aggregate":       func() { s.navigate(env.Aggregate, "new") },
			"settings choice": func() { s.navigate(env.Settings, "kernel"); settlePhone(tt); click(t, tt, i18n.T("日志级别")) },
		} {
			open()
			settlePhone(tt)
			if _, ok := s.phoneSub(); !ok {
				t.Errorf("%s: nothing pushed", name)
				continue
			}
			check(name)
			s.phoneBack()
			settlePhone(tt)
		}
	})
}

// longConnsAPI is the fake with connections of long names and of long ago.
type longConnsAPI struct {
	*fake.Fake
	process string
	node    string
}

func (a longConnsAPI) Connections() []model.Connection {
	conns := a.Fake.Connections()
	for i := range conns {
		conns[i].Process, conns[i].ProcessPath, conns[i].Download = a.process, "", 333_300_000
		conns[i].Chains = []string{"节点选择", a.node}
	}
	return conns
}

// TestPhoneConnsSecondLine: a connection's traffic shows whole on its row's
// second line, and its duration whole or not at all: the process is what is
// cut short.
func TestPhoneConnsSecondLine(t *testing.T) {
	for _, x := range []struct {
		process, node string
		w             int
		times         bool // the duration has room
	}{
		{"git", "东京 03", 360, true},
		{"Google Chrome Helper", "东京 03", 390, true},
		{"Google Chrome Helper", "香港 IEPL 专线 01", 360, false},
		{"Google Chrome Helper", "🇭🇰 香港 IEPL 专线 01 · 流媒体解锁 x2.0", 360, false},
	} {
		t.Run(fmt.Sprintf("%s-%s-%d", x.process, x.node, x.w), func(t *testing.T) {
			s := New(longConnsAPI{fake.NewInstant(), x.process, x.node}, Options{Mobile: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, x.w, 780)
			s.navigate(env.Conns, "")
			settlePhone(tt)
			down, n := env.FmtBytes(333_300_000), 0
			for _, e := range layoutOf(tt) {
				if !strings.Contains(e.text, down) {
					continue
				}
				n++
				if e.cut || e.control == nil || !holds(e.control.box, e.box) {
					t.Errorf("%v is cut", e)
				}
				if times := strings.HasPrefix(e.text, " · "+down+" · "); times != x.times {
					t.Errorf("%q has the duration: %v, want %v", e.text, times, x.times)
				}
			}
			if n == 0 {
				t.Fatalf("no traffic: %q", tt.Texts())
			}
		})
	}
}

// TestPhoneConnDetailHost: a connection's detail has its host in the title and
// as 目标地址 only, there whole, and names the protocol among the rest.
func TestPhoneConnDetailHost(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	tt.SetSize(390, 2000) // for its row, wherever the order has it
	s.navigate(env.Conns, "")
	settlePhone(tt)
	const host = "rr3---sn-i3b7kn7s.googlevideo.com:443"
	click(t, tt, host)
	settlePhone(tt)
	n := 0
	for _, e := range layoutOf(tt) {
		if e.text != host {
			continue
		}
		if n++; n == 2 && (e.cut || e.box.X+e.box.W > 390-32) {
			t.Errorf("目标地址 does not show whole: %v", e)
		}
	}
	if n != 2 || !tt.HasText(i18n.T("协议")) || !tt.HasText(i18n.T("目标地址")) {
		t.Errorf("the host shows %d times: %q", n, tt.Texts())
	}
}

// TestPhoneClosedConnDetail: a closed connection's detail has when it closed
// after how long it lasted, not with its protocol.
func TestPhoneClosedConnDetail(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	cn := api.Connections()[0]
	if err := api.CloseConnection(cn.ID); err != nil {
		t.Fatal(err)
	}
	s.navigate(env.Conns, "")
	settlePhone(tt)
	click(t, tt, i18n.Tf("已关闭 %d", 1))
	settlePhone(tt)
	click(t, tt, cn.Host)
	settlePhone(tt)
	texts := tt.Texts()
	after := func(name string) string {
		t.Helper()
		i := slices.Index(texts, name)
		if i < 0 || i+1 == len(texts) {
			t.Fatalf("no %s: %q", name, texts)
		}
		return texts[i+1]
	}
	closed, _, _ := strings.Cut(i18n.T(" · 已关闭 %s"), "%s")
	if v := after(i18n.T("协议")); v != strings.ToUpper(cn.Network)+" · "+cn.Type {
		t.Errorf("the protocol is %q", v)
	}
	if v := after(i18n.T("时长")); !strings.Contains(v, closed) || strings.HasPrefix(v, closed) {
		t.Errorf("the duration is %q", v)
	}
}

// TestPhoneRevealWholeRow: a row that a search of the settings leads to is
// highlighted from one end of its card to the other, under its chevron too,
// also where its value is under its name.
func TestPhoneRevealWholeRow(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, label := range []string{"日志级别", "ASN 数据库", "GEOIP 规则使用"} {
			_, s, tt := newPhoneSketch(t)
			label = i18n.T(label)
			s.navigate(env.Settings, "kernel#"+label)
			tt.Frame()
			name := shownText(tt, label)
			if name == nil || name.control == nil {
				t.Fatalf("no row %q: %q", label, tt.Texts())
			}
			row := name.control
			soft := env.TokensFor(false, false).AccentSoft
			if row.fill != soft || row.box.W != 390-2*env.PhoneGap {
				t.Errorf("%q: the row %+v has the ground %v, want %v", label, row.box, row.fill, soft)
			}
			for _, e := range layoutOf(tt) {
				if e.control == row && e.fill.A > 0 && e.fill != soft {
					t.Errorf("%q: %+v has another ground, %v", label, e.box, e.fill)
				}
			}
		}
	})
}

// TestPhoneEnglishNarrow: on a phone 360 wide the title Connections shows
// whole, no smaller than a pushed page's, and so does 规则's choice, unscrolled.
func TestPhoneEnglishNarrow(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newPhoneSketch(t)
		set := api.Settings()
		set.Language = i18n.EN
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.SetSize(360, 780)
		s.navigate(env.Conns, "")
		settlePhone(tt)
		if e := shownText(tt, "Connections"); e == nil || e.cut || e.size < phonePushedTitle || e.box.W < lineWidth(t, "Connections", e.size, 700)-1 {
			t.Errorf("the title is %v, of size %v", e, e.size)
		}
		s.navigate(env.Rules, "")
		settlePhone(tt)
		for _, name := range []string{"All", "Custom", "Subs", "Rule Sets"} {
			e := shownText(tt, name)
			if e == nil || e.cut {
				t.Fatalf("%q is %v", name, e)
			}
		}
		if e := shownText(tt, "Rule Sets"); e.scrolls {
			t.Error("the choice scrolls")
		}
	})
}

// TestStatsFiguresLineUp: the shares of 统计's rows are one column at the end,
// and so are the traffic and the requests before them, however long each is.
func TestStatsFiguresLineUp(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{360, 390, 744, 820, 1180} {
			t.Run(fmt.Sprintf("%s-%d", lang, w), func(t *testing.T) {
				i18n.SetLang(lang)
				_, s, tt := newTabletSketch(t, w, 2400)
				s.navigate(env.Stats, "")
				settleFrames(tt)
				clickSegment("规则")(t, nil, s, tt)
				settleFrames(tt)
				ends := map[int]map[float32]int{} // the column, from the end, to where its rows end
				widths := map[float32]bool{}
				var rows [][]*laidOut
				var at *laidOut
				for _, e := range layoutOf(tt) {
					if e.outer == nil || e.text == "" {
						continue
					}
					if e.outer != at {
						at, rows = e.outer, append(rows, nil)
					}
					rows[len(rows)-1] = append(rows[len(rows)-1], e)
				}
				n := 0
				for _, r := range rows {
					last := r[len(r)-1]
					if len(r) < 2 || !strings.HasSuffix(last.text, "%") || !strings.HasSuffix(r[len(r)-2].text, "B") {
						continue // the chart's legend, not a row's figures
					}
					n++
					widths[last.box.W] = true
					for i := range r {
						e := r[len(r)-1-i]
						if ends[i] == nil {
							ends[i] = map[float32]int{}
						}
						ends[i][float32(math.Round(float64(e.box.X+e.box.W)))]++
						if e.cut {
							t.Errorf("%v is cut", e)
						}
					}
				}
				want := 3
				if w < 744 {
					want = 2 // a phone shows no requests
				}
				if n < 4 || len(ends) != want || len(widths) != 1 {
					t.Fatalf("%d rows of the columns %v, shares %v wide", n, ends, widths)
				}
				for i, at := range ends {
					if len(at) != 1 {
						t.Errorf("column %d from the end ends at %v", i, at)
					}
				}
			})
		}
	}
}

// TestWelcomeFirstFrame: the screen before the first subscription shows in the
// middle of the page as soon as it shows, not at its top first.
func TestWelcomeFirstFrame(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		api := fake.NewInstant()
		api.ClearSubscriptions()
		s := New(api, Options{Mobile: true, Sync: true})
		t.Cleanup(s.Close)
		var tt *ui.Tester
		var at []float32 // where its title is, in each frame it is painted in
		view := func(c *ui.Context) {
			s.View(c)
			ui.Box(c).Absolute().Size(1, 1).Draw(func(*ui.Painter, ui.Rect) {
				if tt == nil {
					return
				}
				for _, e := range layoutOf(tt) {
					if e.text == i18n.T("导入订阅") && !e.clear {
						at = append(at, e.box.Y)
					}
				}
			})
		}
		shown := false
		tt = ui.NewTester(func(c *ui.Context) {
			if shown {
				view(c)
			}
		}, 390, 844)
		shown = true
		tt.Frame()
		settlePhone(tt)
		if len(at) == 0 {
			t.Fatalf("never shown: %q", tt.Texts())
		}
		for _, y := range at {
			if y != at[len(at)-1] || y < 200 {
				t.Fatalf("the title is at %v, frame after frame", at)
			}
		}
	})
}
