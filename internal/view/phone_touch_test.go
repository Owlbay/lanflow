package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// inStrip: the 统计 dimensions scroll sideways.
func inStrip(s string) bool {
	for _, l := range []string{"设备", "域名", "进程", "规则", "出口", "地区", "入站"} {
		if s == i18n.T(l) || strings.HasPrefix(l, s) {
			return true
		}
	}
	return false
}

// settleFrames is settlePhone, for the pages' own tests.
func settleFrames(tt *ui.Tester) { settlePhone(tt) }

// touchable reports the elements a finger taps that are under
// env.TouchSize. A search field's box, not the input inside it, takes the
// tap: it is checked by tapping 21 above and below its middle.
func touchable(t *testing.T, tt *ui.Tester, where string) {
	t.Helper()
	var fields []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		switch a.Role {
		case ui.RoleButton, ui.RoleLink, ui.RoleCheckBox, ui.RoleSwitch, ui.RoleRadio, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleMenuButton, ui.RoleTextField, ui.RoleSearch:
		default:
			continue
		}
		if a.Bounds.W == 0 || a.Bounds.H == 0 {
			continue
		}
		if a.Search {
			fields = append(fields, a)
			continue
		}
		partly := a.Role == ui.RoleRadio && inStrip(a.Name) // scrolled out
		if a.Bounds.H < env.TouchSize-0.5 || a.Bounds.W < env.TouchSize-0.5 && !partly {
			t.Errorf("%s: %v %q is %+v", where, a.Role, a.Name, a.Bounds)
		}
	}
	for _, f := range fields {
		for _, dy := range []float32{-21, 21} {
			now, _ := tt.AccessByRole(f.Role, f.Name) // 统计's moves once it is used
			tt.ClickAt(now.Bounds.X+now.Bounds.W/2, now.Bounds.Y+now.Bounds.H/2+dy)
			tt.Frame()
			now, _ = tt.AccessByRole(f.Role, f.Name)
			if !now.Focused {
				t.Errorf("%s: %q does not take a tap %v from its middle", where, f.Name, dy)
			}
			tt.ClickAt(180, now.Bounds.Y-60)
			tt.Frame()
		}
	}
}
