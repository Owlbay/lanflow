package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// subsSnapshots are those of 订阅 and its dialogs.
var subsSnapshots = []snapshot{
	{name: "subs", page: env.Subs},
	{name: "dialog-import", page: env.Subs, arg: "import-url"},
	{name: "dialog-edit-sub", page: env.Subs, wide: true, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("编辑…")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-view-config", page: env.Subs, wide: true, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("查看配置")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-delete-sub", page: env.Subs, wide: true, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("删除…")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-invalid-config", page: env.Subs, wide: true, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("使用此订阅")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "empty-subs-first-run", page: env.Subs, prep: snapFirstRun},
}
