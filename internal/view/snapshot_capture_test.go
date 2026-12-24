package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// captureSnapshots are those of 抓包.
var captureSnapshots = []snapshot{
	{name: "capture", page: env.Capture},
	{name: "capture-detail", page: env.Capture, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, "login.example.com/oauth/token")
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("请求体")); !ok {
			click(t, tt, i18n.T("详情页签")) // a list, where the tabs do not fit
			tt.Frame()
		}
		click(t, tt, i18n.T("请求体"))
	}},
	{name: "capture-editor", page: env.Capture, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("选择范围…"))
	}},
}
