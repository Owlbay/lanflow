package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/logs"
)

// ---- 常规 ----

func (p *Page) general(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	if env.PhoneUI && e.Phone {
		p.phoneGeneral(c, s) // list rows (phone_general.go)
		return
	}
	e.Kit.Section(c, "", "", func() {
		if !e.Mobile { // no login item, window, tray or system proxy there
			p.launchRows(c, s)
		}
		p.languageRows(c, s)
	})
	if env.PhoneUI && e.Mobile && env.Material() { // no 抓包 on Android; the battery instead
		p.phoneAndroidBattery(c, s)
	} else {
		p.captureSection(c, s) // without a title: not under that of another
	}
	p.notifySection(c, s)
	if e.Mac {
		p.menuBarSection(c, t, s)
	}
	if !e.Mobile { // no global shortcuts on iOS and Android
		e.Kit.Section(c, i18n.T("全局快捷键"), "", func() { p.shortcutRows(c, s) })
	}
	p.dataSection(c)
}

// loginRow is 开机时启动 as the system has it: turned off in the system's
// settings, the switch would claim otherwise and could not change that.
func (p *Page) loginRow(c *ui.Context, s model.Settings) {
	asked := ui.Local(ui.Box(c.Key("login-item")).Absolute(), "asked", func() bool { return false })
	if !*asked { // nothing tells of a change in the system's settings
		*asked = true
		p.e.RecheckPermissions()
	}
	n := p.e.PermissionNote(env.PermissionUse{ID: perm.LoginItem, Impact: i18n.T("已在系统设置里关闭")})
	if s.OpenAtLogin && n.Missing {
		p.e.PermissionRow(c, i18n.T("开机时启动"), n, nil)
		return
	}
	p.switchRow(c, i18n.T("开机时启动"), "", s.OpenAtLogin, func(on bool) { s.OpenAtLogin = on; p.save(s, "", nil) })
}

// launchRows are the rows of 常规 a computer alone has: starting up and
// closing the window.
func (p *Page) launchRows(c *ui.Context, s model.Settings) {
	e := p.e
	p.loginRow(c, s)
	p.switchRow(c, i18n.T("启动后自动开启系统代理"), "", s.AutoSystemProxy, func(on bool) { s.AutoSystemProxy = on; p.save(s, "", nil) })
	where, tray := i18n.T("通知区域"), i18n.T("隐藏到托盘")
	if e.Mac {
		where, tray = i18n.T("菜单栏"), i18n.T("隐藏到菜单栏")
	}
	p.switchRow(c, i18n.T("启动时不显示窗口"), i18n.Tf("仅在%s显示图标", where), s.SilentStart, func(on bool) { s.SilentStart = on; p.save(s, "", nil) })
	closeOpts := []string{tray, i18n.T("退出 Lanflow")}
	closeVal := closeOpts[1]
	if s.CloseToTray {
		closeVal = closeOpts[0]
	}
	p.selectRow(c, i18n.T("关闭窗口时"), "", closeVal, closeOpts, func(v string) {
		s.SetCloseWindow(model.CloseQuits)
		if v == closeOpts[0] {
			s.SetCloseWindow(model.CloseHides)
		}
		p.save(s, "", nil)
	})
}

// captureSection is the switch that shows 抓包.
func (p *Page) captureSection(c *ui.Context, s model.Settings) {
	p.e.Kit.Section(c, "", "", func() {
		p.switchRow(c, i18n.T("抓包（HTTPS 解密）"), i18n.T("显示「抓包」页；关闭时停止解密"), s.CaptureEnabled, func(on bool) {
			s.CaptureEnabled = on
			p.save(s, "", nil)
		})
	})
}

// dataSection is 数据: the folder, the settings file, the diagnostics and
// the caches. A phone pushes 导出设置 in place of its dialog.
func (p *Page) dataSection(c *ui.Context) {
	e := p.e
	button := func(label string, onClick func()) {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: label, OnClick: onClick})
	}
	e.Kit.Section(c, i18n.T("数据"), "", func() {
		if !e.Mobile { // the system keeps the app's folder to itself
			e.Kit.Row(c, i18n.T("配置文件夹"), e.API.ConfigDir(), func() {
				button(revealLabel(e), func() { env.RevealInFolder(e.API.ConfigDir()) })
			})
		}
		e.Kit.Row(c, i18n.T("设置文件"), i18n.T("含覆写和自定义规则；导入后立即应用"), func() {
			button(i18n.T("导入…"), func() { go p.importSettings() })
			button(i18n.T("导出…"), func() {
				p.export.subs = false
				if env.PhoneUI && e.Phone {
					p.pushPage(i18n.T("导出设置"), p.phoneExport)
					return
				}
				p.export.open = true
			})
		})
		e.Kit.Row(c, i18n.T("诊断信息"), i18n.T("含日志、运行时配置和网络状态；节点地址、密码和订阅令牌已去除"), func() {
			button(i18n.T("导出…"), func() { go logs.ExportDiagnostics(e) })
		})
		p.cacheRow(c) // 缓存 (caches.go)
	})
}

// ---- 同步 ----

// syncTab holds 配置同步 (iCloud / folder sync, auto/manual toggle, direct
// import, passphrase encryption) and 备份与同步 (WebDAV backup).
func (p *Page) syncTab(c *ui.Context, t *ui.Theme, s model.Settings) {
	// As the tab comes up, and as Lanflow comes back while it shows: here
	// iCloud Drive is offered, and the user may just have turned it on.
	looked := ui.Local(ui.Box(c.Key("icloud-look")).Absolute(), "looked", func() uint32 { return 0 })
	if now := p.e.Fronts() + 1; *looked != now {
		*looked = now
		p.e.Run(func() error { p.e.API.LookForICloud(); return nil }, "")
	}
	if env.PhoneUI && p.e.Phone {
		p.phoneSync(c, s)
		return
	}
	p.configSyncSection(c, t)
	p.backupSection(c, t, s)
}

// portRow is 代理端口 on the desktop: an input that commits on Return or
// when it loses the focus.
func (p *Page) portRow(c *ui.Context, s model.Settings) {
	p.e.Kit.Row(c, i18n.T("代理端口"), i18n.T("HTTP 和 SOCKS5 共用"), func() {
		fieldColumn(c, &p.portErr, func() {
			if p.portErr == "" {
				p.port.show(strconv.Itoa(s.MixedPort))
			}
			in := rowInput(c, "port", &p.port.text, 84, p.portErr).Keyboard(ui.KeyboardNumber).TextAlign(ui.End).FontFeatures("tnum").Label(i18n.T("代理端口"))
			if in.Changed() {
				p.portErr = ""
			}
			if p.port.commit(in) {
				p.commitPort(s)
			}
		})
	})
}

// languageRows are 语言, on a phone or a tablet 触感反馈, and 新手引导.
func (p *Page) languageRows(c *ui.Context, s model.Settings) {
	langVals := i18n.Languages
	langOpts := make([]string, len(langVals))
	for i, lang := range langVals {
		langOpts[i] = i18n.Autonym(lang)
	}
	p.menuRow(c, i18n.T("语言"), "", mapName(s.Language, langVals, langOpts), langOpts, func(v string) {
		s.Language = mapValue(v, langOpts, langVals)
		p.save(s, "", nil)
	})
	if p.e.Mobile {
		on := !p.hapticsOff
		if p.boundSwitchRow(c, "haptics", i18n.T("触感反馈"), "", &on, false) {
			p.setHaptics(on)
		}
	}
	p.e.Kit.Row(c, i18n.T("新手引导"), "", func() {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("重新查看"), OnClick: func() { p.e.Navigate(env.Overview, env.OpenGuide) }})
	})
}

// setHaptics turns 触感反馈 on or off, now and for the next start.
func (p *Page) setHaptics(on bool) {
	p.hapticsOff = !on
	env.SetHaptics(on)
	p.e.SaveUIState("haptics", func(u *model.UIState) { u.HapticsOff = !on })
}

func (p *Page) commitPort(s model.Settings) {
	n, err := strconv.Atoi(strings.TrimSpace(p.port.text))
	if err != nil || n < 1 || n > 65535 {
		p.portErr = i18n.T("端口须为 1–65535 之间的数字")
		return
	}
	if n == s.MixedPort {
		p.portErr = ""
		return
	}
	s.MixedPort = n
	p.save(s, i18n.Tf("代理端口已改为 %d", n), func(err error) { p.portErr = err.Error() })
}
