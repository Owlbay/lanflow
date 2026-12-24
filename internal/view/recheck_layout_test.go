package view

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestCaptureAddressTip: the pointer at rest on a host or a path of 抓包 shows
// the whole address, what is secret in it masked.
func TestCaptureAddressTip(t *testing.T) {
	_, s, tt := newTest(t)
	s.navigate(env.Capture, "")
	settlePhone(tt)
	const whole = "login.example.com/oauth/token" // a row is named so, too
	times := func() (n int) {
		for _, text := range tt.Texts() {
			if text == whole {
				n++
			}
		}
		return n
	}
	rows := times()
	for _, at := range []string{"login.example.com", "/oauth/token"} {
		r, ok := tt.Find(at)
		if !ok {
			t.Fatalf("no %q: %q", at, tt.Texts())
		}
		tt.Move(r.X+min(r.W/2, 10), r.Y+r.H/2)
		pass(tt, 2*time.Second)
		if times() <= rows {
			t.Errorf("on %q no tip: %q", at, tt.Texts())
		}
		tt.Move(1, 1)
		pass(tt, 2*time.Second)
		if times() != rows {
			t.Errorf("the tip of %q stays", at)
		}
	}
	const masked = "/user?access_token=abcd…(16 B)"
	r, ok := tt.Find(masked)
	if !ok {
		t.Fatalf("no %q: %q", masked, tt.Texts())
	}
	named := len(tt.Texts())
	tt.Move(r.X+10, r.Y+r.H/2)
	pass(tt, 2*time.Second)
	if len(tt.Texts()) <= named {
		t.Errorf("on %q no tip: %q", masked, tt.Texts())
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "abcdef0123456789") {
			t.Errorf("a token shows: %q", text)
		}
	}
}

// TestEnglishTabletWhole: a tablet says whole what kind a subscription is, and
// what the buttons of a connection's detail do.
func TestEnglishTabletWhole(t *testing.T) {
	inEnglish(t)
	for _, sz := range []snapWindow{{"1180", 1180, 820}, {"820", 820, 1180}, {"744", 744, 1133}} {
		t.Run(sz.name, func(t *testing.T) {
			api, s, tt := newTabletSketch(t, sz.w, sz.h)
			speak(t, api, i18n.EN)
			aggregateSaved(t, api, s, tt)
			s.navigate(env.Subs, "")
			settlePhone(tt)
			if e := shownText(tt, "Aggregate"); e == nil || e.cut {
				t.Errorf("the kind is %v: %q", e, tt.Texts())
			}
			openConnDetail(t, s, tt, sz.w, sz.h)
			for _, name := range []string{"Route This Domain…", "Route This App…"} {
				if e := shownText(tt, name); e == nil || e.cut || e.box.W < lineWidth(t, name, 15, 500)-1 {
					t.Errorf("%q is %v", name, e)
				}
			}
		})
	}
}

// TestNewAggregateSaves: the button that stores a new aggregate says so, and
// not that it reads the sources in.
func TestNewAggregateSaves(t *testing.T) {
	onPhones(t, func(t *testing.T, _ float32, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.navigate(env.Aggregate, "new")
		settlePhone(tt)
		if a, ok := tt.AccessByRole(ui.RoleButton, "Save"); !ok {
			t.Errorf("no Save: %+v, %q", a, tt.Texts())
		}
	})
}

// TestWidePageTops: the first block of 概览 starts as far under the header as
// those of the other pages, and on a tablet 1180 wide the cards of 设置 end
// where the header does.
func TestWidePageTops(t *testing.T) {
	const minBlock = 100 // no icon or dot is as wide
	for _, sz := range []struct {
		w, h   int
		tablet bool
		top    float32
	}{{DefaultWidth, DefaultHeight, false, 68}, {MinWidth, MinHeight, false, 68}, {1376, 1032, true, 104}, {1210, 834, true, 104}, {1180, 820, true, 104}, {820, 1180, true, 104}, {744, 1133, true, 104}} {
		_, s, tt := newSketch(t)
		tt.SetSize(sz.w, sz.h)
		if sz.tablet {
			_, s, tt = newTabletSketch(t, sz.w, sz.h)
		}
		for _, p := range []env.Page{env.Overview, env.Proxies, env.Subs, env.Conns, env.Rules, env.Net, env.Stats, env.Settings} {
			s.navigate(p, "")
			settlePhone(tt)
			top, end := float32(sz.h), float32(0)
			for _, e := range layoutOf(tt) {
				if e.fill.A > 0 && e.box.X > 90 && e.box.Y > 60 && e.box.W > minBlock { // beside the navigation, under the header
					top, end = min(top, e.box.Y), max(end, e.box.X+e.box.W)
				}
			}
			// The header is as high as its controls, or as a line of its title
			// in a font with higher lines.
			control, title := float32(32), float32(24)
			if sz.tablet {
				control, title = 44, 28
			}
			want := sz.top + max(0, linesHeight(t, env.Title(p), title, 1000)-control)
			if math.Abs(float64(top-want)) > 0.01 {
				t.Errorf("%d×%d: %s starts at %v, want %v", sz.w, sz.h, p, top, want)
			}
			if sz.w > 1210 { // wider than a tablet of 11 inches, 设置 keeps a readable width
				if p == env.Settings && end > 1210-24+1 {
					t.Errorf("%d×%d: the cards of 设置 end at %v", sz.w, sz.h, end)
				}
				continue
			}
			if want := float32(sz.w - 24); p == env.Settings && sz.tablet && math.Abs(float64(end-want)) > 0.5 {
				t.Errorf("%d×%d: the cards of 设置 end at %v, want %v", sz.w, sz.h, end, want)
			}
		}
	}
}

// TestPhoneRowOneLine: on a phone 360 wide a setting's value stands beside its
// label where both have room, and under it where they have not.
func TestPhoneRowOneLine(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	_, s, tt := newPhoneSketch(t)
	tt.SetSize(360, 1600)
	s.navigate(env.Settings, "kernel")
	settlePhone(tt)
	for _, row := range []struct {
		label, value string
		beside       bool
	}{{"GeoSite 数据库", "geosite.dat", true}, {"MMDB 数据库", "geoip.metadb", true}, {"ASN 数据库", "GeoLite2-ASN.mmdb", false}} {
		l, ok := tt.Find(row.label)
		v, ok2 := tt.Find(row.value)
		if !ok || !ok2 || (math.Abs(float64(l.Y+l.H/2-v.Y-v.H/2)) < 1) != row.beside {
			t.Errorf("%s at %v, %s at %v", row.label, l, row.value, v)
		}
		if l.W < lineWidth(t, row.label, 17, 500)-1 {
			t.Errorf("%s is squeezed: %v", row.label, l)
		}
	}
}

// TestPhoneSplitLinesUp: the speeds of 代理 and 直连 on a phone's 概览 end at the
// same places, each way.
func TestPhoneSplitLinesUp(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newPhoneSketch(t)
		tt.SetSize(360, 4000)
		st := model.Status{ProxyUp: 9 << 10, ProxyDown: 860 << 10, DirectUp: 1011 << 10, DirectDown: 6 << 20}
		s.navigate(env.Overview, "")
		s.api = coreStateAPI{api, func(now *model.Status) {
			now.ProxyUp, now.ProxyDown, now.DirectUp, now.DirectDown = st.ProxyUp, st.ProxyDown, st.DirectUp, st.DirectDown
		}}
		s.env.API = s.api
		tt.Frame()
		for _, way := range [][2]string{
			{"↓ " + env.FmtSpeed(st.ProxyDown), "↓ " + env.FmtSpeed(st.DirectDown)},
			{"↑ " + env.FmtSpeed(st.ProxyUp), "↑ " + env.FmtSpeed(st.DirectUp)},
		} {
			a, ok := tt.Find(way[0])
			b, ok2 := tt.Find(way[1])
			if !ok || !ok2 || math.Abs(float64(a.X+a.W-b.X-b.W)) > 0.5 || a.Y == b.Y {
				t.Errorf("%q at %v, %q at %v: %q", way[0], a, way[1], b, tt.Texts())
			}
		}
	})
}

// TestPhoneDNSLinkStartsLine: 更改 under the DNS in effect starts where the
// line above it does.
func TestPhoneDNSLinkStartsLine(t *testing.T) {
	onPhones(t, func(t *testing.T, w float32, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.navigate(env.Net, "")
		settlePhone(tt)
		click(t, tt, i18n.T("DNS 查询"))
		settlePhone(tt)
		line := func() (head, link *laidOut, under bool) {
			t.Helper()
			head, link = shownText(tt, "Current DNS"), shownText(tt, "Change")
			if head == nil || link == nil {
				t.Fatalf("no line: %q", tt.Texts())
			}
			return head, link, link.box.Y > head.box.Y+head.box.H
		}
		head, link, under := line()
		if w == 390 {
			if under {
				t.Errorf("Current DNS at %v, Change at %v", head, link)
			}
			return
		}
		// At 360 it goes under, or in a narrower font where the screen is a
		// little narrower still; until then it is whole beside the DNS.
		for at := int(w); !under && at > 280; {
			if link.cut || link.box.X+link.box.W-12 > float32(at)-16-4+0.01 {
				t.Errorf("%d wide: Change at %v", at, link)
			}
			at -= 4
			tt.SetSize(at, 780)
			settlePhone(tt)
			head, link, under = line()
		}
		if d := link.box.X + 12 - head.box.X; !under || d < -0.01 || d > 0.01 { // 12: around it, for a finger
			t.Errorf("Current DNS at %v, Change at %v", head, link)
		}
	})
}

// TestHostsSnapshot: the steps before the snapshot of the hosts dialog, which
// fail where it does not open.
func TestHostsSnapshot(t *testing.T) {
	i := slices.IndexFunc(settingsSnapshots, func(sh snapshot) bool { return sh.name == "dialog-hosts" })
	sh := settingsSnapshots[i]
	for _, sz := range []snapWindow{{"desktop", DefaultWidth, DefaultHeight}, {"tablet", 1180, 820}, {"tablet-portrait", 820, 1180}} {
		api, s, tt := newTest(t)
		if sz.name != "desktop" {
			api, s, tt = newTabletTest(t, sz.w, sz.h)
		}
		s.navigate(sh.page, sh.arg)
		tt.Frame()
		sh.prep(t, api, s, tt)
	}
}

// TestPhoneJumpTitle: a jump from the search of 设置 ends where the title is
// whole or the small one shows, with the keyboard going meanwhile or not; the
// finger leaves the page wherever it likes, also on the way of the jump.
func TestPhoneJumpTitle(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		between := func(y float32) bool { return y > 0 && y < env.LargeTitleHeight }
		// The least height of a window that has all of the page in view.
		_, s, tt := newPhoneSketch(t)
		tt.SetSize(390, 820)
		s.navigate(env.Settings, "kernel")
		settlePhone(tt)
		whole := 820 + int(s.phoneScroll(env.Settings).MaxY)
		for _, x := range []struct {
			keys     float32
			from, to int // the window's heights
		}{{0, whole - 430, whole - 330}, {500, whole - 90, whole}} { // on the way there the end of the page comes near its start
			met := 0
			for h := x.from; h <= x.to; h += 10 {
				_, s, tt := newPhoneSketch(t)
				tt.SetSize(390, h)
				s.navigate(env.Settings, "")
				settlePhone(tt)
				tt.SetInsets(47, 0, max(34, x.keys), 0)
				settlePhone(tt)
				s.navigate(env.Settings, "kernel#"+i18n.T("MMDB 数据库"))
				tt.Frame()
				pass(tt, 200*time.Millisecond)
				tt.SetInsets(47, 0, 34, 0)
				y := s.phoneScroll(env.Settings)
				seen := false
				for range 40 {
					pass(tt, 50*time.Millisecond)
					seen = seen || between(y.Y)
				}
				if seen {
					met++
				}
				if between(y.Y) {
					t.Errorf("%d high, keyboard %v: the page rests at %v of %v", h, x.keys, y.Y, y.MaxY)
				}
			}
			if met == 0 {
				t.Errorf("keyboard %v: no jump came past the title: nothing is tested", x.keys)
			}
		}

		_, s, tt = newPhoneSketch(t)
		tt.SetSize(390, 600)
		s.navigate(env.Settings, "kernel#"+i18n.T("MMDB 数据库"))
		tt.Frame()
		pass(tt, 50*time.Millisecond)
		tt.FingerDown(195, 300)
		y := s.phoneScroll(env.Settings)
		y.Y = 0
		tt.Frame()
		for _, to := range []float32{295, 290, 284, 280, 275} {
			tt.FingerMove(195, to)
			pass(tt, 100*time.Millisecond)
		}
		pass(tt, time.Second)
		tt.FingerUp(195, 275)
		settlePhone(tt)
		settlePhone(tt)
		if !between(y.Y) {
			t.Errorf("scrolled by a finger, the page went on to %v", y.Y)
		}
	})
}
