package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// The dialogs of the rules, 网络, 抓包 and 检测 pages, for the two button
// rules (dialog_buttons_test.go).
func init() {
	checkedDialogs = append(checkedDialogs,
		checkedDialog{title: "添加规则", snapshot: snapshot{name: "rules/ruleform: add", page: env.Rules,
			prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) { pressButton(t, tt, i18n.T("添加规则")) }}},
		checkedDialog{title: "编辑规则", snapshot: snapshot{name: "rules/ruleform: edit", page: env.Rules, desktop: true,
			prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
				pressButton(t, tt, i18n.Tf("更多 %s", "openai.com"))
				if err := tt.ChooseMenuItem(i18n.T("编辑…")); err != nil {
					t.Fatalf("%v: %q", err, tt.Menu())
				}
				tt.CloseMenu()
			}}},
		checkedDialog{title: "测试地址", snapshot: snapshot{name: "rules/testdialog: result", page: env.Rules, arg: "test",
			prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
				pass(tt, time.Second) // a phone's sheet is in place
				tt.Type("www.google.com")
				pass(tt, time.Second)
				pressButton(t, tt, i18n.T("测试"))
				waitText(t, tt, i18n.T("定位到该规则"))
			}}},
		checkedDialog{title: "添加网站", snapshot: snapshot{name: "netpage/sites: add", page: env.Net, desktop: true,
			prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
				pressButton(t, tt, i18n.T("连通性"))
				pass(tt, time.Second)
				pressButton(t, tt, i18n.T("＋ 添加网站"))
			}}},
		checkedDialog{title: "重新发送请求", snapshot: snapshot{name: "capture/replay: editor", page: env.Capture, desktop: true,
			prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
				decrypting(t, api, s, tt)
				pass(tt, time.Second)
				// The first record that has a request is opened by its row's ⋯.
				opened := false
				for _, row := range tt.AccessAll() {
					if opened || row.Name != i18n.T("更多操作") {
						continue
					}
					tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
					tt.Frame()
					opened = tt.ChooseMenuItem(i18n.T("编辑并重新发送…")) == nil
					tt.CloseMenu()
					pass(tt, time.Second)
				}
				if !opened {
					t.Fatalf("no record to send again: %q", tt.Texts())
				}
				waitText(t, tt, i18n.T("跟随重定向"))
			}}},
		// A tablet's is a dialog too; a phone pushes a page.
		checkedDialog{title: "检测设置", snapshot: snapshot{name: "probe/settings: dialog", page: env.Probe, desktop: true,
			prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) { openCheckSettings(t, s, tt) }}},
	)
}

// pressButton presses the first button that screen readers call name.
func pressButton(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		b, ok = tt.Access(name)
	}
	if !ok {
		t.Fatalf("no button %q: %q", name, tt.Texts())
	}
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	tt.Frame()
}

// waitText runs frames until text shows: what a goroutine reads comes later.
func waitText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for range 200 {
		pass(tt, 100*time.Millisecond)
		tt.Frame()
		if tt.HasText(text) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %q: %q", text, tt.Texts())
}
