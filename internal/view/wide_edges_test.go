package view

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// cardAt reports whether the frame has a light card's ground, or text, anywhere
// from x0 to x1 at the height y.
func cardAt(img image.Image, x0, x1, y int) bool {
	for x := x0; x < x1; x++ {
		if v := color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y; v == 255 || v < 150 {
			return true
		}
	}
	return false
}

// TestPagesRunToTheEdge: what scrolls reaches the window's bottom edge, on a
// tablet under the home indicator; its end comes out from under that. A table,
// which scrolls inside its card, ends above.
func TestPagesRunToTheEdge(t *testing.T) {
	type at struct {
		page     env.Page
		arg, tab string
	}
	scrolling := []at{{env.Net, "", ""}, {env.Probe, "", ""}, {env.Settings, "advanced", ""}}
	check := func(t *testing.T, w, h, nav int, open func() (*fake.Fake, *Shell, *ui.Tester), pages []at) {
		for _, p := range pages {
			_, s, tt := open()
			s.navigate(p.page, p.arg)
			settlePhone(tt)
			if p.tab != "" {
				if err := tt.Click(p.tab); err != nil {
					t.Fatal(err)
				}
				settlePhone(tt)
			}
			// A gap between two cards may be at the edge, or one beside a title:
			// look where they are elsewhere too.
			reaches := cardAt(tt.Image(), nav, w-16, h-1)
			for range 4 {
				if reaches {
					break
				}
				tt.Scroll(float32(w)-200, float32(h)/2, 0, 25)
				settlePhone(tt)
				reaches = cardAt(tt.Image(), nav, w-16, h-1)
			}
			if !reaches {
				t.Errorf("%d×%d: %s %s is cut above the window's edge", w, h, p.page, p.arg)
			}
			tt.Scroll(float32(w)-200, float32(h)/2, 0, 20000)
			settlePhone(tt)
			img, end := tt.Image(), h-1
			for end > 0 && !cardAt(img, nav, w-16, end) { // without the scroll bar
				end--
			}
			if room := h - 1 - end; room < 15 || room > 50 {
				t.Errorf("%d×%d: the end of %s %s has %d under it", w, h, p.page, p.arg, room)
			}
		}
		_, s, tt := open()
		s.navigate(env.Conns, "")
		settlePhone(tt)
		if cardAt(tt.Image(), nav, w, h-10) {
			t.Errorf("%d×%d: the table of 连接 goes on to the window's edge", w, h)
		}
	}
	t.Run("desktop", func(t *testing.T) {
		check(t, MinWidth, MinHeight, env.SidebarWidth, func() (*fake.Fake, *Shell, *ui.Tester) {
			api, s, tt := newTest(t)
			tt.SetSize(MinWidth, MinHeight)
			return api, s, tt
		}, append(slices.Clone(scrolling), at{env.Settings, "general", ""}))
	})
	t.Run("tablet", func(t *testing.T) {
		check(t, 1180, 820, env.SidebarWidthTablet, func() (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 1180, 820) },
			append(slices.Clone(scrolling), at{env.Settings, "kernel", ""}, at{env.Stats, "", "域名"})) // 常规 fits an iPad whole
	})
}

// TestNetCardsLevel: 本机网络 and 代理状态 have their lines side by side at the
// same heights and end together.
func TestNetCardsLevel(t *testing.T) {
	check := func(t *testing.T, w, h int, tt *ui.Tester, right ...string) {
		t.Helper()
		for i, left := range []string{"网络接口", "局域网 IP"} {
			l, ok := tt.Find(left)
			r, ok2 := tt.Find(right[i])
			if !ok || !ok2 || l.Y+l.H/2 != r.Y+r.H/2 {
				t.Errorf("%d×%d: %s at %v, %s at %v", w, h, left, l, right[i], r)
			}
		}
		// Beside the text of the rows, a card is one ground down to its end.
		img := tt.Image()
		end := func(text string) int {
			r, _ := tt.Find(text)
			x, y := int(r.X)-6, int(r.Y)
			for y < h && cardAt(img, x, x+1, y) {
				y++
			}
			return y
		}
		if l, r := end("本机网络"), end("代理状态"); l != r || l == h {
			t.Errorf("%d×%d: the cards end at %d and %d", w, h, l, r)
		}
	}
	for _, size := range [][2]int{{1180, 1200}, {820, 1180}, {744, 1133}} {
		_, s, tt := newTabletTest(t, size[0], size[1])
		s.navigate(env.Net, "")
		settlePhone(tt)
		check(t, size[0], size[1], tt, "VPN", "监听端口")
	}
	_, s, tt := newTest(t)
	tt.SetSize(DefaultWidth, 1000)
	s.navigate(env.Net, "")
	settlePhone(tt)
	check(t, DefaultWidth, 1000, tt, "系统代理", "监听端口")
}

// TestNarrowFactsWhole: where the lines under a name are short of room, the
// traffic of an aggregate and the date of an override go to the next line, and
// none is cut; an aggregate's sources stand under its name.
func TestNarrowFactsWhole(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	under := func(t *testing.T, tt *ui.Tester, upper, lower string) {
		t.Helper()
		if one := shownText(tt, upper+" · "+lower); one != nil && !one.cut { // the font leaves room for both
			return
		}
		u, ok := tt.Find(upper)
		l, ok2 := tt.Find(lower)
		if !ok || !ok2 || u.X != l.X || l.Y <= u.Y {
			t.Errorf("%q at %v, %q at %v: %q", upper, u, lower, l, tt.Texts())
		}
	}
	for _, size := range [][2]int{{820, 1180}, {MinWidth, MinHeight}} {
		api, s, tt := newTest(t)
		tt.SetSize(size[0], size[1])
		if size[0] < MinWidth {
			api, s, tt = newTabletTest(t, size[0], size[1])
		}
		s.navigate(env.Aggregate, "")
		tt.Frame()
		aggregateSaved(t, api, s, tt)
		settlePhone(tt)
		under(t, tt, "6 个节点 · 14 个代理组", "已用 12.0 / 100.0 GB")
		under(t, tt, "全部节点", "air.example.com、节点链接")
	}
	_, s, tt := newTabletTest(t, 744, 1133)
	s.navigate(env.Settings, "override")
	settlePhone(tt)
	dates := 0
	for _, e := range layoutOf(tt) {
		if strings.Contains(e.text, "更新于") {
			if dates++; e.cut || e.box.X+e.box.W > e.to+0.01 {
				t.Errorf("744: %v is cut", e)
			}
		}
	}
	if dates == 0 {
		t.Errorf("744: no dates: %q", tt.Texts())
	}
}

// TestCapturePathsTell: 抓包 on a tablet held upright has the paths beside
// their hosts, 大小 giving way to them; beside the detail one of which only
// its ends would be left is not shown. The tablets are iPads: Android has no
// 抓包.
func TestCapturePathsTell(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	const path = "/oauth/token"
	// roomFor reports whether both ends of the path fit beside its host, as wide
	// as the font has them: in a wide one the host fills the narrowest page's.
	need := lineWidth(t, "login.example.com", 15, 500) + 8 + lineWidth(t, "/oa…en", 13, 400) // env.TextBodyStrong, TextCaption
	roomFor := func(tt *ui.Tester) bool {
		t.Helper()
		host := shownText(tt, "login.example.com")
		if host == nil {
			t.Fatalf("no login.example.com: %q", tt.Texts())
		}
		return need <= host.to-host.box.X-10 // the end of the cell
	}
	for _, size := range [][2]int{{820, 1180}, {744, 1133}, {1180, 820}} {
		_, s, tt := newTabletTest(t, size[0], size[1])
		s.navigate(env.Capture, "")
		settlePhone(tt)
		texts := tt.Texts()
		if slices.Contains(texts, "大小") != (size[0] == 1180) {
			t.Errorf("%d×%d: 大小 is not where there is room for it alone: %q", size[0], size[1], texts)
		}
		if shown, fits := slices.Contains(texts, path), roomFor(tt); shown != fits {
			t.Errorf("%d×%d: the path shows: %v, has room: %v: %q", size[0], size[1], shown, fits, texts)
		}
		if !slices.Contains(texts, path) && (size[0] != 744 || need < 200) { // 193 in the font of a tablet
			t.Errorf("%d×%d: no path, which needs %v: %q", size[0], size[1], need, texts)
		}
		if size[0] != 1180 {
			continue
		}
		click(t, tt, "login.example.com"+path)
		settlePhone(tt)
		if texts := tt.Texts(); slices.Contains(texts, path) != roomFor(tt) || !slices.Contains(texts, "/graphql") {
			t.Errorf("beside the detail: %q", texts)
		}
	}
}
