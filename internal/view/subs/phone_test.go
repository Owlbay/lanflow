package subs

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// TestSwipeColorReadable: the white label of a swiped card's action reads
// (4.5:1) on both themes' colors and on a light system accent, and a color
// that is dark enough stays as it is.
func TestSwipeColorReadable(t *testing.T) {
	light, dark := ui.LightTheme(), ui.DarkTheme()
	for _, col := range []ui.Color{light.Accent, light.Danger, dark.Accent, dark.Danger, dark.Warning} {
		if r := whiteContrast(swipeColor(col)); r < 4.5 {
			t.Errorf("white on %v: %.2f:1", col, r)
		}
	}
	if got := swipeColor(light.Danger); got != light.Danger {
		t.Errorf("light danger changed to %v", got)
	}
}

// TestPhoneDialogButtons: the buttons of the import and edit dialogs are a
// finger's height on a phone.
func TestPhoneDialogButtons(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	e.SetForm(env.FormPhone)
	p := New(e)
	tt := ui.NewTester(p.View, 390, 844)
	check := func(names ...string) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		for _, name := range names {
			if b := access(t, tt, ui.RoleButton, name, 0).Bounds; b.H < env.TouchSize {
				t.Errorf("%s is %.0f high", name, b.H)
			}
		}
	}
	p.imp = importDialog{open: true}
	check("取消", "开始导入")
	p.imp.open = false
	tt.Frame()
	for _, s := range api.Subscriptions() {
		if s.Source == "url" {
			p.openEdit(s)
			break
		}
	}
	check("取消", "保存")
	// 自动更新 stays inside the dialog: every control ends on the screen
	// with the dialog's padding left.
	tt.SetSize(360, 780)
	tt.Frame()
	for _, a := range tt.AccessAll() {
		if a.Name == "每 24 小时" || a.Name == "自动更新" {
			if end := a.Bounds.X + a.Bounds.W; end > 320 {
				t.Errorf("%s ends at %.0f", a.Name, end)
			}
		}
	}
}

// TestPhonePullRefresh: a pull to refresh (Refreshing set by the finger)
// runs 全部更新, and the indicator goes away once it is done, not before.
func TestPhonePullRefresh(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	e.SetForm(env.FormPhone)
	var pending []func()
	run := e.Run
	e.Run = func(job func() error, ok string) {
		pending = append(pending, func() { run(job, ok) })
	}
	p := New(e)
	tt := ui.NewTester(p.View, 390, 844)
	tt.Frame()
	if !tt.HasText("我的机场") {
		t.Fatalf("no cards: %q", tt.Texts())
	}
	// What a pull does (the finger sets Refreshing, PullToRefresh fires).
	p.refresh.Refreshing = true
	p.updateAll()
	tt.Frame()
	if !p.refresh.Refreshing || len(pending) != 1 {
		t.Fatalf("while updating: refreshing %v, %d jobs", p.refresh.Refreshing, len(pending))
	}
	pending[0]()
	tt.Frame()
	if p.refresh.Refreshing {
		t.Fatal("全部更新 done: still refreshing")
	}
	// (The fake's 备用机场 times out: the outcome is that error.)
	if len(*toasts) != 1 {
		t.Fatalf("toasts %v", *toasts)
	}
}
