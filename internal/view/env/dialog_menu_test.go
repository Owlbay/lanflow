package env_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// While a form is sent its ⋯ takes nothing: what is in it could change what
// is being sent. Enlarging changes nothing of it, and stays.
func TestDialogMenuWhileBusy(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		busy, big := false, false
		w, h := 1000, 700
		if form == env.FormPhone {
			w, h = 390, 700
		}
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			env.Dialog(c, open, env.DialogOptions{Title: "表单", Expanded: &big,
				OK:   &env.Btn{Label: "发送", Busy: busy},
				Menu: func(_ *ui.Context, m *ui.Menu) { env.Item(m, "清空") },
			}, func() { ui.Box(c).Height(40) }, nil)
		})
		more := func() (ui.AccessInfo, bool) {
			a, ok := d.AccessByRole(ui.RoleMenuButton, "更多")
			if !ok {
				t.Fatalf("form %v: no ⋯: %q", form, d.Texts())
			}
			d.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			d.settle()
			opened := d.ChooseMenuItem("清空") == nil
			d.CloseMenu()
			d.settle()
			return a, opened
		}
		if a, opened := more(); a.Disabled || !opened {
			t.Errorf("form %v: ⋯ before sending: disabled %v, opened %v", form, a.Disabled, opened)
		}
		busy = true
		d.settle()
		if a, opened := more(); !a.Disabled || opened {
			t.Errorf("form %v: ⋯ while sending: disabled %v, opened %v", form, a.Disabled, opened)
		}
		if form != env.FormPhone {
			d.click(t, "放大窗口")
			if !big {
				t.Errorf("form %v: not enlarged while sending", form)
			}
		}
		busy = false
		d.settle()
		if _, opened := more(); !opened {
			t.Errorf("form %v: ⋯ after sending does not open", form)
		}
	}
}

// TestDialogMenuOutside: a press beside a menu that is open in a dialog, outside
// the dialog as well, closes the menu alone.
func TestDialogMenuOutside(t *testing.T) {
	for _, form := range dialogForms {
		w, h := windowOf(form)
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			env.Dialog(c, open, env.DialogOptions{Title: "表单", OK: &env.Btn{Label: "发送"},
				Menu: func(_ *ui.Context, m *ui.Menu) { env.Item(m, "清空") },
			}, func() { ui.Box(c).Height(40) }, nil)
		})
		a, _ := d.AccessByRole(ui.RoleMenuButton, "更多")
		d.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
		d.settle()
		if d.Menu() == nil {
			t.Fatalf("form %v: no menu", form)
		}
		d.ClickAt(4, 4)
		d.settle()
		if _, ok := d.AccessByRole(ui.RoleMenuButton, "更多"); !ok || d.Menu() != nil {
			t.Errorf("form %v: the dialog shows %v, menu %q", form, ok, d.Menu())
		}
	}
}
