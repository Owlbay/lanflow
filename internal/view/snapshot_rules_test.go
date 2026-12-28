package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// rulesSnapshots are those of 规则.
var rulesSnapshots = []snapshot{
	{name: "rules", page: env.Rules},
	{name: "dialog-rules-add", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("添加规则"))
	}},
	{name: "dialog-rules-test", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("测试地址"))
	}},
	{name: "rules-sets", page: env.Rules, prep: clickSegment("规则集")},
	{name: "rules-custom", page: env.Rules, prep: clickSegment("自定义")},
	{name: "rules-disabled", page: env.Rules, prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		for _, i := range []int{0, 4} {
			if err := api.SetRuleDisabled(i, true); err != nil {
				t.Fatal(err)
			}
		}
		tt.Frame()
	}},
	{name: "rules-menu", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "openai.com"))
	}},
	{name: "rules-deleted", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		deleteRule(t, tt, "openai.com")
	}},
	{name: "dialog-rules-tested", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("测试地址"))
		tt.Type("www.google.com")
		click(t, tt, i18n.T("测试"))
	}},
	{name: "empty-rules-stopped", page: env.Rules, prep: stopCore},
}
