package view

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// newTrayState is the panel over a, off the Mac as goos's; "" is the Mac's. Its
// jobs end off the UI thread, and are seen in the next frame.
func newTrayState(t *testing.T, a *trayAPI, goos string) (*panelTestHost, *trayPanel, *ui.Tester) {
	t.Helper()
	h, p, tt := newTrayPanelStill(a, goos == "")
	if goos != "" {
		p.setOS(goos)
	}
	tt.Frame()
	return h, p, tt
}

func trayButtons(tt *ui.Tester) (names []string) {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && !a.Disabled {
			names = append(names, a.Name)
		}
	}
	return names
}

// TestTrayPanelErrorActions: what has failed says why, with what helps: another
// port, a download, or the logs and another try (specs/tray-panel §3).
func TestTrayPanelErrorActions(t *testing.T) {
	const portErr = "端口 7890 被其他程序占用（ClashX Pro，PID 5120）。请退出该程序。\n详情"
	for _, tc := range []struct {
		name            string
		set             func(*testing.T, *trayAPI)
		port            int
		says, not       []string
		buttons, others []string
	}{
		{name: "port", set: trayCore(model.CoreError, portErr, model.CoreErrorPort), port: 7891,
			says:    []string{"连接失败", "端口 7890 被其他程序占用（ClashX Pro，PID 5120）", "可改用 7891，或退出占用它的程序"},
			not:     []string{"请退出该程序", "详情"},
			buttons: []string{"换端口"}, others: []string{"查看日志", "重试", "下载内核"}},
		{name: "no other port", set: trayCore(model.CoreError, portErr, model.CoreErrorPort),
			says:    []string{"连接失败", "请退出该程序"},
			not:     []string{"可改用"},
			buttons: []string{"查看日志", "重试"}, others: []string{"换端口", "下载内核"}},
		{name: "missing", set: trayCore(model.CoreMissing, "", ""),
			says:    []string{"连接失败", "Mihomo 内核文件不存在或无法执行"},
			buttons: []string{"下载内核"}, others: []string{"查看日志", "重试", "换端口"}},
		{name: "other", set: trayCore(model.CoreError, "配置解析失败：第 3 行", ""),
			says:    []string{"连接失败", "配置解析失败：第 3 行"},
			buttons: []string{"查看日志", "重试"}, others: []string{"换端口", "下载内核"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTrayAPI(t)
			tc.set(t, a)
			a.port = tc.port
			_, p, tt := newTrayState(t, a, "")
			settled := func() bool { tt.Frame(); return p.work.portFor == "" || !p.work.portBusy }
			waitUntil(t, settled)
			for _, s := range tc.says {
				if !tt.HasText(s) {
					t.Errorf("no %q: %q", s, tt.Texts())
				}
			}
			for _, s := range append(tc.not, "内核未启动", "启动内核") {
				if tt.HasText(s) {
					t.Errorf("%q is there: %q", s, tt.Texts())
				}
			}
			has := trayButtons(tt)
			for _, b := range tc.buttons {
				if !slices.Contains(has, b) {
					t.Errorf("no %s: %q", b, has)
				}
			}
			for _, b := range tc.others {
				if slices.Contains(has, b) {
					t.Errorf("%s is offered: %q", b, has)
				}
			}
			alerts := 0
			for _, e := range tt.AccessAll() {
				if e.Role == ui.RoleAlert {
					alerts++
				}
			}
			if alerts != 1 {
				t.Errorf("the reason is told as %d alerts", alerts)
			}
		})
	}
}

// TestTrayPanelErrorButtonsAct: each does what it says.
func TestTrayPanelErrorButtonsAct(t *testing.T) {
	a := newTrayAPI(t)
	trayCore(model.CoreError, "端口 7890 被占用", model.CoreErrorPort)(t, a)
	a.port, a.portWait = 7892, make(chan struct{}) // 7891 is taken in the fake
	h, _, tt := newTrayState(t, a, "")
	// Until a port is known there is nothing to change to, nor another button
	// that would then give way to this one.
	if b, ok := tt.AccessByRole(ui.RoleButton, "换端口"); !ok || !b.Disabled {
		t.Fatalf("while a port is looked for: %+v, %q", b, tt.Texts())
	}
	close(a.portWait)
	trayWait(t, tt, "可改用 7892")
	trayClick(t, tt, "换端口")
	if got := a.Settings().MixedPort; got != 7892 {
		t.Errorf("the port is %d", got)
	}
	if h.jobs != 1 || len(h.failed) != 0 {
		t.Errorf("%d jobs, failed %q", h.jobs, h.failed)
	}

	a = newTrayAPI(t)
	trayCore(model.CoreError, "x", "")(t, a)
	h, _, tt = newTrayState(t, a, "")
	trayClick(t, tt, "查看日志")
	if !slices.Equal(h.opened, []string{OpenLogs}) {
		t.Errorf("查看日志 opened %q", h.opened)
	}

	a = newTrayAPI(t)
	trayCore(model.CoreMissing, "", "")(t, a)
	a.download = model.CoreDownload{Error: "连接超时"}
	_, _, tt = newTrayState(t, a, "")
	if !tt.HasText("连接超时") {
		t.Errorf("why the download failed is not told: %q", tt.Texts())
	}
	a.download = model.CoreDownload{Active: true, Phase: "下载", Version: "v1", Bytes: 1 << 20, Total: 2 << 20}
	tt.Frame()
	if !tt.HasText("50%") || slices.Contains(trayButtons(tt), "下载内核") {
		t.Errorf("while downloading: %q", tt.Texts())
	}
}

// TestTrayPanelTUNHelper: before the helper of TUN is installed, or installed
// anew, the panel says what it is; a no changes nothing (specs/tray-panel §3).
func TestTrayPanelTUNHelper(t *testing.T) {
	for _, tc := range []struct {
		name, text, ok string
		reinstall      bool
	}{
		{"none", "它随系统运行，为 TUN 模式创建虚拟网卡。需要管理员密码，Lanflow 更新后可能要再输一次。", "安装并开启", false},
		{"outdated", "Lanflow 或内核更换版本后，要重装组件才能用 TUN 模式。需要管理员密码。", "重新安装", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTrayAPI(t)
			if tc.reinstall {
				a.SetHelperStale()
			}
			h, _, tt := newTrayState(t, a, "")
			if tt.HasText("需重装组件") != tc.reinstall {
				t.Errorf("需重装组件 under the name: %q", tt.Texts())
			}
			asked := func(want bool) {
				t.Helper()
				tt.Frame()
				if tt.HasText(tc.text) != want {
					t.Fatalf("the explanation shows %v: %q", !want, tt.Texts())
				}
				if sw := traySwitch(t, tt, "TUN 模式"); sw.Checked || sw.Mixed {
					t.Fatalf("the switch is not off: %+v", sw)
				}
				if a.installs.Load() != 0 || len(h.failed) != 0 || len(h.opened) != 0 || a.Status().TUN {
					t.Fatalf("installed %d times, failed %q, opened %q, TUN %v", a.installs.Load(), h.failed, h.opened, a.Status().TUN)
				}
			}
			for _, no := range []func(){
				func() { trayClick(t, tt, "取消") },
				func() { trayTap(t, tt, "TUN 模式") }, // the switch again
				func() { tt.Key(0, ui.KeyEscape) },
			} {
				asked(false)
				trayTap(t, tt, "TUN 模式")
				asked(true)
				no()
				asked(false)
				if !tt.Focused("TUN 模式") {
					t.Error("the focus is not on the switch again")
				}
			}

			trayTap(t, tt, "TUN 模式")
			trayClick(t, tt, tc.ok)
			waitUntil(t, func() bool { tt.Frame(); return traySwitch(t, tt, "TUN 模式").Checked })
			if a.installs.Load() != 1 || !a.Status().TUN || tt.HasText(tc.text) || tt.HasText("需重装组件") {
				t.Errorf("after %s: installed %d times, TUN %v, %q", tc.ok, a.installs.Load(), a.Status().TUN, tt.Texts())
			}
			if len(h.failed) != 0 || !slices.Equal(h.oks, []string{"TUN 模式已开启"}) { // which shows once the panel is closed
				t.Errorf("told of %q %q", h.failed, h.oks)
			}
		})
	}
}

// TestTrayPanelTUNHelperOutlives: the system's prompt takes the focus, which
// closes the panel. The next one shows that TUN is on its way, and a failure is
// notified; that the user closed the prompt is none.
func TestTrayPanelTUNHelperOutlives(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		failed int
	}{{"refused", app.ErrAuthCanceled, 0}, {"failed", errors.New("磁盘已满"), 1}, {"done", nil, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTrayAPI(t)
			answer := make(chan error)
			a.install = func() error { return <-answer }
			h := &panelTestHost{api: a, macOS: true, async: true}
			tr := &tray{h: panelHostAdapter{h}}
			first := newTrayPanel(tr, tr.h)
			tt := ui.NewTester(first.View, trayPanelWidth, trayPanelMaxH)
			trayTap(t, tt, "TUN 模式")
			waitUntil(t, func() bool { tt.Frame(); return tt.HasText("安装并开启") }) // found out off the UI thread
			trayClick(t, tt, "安装并开启")
			waitUntil(t, func() bool { return a.installs.Load() == 1 })
			first.work.gone(first)

			tt = ui.NewTester(newTrayPanel(tr, tr.h).View, trayPanelWidth, trayPanelMaxH)
			tt.Frame()
			if sw := traySwitch(t, tt, "TUN 模式"); !sw.Mixed || sw.Value != "正在开启…" || sw.Disabled {
				t.Fatalf("in the next panel: %+v", sw)
			}
			trayTap(t, tt, "TUN 模式") // cannot be called off
			if tt.HasText("安装并开启") {
				t.Fatalf("asked again: %q", tt.Texts())
			}
			answer <- tc.err
			waitUntil(t, func() bool { tt.Frame(); return !traySwitch(t, tt, "TUN 模式").Mixed })
			if on := traySwitch(t, tt, "TUN 模式").Checked; on != (tc.err == nil) {
				t.Errorf("TUN shows %v after it", on)
			}
			if len(h.failed) != tc.failed || a.installs.Load() != 1 {
				t.Errorf("notified %q, installed %d times", h.failed, a.installs.Load())
			}
		})
	}
}

// TestTrayPanelTUNWhileStopped: a stopped core does not say that TUN is off,
// what is set does, as on 概览.
func TestTrayPanelTUNWhileStopped(t *testing.T) {
	a := newTrayAPI(t)
	if err := a.Fake.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := a.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	trayCore(model.CoreStopped, "", "")(t, a)
	_, _, tt := newTrayState(t, a, "")
	if !traySwitch(t, tt, "TUN 模式").Checked {
		t.Error("TUN shows off while the core is stopped, though it is set on")
	}
}

// staleHelper is a helper that is there, and does not fit.
type staleHelper struct{ *trayAPI }

func (staleHelper) TUNHelperInstalled() bool { return true }

// TestBackgroundTUNReinstall: the tray's own menu does not turn TUN on through
// a helper that no longer fits; the window asks about it.
func TestBackgroundTUNReinstall(t *testing.T) {
	a := newTrayAPI(t)
	a.SetHelperStale()
	opened := make(chan string, 1)
	b := NewBackground(staleHelper{a}, BackgroundOptions{ShowWindow: func(arg string) { opened <- arg }})
	b.setTUN(true)
	select {
	case arg := <-opened:
		if arg != OpenTUN {
			t.Errorf("opened %q", arg)
		}
	case <-time.After(time.Second):
		t.Error("the window was not asked")
	}
	if a.Status().TUN {
		t.Error("TUN was turned on")
	}
}

// TestTrayPanelHelperPermission: the switch of TUN shows how the permission of
// its helper stands, with permission-on-use's own parts.
func TestTrayPanelHelperPermission(t *testing.T) {
	a := newTrayAPI(t)
	a.SetPermission(perm.Helper, perm.NotAsked, false)
	_, _, tt := newTrayState(t, a, "")
	if tt.HasText("等待系统授权…") || slices.Contains(trayButtons(tt), "安装…") {
		t.Fatalf("something is said while nothing is amiss: %q", tt.Texts())
	}
	a.SetWaiting(perm.Helper, true)
	tt.Frame()
	if sw := traySwitch(t, tt, "TUN 模式"); !sw.Mixed || sw.Value != "等待系统授权…" || !tt.HasText("等待系统授权…") {
		t.Errorf("while the prompt is up: %+v, %q", sw, tt.Texts())
	}
	a.Calls()
	trayTap(t, tt, "TUN 模式")
	waitUntil(t, func() bool { return slices.Contains(a.Calls(), "cancel helper") })

	a.SetWaiting(perm.Helper, false)
	a.SetPermission(perm.Helper, perm.Restricted, false)
	tt.Frame()
	if sw := traySwitch(t, tt, "TUN 模式"); !sw.Disabled || !tt.HasText("此电脑的管理员不允许") {
		t.Errorf("not allowed: %+v, %q", sw, tt.Texts())
	}
	a.SetPermission(perm.Helper, perm.NotAsked, false)
	a.SetPermissionProblem(perm.Helper, "磁盘已满")
	tt.Frame()
	if !tt.HasText("磁盘已满") {
		t.Errorf("the problem is not told: %q", tt.Texts())
	}
}

// TestTrayPanelRechecksPermissions: as a panel opens, the system is asked anew
// how the permissions stand, off the UI thread.
func TestTrayPanelRechecksPermissions(t *testing.T) {
	a := newTrayAPI(t)
	h := &panelTestHost{api: a, macOS: true}
	tr := &tray{h: panelHostAdapter{h}}
	a.Calls()
	tr.newPanel()
	waitUntil(t, func() bool { return slices.Contains(a.Calls(), "recheck") })
}

// TestTrayPanelPlatforms: Linux has no TUN, and the system proxy the whole row;
// the shortcuts are those of the system (specs/tray-panel §5).
func TestTrayPanelPlatforms(t *testing.T) {
	for _, tc := range []struct {
		os, quit, open string
		tun            bool
	}{{"", "⌘Q", "⌘O", true}, {"windows", "Ctrl+Q", "Ctrl+O", true}, {"linux", "Ctrl+Q", "Ctrl+O", false}} {
		_, _, tt := newTrayState(t, newTrayAPI(t), tc.os)
		if _, ok := tt.AccessByRole(ui.RoleSwitch, "TUN 模式"); ok != tc.tun || tt.HasText("TUN") != tc.tun {
			t.Errorf("%q: TUN is there: %v, %q", tc.os, ok, tt.Texts())
		}
		sw := traySwitch(t, tt, "系统代理").Bounds
		if right := sw.X + sw.W; (right > trayPanelWidth-2*trayPanelPad-2) == tc.tun {
			t.Errorf("%q: the switch of the system proxy ends at %.0f", tc.os, right)
		}
		if b, _ := tt.AccessByRole(ui.RoleButton, "打开 Lanflow"); b.Description != tc.open {
			t.Errorf("%q: the tip of 打开 Lanflow is %q", tc.os, b.Description)
		}
		if b, _ := tt.AccessByRole(ui.RoleButton, "退出"); b.Description != tc.quit {
			t.Errorf("%q: the tip of 退出 is %q", tc.os, b.Description)
		}
	}
}

// TestTrayPanelNoSubscription: there is but one thing to do.
func TestTrayPanelNoSubscription(t *testing.T) {
	a := newTrayAPI(t)
	a.noSubs = true
	a.edit = func(st *model.Status) { st.Core, st.HasSubscriptions = model.CoreStopped, false }
	h, _, tt := newTrayState(t, a, "")
	if !tt.HasText("还没有订阅") {
		t.Errorf("%q", tt.Texts())
	}
	if got, want := trayButtons(tt), []string{"导入订阅", "打开 Lanflow", "退出"}; !slices.Equal(got, want) {
		t.Errorf("buttons %q, want %q", got, want)
	}
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleSwitch {
			t.Errorf("a switch: %q", e.Name)
		}
	}
	trayClick(t, tt, "导入订阅")
	if !slices.Equal(h.opened, []string{""}) {
		t.Errorf("导入订阅 opened %q", h.opened)
	}
	// A core that runs all the same is shown as one.
	a.edit = func(st *model.Status) { st.HasSubscriptions = false }
	tt.Frame()
	if tt.HasText("还没有订阅") || !tt.HasText("已连接") || !tt.HasText("香港 01") {
		t.Errorf("while the core runs: %q", tt.Texts())
	}
}

// TestTrayPanelNode: the node is named as assistive technology says it, with
// its delay, and is the way to its row.
func TestTrayPanelNode(t *testing.T) {
	a := newTrayAPI(t)
	delay := 86
	a.proxies = func(px *model.ProxySnapshot) {
		pr := px.Proxies["东京 03"]
		pr.Delay = delay
		px.Proxies["东京 03"] = pr
	}
	_, p, tt := newTrayState(t, a, "")
	node := func(name string) ui.AccessInfo {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, "当前节点，"+name)
		if !ok {
			t.Fatalf("no node %s: %q", name, tt.Texts())
		}
		return b
	}
	k := env.TokensFor(false, false)
	for _, tc := range []struct {
		delay      int
		text, says string
		ink        ui.Color
	}{{86, "86 ms", "86 毫秒", k.Nav}, {300, "300 ms", "300 毫秒", k.Nav}, {301, "301 ms", "301 毫秒", k.WarnText},
		{801, "801 ms", "801 毫秒", k.BadText}, {-1, "超时", "超时", k.BadText}} {
		delay = tc.delay
		tt.Frame()
		if got := node("东京 03").Value; got != tc.says {
			t.Errorf("%d: reads %q, want %q", tc.delay, got, tc.says)
		}
		i := slices.IndexFunc(layoutOf(tt), func(e *laidOut) bool { return e.text == tc.text })
		if i < 0 {
			t.Errorf("%d: no %q: %q", tc.delay, tc.text, tt.Texts())
		} else if e := layoutOf(tt)[i]; e.ink != tc.ink { // the head comes first
			t.Errorf("%d: in %v, want %v", tc.delay, e.ink, tc.ink)
		}
	}

	// Through the groups to the node; a click has the list show its group.
	if err := a.SelectProxy("节点选择", "自动选择"); err != nil {
		t.Fatal(err)
	}
	p.selectGroup("流媒体")
	p.searching, p.query = true, "x"
	tt.Frame()
	b := node("香港 01").Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
	if p.group != "节点选择" || p.searching || p.query != "" {
		t.Errorf("the list shows %q, search %q", p.group, p.query)
	}

	if err := a.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := node("直连"); d.Value != "" {
		t.Errorf("in direct mode the delay is %q", d.Value)
	}
	if err := a.SetMode(model.ModeRule); err != nil {
		t.Fatal(err)
	}

	if err := a.SelectProxy("节点选择", "东京 03"); err != nil {
		t.Fatal(err)
	}
	// A core that stopped leaves its groups: the last node is still named.
	p.tr.refresh(false)
	a.edit = func(st *model.Status) { st.Core = model.CoreStopped }
	p.tr.refresh(false)
	tt.Frame()
	if !slices.Contains(tt.Texts(), "东京 03") {
		t.Errorf("the last node is not named: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "当前节点，东京 03"); ok {
		t.Error("it can be clicked while there is no list")
	}
	// Those of another subscription than the one in use are not its.
	id := a.Status().CurrentSubscription
	for _, other := range []bool{true, false} {
		a.edit = func(st *model.Status) {
			if st.Core = model.CoreStopped; other {
				st.CurrentSubscription = id + "-other"
			}
		}
		tt.Frame()
		if slices.Contains(tt.Texts(), "东京 03") == other {
			t.Errorf("another subscription in use: %v, and %q", other, tt.Texts())
		}
	}
}

// TestTrayPanelMoreMenu: what is in ⋯, what each does, and that the terminal
// commands take its place.
func TestTrayPanelMoreMenu(t *testing.T) {
	a := newTrayAPI(t)
	capture := func(on bool) {
		t.Helper()
		if err := app.EditSettings(a, func(s *model.Settings) { s.CaptureEnabled = on }); err != nil {
			t.Fatal(err)
		}
	}
	capture(false)
	h, p, tt := newTrayState(t, a, "")
	closed := 0
	p.close = func() { closed++ }
	trayClick(t, tt, "更多")
	if tt.HasText("打开抓包") {
		t.Errorf("without HTTPS capture: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	capture(true)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "HTTPS 解密"); ok {
		t.Error("the row of HTTPS decryption shows while there is none")
	}
	trayMore(t, tt, "打开抓包")
	trayMore(t, tt, "反馈问题…")
	if !slices.Equal(h.opened, []string{OpenCapture, OpenFeedback}) || closed != 2 {
		t.Errorf("opened %q, closed %d times", h.opened, closed)
	}

	trayMore(t, tt, "复制终端代理命令")
	tt.Frame()
	if !tt.HasText("fish") || tt.HasText("反馈问题…") {
		t.Fatalf("the commands are not in its place: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("fish") || closed != 2 {
		t.Fatalf("Escape: %q, closed %d times", tt.Texts(), closed)
	}
	trayClick(t, tt, "更多") // it starts over
	if tt.HasText("fish") || !tt.HasText("反馈问题…") {
		t.Fatalf("opened again: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	p.copiedUntil = time.Now().Add(time.Hour)
	tt.Frame()
	if !tt.HasText("已复制") {
		t.Errorf("已复制 is not told: %q", tt.Texts())
	}

	// The row of a decryption under way ends it; the menu has no way in then.
	trayDecrypts(t, a)
	tt.Frame()
	if !traySwitch(t, tt, "HTTPS 解密").Checked {
		t.Error("HTTPS 解密 is not on")
	}
	trayClick(t, tt, "更多")
	if tt.HasText("打开抓包") {
		t.Errorf("while decrypting: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	trayTap(t, tt, "HTTPS 解密")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "HTTPS 解密"); ok || a.CaptureStatus().Enabled {
		t.Error("the row is still there")
	}
}

// TestTrayPanelShortcuts: ⌘O opens the window and ⌘Q quits, from anywhere in
// the panel; Escape closes what is open, one at a time.
func TestTrayPanelShortcuts(t *testing.T) {
	h, p, tt := newTrayState(t, newTrayAPI(t), "")
	closed := 0
	p.close = func() { closed++ }
	tt.Key(ui.Cmd, ui.KeyO)
	if !slices.Equal(h.opened, []string{""}) || closed != 1 {
		t.Errorf("⌘O: opened %q, closed %d times", h.opened, closed)
	}
	tt.Key(ui.Cmd, ui.KeyQ)
	if h.quits != 1 || closed != 2 {
		t.Errorf("⌘Q: quit %d times, closed %d", h.quits, closed)
	}

	trayTap(t, tt, "TUN 模式")
	trayClick(t, tt, "更多")
	menu := func() bool { return tt.HasText("反馈问题…") }
	asked := func() bool { return tt.HasText("安装并开启") }
	if !menu() || !asked() {
		t.Fatalf("%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if menu() || !asked() {
		t.Errorf("the first Escape: menu %v, question %v", menu(), asked())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if asked() {
		t.Errorf("the second Escape: %q", tt.Texts())
	}
}

// TestTrayPanelStatusTold: a screen reader reads out how the connection comes
// to stand, an error at once, and what is asked.
func TestTrayPanelStatusTold(t *testing.T) {
	a := &trayStatusAPI{Fake: fake.NewInstant(), st: model.Status{Core: model.CoreStopped, HasSubscriptions: true}}
	_, _, tt := newTrayPanelTester(t, a, true)
	tt.UseScreenReader()
	tt.Frame()
	tt.Announcements()
	a.st.Core = model.CoreRunning
	a.st.SystemProxy = true
	tt.Frame()
	if said := tt.Announcements(); !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "已连接") }) {
		t.Errorf("announced %q", said)
	}
	trayTap(t, tt, "TUN 模式")
	if said := tt.Announcements(); !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "它随系统运行") }) {
		t.Errorf("announced %q", said)
	}
	a.st = model.Status{Core: model.CoreError, CoreError: "x 坏了", HasSubscriptions: true}
	tt.Frame()
	if said := tt.Alerts(); !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "x 坏了") }) {
		t.Errorf("alerts %q", said)
	}
}

// TestTrayPanelRedrawn: a change of what the panel alone shows is drawn.
func TestTrayPanelRedrawn(t *testing.T) {
	h := panelHostAdapter{&panelTestHost{api: newTrayAPI(t), macOS: true}}
	drawn := 0
	tr := &tray{h: h}
	tr.panelUI = newTrayPanel(tr, h)
	tr.panelUI.redraw = func() { drawn++ }
	for i, topic := range []app.Topic{app.TopicPerms, app.TopicCoreDownload} {
		if tr.changed(topic); drawn != i+1 {
			t.Errorf("after %s: drawn %d times", topic, drawn)
		}
	}
}

// TestTrayPanelWhileStarting: what needs the core is out of use as soon as its
// start is asked for, though the status does not say so yet.
func TestTrayPanelWhileStarting(t *testing.T) {
	api := newTraySlowAPI()
	if err := api.Fake.StopCore(); err != nil {
		t.Fatal(err)
	}
	_, tt := newSlowPanel(t, api)
	for _, starting := range []bool{false, true} {
		if starting {
			trayTap(t, tt, "内核开关")
			waitCall(t, api.starts, "StartCore")
			tt.Frame()
		}
		for _, label := range []string{"系统代理", "TUN 模式"} {
			if sw := traySwitch(t, tt, label); sw.Disabled != starting {
				t.Errorf("starting %v: %s disabled %v", starting, label, sw.Disabled)
			}
		}
	}
}

// The first request's own item is what a click answers.
func TestTrayPanelConsentClick(t *testing.T) {
	h, _, tt := newTrayState(t, newTrayAPI(t), "")
	var clicked []int
	for i := range 2 {
		h.extra = append(h.extra, &mygo.MenuItem{Label: "待授权", ToolTip: i18n.Tf("允许「%s」读取敏感内容吗？", "claude"),
			Click: func(*mygo.MenuItem, *mygo.Window) { clicked = append(clicked, i) }})
	}
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, "允许「claude」读取敏感内容吗？")
	if !ok || b.Description != "还有 1 个请求" {
		t.Fatalf("%+v, %q", b, tt.Texts())
	}
	tt.ClickAt(b.Bounds.X+20, b.Bounds.Y+b.Bounds.H/2)
	if !slices.Equal(clicked, []int{0}) {
		t.Errorf("clicked %v", clicked)
	}
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	tt.Frame()
	if !slices.Contains(tt.Texts(), "1 more request") {
		t.Errorf("in English: %q", tt.Texts())
	}
}

// TestTrayPanelHelperElsewhere: while the helper is removed on another page
// the switch stays as it is, and a click neither turns TUN off nor calls the
// removal off.
func TestTrayPanelHelperElsewhere(t *testing.T) {
	a := newTrayAPI(t)
	if err := a.Fake.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := a.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	a.SetPermission(perm.Helper, perm.Allowed, false)
	a.SetWaiting(perm.Helper, true)
	_, _, tt := newTrayState(t, a, "")
	if sw := traySwitch(t, tt, "TUN 模式"); !sw.Checked || sw.Mixed || !sw.Disabled || tt.HasText("等待系统授权…") {
		t.Errorf("while it is removed elsewhere: %+v, %q", sw, tt.Texts())
	}
	a.Calls()
	_ = tt.Click("TUN 模式")
	tt.Frame()
	if calls := a.Calls(); len(calls) != 0 || !a.Status().TUN {
		t.Errorf("a click did %q, TUN %v", calls, a.Status().TUN)
	}

	// Once the user is known to have agreed there is nothing to call off.
	if err := a.SetTUN(false); err != nil {
		t.Fatal(err)
	}
	a.SetAgreed(true)
	tt.Frame()
	if sw := traySwitch(t, tt, "TUN 模式"); sw.Value != "正在处理" || slices.Contains(trayButtons(tt), "取消") {
		t.Errorf("once agreed: %+v, %q", sw, trayButtons(tt))
	}
	a.Calls()
	trayTap(t, tt, "TUN 模式")
	tt.Frame()
	if calls := a.Calls(); len(calls) != 0 {
		t.Errorf("a click then did %q", calls)
	}
}

// TestTrayPanelKeychain: a core that waits for the keychain is 未连接 with the
// reason, and the window asks for it, whatever was clicked (specs/tray-panel
// §3).
func TestTrayPanelKeychain(t *testing.T) {
	for _, tc := range []struct {
		name  string
		known bool // that it waits, before the click
		click string
		opens string
	}{{"button", true, "继续", OpenConnect}, {"switch", true, "内核开关", OpenConnect}, {"proxy", true, "系统代理", OpenProxy}, {"first start", false, "内核开关", OpenConnect}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTrayAPI(t)
			trayNeedsKeychain(t, a)
			if !tc.known {
				a.edit = func(st *model.Status) { st.NeedsKeychain = false }
			}
			h, _, tt := newTrayState(t, a, "")
			const line = "启动需要读取节点密码"
			if tt.HasText(line) != tc.known || !tt.HasText("未连接") || tt.HasText("连接失败") {
				t.Fatalf("%q", tt.Texts())
			}
			if tc.name == "button" {
				trayClick(t, tt, tc.click)
			} else {
				clickSwitch(t, tt, tc.click)
			}
			waitUntil(t, func() bool { tt.Frame(); return len(h.opened) > 0 })
			if !slices.Equal(h.opened, []string{tc.opens}) || len(h.failed) != 0 {
				t.Errorf("opened %q, failed %q", h.opened, h.failed)
			}
			if calls := a.Calls(); slices.Contains(calls, "request keychain") || a.Status().Core != model.CoreStopped {
				t.Errorf("the panel asked by itself: %q", calls)
			}
		})
	}
}

type keychainTUN struct{ *trayAPI }

func (keychainTUN) SetTUN(bool) error {
	return &app.AuthError{Permission: perm.Keychain, State: perm.Denied}
}

// TestTrayTUNKeychain: nor does the panel ask on the way to TUN, in the words
// it has for TUN's helper.
func TestTrayTUNKeychain(t *testing.T) {
	for on, want := range map[bool]string{true: OpenTUN, false: OpenTUNOff} {
		h := &panelTestHost{api: keychainTUN{newTrayAPI(t)}, macOS: true}
		w := newTrayWork(panelHostAdapter{h})
		p := &trayPanel{}
		w.shows(p)
		w.turnTUN(on)
		waitUntil(t, func() bool { w.drain(); return len(h.opened) > 0 })
		if !slices.Equal(h.opened, []string{want}) || p.tunAsk != nil || len(h.failed) != 0 {
			t.Errorf("on=%v: opened %q, asked %+v, failed %q", on, h.opened, p.tunAsk, h.failed)
		}
	}
}

// TestOpenConnect: the window that the panel opens asks, and connects.
func TestOpenConnect(t *testing.T) {
	api, s, tt := newTest(t)
	api.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	s.navigate(env.Rules, "")
	s.Open(OpenConnect)
	waitText(t, tt, "需要访问钥匙串")
	if api.Status().Core != model.CoreStopped || s.page != env.Overview {
		t.Fatalf("core %v, on %v", api.Status().Core, s.page)
	}
	waitText(t, tt, "启动需要读取节点密码") // on the card, under the question
	pass(tt, time.Second)         // the question is in place
	tt.Frame()
	var yes ui.Rect // the question's, over the card's
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "继续" {
			yes = a.Bounds
		}
	}
	tt.ClickAt(yes.X+yes.W/2, yes.Y+yes.H/2)
	waitUntil(t, func() bool { tt.Frame(); return api.Status().Core == model.CoreRunning })
}
