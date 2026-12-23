package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/view/env"
)

// ---- 代理 ----

func (p *Page) proxy(c *ui.Context, s model.Settings, st model.Status) {
	e := p.e
	if env.PhoneUI && e.Mobile && env.Material() { // a tablet has it too
		p.phoneAndroidAppProxy(c, s)
	}
	e.Kit.Section(c, "", "", func() {
		// Android's VPN routes through tun0 alone, with no local
		// HTTP/SOCKS5 port to set; iOS keeps its port.
		switch {
		case !env.PhoneUI || !e.Mobile:
			p.portRow(c, s)
		case env.Material():
		case e.Phone:
			p.phonePortRow(c, s)
		default:
			p.portRow(c, s)
		}
		// iOS and Android share no proxy with the network and have no
		// system proxy whose exceptions to edit.
		if !e.Mobile {
			lanDesc := ""
			if s.AllowLAN {
				addr := st.LANAddress
				if addr == "" {
					addr = i18n.T("本机局域网地址")
				}
				lanDesc = i18n.Tf("其他设备可通过 %s:%d 使用代理", addr, s.MixedPort)
			}
			p.switchRow(c, i18n.T("允许局域网连接"), lanDesc, s.AllowLAN, func(on bool) { s.AllowLAN = on; p.save(s, "", nil) })
			if s.AllowLAN && len(s.Advanced.Authentication) == 0 {
				p.sectionBanner(c, "warn", i18n.T("没有设置代理认证：同一网络里的任何设备都能使用这个代理。"), func() {
					env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("设置认证…"), OnClick: func() { p.requestTab(tabAdvanced) }})
				})
			}
			e.Kit.Row(c, i18n.T("不走代理的地址"), i18n.Tn(len(s.Bypass), "%d 条", len(s.Bypass)), func() {
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("编辑…"), OnClick: func() {
					p.bypass.start(strings.Join(s.Bypass, "\n"))
				}})
			})
		}
		p.switchRow(c, i18n.T("实测节点出口位置"), i18n.T("经节点访问 www.cloudflare.com"), s.ProbeExits, func(on bool) {
			s.ProbeExits = on
			p.save(s, "", nil)
		})
	})
	p.delaySection(c, s)
	if env.PhoneUI && e.Phone {
		p.phoneWiFi(c, s)
	} else {
		p.wifiSection(c, s) // 按 Wi-Fi 切换订阅 (wifi.go)
	}
}

// ---- TUN ----

func (p *Page) tunTab(c *ui.Context, s model.Settings, st model.Status) {
	e := p.e
	e.Kit.Section(c, "", "", func() {
		tunDesc := i18n.T("接管所有应用的流量")
		switch {
		case st.TUNAvailable:
		case env.NoTUNHelper(e):
			tunDesc = i18n.T("Linux 版暂不支持 TUN 模式，将在后续版本提供；请先使用系统代理")
		case !st.HelperReinstall:
			tunDesc = i18n.T("接管所有应用的流量，首次开启需要安装权限组件")
		}
		p.tunRow(c, tunDesc, st)
		if st.HelperReinstall {
			p.sectionBanner(c, "warn", i18n.T("已安装的权限组件来自另一个版本的澜流，TUN 模式暂不可用，需要重新安装权限组件。"), func() {
				env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("重新安装…"), Disabled: p.tunBusy, OnClick: func() { p.reinstallHelper(s.TUN) }})
			})
		}
		if st.TUNAvailable || st.TUN {
			stackOpts := []string{"mixed", "system", "gvisor", "mips"}
			stack := s.TUNStack
			if stack == "" {
				stack = "mixed"
			}
			p.selectRow(c, i18n.T("TUN 协议栈"), i18n.T("一般保持 mixed，有兼容问题时改用 system 或 gvisor；mips 需要内核 v1.19.31 或更高"), stack, stackOpts, func(v string) {
				s.TUNStack = v
				p.save(s, "", nil)
			})
			if e.Mac {
				p.switchRow(c, i18n.T("自动设置系统 DNS"), i18n.T("开启 TUN 时改为 223.5.5.5，关闭 TUN 或退出时恢复"), s.TUNSetDNS, func(on bool) {
					s.TUNSetDNS = on
					p.save(s, "", nil)
				})
			}
		}
	})
	e.Kit.Section(c, "", "", func() {
		p.atrustRow(c, s, st)
		p.tailscaleRow(c, s, st)
		p.tailscaleBuiltinRow(c, s, st)
	})
	e.Kit.Section(c, "", "", func() {
		e.Kit.Row(c, i18n.T("MTU、严格路由与排除网段"), "", func() {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("前往高级设置"), OnClick: func() { p.requestTab(tabAdvanced) }})
		})
	})
}

// tunRow is the switch of TUN. While it is on its way it says so in place of
// desc and takes no click: it cannot be called off.
func (p *Page) tunRow(c *ui.Context, desc string, st model.Status) {
	state := p.tunTurning
	switch state {
	case env.SwitchTurningOn:
		desc = i18n.T("正在开启…")
	case env.SwitchTurningOff:
		desc = i18n.T("正在关闭…")
	default:
		state = env.SwitchOf(st.TUN)
	}
	turning := p.tunTurning != env.SwitchOff
	label := i18n.T("TUN 模式（增强模式）")
	p.e.Kit.Row(c, label, desc, func() {
		sw := env.Switch(c.Key(label), env.SwitchRow, state, label, func() {
			if !p.tunBusy {
				p.setTUN(!st.TUN)
			}
		}).Disabled(!turning && (p.saving || p.tunBusy))
		if turning {
			sw.Value(desc)
		}
	})
}

// setTUN is env.SetTUN with the switch on its way while the job runs, which
// is after the user agreed to install the helper.
func (p *Page) setTUN(on bool) {
	way := env.SwitchTurningOff
	if on {
		way = env.SwitchTurningOn
	}
	env.SetTUN(p.tunEnv(way), on)
}

// reinstallHelper is env.ReinstallHelper. The switch is on its way only where
// TUN is turned on again with the new helper.
func (p *Page) reinstallHelper(tunWanted bool) {
	way := env.SwitchOff
	if tunWanted {
		way = env.SwitchTurningOn
	}
	env.ReinstallHelper(p.tunEnv(way), tunWanted)
}

// tunEnv is the Env for env.SetTUN and env.ReinstallHelper. Its Run runs one
// job at a time, with the switch at way meanwhile, and tells only of a
// failure: the page shows the rest.
func (p *Page) tunEnv(way env.SwitchState) *env.Env {
	return &env.Env{
		API: p.e.API, Toast: p.e.Toast, Confirm: p.e.Confirm, Redraw: p.e.Redraw, Linux: p.e.Linux,
		Run: func(job func() error, _ string) {
			if p.tunBusy {
				return
			}
			p.tunBusy, p.tunTurning = true, way
			p.e.Then(job, func(err error) {
				p.tunBusy, p.tunTurning = false, env.SwitchOff
				if err != nil {
					p.e.Toast(err.Error(), true)
				}
			})
		},
	}
}

// start opens the dialog on text.
func (d *dialogText) start(text string) {
	d.text, d.saved, d.open = text, text, true
	d.session++
}

// linesDialog is a dialog that edits a list, one item a line, under what
// note says. ok is its button; extra draws what else goes at the bottom.
func linesDialog(c *ui.Context, d *dialogText, title, label, note, okLabel string, ok func(), extra func()) {
	env.Dialog(c.Key("lines:"+label), &d.open, env.DialogOptions{Title: title, Unsaved: d.text != d.saved,
		OK: &env.Btn{Label: okLabel, OnClick: func() { d.open = false; ok() }}},
		func() {
			env.Text(c, env.TextCaption, note).TextColor(env.Tokens(c).Muted)
			linesField(c, "lines-"+strconv.Itoa(d.session), label, &d.text, "", 8, 16)
		}, extra)
}

func (p *Page) bypassDialog(c *ui.Context, s model.Settings) {
	linesDialog(c, &p.bypass, i18n.T("不走代理的地址|标题"), i18n.T("不走代理的地址"), i18n.T("每行一个：域名、IP 或网段。只对系统代理生效。"), i18n.T("保存"), func() {
		s.Bypass = lines(p.bypass.text)
		p.save(s, i18n.T("已更新不走代理的地址"), nil)
	}, func() {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("恢复默认"), OnClick: func() {
			p.bypass.text = strings.Join(defaultBypass, "\n")
		}})
	})
}

var defaultBypass = sysproxy.DefaultBypass
