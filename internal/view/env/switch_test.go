package env_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestSwitchInClosingDialog: a dialog on its way out still paints the switch
// it holds, which is no longer there to be asked about.
func TestSwitchInClosingDialog(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		open := true
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
			env.Dialog(c, &open, env.DialogOptions{Title: "新建链路"}, func() {
				env.Switch(c, env.SwitchRow, env.SwitchOn, "启用", nil)
			}, nil)
		}), 390, 844)
		tt.Frame()
		tt.Advance(time.Second)
		if _, ok := tt.AccessByRole(ui.RoleSwitch, "启用"); !ok {
			t.Fatalf("form %d: no switch", form)
		}
		open = false
		tt.Frame()
		for range 60 {
			tt.Advance(16 * time.Millisecond)
		}
		if _, ok := tt.AccessByRole(ui.RoleSwitch, "启用"); ok {
			t.Fatalf("form %d: the dialog stays", form)
		}
	}
}
