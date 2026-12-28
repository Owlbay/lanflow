package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestNoSubscription: without a subscription the core has nothing to start
// with, and 代理, 连接 and 规则 lead to the import, each in the middle of its
// page; with a node of the user's own it starts.
func TestNoSubscription(t *testing.T) {
	for name, open := range map[string]func(*testing.T) (*fake.Fake, *Shell, *ui.Tester){
		"desktop": newTest, "phone": newPhoneTest,
		"tablet": func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 820, 1180) },
	} {
		t.Run(name, func(t *testing.T) {
			api, s, tt := open(t)
			api.ClearSubscriptions()
			show := func(p env.Page) {
				s.navigate(p, "")
				settlePhone(tt)
			}
			show(env.Subs)
			middle, ok := tt.Find(i18n.T("还没有订阅"))
			if !ok {
				t.Fatalf("no empty state: %q", tt.Texts())
			}
			for _, p := range []env.Page{env.Proxies, env.Conns, env.Rules} {
				show(p)
				at, ok := tt.Find(i18n.T("还没有订阅"))
				if _, start := tt.AccessByRole(ui.RoleButton, i18n.T("启动内核")); !ok || start {
					t.Errorf("%s: no 还没有订阅, or 启动内核: %q", p, tt.Texts())
					continue
				}
				if name == "phone" && (at.Y-middle.Y > 60 || middle.Y-at.Y > 60) {
					t.Errorf("%s: 还没有订阅 at %v, on 订阅 at %v", p, at.Y, middle.Y)
				}
				b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("导入订阅"))
				if !ok {
					t.Errorf("%s: no 导入订阅: %q", p, tt.Texts())
					continue
				}
				tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
				settlePhone(tt)
				if _, open := tt.AccessByRole(ui.RoleDialog, i18n.T("从链接导入")); s.Page() != env.Subs || !open {
					t.Errorf("%s: 导入订阅 opens %s: %q", p, s.Page(), tt.Texts())
				}
				click(t, tt, i18n.T("取消"))
				settlePhone(tt)
			}

			if _, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
				t.Fatal(err)
			}
			for _, p := range []env.Page{env.Proxies, env.Conns, env.Rules} {
				show(p)
				if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T("启动内核")); !ok || tt.HasText(i18n.T("还没有订阅")) {
					t.Errorf("%s with a node of one's own: %q", p, tt.Texts())
				}
			}
		})
	}
}

// TestNoSubscriptionLowPhone: on a phone on its side with the largest text both
// buttons of 代理 can be scrolled to and tapped, clear of the bar of tabs.
func TestNoSubscriptionLowPhone(t *testing.T) { mobileLooks(t, testNoSubscriptionLowPhone) }

func testNoSubscriptionLowPhone(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range i18n.Languages {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLang(lang)
			api, s, tt := newPhoneTest(t)
			api.ClearSubscriptions()
			tt.SetPreferences(ui.Preferences{TextScale: 2})
			tt.SetInsets(0, 0, 21, 0)
			tt.SetSize(640, 360)
			s.navigate(env.Proxies, "")
			settlePhone(tt)
			tt.Wheel(320, 160, 0, 2000)
			settlePhone(tt)
			b, ok := tt.Access(i18n.T("手动添加节点"))
			if !ok {
				t.Fatalf("no 手动添加节点: %q", tt.Texts())
			}
			if b.Bounds.H < 43.9 {
				t.Errorf("only %+v of 手动添加节点 shows", b.Bounds)
			}
			tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			settlePhone(tt)
			if !tt.HasText(i18n.T("手动填写…")) || s.Page() != env.Proxies {
				t.Errorf("手动添加节点 at %+v opens no menu, on %s: %q", b.Bounds, s.Page(), tt.Texts())
			}
		})
	}
}

// TestUpdateAllNeedsOne: 全部更新 is there to press only with a subscription
// that can be updated: neither a node of the user's own nor a file is one.
func TestUpdateAllNeedsOne(t *testing.T) {
	for name, open := range map[string]func(*testing.T) (*fake.Fake, *Shell, *ui.Tester){"desktop": newTest, "phone": newPhoneTest} {
		t.Run(name, func(t *testing.T) {
			api, s, tt := open(t)
			check := func(when string, want bool) {
				t.Helper()
				s.navigate(env.Subs, "")
				settlePhone(tt)
				if b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("全部更新")); !ok || b.Disabled == want {
					t.Errorf("%s: 全部更新 %+v (%v)", when, b, ok)
				}
				found := false
				for _, it := range s.palItems(ui.Services{}) {
					found = found || it.title == i18n.T("更新全部订阅")
				}
				if found != want {
					t.Errorf("%s: the search has 更新全部订阅: %v", when, found)
				}
			}
			check("links", true)
			api.ClearSubscriptions()
			if _, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
				t.Fatal(err)
			}
			check("a node of one's own", false)
			if _, err := api.ImportSubscriptionFile("/tmp/a.yaml", true); err != nil {
				t.Fatal(err)
			}
			check("a file", false)
		})
	}
}
