package view

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// checkedDialog is a dialog the two button rules of specs/dialogs are checked
// on. To have one checked, add a row to checkedDialogs: name is the file and
// the dialog, title what its panel is called (part of it will do, and with it a
// row cannot pass on some other dialog), and page, arg and prep bring it up as
// those of a snapshot do. desktop keeps it off the tablet and the phone.
//
// The buttons counted are those drawn outside what scrolls. A dialog to look
// at, without OK or footer, that has rows to click in its body puts them in
// env.DialogFields, else they count too.
type checkedDialog struct {
	snapshot
	title string
	three bool // the agent's consent, which alone has three (决策 9)
}

var checkedDialogs = []checkedDialog{
	// shell_dialogs.go
	{title: "退出后将关闭系统代理", snapshot: snapshot{name: "shell_dialogs: quit", page: env.Overview, desktop: true,
		prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) { s.AskQuit(func() {}) }}},
	{title: "系统代理未恢复", snapshot: snapshot{name: "shell_dialogs: recovery", page: env.Overview, desktop: true,
		prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.SetPendingRecovery(true) }}},
	{title: "更新失败", snapshot: snapshot{name: "shell_dialogs: error detail", page: env.Overview,
		prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
			s.showDetail("", "更新失败\ni/o timeout")
		}}},
	{title: "的新内容无法使用", snapshot: snapshot{name: "shell_dialogs: invalid config", page: env.Overview,
		prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
			s.handleNotice(nil, invalidNotice("line 42: proxy 'xx' not found"))
		}}},

	// env/discard.go, as subs/aggregate.go asks it
	{title: "放弃修改？", snapshot: snapshot{name: "env: discard", page: env.Overview,
		prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) { s.env.ConfirmDiscard("", "", func() {}) }}},

	// agents.go
	{title: "修改 Lanflow 的配置吗", three: true, snapshot: snapshot{name: "agents: write", page: env.Overview, desktop: true,
		prep: askConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: `SetMode("global")`})}},
	{title: "读取敏感内容吗", snapshot: snapshot{name: "agents: sensitive", page: env.Overview, desktop: true,
		prep: askConsent(AgentConsent{Client: "ctl", Kind: "sensitive", Summary: "Connections()"})}},

	// capture/page.go, capture/editor.go
	{title: "导出含正文的 HAR？", snapshot: snapshot{name: "capture/page: HAR", page: env.Capture, desktop: true,
		prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
			decrypting(t, api, s, tt) // there are bodies to export
			headerMenu("导出 HAR（含正文）…")(t, api, s, tt)
		}}},
	{title: "重新生成根证书？", snapshot: snapshot{name: "capture/page: new root", page: env.Capture, desktop: true,
		prep: headerMenu("重新生成根证书…")}},
	{title: "移除根证书？", snapshot: snapshot{name: "capture/page: remove root", page: env.Capture, desktop: true,
		prep: headerMenu("移除根证书并删除私钥…")}},
	{title: "清理旧版根证书？", snapshot: snapshot{name: "capture/page: old roots", page: env.Capture, desktop: true,
		prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
			api.SetCaptureLeftoverRoots([]string{"0123abcd"})
			tt.Frame()
			pass(tt, time.Second) // the banner has its height
			tt.Frame()
			click(t, tt, "清理旧证书")
		}}},
	{title: "解密 new.example.org？", snapshot: snapshot{name: "capture/editor: add host", page: env.Capture, arg: "add-host:new.example.org", desktop: true}},
	{title: "解密程序 ", snapshot: snapshot{name: "capture/editor: add app", page: env.Capture, arg: "add-app:/usr/bin/curl\ncurl", desktop: true}},

	// conns/page.go, stats/page.go, probe/settings.go, probe/report.go
	{title: "断开全部", snapshot: snapshot{name: "conns/page: close all", page: env.Conns, desktop: true,
		prep: headerMenu("全部断开")}},
	{title: "重置统计？", snapshot: snapshot{name: "stats/page: reset", page: env.Stats, desktop: true,
		prep: headerMenu("重置统计")}},
	{title: "清除检测历史？", snapshot: snapshot{name: "probe/settings: clear history", page: env.Probe, desktop: true,
		prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
			api.ShowHistory(probeNode, fake.HistorySteady)
			tt.SetSize(DefaultWidth, 2000) // the whole of 检测设置
			openCheckSettings(t, s, tt)
			click(t, tt, "清除历史…")
		}}},
	{title: "导出完整报告？", snapshot: snapshot{name: "probe/report: full report", page: env.Probe, desktop: true,
		prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
			showProbe(fake.ProbeOneAddress)(t, api, s, tt)
			headerMenu("导出完整报告…")(t, api, s, tt)
		}}},
}

// otherDialogs are the dialogs of the snapshots that have no row in
// checkedDialogs, with no title to look for. A phone has its own snapshots.
func otherDialogs(form string) []checkedDialog {
	list := dialogSnapshots()
	if form == "phone" {
		list = slices.DeleteFunc(slices.Concat(phoneSnapshots, moreSnapshots), func(sh snapshot) bool { return !strings.HasPrefix(sh.name, "dialog-") })
	}
	var out []checkedDialog
	for _, sh := range list {
		if !slices.ContainsFunc(checkedDialogs, func(d checkedDialog) bool { return d.name == sh.name }) {
			out = append(out, checkedDialog{snapshot: sh, three: strings.HasPrefix(sh.name, "dialog-consent")})
		}
	}
	return out
}

// The new version's dialog is of the shell, and found by an updater.
func init() {
	update := snapshot{name: "dialog-update", page: env.Overview, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		t.Helper()
		page := withUpdate(s, &fakeAppUpdate{version: "0.3.0", notes: "### 0.3.0\n\n- Messages\n- Permissions"}, nil)
		page.CheckAppUpdate(true, nil)
		tt.Frame()
		s.updOpen = true
	}}
	snapshots = append(snapshots, update)
	phoneSnapshots = append(phoneSnapshots, update)
}

func askConsent(req AgentConsent) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		spySystem(s.sys)
		asksInWindow(s, req, func(string) {})
	}
}

// headerMenu chooses item in the ⋯ of the page's header.
func headerMenu(item string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		click(t, tt, "更多")
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		tt.CloseMenu()
	}
}

// dialogButtons are the texts of the buttons and rows to click of the dialog
// called title, and those among them that are outside what scrolls.
func dialogButtons(t *testing.T, tt *ui.Tester, title string) (all, foot []string) {
	t.Helper()
	panel, in := panelOf(tt)
	if panel == nil || !strings.Contains(panel.label, title) {
		t.Fatalf("no dialog %q: %v %q", title, panel, tt.Texts())
	}
	var buttons []*laidOut
	words := map[*laidOut]string{}
	for _, e := range in {
		b := e
		if !b.tap {
			b = e.control
		}
		if e.text == "" || !slices.Contains(in, b) {
			continue
		}
		if _, seen := words[b]; !seen {
			buttons = append(buttons, b)
		}
		words[b] += e.text
	}
	for _, b := range buttons {
		all = append(all, words[b])
		if b.top == 0 {
			foot = append(foot, words[b])
		}
	}
	return all, foot
}

// eachDialog runs check on every one of checkedDialogs, on a desktop, a tablet
// and a phone.
func eachDialog(t *testing.T, check func(t *testing.T, d checkedDialog, tt *ui.Tester)) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, form := range []struct {
		name string
		look mobile.Look
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"desktop", mobile.Automatic, newSketch},
		{"tablet", mobile.Cupertino, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) }},
		{"phone", mobile.Cupertino, newPhoneSketch},
	} {
		for _, d := range slices.Concat(checkedDialogs, otherDialogs(form.name)) {
			if d.desktop && form.name != "desktop" {
				continue
			}
			t.Run(form.name+"/"+d.name, func(t *testing.T) {
				mobile.SetLook(form.look)
				api, s, tt := form.open(t)
				s.navigate(d.page, d.arg)
				tt.Frame()
				if d.prep != nil {
					d.prep(t, api, s, tt)
				}
				tt.Frame()
				pass(tt, time.Second)
				tt.Frame()
				// What is a page on a phone or a tablet has no panel.
				if panel, _ := panelOf(tt); panel == nil && d.title == "" && form.name != "desktop" {
					t.Skip("a page here")
				}
				check(t, d, tt)
			})
		}
	}
}

// TestDialogCloseWords: a dialog to look at has a ×, and no button says 关闭,
// 好 or 完成.
func TestDialogCloseWords(t *testing.T) {
	eachDialog(t, func(t *testing.T, d checkedDialog, tt *ui.Tester) {
		all, _ := dialogButtons(t, tt, d.title)
		for _, word := range []string{"关闭", "好", "完成"} {
			if slices.Contains(all, word) {
				t.Errorf("a button says %q: %q", word, all)
			}
		}
	})
}

// TestDialogMaxTwoButtons: no dialog but the agent's consent has a third
// button.
func TestDialogMaxTwoButtons(t *testing.T) {
	eachDialog(t, func(t *testing.T, d checkedDialog, tt *ui.Tester) {
		most := 2
		if d.three {
			most = 3
		}
		if _, foot := dialogButtons(t, tt, d.title); len(foot) > most {
			t.Errorf("%d buttons: %q", len(foot), foot)
		}
	})
}
