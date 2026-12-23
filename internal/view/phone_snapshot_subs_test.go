package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneSubsSnapshots are 订阅's frames (phoneSnapshots).
var phoneSubsSnapshots = []snapshot{
	{name: "subs", page: env.Subs},
	{name: "dialog-import", page: env.Subs, arg: "import-url"},
	// 订阅, 聚合订阅 and 规则 (internal/view/subs, internal/view/rules).
	{name: "subs-empty", page: env.Subs, prep: snapFirstRun},
	{name: "subs-menu", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		tt.Advance(time.Second)
	}},
	{name: "subs-import-menu", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("导入"))
		tt.Advance(time.Second)
	}},
	{name: "dialog-import-error", page: env.Subs, arg: "import-url:https://example.com/fail", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		pressDialog(t, tt, i18n.T("导入"))
		tt.Advance(time.Second)
	}},
	{name: "subs-swiped", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		r, ok := tt.Find("备用机场")
		if !ok {
			t.Fatalf("no 备用机场: %q", tt.Texts())
		}
		// The progress bar spans the card: start a finger near its end.
		bar, _ := tt.Find(i18n.T("已用流量"))
		x, y := bar.X+bar.W-8, r.Y+r.H/2
		tt.FingerDown(x, y)
		tt.Advance(50 * time.Millisecond)
		for range 9 {
			x -= 20
			tt.FingerMove(x, y)
			tt.Frame()
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(x, y)
		for range 120 {
			tt.Advance(16 * time.Millisecond)
		}
	}},
}
