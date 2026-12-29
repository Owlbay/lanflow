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
				if e.Windows { // whose firewall may ask, and says nothing of the answer
					lanDesc += "\n" + i18n.T("Windows 询问时，允许「专用网络」")
				}
			}
			p.switchRow(c, i18n.T("允许局域网连接"), lanDesc, s.AllowLAN, func(on bool) { s.AllowLAN = on; p.save(s, "", nil) })
			noAuth := s.AllowLAN && len(s.Advanced.Authentication) == 0
			authLocked := i18n.T("已保存的代理认证读不到。")
			if e.API.Unreadable().ToEnter() { // else the core runs with it, or waits
				authLocked = i18n.T("已保存的代理认证读不到，其他设备暂时不能使用这个代理。")
			}
			p.sectionBanner(c.Key("auth-locked"), noAuth && st.AuthLocked, "warn", authLocked, func() {
				e.KeyButton(c, func() { p.openEntry("advanced#"+i18n.T("代理认证"), func() {}) })
			})
			p.sectionBanner(c.Key("lan-auth"), noAuth && !st.AuthLocked, "warn", i18n.T("没有设置代理认证：同一网络里的任何设备都能使用这个代理。"), func() {
				env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("设置认证…"), OnClick: func() { p.requestTab(tabAdvanced) }})
			})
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
		p.switchRow(c, i18n.T("阻止海外 QUIC (HTTP/3)"), i18n.T("对非中国大陆及非局域网的 UDP 443 流量返回拒绝，促使浏览器立即回退到 HTTP/2 (TCP)"), s.Advanced.BlockQUIC, func(on bool) {
			s.Advanced.BlockQUIC = on
			p.save(s, "", nil)
		})
	})
	p.delaySection(c, s)
	p.wifiSection(c, s) // 按 Wi-Fi 切换订阅 (wifi.go)
}

// ---- TUN ----

func (p *Page) tunTab(c *ui.Context, s model.Settings, st model.Status) {
	e := p.e
	e.Kit.Section(c, "", "", func() {
		p.tunRow(c, st)
		p.sectionBanner(c.Key("helper"), e.TUNMissing(), "warn", i18n.T("TUN 模式没有开启：Lanflow 或内核更换版本后，要重新安装权限组件。"), func() {
			// The switch shows off, and would turn it on.
			_, busy := e.TUNTurning()
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("关闭 TUN"), Disabled: busy, OnClick: func() { env.SetTUN(e, false, nil) }})
			env.PermissionButton(c, e.TUNNote("", nil))
		})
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

// tunRow is the switch of TUN. While it is on its way, whatever asked for
// that, it says so and takes no click: it cannot be called off, but while the
// user is asked for the helper.
func (p *Page) tunRow(c *ui.Context, st model.Status) {
	idle := i18n.T("接管所有应用的流量")
	n := p.e.TUNNote(idle, nil)
	n.Button = "" // the banner's
	if n.Tone == env.PermissionWarn && p.e.TUNMissing() {
		n.Tone, n.Text = env.PermissionMuted, idle // the banner says it
	}
	if env.NoTUNHelper(p.e) && !st.TUNAvailable {
		n.Text = i18n.T("Linux 版暂不支持 TUN 模式，将在后续版本提供；请先使用系统代理")
	}
	state, busy := p.e.TUNTurning()
	turning := state != env.SwitchOff && !n.Waiting
	if turning {
		n.Tone, n.Text = env.PermissionMuted, i18n.T("正在开启…")
		if state == env.SwitchTurningOff {
			n.Text = i18n.T("正在关闭…")
		}
	}
	label := i18n.T("TUN 模式（增强模式）")
	p.e.PermissionRow(c, label, n, func() {
		if turning {
			env.Switch(c.Key(label), env.SwitchRow, state, label, func() {}).Value(n.Text)
			return
		}
		env.PermissionSwitch(c.Key(label), env.SwitchRow, st.TUN, label, n, func() { env.SetTUN(p.e, !st.TUN, nil) }).
			Disabled(n.Restricted || !n.Waiting && (p.saving || busy))
	})
}

// start opens the dialog on text.
func (d *dialogText) start(text string) {
	d.text, d.saved, d.open = text, text, true
	d.session++
}

// linesDialog is a dialog that edits a list, one item a line, under what
// note says. ok is its button; last draws the row that ends the content.
func linesDialog(c *ui.Context, d *dialogText, title, label, note, okLabel string, ok func(), last func()) {
	env.Dialog(c.Key("lines:"+label), &d.open, env.DialogOptions{Title: title, Unsaved: d.text != d.saved,
		OK: &env.Btn{Label: okLabel, OnClick: func() { d.open = false; ok() }}},
		func() {
			env.Text(c, env.TextCaption, note).TextColor(env.Tokens(c).Muted)
			linesField(c, "lines-"+strconv.Itoa(d.session), label, &d.text, "", 8, 16)
			if last != nil {
				last()
			}
		}, nil)
}

func (p *Page) bypassDialog(c *ui.Context, s model.Settings) {
	linesDialog(c, &p.bypass, i18n.T("不走代理的地址|标题"), i18n.T("不走代理的地址"), i18n.T("每行一个：域名、IP 或网段。只对系统代理生效。"), i18n.T("保存"), func() {
		s.Bypass = lines(p.bypass.text)
		p.save(s, i18n.T("已更新不走代理的地址"), nil)
	}, func() {
		env.RowGroup(c, func() {
			env.RowAction(c, env.Btn{Label: i18n.T("恢复默认"), OnClick: func() { p.bypass.text = strings.Join(defaultBypass, "\n") }})
		})
	})
}

var defaultBypass = sysproxy.DefaultBypass
