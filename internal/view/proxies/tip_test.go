package proxies

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
)

// TestTestAllTip: a computer shows the shortcut of 全部测速 as its tip.
func TestTestAllTip(t *testing.T) {
	for mac, want := range map[bool]string{true: "⌘R", false: "Ctrl+R"} {
		e, _ := testEnv(fake.NewInstant())
		e.Mac = mac
		tt := open(New(e), 1000, 700)
		if a, ok := tt.AccessByRole(ui.RoleButton, "全部测速"); !ok || a.Description != want {
			t.Errorf("mac %v: the tip is %q (%v), want %q", mac, a.Description, ok, want)
		}
	}
}
