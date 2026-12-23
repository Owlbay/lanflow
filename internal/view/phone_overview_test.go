package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneVPNSwitch taps 概览's connect button: on starts the core (it
// runs only in the VPN), off stops it; the settings' TUN is left alone.
func TestPhoneVPNSwitch(t *testing.T) {
	api, _, tt := newPhoneTest(t)
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(i18n.T("未连接")) {
		t.Fatalf("stopped core: %q", tt.Texts())
	}
	btn, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("连接 VPN"))
	if !ok || btn.Bounds.W < 100 || btn.Bounds.H < 100 {
		t.Fatalf("connect button: %+v %v", btn.Bounds, ok)
	}
	tapAt(tt, btn.Bounds)
	tun := api.Settings().TUN
	if st := api.Status(); st.Core != model.CoreRunning {
		t.Fatalf("VPN on: core %v", st.Core)
	}
	if api.Settings().TUN != tun {
		t.Fatal("the connect button changed the TUN setting")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(i18n.T("已连接")) {
		t.Fatalf("connected: %q", tt.Texts())
	}
	btn, ok = tt.AccessByRole(ui.RoleSwitch, i18n.T("断开 VPN"))
	if !ok || !btn.Checked {
		t.Fatalf("disconnect button: %+v %v", btn, ok)
	}
	tapAt(tt, btn.Bounds)
	if st := api.Status(); st.Core != model.CoreStopped {
		t.Fatalf("VPN off: core %v", st.Core)
	}
}

// TestPhoneHomeCards: 概览's node card opens the main group in 代理, the
// subscription card 订阅; the exit map is not on 概览.
func TestPhoneHomeCards(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	if tt.HasText(i18n.T("出口地图")) {
		t.Fatal("the exit map is on 概览")
	}
	node, _ := overviewMainNode(api)
	if !tt.HasText(node) {
		t.Fatalf("no current node %q: %q", node, tt.Texts())
	}
	phoneClick(t, tt, i18n.T("当前节点"))
	if s.Page() != env.Proxies {
		t.Fatalf("node card opens %s", s.Page())
	}
	tapTab(t, tt, env.Title(env.Overview))
	phoneClick(t, tt, i18n.T("当前订阅"))
	if s.Page() != env.Subs {
		t.Fatalf("subscription card opens %s", s.Page())
	}
}

// overviewMainNode is the node the main group uses, through its groups.
func overviewMainNode(api *fake.Fake) (string, string) {
	px := api.Proxies()
	groups := map[string]string{}
	for _, g := range px.Groups {
		groups[g.Name] = g.Now
	}
	name := px.MainGroup
	for range 8 {
		now, ok := groups[name]
		if !ok {
			break
		}
		name = now
	}
	return name, px.MainGroup
}

// TestPhoneHomeStates: 概览's button and its lines while connecting and
// after an error, which shows the core's error text.
func TestPhoneHomeStates(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	setCore(s, model.CoreStarting, "")
	tt.Frame()
	if !tt.HasText(i18n.T("正在连接…")) {
		t.Fatalf("starting: %q", tt.Texts())
	}
	setCore(s, model.CoreError, "start mihomo: permission denied")
	tt.Frame()
	if !tt.HasText(i18n.T("连接出错")) || !tt.HasText("start mihomo: permission denied") {
		t.Fatalf("error: %q", tt.Texts())
	}
}

// TestAndroidHome: 概览 on Android has the button of the VPN and its cards.
func TestAndroidHome(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	_, _, tt := newPhoneTest(t)
	tt.Frame()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("断开 VPN"))
	if !ok {
		sw, ok = tt.AccessByRole(ui.RoleSwitch, i18n.T("连接 VPN"))
	}
	if !ok || sw.Bounds.W < 100 || sw.Bounds.H < 100 {
		t.Fatalf("missing large VPN hero switch: %+v %v", sw.Bounds, ok)
	}
	for _, want := range []string{"实时速度", "分流统计", "代理", "直连", "活动连接", "本次流量", "分应用代理", "电池策略"} {
		if !envtestHasScrolled(tt, i18n.T(want)) {
			t.Errorf("Material Home missing %q: %q", want, tt.Texts())
		}
	}
}
