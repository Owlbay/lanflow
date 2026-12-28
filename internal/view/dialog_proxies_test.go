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

// The dialogs of 代理: a node of the user's own, and the chains.
func init() {
	checkedDialogs = append(checkedDialogs,
		checkedDialog{title: "添加节点", snapshot: snapshot{name: "proxies/manual_dialog: add", page: env.Proxies, prep: nodeForm("VMess")}},
		checkedDialog{title: "编辑节点", snapshot: snapshot{name: "proxies/manual_dialog: edit", page: env.Proxies, prep: editNode}},
		checkedDialog{title: "链式代理", snapshot: snapshot{name: "proxies/chains: list", page: env.Proxies, prep: chainList}},
		checkedDialog{title: "新建链路", snapshot: snapshot{name: "proxies/chains: new", page: env.Proxies, prep: chainError}},
		checkedDialog{title: "编辑链路", snapshot: snapshot{name: "proxies/chains: edit", page: env.Proxies, prep: editChain}},
	)
}

// nodeDialogSnapshots are those of these dialogs, on every device.
var nodeDialogSnapshots = []snapshot{
	{name: "dialog-node-add", page: env.Proxies, prep: nodeForm("VMess")},
	{name: "dialog-node-error", page: env.Proxies, prep: nodeError},
	{name: "dialog-node-edit", page: env.Proxies, prep: editNode},
	{name: "dialog-chains", page: env.Proxies, prep: chainList},
	{name: "dialog-chain-edit", page: env.Proxies, prep: editChain},
	{name: "dialog-chain-hop", page: env.Proxies, prep: chooseHop},
}

// clickRow clicks what has role and the name label, at its start, scrolled to if
// need be: beside a switch or a menu at its end.
func clickRow(t *testing.T, tt *ui.Tester, role ui.Role, label string) {
	t.Helper()
	a, ok := tt.AccessByRole(role, label)
	if !ok {
		t.Fatalf("no %q: %q", label, tt.Texts())
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/4, a.Bounds.Y+a.Bounds.H/2)
	tt.Frame()
}

// nodeForm opens the form for a new node and chooses its protocol there.
func nodeForm(protocol string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		clickRow(t, tt, ui.RoleMenuButton, i18n.T("添加节点"))
		if err := tt.ChooseMenuItem(i18n.T("手动填写…")); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		pass(tt, time.Second)
		tt.Frame()
		clickRow(t, tt, ui.RolePopUpButton, i18n.T("协议"))
		pass(tt, time.Second)
		tt.Frame()
		clickRow(t, tt, ui.RoleRadio, protocol)
		pass(tt, time.Second)
		tt.Frame()
		if a, _ := tt.AccessByRole(ui.RolePopUpButton, i18n.T("协议")); a.Value != protocol {
			t.Fatalf("the protocol is %q, not %q", a.Value, protocol)
		}
	}
}

// nodeError saves a node that lacks its password.
func nodeError(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	nodeForm("Trojan")(t, api, s, tt)
	clickRow(t, tt, ui.RoleTextField, i18n.T("节点名称"))
	tt.Type("东京 VPS")
	clickRow(t, tt, ui.RoleTextField, i18n.T("服务器"))
	tt.Type("example.com")
	tt.Frame()
	click(t, tt, i18n.T("保存"))
	pass(tt, time.Second)
	tt.Frame()
	if want := i18n.Tf("请填写「%s」。", i18n.T("密码")); !tt.HasText(want) {
		t.Fatalf("no %q: %q", want, tt.Texts())
	}
}

// editNode opens the form of a node of the user's own.
func editNode(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	if _, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeVLESS, Server: "203.0.113.8", Port: 443,
		UUID: "22222222-2222-2222-2222-222222222222", Flow: "xtls-rprx-vision", UDP: true, TLS: true, SNI: "cdn.example.com",
		ClientFingerprint: "chrome", Network: "ws", WSPath: "/ws", RealityPublicKey: "pubkey", RealityShortID: "abcd"}); err != nil {
		t.Fatal(err)
	}
	stopCore(t, api, s, tt) // which lists them by themselves
	tt.Frame()
	clickRow(t, tt, ui.RoleMenuButton, i18n.Tf("更多 %s", "东京 VPS"))
	if err := tt.ChooseMenuItem(i18n.T("编辑…")); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	pass(tt, time.Second)
	tt.Frame()
}

// chainList opens the list of the chains: one in force, one that is off and one
// that does not work.
func chainList(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	t.Helper()
	if _, err := api.SetProxyChains([]model.ProxyChain{
		{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true},
		{Name: "备用", Hops: []string{"东京 03", "香港 01"}},
	}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickRow(t, tt, ui.RoleMenuButton, i18n.T("更多"))
	if err := tt.ChooseMenuItem(i18n.T("链式代理…")); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	pass(tt, time.Second)
	tt.Frame()
}

// editChain opens a chain of the list.
func editChain(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	chainList(t, api, s, tt)
	clickRow(t, tt, ui.RoleButton, "中转")
	pass(tt, time.Second)
	tt.Frame()
}
