package view

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// shellSnapshots are those of the shell's own: its dialogs, the toasts, the global search and the navigation's states.
var shellSnapshots = []snapshot{
	{name: "disclaimer", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.gate.due = true
	}},
	{name: "dialog-close-window", page: env.Overview, desktop: true, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.hiddenFlag = ""
		s.Closing(func() {})
	}},
	{name: "dialog-close-over-feedback", page: env.Overview, desktop: true, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.OpenFeedback(i18n.T("内核意外退出，重新启动失败。"))
		s.hiddenFlag = ""
		s.Closing(func() {})
	}},
	{name: "dialog-quit", page: env.Overview, desktop: true, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.AskQuit(func() {})
	}},
	{name: "dialog-recovery", page: env.Overview, desktop: true, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		api.SetPendingRecovery(true)
	}},
	// The shell's own dialogs with long content: they must grow with the
	// window and scroll rather than run off it.
	{name: "dialog-error-detail-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.showDetail("", longText(i18n.T("更新失败")+": Get \"https://sub.example.com/api/v1/client/subscribe?token=***\": dial tcp 203.0.113.7:443: i/o timeout", 60))
	}},
	{name: "dialog-invalid-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.handleNotice(nil, invalidNotice(longText("line 42: proxy-groups[1]: proxy 'xx' not found; rules[17]: unknown rule type RULE-SET-XYZ", 40)))
	}},
	{name: "card-crash", page: env.Overview, prep: func(_ *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		api.SimulateCrash()
		api.PushNotice(app.NewNotice(app.EvCrashReport, i18n.T("上次意外退出了"), ""))
		settleToast(tt)
	}},
	{name: "card-service-silent", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.SetRestartService(func(bool) {})
		s.ServiceConnection(false)
		after(tt, 11*time.Second)
	}},
	{name: "card-service-old", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.SetRestartService(func(bool) {})
		s.ServiceVersion(ServiceVersion{Service: "0.1.39", Window: "0.1.40"})
		settleToast(tt)
	}},
	{name: "card-window-old", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.ServiceVersion(ServiceVersion{Service: "0.1.41", Window: "0.1.40", Open: func() {}})
		settleToast(tt)
	}},
	{name: "card-versions-differ", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.SetRestartService(func(bool) {})
		s.ServiceVersion(ServiceVersion{Service: "0.1.40", Window: "0.1.40", Refused: true})
		settleToast(tt)
	}},
	{name: "pill-service-away", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.ServiceConnection(false)
		after(tt, time.Second)
	}},
	{name: "banner-chains", page: env.Proxies, prep: chainsBroken},
	{name: "card-agent", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		k := minute()
		k.t.Left = 42 * time.Second
		s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "Claude", Kind: "write", Clock: k}, func(string) {})
		settleToast(tt)
	}},
	{name: "dialog-consent-time", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		k := minute()
		k.t.Left = 42 * time.Second
		asksInWindow(s, AgentConsent{Client: "mcp:claude", Agent: "Claude", Kind: "write", Clock: k, Summary: `rules.add {"type":"DOMAIN-SUFFIX","value":"example.com","target":"节点选择"}`}, func(string) {})
	}},
	{name: "dialog-consent-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		asksInWindow(s, AgentConsent{Client: "mcp:claude", Agent: "Claude", Kind: "write", Summary: longText(`rules.add {"type":"DOMAIN-SUFFIX","value":"example.com","target":"节点选择"}`, 30)}, func(string) {})
	}},
	{name: "dialog-invalid-expanded", page: env.Overview, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.handleNotice(nil, invalidNotice(longText("line 42: proxy-groups[1]: proxy 'xx' not found", 12)))
		tt.Frame()
		click(t, tt, i18n.T("放大窗口"))
	}},
	{name: "dialog-feedback", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.OpenFeedback("开启 TUN 后部分网站打不开")
	}},
	{name: "dialog-feedback-preview", page: env.Overview, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.OpenFeedback("开启 TUN 后部分网站打不开")
		tt.Frame()
		settlePhone(tt)
		next := i18n.T("预览将要发送的内容")
		if s.env.Phone {
			next = i18n.T("预览")
		}
		click(t, tt, next)
	}},
	{name: "toast-ok", page: env.Overview, desktop: true, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.ToggleSystemProxy()
		settleToast(tt)
	}},
	{name: "toast-error", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.run(func() error {
			return fmt.Errorf(i18n.T("%w。仍在使用上次的配置。"), errors.New(i18n.T("超时")))
		}, "")
		settleToast(tt)
	}},
	{name: "dialog-error-detail-toast", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.run(func() error {
			return fmt.Errorf(i18n.T("%w。仍在使用上次的配置。"), errors.New(i18n.T("超时")))
		}, "")
		tt.Frame()
		click(t, tt, i18n.T("查看详情"))
	}},
	{name: "toast-core-crash", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		queueNotice(s, app.NewNotice(app.EvConnDown, i18n.T("连接已中断"), i18n.T("内核意外退出，重新启动失败。")))
		settleToast(tt)
	}},

	// The global search, and what was typed in it.
	{name: "dialog-palette", page: env.Overview, prep: openPalette("")},
	{name: "dialog-palette-search", page: env.Overview, prep: openPalette("dns")},
	{name: "dialog-palette-none", page: env.Overview, prep: openPalette("zzzz")},

	// The navigation: what the status at its end says, 解密中 and NEW.
	{name: "nav-conns", page: env.Conns, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.Tick() }},
	{name: "nav-stopped", page: env.Logs, prep: stopCore},
	{name: "nav-idle", page: env.Logs, desktop: true, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SetSystemProxy(false); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "nav-error", page: env.Logs, prep: func(_ *testing.T, api *fake.Fake, s *Shell, _ *ui.Tester) {
		failed := model.CoreError
		s.api = &statusAPI{Fake: api, core: &failed, err: "端口 7890 被占用"}
		s.onChange(app.TopicStatus)
	}},
	{name: "nav-decrypting", page: env.Logs, prep: decrypting},
	{name: "nav-new", page: env.Logs, prep: func(_ *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		withUpdate(s, &fakeAppUpdate{version: "9.9.9"}, nil).CheckAppUpdate(true, nil)
	}},
}

// openPalette opens the global search and types query.
func openPalette(query string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.OpenSearch()
		tt.Frame()
		tt.Type(query)
	}
}

// decrypting turns 抓包's decryption on.
func decrypting(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	t.Helper()
	if err := api.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// invalidNotice is the notice of content that does not work, which the user
// just asked for: a dialog.
func invalidNotice(raw string) app.Notice {
	n := app.NewNotice(app.EvSubInvalid, i18n.Tf("「%s」的新内容无法使用", "备用机场"), i18n.T("仍在使用上次的内容。")).About("s2")
	n.Form, n.Raw = app.FormDialog, raw
	return n
}

// chainsBroken has two of the chains not work.
func chainsBroken(_ *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	api.SetChainsBroken(i18n.Tf("「%s」是 WireGuard 节点：链路与原节点共用私钥，同时使用会互相顶掉会话。", "WG 01"), "2")
	settleToast(tt)
}
