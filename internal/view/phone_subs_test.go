package view

import (
	"strings"
	"testing"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneSubsCards: on a phone the 订阅 page shows borderless cards
// without the desktop's buttons: a tap on one uses it, a swipe left shows
// 编辑 and 删除, and the top bar's + opens the import menu.
func TestPhoneSubsCards(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	s.navigate(env.Subs, "")
	tt.Frame()
	for _, gone := range []string{i18n.T("双击切换订阅 · 可将 YAML 文件拖到此处导入"), i18n.T("全部更新"), i18n.Tf("更多 %s", "备用机场")} {
		if _, ok := tt.Find(gone); ok {
			t.Fatalf("%q shows on a phone: %q", gone, tt.Texts())
		}
	}
	// (备用机场's config fails the fake's check: 本地测试's does not.)
	click(t, tt, "本地测试")
	tt.Frame()
	for _, sub := range api.Subscriptions() {
		if sub.Current && sub.Name != "本地测试" {
			t.Fatalf("tapping a card did not use it: %s is current", sub.Name)
		}
	}
	wait := func(d time.Duration) {
		for range int(d / (16 * time.Millisecond)) {
			tt.Advance(16 * time.Millisecond)
		}
	}
	// A swipe left on 备用机场 shows 删除 at the card's end; a tap on it asks.
	r, ok := tt.Find("备用机场")
	if !ok {
		t.Fatalf("no 备用机场: %q", tt.Texts())
	}
	y := r.Y + r.H/2
	tt.FingerDown(350, y)
	wait(50 * time.Millisecond)
	for x := float32(330); x >= 150; x -= 20 {
		tt.FingerMove(x, y)
		tt.Frame()
		tt.Advance(16 * time.Millisecond)
	}
	wait(200 * time.Millisecond)
	tt.FingerUp(150, y)
	wait(2 * time.Second)
	tt.FingerDown(350, y)
	tt.FingerUp(350, y)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(i18n.Tf("删除「%s」？", "备用机场")) {
		t.Fatalf("swiped 备用机场, then tapped 删除: no confirmation: %q", tt.Texts())
	}
	click(t, tt, i18n.T("取消"))
	tt.Frame()
	// (The pull to refresh: subs.TestPhonePullRefresh; a desktop system's
	// scroll views have no overscroll for a finger to pull.)
	// The top bar's + is a finger's size and opens the imports.
	plus, ok := tt.Find(i18n.T("导入"))
	if !ok || plus.W < env.TouchSize || plus.H < env.TouchSize || plus.Y > 120 || plus.X+plus.W > 390 {
		t.Fatalf("+ of the top bar: %v %v", plus, ok)
	}
	click(t, tt, i18n.T("导入"))
	if menu := strings.Join(tt.Menu(), "|"); !strings.Contains(menu, i18n.T("从链接导入…")) || !strings.Contains(menu, i18n.T("新建聚合订阅…")) {
		t.Fatalf("+ menu: %q", menu)
	}
}
