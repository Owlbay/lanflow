package subs

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestUpdateAllTip: a computer shows the shortcut of 全部更新 as its tip.
func TestUpdateAllTip(t *testing.T) {
	for mac, want := range map[bool]string{true: "⌘R", false: "Ctrl+R"} {
		e, _ := testEnv(fake.NewInstant())
		e.Mac = mac
		p := New(e)
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) { p.View(c) }), 900, 600)
		if a, ok := tt.AccessByRole(ui.RoleButton, "全部更新"); !ok || a.Description != want {
			t.Errorf("mac %v: the tip is %q (%v), want %q", mac, a.Description, ok, want)
		}
	}
}
