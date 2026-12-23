package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/logs"
)

// ---- 常规 ----

func (p *Page) general(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	if env.PhoneUI && e.Phone {
		p.phoneGeneral(c, t, s) // list rows (phone_general.go)
		return
	}
	tray := i18n.T("隐藏到托盘")
	if e.Mac {
		tray = i18n.T("隐藏到菜单栏")
	}
	// Two columns at ≥1100 pt (docs/design.md §5.8): 常规 and the shortcuts
	// on the left, data, backup and about on the right.
	env.Columns(c, 24, func() {
		e.Kit.Section(c, i18n.T("常规"), "", func() {
			if e.Mobile {
				// iOS and Android have no login item, window, tray or
				// system proxy: only the look and the language.
				p.lookRows(c, s)
				return
			}
			loginDesc := ""
			if e.Windows {
				if s.RunAsAdmin {
					loginDesc = i18n.T("通过任务计划程序以管理员权限开机启动，无需每次确认 UAC")
				} else {
					loginDesc = i18n.T("登录 Windows 时自动启动澜流后台服务")
				}
			}
			p.switchRow(c, i18n.T("开机时启动"), loginDesc, s.OpenAtLogin, func(on bool) { s.OpenAtLogin = on; p.save(s, "", nil) })
			if e.Windows {
				adminDesc := i18n.T("启动时请求管理员权限，用于安装和使用 TUN 模式及管理内核")
				if e.Elevated {
					adminDesc = i18n.T("当前已以管理员身份运行；开启后每次启动均请求管理员权限")
				}
				p.switchRow(c, i18n.T("默认使用管理员启动"), adminDesc, s.RunAsAdmin, func(on bool) {
					s.RunAsAdmin = on
					p.saveThen(s, func(err error) {
						if err != nil {
							p.e.Toast(err.Error(), true)
							return
						}
						if on && !e.Elevated && p.relaunchElevated != nil {
							e.Confirm(i18n.T("以管理员身份重新启动？"), i18n.T("已开启「默认使用管理员启动」。是否立即以管理员身份重新启动澜流，使管理员权限和开机启动配置生效？"), i18n.T("立即重启"), false, p.relaunchElevated)
						}
					})
				})
				if s.RunAsAdmin && !e.Elevated && p.relaunchElevated != nil {
					p.sectionBanner(c, "info", i18n.T("当前以普通用户身份运行，以管理员身份重启后生效。"), func() {
						ui.Button(c, i18n.T("以管理员身份重启")).OnClick(p.relaunchElevated)
					})
				}
			}
			p.switchRow(c, i18n.T("启动后自动开启系统代理"), "", s.AutoSystemProxy, func(on bool) { s.AutoSystemProxy = on; p.save(s, "", nil) })
			where := i18n.T("通知区域")
			if e.Mac {
				where = i18n.T("菜单栏")
			}
			p.switchRow(c, i18n.T("启动时不显示窗口"), i18n.Tf("仅在%s显示图标", where), s.SilentStart, func(on bool) { s.SilentStart = on; p.save(s, "", nil) })
			closeOpts := []string{tray, i18n.T("退出澜流")}
			closeVal := closeOpts[1]
			if s.CloseToTray {
				closeVal = closeOpts[0]
			}
			p.selectRow(c, i18n.T("关闭窗口时"), "", closeVal, closeOpts, func(v string) { s.CloseToTray = v == closeOpts[0]; p.save(s, "", nil) })
			p.lookRows(c, s)
		})
		if env.PhoneUI && e.Mobile && env.Material() { // no 抓包 on Android; the VPN's notification and the battery instead
			p.phoneAndroidNotifyBattery(c, s)
		} else {
			e.Kit.Section(c, i18n.T("功能"), "", func() {
				p.switchRow(c, i18n.T("抓包（HTTPS 解密）"), i18n.T("显示「抓包」页，可按域名或程序解密 HTTPS 请求；关闭时同时停止解密"), s.CaptureEnabled, func(on bool) {
					s.CaptureEnabled = on
					p.save(s, "", nil)
				})
			})
		}
		if e.Mac {
			p.menuBarSection(c, t, s)
		}
		if !e.Mobile { // no global shortcuts on iOS and Android
			e.Kit.Section(c, i18n.T("全局快捷键"), i18n.T("在任何应用中按下即可触发；留空即关闭"), func() { p.shortcutRows(c, t, s) })
		}
	}, func() {
		e.Kit.Section(c, i18n.T("数据"), "", func() {
			if !e.Mobile { // the system keeps the app's folder to itself
				e.Kit.Row(c, i18n.T("配置文件夹"), e.API.ConfigDir(), func() {
					ui.Button(c, revealLabel(e)).OnClick(func() { env.RevealInFolder(e.API.ConfigDir()) })
				})
			}
			e.Kit.Row(c, i18n.T("导出 / 导入设置"), i18n.T("设置、覆写与自定义规则保存为 lanflow.yaml；导入会按文件内容应用"), func() {
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, i18n.T("导出…")).Clicked() {
						p.export.open, p.export.subs = true, false
					}
					if ui.Button(c, i18n.T("导入…")).Clicked() {
						go p.importSettings()
					}
				})
			})
			e.Kit.Row(c, i18n.T("诊断信息"), i18n.T("把日志、运行时配置和网络状态打包成 ZIP，便于排查问题；节点地址、密码和订阅令牌已去除"), func() {
				if ui.Button(c, i18n.T("导出诊断信息…")).Clicked() {
					go logs.ExportDiagnostics(e)
				}
			})
			p.cacheRow(c)
		})
		e.Kit.Section(c, i18n.T("关于"), "", func() {
			ui.Row(c).Gap(12).MinHeight(56).PaddingX(12).Children(func() {
				ui.Column(c).Gap(4).Grow(1).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Baseline).Children(func() {
						ui.Text(c, i18n.T("澜流 Lanflow")).FontWeight(600)
						ui.Text(c, AppVersion()).TextColor(t.TextMuted).FontFeatures("tnum")
					})
					ui.RichText(c).FontSize(12).TextColor(t.TextMuted).Children(func() {
						ui.Text(c, i18n.T("基于 Mihomo（GPL-3.0）· "))
						ui.Link(c, i18n.T("Mihomo 源代码"), "https://github.com/MetaCubeX/mihomo/tree/"+app.PinnedCoreVersion)
						ui.Text(c, " · ")
						ui.Link(c, i18n.T("许可证"), "https://github.com/MetaCubeX/mihomo/blob/"+app.PinnedCoreVersion+"/LICENSE")
					})
				})
			})
			switch {
			case !e.Mobile:
				p.updateRows(c, t, s)
			case env.PhoneUI && env.Material() && p.upd.Enabled(): // iOS: the store updates the app
				p.phoneUpdateRows(c, t, s)
			}
			p.starRow(c)
			p.feedbackRows(c, t, s)
		})
	})
}

// ---- 同步 ----

// syncTab holds 配置同步 (iCloud / folder sync, auto/manual toggle, direct
// import, passphrase encryption) and 备份与同步 (WebDAV backup).
func (p *Page) syncTab(c *ui.Context, t *ui.Theme, s model.Settings) {
	if env.PhoneUI && p.e.Phone {
		p.phoneSync(c, s)
		return
	}
	env.Columns(c, 24, func() {
		p.configSyncSection(c, t)
	}, func() {
		p.backupSection(c, t, s)
	})
}

// portRow is 代理端口 on the desktop: an input that commits on Return or
// when it loses the focus.
func (p *Page) portRow(c *ui.Context, t *ui.Theme, s model.Settings) {
	p.e.Kit.Row(c, i18n.T("代理端口"), i18n.T("HTTP 和 SOCKS5 共用此端口"), func() {
		ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
			if p.portErr == "" {
				p.port.show(strconv.Itoa(s.MixedPort))
			}
			in := ui.TextInput(c.Key("port"), &p.port.text).Width(84).TextAlign(ui.End).FontFeatures("tnum").
				Label(i18n.T("代理端口")).Invalid(p.portErr != "")
			if in.Changed() {
				p.portErr = ""
			}
			if p.port.commit(in) {
				p.commitPort(s)
			}
			if p.portErr != "" {
				ui.Text(c, p.portErr).FontSize(11).TextColor(t.Danger).MaxWidth(320).TextAlign(ui.End)
			}
		})
	})
}

// lookRows are the 外观 and 语言 rows of 常规.
func (p *Page) lookRows(c *ui.Context, s model.Settings) {
	appOpts := []string{i18n.T("跟随系统"), i18n.T("浅色"), i18n.T("深色")}
	appVals := []string{"system", "light", "dark"}
	p.selectRow(c, i18n.T("外观"), "", mapName(s.Appearance, appVals, appOpts), appOpts, func(v string) {
		s.Appearance = mapValue(v, appOpts, appVals)
		p.save(s, "", nil)
	})
	langOpts := []string{i18n.Autonym(i18n.ZH), i18n.Autonym(i18n.EN)}
	langVals := []string{"zh", "en"}
	p.selectRow(c, i18n.T("语言"), "", mapName(s.Language, langVals, langOpts), langOpts, func(v string) {
		s.Language = mapValue(v, langOpts, langVals)
		p.save(s, "", nil)
	})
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
