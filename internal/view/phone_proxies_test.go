package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneProxiesV2: on a phone the 代理 page shows the groups as pills
// and the chosen group's members as cards; a tap on a pill chooses the
// group, a tap on a card the node, and the top bar tests the group.
func TestPhoneProxiesV2(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	s.navigate(env.Proxies, "")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T("测速当前组")); !ok {
		t.Fatalf("no 测速当前组 in the top bar: %q", tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "东京 03 · ") {
		t.Fatalf("the main group is not chosen: %q", tt.Texts())
	}
	tap := func(label string) ui.AccessInfo {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("no button %q: %q", label, tt.Texts())
		}
		if info.Bounds.H < env.TouchSize {
			t.Errorf("%q is %v pt high, want at least %d", label, info.Bounds.H, env.TouchSize)
		}
		x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
		tt.FingerDown(x, y)
		tt.FingerUp(x, y)
		tt.Frame()
		return info
	}
	tap("流媒体")
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "香港 01") || !tt.HasText("台湾 01") {
		t.Fatalf("流媒体's cards do not show: %q", tt.Texts())
	}
	card := tap("新加坡 02")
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
	// Another page asks for a group: 概览's current node card.
	s.navigate(env.Proxies, "自动选择")
	tt.Frame()
	if !tt.HasText(i18n.T("自动测速") + " · " + i18n.Tn(6, "当前 %s · %d 个节点", "香港 01", 6)) {
		t.Fatalf("自动选择 is not chosen: %q", tt.Texts())
	}
}
