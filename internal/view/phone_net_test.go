package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneNet: 网络 on a phone shows the VPN in place of the system proxy
// and TUN, and nothing about TUN: not on the direct card, not in what a DNS
// query answers.
func TestPhoneNet(t *testing.T) { mobileLooks(t, testPhoneNet) }

func testPhoneNet(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Net, "")
	tt.Frame()
	if !tt.HasText("VPN") || tt.HasText(i18n.T("系统代理")) || tt.HasText(i18n.T("TUN 模式")) {
		t.Errorf("网络 on a phone: want the VPN line and no system proxy or TUN; texts %q", tt.Texts())
	}
	noTUN := func(where string) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if strings.Contains(a.Name+a.Description, "TUN") {
				t.Errorf("%s: %q %q", where, a.Name, a.Description)
			}
		}
		for _, x := range tt.Texts() {
			if strings.Contains(x, "TUN") {
				t.Errorf("%s: %q", where, x)
			}
		}
	}
	noTUN("概况")
	// A line with a link ends where one without does: the link's padding,
	// 6 to each side, reaches past the word.
	tt.Scroll(195, 500, 0, 2000)
	settleFrames(tt)
	on, ok := tt.Find("已开启")
	link, linked := tt.Find("更改监听端口")
	if !ok || !linked {
		t.Fatalf("no VPN or port line: %q", tt.Texts())
	}
	if d := link.X + link.W - 6 - (on.X + on.W); d < -0.5 || d > 0.5 {
		t.Errorf("代理状态's right edges differ by %v: %+v, %+v", d, on, link)
	}
	tt.Scroll(195, 500, 0, -4000)
	settleFrames(tt)
	click(t, tt, i18n.T("DNS 查询"))
	tt.Frame()
	click(t, tt, i18n.T("查询"))
	tt.Frame()
	noTUN("DNS 查询")
}

// longNodeAPI has a main node with a long name, delay away, and sites that
// take as long as via and direct say.
type longNodeAPI struct {
	*fake.Fake
	delay, via, direct int
}

const chainNode = "🇯🇵 日本东京 IEPL 专线 Premium 01 | 1.5x"

func (a longNodeAPI) ExitRoutes() []model.ExitRoute {
	r := a.Fake.ExitRoutes()
	for i := range r {
		r[i].Node = chainNode
	}
	return r
}

func (a longNodeAPI) Proxies() model.ProxySnapshot {
	s := a.Fake.Proxies()
	p := s.Proxies["东京 03"]
	p.Delay = a.delay
	s.Proxies[chainNode] = p
	return s
}

func (a longNodeAPI) Sites() []model.SiteCheck {
	s := a.Fake.Sites()
	for i := range s {
		s[i].ViaProxy, s[i].Direct = a.via, a.direct
	}
	return s
}

// netOn opens 网络 in a mobile window w × h, in lang and at the text scale.
func netOn(t *testing.T, a longNodeAPI, w, h int, lang string, scale float32) *ui.Tester {
	t.Helper()
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	set := a.Fake.Settings()
	set.Language = lang
	if err := a.Fake.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	i18n.SetLang(lang)
	s := New(a, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	i18n.SetLang(lang)
	tt := newSketchTester(t, s.View, w, h)
	tt.SetPreferences(ui.Preferences{TextScale: scale})
	s.navigate(env.Net, "")
	settleFrames(tt)
	return tt
}

// whole fails unless every one of text is drawn uncut and before right, and
// returns where they are. size is its unscaled font size.
func whole(t *testing.T, tt *ui.Tester, text string, size float32, weight int, scale, right float32) []ui.Rect {
	t.Helper()
	return wholeIn(t, tt, text, lineWidth(t, text, size*scale, weight), scale, right)
}

// wholeIn is whole for a text that needs need, on one line.
func wholeIn(t *testing.T, tt *ui.Tester, text string, need, scale, right float32) []ui.Rect {
	t.Helper()
	var at []ui.Rect
	for _, a := range tt.AccessAll() {
		// The chain's numbers are read with what was measured.
		if a.Name == text || strings.HasSuffix(a.Name, "："+text) || strings.HasSuffix(a.Name, ": "+text) {
			at = append(at, a.Bounds)
		}
	}
	if len(at) == 0 {
		t.Errorf("no %q in %q", text, tt.Texts())
	}
	for _, r := range at {
		if r.H == 0 { // scrolled out of sight
			continue
		}
		// Less than a hundredth is rounding; any more ends the text in "…".
		if r.W < need-0.01 || r.X < 0 || r.X+r.W > right+0.01 {
			t.Errorf("%q cut at scale %v: %+v, needs %.2f before %v", text, scale, r, need, right)
		}
	}
	return at
}

// wordWidth is the width s takes uncut on a line of env.Text, which has no
// figures of one width as lineWidth's have.
func wordWidth(s string, size float32, weight int) (w float32) {
	ui.NewTester(func(c *ui.Context) {
		w, _ = c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
	}, 100, 100).Frame()
	return w
}

// The chain's numbers are whole on the narrowest phone, however long the
// node's name, and at every text scale; the names of the other stops are not
// broken inside a word, and nothing leaves the card.
func TestPhoneChainWhole(t *testing.T) {
	const (
		size  = 11 // env.TextMini
		right = 360 - 16 - 12
	)
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, ms := range [][2]int{{86, 2412}, {1286, 2412}, {-1, 2412}, {-1, -1}} {
			a := longNodeAPI{fake.NewInstant(), ms[0], ms[1], 12}
			tt := netOn(t, a, 360, 1600, lang, 2) // opens at the largest
			for _, scale := range []float32{2, 1.5, 1.2, 1.1, 1} {
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				settleFrames(tt)
				for _, ms := range ms {
					text := env.FmtDelay(ms, false)
					if ms < 0 {
						text = i18n.T("无法访问")
					}
					whole(t, tt, text, size, 500, scale, right)
				}
				for _, name := range []string{"路由器", "互联网"} { // a word in English
					// Drawn without the figures' features, which keep the letters of
					// some fonts further apart.
					wholeIn(t, tt, i18n.T(name), wordWidth(i18n.T(name), size*scale, 500), scale, right)
				}
			}
		}
	}
}

// 连通性 shows both results of a site whole, side by side or one under the
// other, on a phone and on a tablet held upright, at every text scale; the
// site's address is not squeezed into a column of letters.
func TestSiteResultsWhole(t *testing.T) {
	const size = 13 // env.TextCaption where it is touched
	for _, win := range []struct{ w, h int }{{360, 1600}, {744, 1133}, {1180, 820}} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			for _, ms := range [][2]int{{-1, 1048}, {-1, -1}, {1048, 1048}} {
				a := longNodeAPI{fake.NewInstant(), 86, ms[0], ms[1]}
				tt := netOn(t, a, win.w, win.h, lang, 2) // opens at the largest
				click(t, tt, i18n.T("连通性"))
				for _, scale := range []float32{2, 1.5, 1.2, 1} {
					tt.SetPreferences(ui.Preferences{TextScale: scale})
					settleFrames(tt)
					where := fmt.Sprintf("%d wide, %s, scale %v, %v", win.w, lang, scale, ms)
					var at []ui.Rect
					for i, text := range []string{i18n.T("无法访问"), "1048 ms"} {
						if n := []int{-1, 1048}[i]; ms[0] == n || ms[1] == n {
							at = append(at, whole(t, tt, text, size, 400, scale, float32(win.w))...)
						}
					}
					for i, a := range at {
						for _, b := range at[:i] {
							if a.X < b.X+b.W+4 && b.X < a.X+a.W+4 && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
								t.Errorf("%s: results meet: %+v, %+v", where, a, b)
							}
						}
					}
					host, ok := tt.Find("www.cloudflare.com")
					if high := linesHeight(t, "www.cloudflare.com", size*scale, 3000); !ok || host.H > 1.6*high {
						t.Errorf("%s: address %+v, a line is %v high", where, host, high)
					}
				}
			}
		}
	}
}

// TestPhoneSitesRoom: on a 360 wide phone 连通性 has the whole address of each
// site beside the results, whatever they are, and those stand 8 to 12 apart, or as much more as
// a result is narrower than their column.
func TestPhoneSitesRoom(t *testing.T) {
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, ms := range []int{-1, 1048} {
			a := longNodeAPI{fake.NewInstant(), 86, ms, ms}
			tt := netOn(t, a, 360, 1600, lang, 1)
			click(t, tt, i18n.T("连通性"))
			settleFrames(tt)
			for _, s := range a.Sites() {
				host := strings.TrimPrefix(s.URL, "https://")
				host, _, _ = strings.Cut(host, "/")
				whole(t, tt, host, 13, 400, 1, 360)
			}
			text := i18n.T("无法访问")
			if ms > 0 {
				text = env.FmtDelay(ms, false)
			}
			at := whole(t, tt, text, 13, 400, 1, 360)
			if len(at) < 2 || at[0].Y != at[1].Y {
				t.Fatalf("%s: no two results side by side: %+v", lang, at)
			}
			if lang == i18n.EN && ms < 0 {
				continue // "Failed" is narrower than its column
			}
			// The columns are as wide as 无法访问: a result narrower than that, as
			// it is in some fonts, is as much further from the one before it.
			most := max(12, 8+1+wordWidth(i18n.T("无法访问"), 13, 400)-at[1].W)
			if gap := at[1].X - (at[0].X + at[0].W); gap < 7.9 || gap > most+0.01 {
				t.Errorf("%s: %q are %v apart, %v at most", lang, text, gap, most)
			}
		}
	}
}
