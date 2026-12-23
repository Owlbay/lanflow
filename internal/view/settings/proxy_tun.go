package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/view/env"
)

// ---- 代理 ----

func (p *Page) proxy(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	e := p.e
	// Two columns at ≥1100 pt: 代理 on the left, the rest on the right.
	env.Columns(c, 24, func() {
		if env.PhoneUI && e.Phone && env.Material() {
			p.phoneAndroidAppProxy(c, s)
		}
		e.Kit.Section(c, i18n.T("代理|设置"), "", func() {
			// Android's VPN routes through tun0 alone, with no local
			// HTTP/SOCKS5 port to set; iOS keeps its port.
			switch {
			case !env.PhoneUI || !e.Mobile:
				p.portRow(c, t, s)
			case env.Material():
			case e.Phone:
				p.phonePortRow(c, s)
			default:
				p.portRow(c, t, s)
			}
			lanDesc := i18n.T("仅本机可以使用代理")
			if s.AllowLAN {
				addr := st.LANAddress
				if addr == "" {
					addr = i18n.T("本机局域网地址")
				}
				lanDesc = i18n.Tf("其他设备可通过 %s:%d 使用代理", addr, s.MixedPort)
			}
			// iOS and Android share no proxy with the network and have no
			// system proxy whose exceptions to edit.
			if !e.Mobile {
				p.switchRow(c, i18n.T("允许局域网连接"), lanDesc, s.AllowLAN, func(on bool) { s.AllowLAN = on; p.save(s, "", nil) })
				if s.AllowLAN && len(s.Advanced.Authentication) == 0 {
					p.sectionBanner(c, "warn", i18n.T("没有设置代理认证：同一网络里的任何设备都能使用这个代理。"), func() {
						ui.Button(c, i18n.T("设置认证…")).OnClick(func() { p.requestTab(tabAdvanced) })
					})
				}
				e.Kit.Row(c, i18n.T("不走代理的地址"), i18n.Tf("%d 条", len(s.Bypass)), func() {
					ui.Button(c, i18n.T("编辑…")).OnClick(func() {
						p.bypass.text = strings.Join(s.Bypass, "\n")
						p.bypass.session++
						p.bypass.open = true
					})
				})
			}
			p.switchRow(c, i18n.T("实测节点出口位置"), i18n.T("经节点访问 www.cloudflare.com/cdn-cgi/trace，确定真实出口位置"), s.ProbeExits, func(on bool) {
				s.ProbeExits = on
				p.save(s, "", nil)
			})
		})
	}, func() {
		p.delaySection(c, t, s)
		if env.PhoneUI && e.Phone {
			p.phoneWiFi(c, s)
		} else {
			p.wifiSection(c, t, s) // 按 Wi-Fi 切换订阅 (wifi.go)
		}
	})
}

// ---- TUN ----

func (p *Page) tunTab(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	e := p.e
	e.Kit.Section(c, i18n.T("TUN 模式"), i18n.T("通过虚拟网卡接管系统全部流量，包括不遵守系统代理的终端与应用"), func() {
		tunDesc := i18n.T("接管所有应用的流量，首次开启需要安装权限组件")
		if !st.TUNAvailable && env.NoTUNHelper(e) {
			tunDesc = i18n.T("Linux 版暂不支持 TUN 模式，将在后续版本提供；请先使用系统代理")
		}
		if st.TUNAvailable {
			tunDesc = i18n.T("接管所有应用的流量，包括不遵守系统代理的程序")
		}
		p.switchRow(c, i18n.T("TUN 模式（增强模式）"), tunDesc, st.TUN, p.setTUN)
		if st.HelperReinstall {
			p.sectionBanner(c, "warn", i18n.T("已安装的权限组件来自另一个版本的澜流，TUN 模式暂不可用，需要重新安装权限组件。"), func() {
				ui.Button(c, i18n.T("重新安装…")).OnClick(func() { env.ReinstallHelper(p.e, s.TUN) })
			})
		}
		if st.TUNAvailable || st.TUN {
			stackOpts := []string{"mixed", "system", "gvisor", "mips"}
			stack := s.TUNStack
			if stack == "" {
				stack = "mixed"
			}
			p.selectRow(c, i18n.T("TUN 协议栈"), i18n.T("一般保持 mixed；兼容性问题时可改为 system 或 gvisor；mips 是内核新的用户态协议栈，内核低于 v1.19.31 时按 mixed 运行"), stack, stackOpts, func(v string) {
				s.TUNStack = v
				p.save(s, "", nil)
			})
			if e.Mac {
				p.switchRow(c, i18n.T("自动设置系统 DNS"), i18n.T("开启 TUN 时把系统 DNS 指向 223.5.5.5，让 DNS 查询经过澜流；关闭 TUN 或退出时恢复原设置"), s.TUNSetDNS, func(on bool) {
					s.TUNSetDNS = on
					p.save(s, "", nil)
				})
			}
		}
		p.atrustRow(c, s, st)
		p.tailscaleRow(c, s, st)
		p.tailscaleBuiltinRow(c, s, st)
	})
	e.Kit.Section(c, i18n.T("进阶 TUN 参数"), "", func() {
		e.Kit.Row(c, i18n.T("MTU、严格路由与排除网段"), i18n.T("在「高级」分栏中配置精细的虚拟网卡参数"), func() {
			ui.Button(c, i18n.T("前往高级设置")).OnClick(func() { p.requestTab(tabAdvanced) })
		})
	})
}

func (p *Page) setTUN(on bool) { env.SetTUN(p.e, on) }

func (p *Page) bypassDialog(c *ui.Context, t *ui.Theme, s model.Settings) {
	if !p.bypass.open {
		return
	}
	env.Modal(c, &p.bypass.open, func() {
		ui.Column(c.Key(p.bypass.session)).Width(env.DialogWidth(c, 460)).Gap(12).Children(func() {
			ui.Text(c, i18n.T("不走代理的地址|标题")).FontSize(15).FontWeight(600)
			ui.Text(c, i18n.T("每行一个：域名、IP 或网段。系统代理开启时，这些地址直接连接。")).FontSize(12).TextColor(t.TextMuted)
			ui.TextArea(c.Key("bypass"), &p.bypass.text).Font("monospace").FontSize(12).Height(min(env.DialogMaxHeight(c, 160), 280)).Label(i18n.T("不走代理的地址"))
			ui.Row(c).Gap(8).Children(func() {
				if env.DialogButton(ui.Button(c, i18n.T("恢复默认")), p.e.Touch).Clicked() {
					p.bypass.text = strings.Join(defaultBypass, "\n")
				}
				ui.Spacer(c)
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Touch).Clicked() {
					p.bypass.open = false
				}
				env.DialogButton(ui.PrimaryButton(c, i18n.T("保存")), p.e.Touch).OnClick(func() {
					s.Bypass = lines(p.bypass.text)
					p.bypass.open = false
					p.save(s, i18n.T("已更新不走代理的地址"), nil)
				})
			})
		})
	})
}

var defaultBypass = sysproxy.DefaultBypass
