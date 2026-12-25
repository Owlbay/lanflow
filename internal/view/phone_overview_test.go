package view

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneVPNSwitch taps 概览's big switch: on starts the core (it runs only
// in the VPN), off stops it; the settings' TUN is left alone and nothing is
// notified.
func TestPhoneVPNSwitch(t *testing.T) { mobileLooks(t, testPhoneVPNSwitch) }

func testPhoneVPNSwitch(t *testing.T) {
	api, _, tt := newPhoneSketch(t)
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(i18n.T("未连接")) {
		t.Fatalf("stopped core: %q", tt.Texts())
	}
	btn, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("连接 VPN"))
	if !ok || btn.Bounds.W < env.TouchSize || btn.Bounds.H < env.TouchSize {
		t.Fatalf("connect switch: %+v %v", btn.Bounds, ok)
	}
	tun := api.Settings().TUN
	tapAt(tt, btn.Bounds)
	if st := api.Status(); st.Core != model.CoreRunning {
		t.Fatalf("VPN on: core %v", st.Core)
	}
	if api.Settings().TUN != tun {
		t.Fatal("the switch changed the TUN setting")
	}
	pass(tt, time.Second)
	tt.Frame()
	if !tt.HasText(i18n.T("已连接")) || !tt.HasText(i18n.T("已运行")) {
		t.Fatalf("connected: %q", tt.Texts())
	}
	btn, ok = tt.AccessByRole(ui.RoleSwitch, i18n.T("断开 VPN"))
	if !ok || !btn.Checked {
		t.Fatalf("disconnect switch: %+v %v", btn, ok)
	}
	tapAt(tt, btn.Bounds)
	if st := api.Status(); st.Core != model.CoreStopped {
		t.Fatalf("VPN off: core %v", st.Core)
	}
}

// TestPhoneHomeCards: 概览's button and cards open their pages, and the exits
// and the traffic of the day are on it, under the large title.
func TestPhoneHomeCards(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	node, _ := overviewMainNode(api)
	if !tt.HasText(node) {
		t.Fatalf("no current node %q: %q", node, tt.Texts())
	}
	for _, want := range []string{"出口地图", "今天的流量"} {
		if _, ok := tt.Find(i18n.T(want)); !ok {
			t.Errorf("概览 has no %q: %q", want, tt.Texts())
		}
	}
	for _, c := range []struct {
		text string
		page env.Page
	}{
		{i18n.T("切换节点"), env.Proxies},
		{i18n.T("当前订阅，打开订阅页"), env.Subs},
		{i18n.Tn(len(api.Connections()), "%d 个连接，打开连接页", len(api.Connections())), env.Conns},
		{i18n.T("今天的流量，打开统计页"), env.Stats},
	} {
		s.navigate(env.Overview, "")
		s.phoneScroll(env.Overview).Y = 0
		tt.Frame()
		if c.page == env.Stats { // at the page's end
			tt.Scroll(195, 400, 0, 5000)
			pass(tt, time.Second)
			tt.Frame()
		}
		phoneClick(t, tt, c.text)
		if s.Page() != c.page {
			t.Errorf("%q opens %s, want %s", c.text, s.Page(), c.page)
		}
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

// TestPhoneHomeStates: 概览's card while connecting and after an error, which
// shows the core's error text and leads to the log.
func TestPhoneHomeStates(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	setCore(s, model.CoreStarting, "")
	tt.Frame()
	if !tt.HasText(i18n.T("正在连接…")) || !tt.HasText(i18n.T("再点一次可取消")) {
		t.Fatalf("starting: %q", tt.Texts())
	}
	setCore(s, model.CoreError, "start mihomo: permission denied")
	tt.Frame()
	for _, want := range []string{i18n.T("连接失败"), "start mihomo: permission denied", i18n.T("重试")} {
		if !tt.HasText(want) {
			t.Fatalf("error without %q: %q", want, tt.Texts())
		}
	}
	phoneClick(t, tt, i18n.T("查看日志"))
	if s.Page() != env.Logs {
		t.Fatalf("查看日志 opens %s", s.Page())
	}
}

// TestPhoneHomeMenu: iOS has 重启内核 under ⋯, and no terminal command.
func TestPhoneHomeMenu(t *testing.T) {
	mobile.SetLook(mobile.Cupertino)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	_, _, tt := newPhoneSketch(t)
	for _, label := range []string{"全部测速", "更新订阅"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T(label)); !ok {
			t.Errorf("no %q in the top bar", label)
		}
	}
	openPhoneMore(t, tt)
	if !tt.HasText(i18n.T("重启内核")) || tt.HasText(i18n.T("复制终端代理命令")) || tt.HasText(i18n.T("跟随系统")) {
		t.Fatalf("⋯ on iOS: %q", tt.Texts())
	}
}

// openPhoneMore taps the ⋯ of the top bar (the tab of that name is no button).
func openPhoneMore(t *testing.T, tt *ui.Tester) {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.T("更多"))
	if !ok {
		b, ok = tt.AccessByRole(ui.RoleButton, i18n.T("更多"))
	}
	if !ok {
		t.Fatalf("no ⋯: %q", tt.Texts())
	}
	tapAt(tt, b.Bounds)
}

// TestAndroidHome: 概览 on Android is the same column, with the speeds through
// nodes and direct, and the appearance under ⋯. 分应用代理 and 电池 are in 更多.
func TestAndroidHome(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	api, _, tt := newPhoneTest(t)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("断开 VPN")); !ok {
		t.Fatalf("no VPN switch: %q", tt.Texts())
	}
	for _, want := range []string{"代理", "直连", "出口 IP", "已运行", "切换节点"} {
		if !tt.HasText(i18n.T(want)) {
			t.Errorf("概览 missing %q: %q", want, tt.Texts())
		}
	}
	st := api.Status()
	for _, want := range []string{"↓ " + env.FmtSpeed(st.ProxyDown), "↑ " + env.FmtSpeed(st.DirectUp)} {
		if !tt.HasText(want) {
			t.Errorf("no split speed %q: %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"分应用代理", "电池策略"} {
		if tt.HasText(i18n.T(gone)) {
			t.Errorf("概览 still has %q", gone)
		}
	}
	openPhoneMore(t, tt)
	if tt.HasText(i18n.T("重启内核")) {
		t.Errorf("Android restarts with the switch: %q", tt.Texts())
	}
	if err := tt.Click(i18n.T("深色")); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	pass(tt, 300*time.Millisecond) // it waits for the menu to go
	if got := api.Settings().Appearance; got != "dark" {
		t.Errorf("appearance %q", got)
	}
}

// cancelCounter counts the starts called off.
type cancelCounter struct {
	*statusAPI
	cancels int
}

func (a *cancelCounter) CancelStart() error {
	a.cancels++
	return nil
}

// TestPhoneHomeCancel: the big switch, tapped while connecting, calls the
// start off.
func TestPhoneHomeCancel(t *testing.T) {
	starting := model.CoreStarting
	api := &cancelCounter{statusAPI: &statusAPI{Fake: fake.NewInstant(), core: &starting}}
	s := New(api, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, 390, 844)
	btn, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("连接 VPN"))
	if !ok {
		t.Fatalf("no switch: %q", tt.Texts())
	}
	tapAt(tt, btn.Bounds)
	if api.cancels != 1 {
		t.Errorf("CancelStart called %d times", api.cancels)
	}
}

// curveHeight is the least a speed's last minute is high (tiles.go).
const curveHeight = 52

// TestPhoneHomeFits: 360 wide, on both systems, in both languages, light and
// dark, in every state of the core, no text runs out of the page and the
// speeds' curves are not squeezed; with enlarged text the small cards go
// under each other.
func TestPhoneHomeFits(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	states := []struct {
		core model.CoreState
		err  string
	}{
		{core: model.CoreRunning},
		{core: model.CoreStopped},
		{core: model.CoreStarting},
		{core: model.CoreError, err: "listen tcp 127.0.0.1:7890: bind: address already in use"},
		{core: model.CoreMissing},
	}
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			for _, scale := range []float32{1, 1.5, 2} {
				_, s, tt := newPhoneSketch(t)
				i18n.SetLang(lang)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				tt.SetSize(360, 4000) // all of the page
				tt.SetInsets(24, 0, 0, 0)
				for _, dark := range []bool{false, true} {
					tt.SetDark(dark)
					for _, state := range states {
						setCore(s, state.core, state.err)
						tt.Frame()
						tt.Frame()
						where := fmt.Sprintf("look %v, %s, dark %v, ×%v, core %v", look, lang, dark, scale, state.core)
						for _, text := range tt.Texts() {
							if r, ok := tt.Find(text); ok && (r.X < 0 || r.X+r.W > 360.5) {
								t.Errorf("%s: %q runs out: %+v", where, text, r)
							}
						}
						curves := 0
						for _, title := range []string{"下载", "上传"} {
							name := i18n.Tf("%s，最近 60 秒", i18n.T(title))
							for _, a := range tt.AccessAll() {
								if a.Name != name {
									continue
								}
								curves++
								if a.Bounds.H < curveHeight-0.01 {
									t.Errorf("%s: %q is %.1f high", where, name, a.Bounds.H)
								}
							}
						}
						if curves != 2 {
							t.Errorf("%s: %d curves", where, curves)
						}
						down, ok := tt.Find(i18n.T("下载"))
						up, ok2 := tt.Find(i18n.T("上传"))
						stacked := up.X == down.X && up.Y > down.Y
						if !ok || !ok2 || stacked != (scale >= 1.5) {
							t.Errorf("%s: 下载 %+v (%v), 上传 %+v (%v)", where, down, ok, up, ok2)
						}
					}
				}
			}
		}
	}
}

// TestPhoneHomeTouchTargets: what a finger taps on 概览 is at least
// env.TouchSize each way: 今天的流量's title, too, the card's only way to 统计,
// and the modes, whichever is chosen, where enlarged they scroll sideways.
func TestPhoneHomeTouchTargets(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		for _, lang := range i18n.Languages {
			for _, scale := range []float32{1, 2} {
				api, _, tt := newPhoneSketch(t)
				speak(t, api, lang)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				tt.SetSize(360, 4000) // all of the page
				for _, mode := range []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect} {
					if err := api.SetMode(mode); err != nil {
						t.Fatal(err)
					}
					for range 6 { // the chosen one scrolls into view
						tt.Frame()
					}
					where := fmt.Sprintf("look %v, %s, ×%v, %s", look, lang, scale, mode)
					if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T("今天的流量，打开统计页")); !ok {
						t.Errorf("%s: no way to 统计: %q", where, tt.Texts())
					}
					checkTouchTargets(t, tt, where)
				}
			}
		}
	}
}
