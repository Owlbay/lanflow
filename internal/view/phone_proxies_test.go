package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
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

	// 添加节点 opens the menu of protocols, ⋯ the rest.
	tap(ui.RoleMenuButton, i18n.T("添加节点"))
	if !slices.Contains(tt.Menu(), i18n.T("导入剪贴板")) {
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
