package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneRulesSnapshots are 规则's frames (phoneSnapshots).
var phoneRulesSnapshots = []snapshot{
	{name: "rules", page: env.Rules},
	{name: "rules-custom", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("自定义"))
	}},
	{name: "dialog-rules-add", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("添加规则"))
	}},
	{name: "dialog-rules-test", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("测试地址"))
		tt.Frame()
		pass(tt, time.Second) // the sheet is in place
		tt.Frame()
		tt.Type("www.google.com")
		click(t, tt, i18n.T("测试"))
	}},
}
