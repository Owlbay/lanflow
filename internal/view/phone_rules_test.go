package view

import (
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneRulesList: on a phone the 规则 page lists the rules in two
// lines, and 添加规则 opens a dialog that fits the screen.
func TestPhoneRulesList(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Rules, "")
	tt.Frame()
	for _, want := range []string{i18n.T("自定义规则"), i18n.T("订阅规则"), "openai.com", "google.com"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
	}
	add, ok := tt.Find(i18n.T("添加规则"))
	if !ok || add.H < env.TouchSize || add.X+add.W > 390 {
		t.Fatalf("添加规则: %v %v", add, ok)
	}
	click(t, tt, i18n.T("添加规则"))
	tt.Frame()
	save, ok := tt.Find(i18n.T("保存"))
	if !ok || save.X+save.W > 390 {
		t.Fatalf("the add dialog's 保存 is off the screen: %v %v", save, ok)
	}
}
