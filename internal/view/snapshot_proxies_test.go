package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// proxiesSnapshots are those of 代理.
var proxiesSnapshots = append([]snapshot{
	{name: "proxies", page: env.Proxies, prep: proxyGrid},
	{name: "proxies-list", page: env.Proxies, prep: clickSegment("列表")},
	{name: "proxies-auto", page: env.Proxies, arg: "自动选择", prep: fixedAuto},
	{name: "proxies-testing", page: env.Proxies, prep: proxiesTesting},
	{name: "proxies-providers", page: env.Proxies, prep: clickOnly("代理集合")},
	{name: "proxies-chain", page: env.Proxies, prep: proxyChain},
	{name: "proxies-add", page: env.Proxies, prep: clickOnly("添加节点")},
	{name: "dialog-chain-error", page: env.Proxies, prep: chainError},
	{name: "empty-proxies-stopped", page: env.Proxies, prep: stoppedWithNode},
	{name: "empty-proxies-first-run", page: env.Proxies, prep: snapFirstRun},
	{name: "empty-proxies-search", page: env.Proxies, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("zzzz")
	}},
	{name: "mode-direct-proxies", page: env.Proxies, prep: setMode(model.ModeDirect)},
}, nodeDialogSnapshots...)

// proxyGrid shows 代理's nodes as cards, as they are at first.
func proxyGrid(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("网格")); ok {
		clickSegment("网格")(t, api, s, tt)
	}
}

// fixedAuto has 自动选择 keep a node.
func fixedAuto(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	proxyGrid(t, api, s, tt)
	if err := api.SelectProxy("自动选择", "香港 02"); err != nil {
		t.Fatal(err)
	}
}

// proxiesTesting has 全部测速 go on while the snapshot is taken.
func proxiesTesting(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	proxyGrid(t, api, s, tt)
	api.Delay = time.Second
	s.env.RunThen = func(job func() error, _ func(error)) { go func() { _ = job() }() }
	click(t, tt, i18n.T("全部测速"))
	deadline := time.Now().Add(20 * time.Second)
	for api.Proxies().TestDone < 3 {
		if time.Now().After(deadline) {
			t.Fatal("the test does not go on")
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Cleanup(func() { _ = api.CancelDelayTests() })
}

// proxyChain shows a chain in force.
func proxyChain(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	if _, err := api.SetProxyChains([]model.ProxyChain{{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	s.navigate(env.Proxies, "中转")
	tt.Frame()
}

// chainError saves a new chain that has no nodes yet, which the dialog refuses
// under its fields (env.DialogError).
func chainError(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
	t.Helper()
	more, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.T("更多"))
	if !ok {
		t.Fatalf("no menu of the page: %q", tt.Texts())
	}
	tt.ClickAt(more.Bounds.X+more.Bounds.W/2, more.Bounds.Y+more.Bounds.H/2)
	for _, label := range []string{"链式代理…", "新建链路"} {
		pass(tt, time.Second)
		click(t, tt, i18n.T(label))
	}
	pass(tt, time.Second)
	tt.Type("中转")
	click(t, tt, i18n.T("保存"))
	pass(tt, time.Second)
	if want := i18n.Tf("第 %d 跳还没有选择。", 1); !tt.HasText(want) {
		t.Fatalf("no %q: %q", want, tt.Texts())
	}
}

// stoppedWithNode stops the core, which leaves the manual nodes.
func stoppedWithNode(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	if _, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
		t.Fatal(err)
	}
	stopCore(t, api, s, tt)
}
