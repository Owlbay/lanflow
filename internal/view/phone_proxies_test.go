package view

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneProxiesV2: on a phone the 代理 page shows the groups as a strip of
// cards and the chosen group's members as cards under it; a tap on a group
// shows its nodes, a tap on a node chooses it. The top bar has the search,
// 全部测速, ⋯ and 添加节点.
func TestPhoneProxiesV2(t *testing.T) { mobileLooks(t, testPhoneProxiesV2) }

func testPhoneProxiesV2(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	s.navigate(env.Proxies, "")
	tt.Frame()
	for l, role := range map[string]ui.Role{"搜索": ui.RoleButton, "全部测速": ui.RoleButton, "添加节点": ui.RoleMenuButton} {
		if a, ok := tt.AccessByRole(role, i18n.T(l)); !ok || a.Bounds.W < env.TouchSize || a.Bounds.H < env.TouchSize {
			t.Errorf("%s in the top bar: %+v (%v)", l, a.Bounds, ok)
		}
	}
	chosen := func() string {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleTab && a.Selected && a.Name != i18n.T("代理") {
				return a.Name
			}
		}
		return ""
	}
	if got := chosen(); got != "节点选择" {
		t.Fatalf("%q is chosen: %q", got, tt.Texts())
	}
	tap := func(role ui.Role, label string) ui.AccessInfo {
		t.Helper()
		info, ok := tt.AccessByRole(role, label)
		if !ok {
			t.Fatalf("no %q: %q", label, tt.Texts())
		}
		if info.Bounds.H < env.TouchSize {
			t.Errorf("%q is %v pt high, want at least %d", label, info.Bounds.H, env.TouchSize)
		}
		tapAt(tt, info.Bounds)
		return info
	}
	tap(ui.RoleTab, "自动选择")
	if got := chosen(); got != "自动选择" {
		t.Fatalf("a tap on 自动选择 chose %q", got)
	}
	s.navigate(env.Proxies, "流媒体") // as 概览's current node card
	tt.Frame()
	if got := chosen(); got != "流媒体" || !tt.HasText("台湾 01") {
		t.Fatalf("流媒体's cards do not show: %q", tt.Texts())
	}
	pass(tt, time.Second)
	tt.Frame()
	if a, _ := tt.AccessByRole(ui.RoleTab, "流媒体"); a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > 390 {
		t.Errorf("the chosen group is out of view: %+v", a.Bounds)
	}
	card := tap(ui.RoleButton, "新加坡 02")
	if card.Bounds.W > 390/2 {
		t.Errorf("a card is %v pt wide: not two to a row", card.Bounds.W)
	}
	tt.Frame()
	now := ""
	for _, g := range api.Proxies().Groups {
		if g.Name == "流媒体" {
			now = g.Now
		}
	}
	if now != "新加坡 02" {
		t.Fatalf("a tap on a card did not choose it: 流媒体 uses %q", now)
	}

	// The last card is clear of the bottom bar at the end of the page.
	untilStill(tt, 20, func() {
		tt.Scroll(195, 400, 0, 400)
		tt.Frame()
	})
	bar, _ := tt.AccessByRole(ui.RoleTab, i18n.T("更多"))
	if a, ok := tt.AccessByRole(ui.RoleDisclosure, i18n.T("代理集合")); !ok || a.Bounds.Y+a.Bounds.H > bar.Bounds.Y {
		t.Errorf("代理集合 at %+v (%v), the bar at %v: %q", a.Bounds, ok, bar.Bounds.Y, tt.Texts())
	}

	// 添加节点 opens the menu of the ways to add one, ⋯ the rest.
	tap(ui.RoleMenuButton, i18n.T("添加节点"))
	if !slices.Contains(tt.Menu(), i18n.T("从剪贴板导入")) {
		t.Fatalf("添加节点's menu: %q", tt.Menu())
	}
}

// TestPhoneFixedNodeName: on the narrowest phone the card of the node that a
// group which picks by itself uses has its pin in the corner and the mark
// below, so that the name stays legible.
func TestPhoneFixedNodeName(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	tt.SetSize(360, 780)
	if err := api.SelectProxy("自动选择", "香港 02"); err != nil {
		t.Fatal(err)
	}
	s.navigate(env.Proxies, "自动选择")
	tt.Frame()
	tt.Frame()
	pin, ok := tt.AccessByRole(ui.RoleButton, i18n.Tf("取消固定 %s", "香港 02"))
	mark, marked := tt.AccessByRole(ui.RoleImage, i18n.T("当前"))
	if !ok || !marked {
		t.Fatalf("pin %v, mark %v: %q", ok, marked, tt.Texts())
	}
	if mid := pin.Bounds.Y + pin.Bounds.H/2; mark.Bounds.Y < mid+14 {
		t.Errorf("the mark at %+v takes the name's room, the pin at %+v", mark.Bounds, pin.Bounds)
	}
	if mark.Bounds.X > pin.Bounds.X {
		t.Errorf("the mark at %+v is not at the protocol", mark.Bounds)
	}
}

// TestTabletProxiesHeader: on an iPad mini upright, the narrowest tablet, the
// header's buttons are in the window with their text, and the cards too.
func TestTabletProxiesHeader(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		_, s, tt := newTabletTest(t, 744, 1133)
		i18n.SetLang(lang)
		s.navigate(env.Proxies, "")
		proxyGrid(t, nil, s, tt)
		pass(tt, time.Second)
		tt.Frame()
		tt.Frame()
		for _, l := range []string{i18n.T("添加节点"), i18n.T("更多"), i18n.T("排序"), "香港 01", "东京 03"} {
			a, ok := tt.AccessByRole(ui.RoleButton, l)
			if !ok {
				a, ok = tt.AccessByRole(ui.RoleMenuButton, l)
			}
			if b := a.Bounds; !ok || b.X < 0 || b.X+b.W > 744 || b.W < env.TouchSize || b.H < env.TouchSize {
				t.Errorf("%s: %s at %+v (%v)", lang, l, b, ok)
			}
		}
		if a, _ := tt.AccessByRole(ui.RoleMenuButton, i18n.T("添加节点")); lang == i18n.ZH && a.Bounds.W < 100 {
			t.Errorf("添加节点 is %v wide: no text", a.Bounds.W)
		}
	}
}

// longCards is the fake with names and protocols too long for a phone's card.
type longCards struct{ *fake.Fake }

func (a longCards) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	px.Proxies = maps.Clone(px.Proxies)
	px.Groups = slices.Clone(px.Groups)
	var names []string
	for i, kind := range []string{"Shadowsocks", "ShadowsocksR", "Hysteria2", "WireGuard", "TrustTunnel", "Vmess"} {
		n := fmt.Sprintf("新加坡 高级专线 流媒体解锁 0%d", i+1)
		px.Proxies[n] = model.Proxy{Name: n, Type: kind, Delay: 1024}
		names = append(names, n)
	}
	for i := range px.Groups {
		if g := &px.Groups[i]; g.Name == "节点选择" || g.Name == "自动选择" {
			g.All = append(slices.Clone(names), g.All...)
			g.Now = names[4]
		}
	}
	return px
}

// TestPhoneCardFits: on a phone's narrow cards a name as 新加坡 02 is whole, the
// mark of the node in use beside its protocol, not in the name's room; every
// protocol is whole, shorter where it must be, and read out in full.
func TestPhoneCardFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	kinds := []string{"Shadowsocks", "ShadowsocksR", "SS", "SSR", "Hysteria2", "WireGuard", "TrustTunnel", "VMess", "VLESS", "Trojan"}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{360, 390} {
			for _, scale := range []float32{1, 1.3, 2} {
				for _, group := range []string{"节点选择", "自动选择"} {
					for _, list := range []bool{false, true} {
						t.Run(fmt.Sprintf("%s-%d-%v-%s-%v", lang, w, scale, group, list), func(t *testing.T) {
							i18n.SetLang(lang)
							s := New(longCards{fake.NewInstant()}, Options{Mobile: true, Sync: true})
							t.Cleanup(s.Close)
							tt := newSketchTester(t, s.View, w, 3600)
							tt.SetPreferences(ui.Preferences{TextScale: scale})
							s.navigate(env.Proxies, group)
							settleFrames(tt)
							if list {
								clickSegment("列表")(t, nil, s, tt)
								settleFrames(tt)
							}
							all := layoutOf(tt)
							var name, mark, kind *laidOut
							shown := map[string]bool{}
							for _, e := range all {
								switch {
								case e.text == "新加坡 02" && e.box.Y > 200:
									name = e
								case e.role == ui.RoleImage && e.label == i18n.T("当前"):
									mark = e
								case strings.HasSuffix(e.text, " ms") && !list:
									// Within the card, whose padding is 14.
									edge := (float32(w)-12)/2 - 14
									if e.box.X > float32(w)/2 || scale == 2 {
										edge = float32(w) - 16 - 14
									}
									if e.cut || e.box.X+e.box.W > edge+0.5 {
										t.Errorf("%q at %+v leaves its card at %v", e.text, e.box, edge)
									}
								case slices.Contains(kinds, e.text):
									shown[e.text] = true
									if e.cut || e.box.X+e.box.W > float32(w) {
										t.Errorf("%q is cut at %+v", e.text, e.box)
									}
									if e.text == "TrustTunnel" {
										kind = e
									}
									if full := (map[string]string{"SS": "Shadowsocks", "SSR": "ShadowsocksR"})[e.text]; e.label != full {
										t.Errorf("%q reads out %q", e.text, e.label)
									}
								}
							}
							if name == nil || name.cut || mark == nil || kind == nil {
								t.Fatalf("新加坡 02 %v, mark %v, TrustTunnel %v", name, mark, kind)
							}
							if d := mark.box.Y + mark.box.H/2 - kind.box.Y - kind.box.H/2; !list && (d < -1 || d > 1 || mark.box.X > kind.box.X) {
								t.Errorf("the mark at %+v is not before the protocol at %+v", mark.box, kind.box)
							}
							// Whole at 390, and at 360 only in a font narrow
							// enough for it, a little smaller, beside a delay.
							room := (float32(w)-2*16-12)/2 - 2*14 - 6 - lineWidth(t, "5000 ms", 13, 400)
							if fits := w == 390 || 0.9*lineWidth(t, "Shadowsocks", 13, 400) <= room; scale == 1 && !list && shown["Shadowsocks"] != fits {
								t.Errorf("Shadowsocks at %d wide: %v", w, shown)
							}
							if list && !shown["Shadowsocks"] {
								t.Errorf("no Shadowsocks in a list: %v", shown)
							}
						})
					}
				}
			}
		}
	}
}

// TestPhoneCardKeepsHeight: the card of a long protocol with the mark, whose
// delay goes to a line of its own, is no higher than the others.
func TestPhoneCardKeepsHeight(t *testing.T) {
	s := New(longCards{fake.NewInstant()}, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, 360, 2400)
	s.navigate(env.Proxies, "节点选择")
	settleFrames(tt)
	high := map[int]float32{}
	for _, i := range []int{1, 5} { // of two rows
		a, ok := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("新加坡 高级专线 流媒体解锁 0%d", i))
		if !ok {
			t.Fatalf("no card %d", i)
		}
		high[i] = a.Bounds.H
	}
	if high[1] != high[5] {
		t.Errorf("the card in use is %v high, another %v", high[5], high[1])
	}
}

// TestPhoneLongNameKeepsNumber: names too long for a card or a row that differ
// in their last figure alone do not look the same.
func TestPhoneLongNameKeepsNumber(t *testing.T) {
	const long = "新加坡 高级专线 流媒体解锁 原生住宅 低延迟 游戏加速 0"
	for _, list := range []bool{false, true} {
		look := func(name string) []uint8 {
			api := renamed{fake.NewInstant(), name}
			s := New(api, Options{Mobile: true, Sync: true})
			t.Cleanup(s.Close)
			tt := ui.NewTester(s.View, 360, 780)
			s.navigate(env.Proxies, "节点选择")
			tt.Frame()
			if list {
				clickSegment("列表")(t, nil, s, tt)
			}
			pass(tt, time.Second)
			tt.Frame()
			cut := false
			for _, e := range layoutOf(tt) {
				cut = cut || e.text == name && e.cut
			}
			if !cut {
				t.Fatalf("%q is not cut: %q", name, tt.Texts())
			}
			return tt.Image().Pix
		}
		if slices.Equal(look(long+"2"), look(long+"3")) {
			t.Errorf("list %v: 02 and 03 look the same", list)
		}
	}
}

// renamed is the fake whose 节点选择 begins with a node of that name.
type renamed struct {
	*fake.Fake
	name string
}

func (a renamed) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	px.Proxies = maps.Clone(px.Proxies)
	px.Groups = slices.Clone(px.Groups)
	px.Proxies[a.name] = model.Proxy{Name: a.name, Type: "Vmess", Delay: 100}
	for i := range px.Groups {
		if g := &px.Groups[i]; g.Name == "节点选择" {
			g.All = append([]string{a.name}, g.All...)
		}
	}
	return px
}
