package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// subsSnapshots are those of 订阅 and its dialogs.
var subsSnapshots = []snapshot{
	{name: "subs", page: env.Subs},
	{name: "dialog-import", page: env.Subs, arg: "import-url"},
	{name: "dialog-edit-sub", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("编辑…")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-view-config", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("查看配置")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "subs-menu", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		tt.Advance(time.Second)
	}},
	{name: "subs-import-menu", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("导入"))
		tt.Advance(time.Second)
	}},
	{name: "subs-deleted", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("删除")); err != nil {
			t.Fatal(err)
		}
		settleToast(tt)
	}},
	{name: "dialog-import-error", page: env.Subs, arg: "import-url:https://example.com/fail", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		pressDialog(t, tt, i18n.T("导入"))
		tt.Advance(time.Second)
	}},
	{name: "dialog-invalid-config", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("使用此订阅")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "empty-subs-first-run", page: env.Subs, prep: snapFirstRun},
}

// pressDialog clicks the button named label that is drawn last, a dialog's
// over the page's.
func pressDialog(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for range 2 { // what comes in is in its place
		tt.Advance(time.Second)
		tt.Frame()
	}
	var at *ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == label {
			at = &a.Bounds
		}
	}
	if at == nil {
		t.Fatalf("no button %s: %q", label, tt.Texts())
	}
	tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
	tt.Frame()
}
