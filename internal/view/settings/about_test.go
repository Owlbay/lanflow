package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestAboutTab: 关于 is a section of its own on every form, with the version,
// what Lanflow does, the links and the feedback; 常规 no longer has them. What
// only a computer does is not named on a phone or a tablet.
func TestAboutTab(t *testing.T) {
	if l := logos(); l.light == nil || l.dark == nil {
		t.Fatal("the icon does not decode")
	}
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		e, r := testEnv(fake.NewInstant())
		e.Mobile, e.Phone = form != env.FormDesktop, form == env.FormPhone
		e.OpenFeedback = func() {}
		p := New(e)
		tt := ui.NewTester(envtest.Themed(form, p.View), 1000, 3000)
		if tt.HasText("反馈上报") || tt.HasText(AppVersion()) {
			t.Errorf("form %v: 常规 still has 关于: %q", form, tt.Texts())
		}
		r.arg = "about"
		tt.Frame()
		tt.Frame()
		if p.Tab() != "about" {
			t.Fatalf("form %v: opened %s", form, p.Tab())
		}
		for _, want := range []string{AppVersion(), "管理订阅、切换节点、按规则分流的代理客户端。", "主要功能", "使用文档", "更新日志",
			"在 GitHub 上点 Star", "第三方组件与许可证", "Mihomo 源代码", "反馈问题", "反馈上报"} {
			if !tt.HasText(want) {
				t.Errorf("form %v: no %q in %q", form, want, tt.Texts())
			}
		}
		for _, only := range []string{"关窗不断网", "接入 AI agent", "应用更新"} {
			if tt.HasText(only) == e.Mobile {
				t.Errorf("form %v: %q shown = %v", form, only, !e.Mobile)
			}
		}
	}
}
