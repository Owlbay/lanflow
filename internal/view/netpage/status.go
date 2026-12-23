package netpage

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- local network & proxy status ----

func (p *Page) localSection(c *ui.Context, t *ui.Theme, n model.NetInfo) {
	p.panel(c, t, i18n.T("本机网络"), func() {
		ipv6 := n.IPv6
		if ipv6 == "" {
			ipv6 = i18n.T("未分配公网地址")
		}
		// One pair per line, the value wrapping: two pairs a line cut the
		// values short.
		ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1)).GapX(12).GapY(6).AlignItems(ui.Start).Children(func() {
			line := func(k, v string) {
				ui.Text(c, k).FontSize(12).TextColor(t.TextMuted).SingleLine()
				ui.Text(c, v).FontSize(12).FontFeatures("tnum").Selectable()
			}
			line(i18n.T("网络接口"), env.Dash(n.Interface))
			line(i18n.T("Wi-Fi 名称"), env.Dash(n.SSID))
			line(i18n.T("局域网 IP"), env.Dash(n.LANIP))
			line(i18n.T("网关"), env.Dash(n.Gateway))
			line(i18n.T("系统 DNS"), env.Dash(strings.Join(n.DNS, ", ")))
			line("IPv6", ipv6)
		})
	})
}

// effective reads the effective DNS and sniffer settings again when they
// may have changed.
func (p *Page) effective() {
	if !p.effStale.Take() {
		return
	}
	e := p.e
	p.effDNS = e.API.EffectiveDNS()
	p.snifferOn = e.API.Settings().Sniffer.Enable
	if p.snifferOn {
		p.effSniffer = e.API.EffectiveSniffer()
	}
}

func (p *Page) proxySection(c *ui.Context, t *ui.Theme, st model.Status) {
	e := p.e
	p.effective()
	if e.Mobile {
		p.phoneProxySection(c, t, st)
		return
	}
	p.panel(c, t, i18n.T("代理状态"), func() {
		// Label, value and a link to where it is configured, one line each.
		ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1), ui.FitContent()).GapX(8).GapY(6).AlignItems(ui.Center).Children(func() {
			p.statusLine(c, t, i18n.T("系统代理"), func() {
				if st.SystemProxy {
					e.Kit.Dot(c, "green")
					statusText(c, i18n.Tf("指向澜流 127.0.0.1:%d", st.MixedPort))
				} else {
					e.Kit.Dot(c, "gray")
					ui.Text(c, i18n.T("未开启")).FontSize(12).TextColor(t.TextMuted)
				}
			}, env.Settings, "proxy")
			port := i18n.Tf("%d（HTTP + SOCKS5）", st.MixedPort)
			if st.AllowLAN {
				port += " · " + i18n.T("允许局域网连接")
			}
			p.statusLine(c, t, i18n.T("监听端口"), func() { statusText(c, port) }, env.Settings, "proxy")
			p.statusLine(c, t, i18n.T("TUN 模式"), func() {
				if st.TUN {
					e.Kit.Dot(c, "green")
					statusText(c, i18n.T("已开启"))
				} else {
					e.Kit.Dot(c, "gray")
					ui.Text(c, i18n.T("未开启")).FontSize(12).TextColor(t.TextMuted)
				}
			}, env.Settings, "tun")
			// 嗅探 and DNS report the effective config (docs/design.md §5.7): the
			// subscription's sections in 跟随订阅 mode, Lanflow's when taken over.
			snf := i18n.T("未开启")
			if p.snifferOn {
				snf = i18n.T("已开启") + " · " + sourceName(p.effSniffer.Source)
			}
			p.statusLine(c, t, i18n.T("嗅探"), func() { statusText(c, snf) }, env.Settings, "sniffer")
			p.statusLine(c, t, "DNS", func() { statusText(c, dnsStatusText(p.effDNS)) }, env.Settings, "dns")
			ctrlDesc := i18n.T("本机套接字，仅澜流可访问")
			if e.Windows {
				ctrlDesc = i18n.T("本机命名管道，仅澜流可访问")
			}
			p.statusLine(c, t, i18n.T("控制接口"), func() { statusText(c, ctrlDesc) }, "", "")
			if a := st.ATrust; a.Running {
				p.statusLine(c, t, i18n.T("aTrust 兼容"), func() {
					e.Kit.Dot(c, "green")
					ui.Column(c).Gap(2).Shrink(1).Children(func() {
						statusText(c, atrustSummary(a))
						ui.Text(c, atrustDetail(a)).FontSize(11).TextColor(t.TextMuted).Selectable()
					})
				}, env.Settings, "tun")
			}
		})
	})
}

// phoneProxySection is 代理状态 on iOS and Android: the system VPN in place
// of the system proxy and TUN, which they have not, and no control socket
// or aTrust; the values wrap.
func (p *Page) phoneProxySection(c *ui.Context, t *ui.Theme, st model.Status) {
	e := p.e
	p.panel(c, t, i18n.T("代理状态"), func() {
		grid := ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1), ui.FitContent()).GapX(8).AlignItems(ui.Center)
		if !e.Phone { // on a phone each line is a finger high already
			grid.GapY(6)
		}
		grid.Children(func() {
			p.statusLine(c, t, "VPN", func() {
				if st.Core == model.CoreRunning {
					e.Kit.Dot(c, "green")
					p.wrapText(c, i18n.T("已连接，本机流量经澜流"))
				} else {
					e.Kit.Dot(c, "gray")
					ui.Text(c, i18n.T("未连接")).FontSize(12).TextColor(t.TextMuted)
				}
			}, "", "")
			port := i18n.Tf("%d（HTTP + SOCKS5）", st.MixedPort)
			if st.AllowLAN {
				port += " · " + i18n.T("允许局域网连接")
			}
			p.statusLine(c, t, i18n.T("监听端口"), func() { p.wrapText(c, port) }, env.Settings, "proxy")
			snf := i18n.T("未开启")
			if p.snifferOn {
				snf = i18n.T("已开启") + " · " + sourceName(p.effSniffer.Source)
			}
			p.statusLine(c, t, i18n.T("嗅探"), func() { p.wrapText(c, snf) }, env.Settings, "sniffer")
			p.statusLine(c, t, "DNS", func() { p.wrapText(c, dnsStatusText(p.effDNS)) }, env.Settings, "dns")
		})
	})
}

// wrapText is a 代理状态 value on a phone, wrapping.
func (p *Page) wrapText(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(12).FontFeatures("tnum").Shrink(1)
}

// statusLine is one 代理状态 line as three grid cells: the label, the
// value value draws and the link to page (with arg) where it is
// configured; no link when page is "".
func (p *Page) statusLine(c *ui.Context, t *ui.Theme, k string, value func(), page env.Page, arg string) {
	ui.Text(c, k).FontSize(12).TextColor(t.TextMuted).SingleLine()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(value)
	if page == "" {
		none := ui.Box(c)
		if p.e.Phone {
			none.Height(env.TouchSize) // as high as the lines with a link
		}
		return
	}
	l := p.e.GoLink(c, i18n.T("更改"), i18n.Tf("更改%s", k), page, arg)
	if p.e.Phone {
		// A finger's height.
		l.Padding(16, 6)
	}
}

// statusText is a 代理状态 value.
func statusText(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(12).FontFeatures("tnum").SingleLine().Shrink(1).Tooltip(s)
}

// atrustSummary is the 代理状态 line for a detected aTrust.
func atrustSummary(a model.ATrustState) string {
	return i18n.Tf("已启用 · 内网网段 %d 个 · 内网域名 %d 个", len(a.CIDRs), len(a.Domains))
}

// atrustDetail lists what aTrust 兼容 keeps out of Lanflow.
func atrustDetail(a model.ATrustState) string {
	var parts []string
	if len(a.CIDRs) > 0 {
		parts = append(parts, strings.Join(a.CIDRs, ", "))
	}
	if len(a.Domains) > 0 {
		parts = append(parts, strings.Join(a.Domains, ", "))
	}
	if len(a.Gateways) > 0 {
		parts = append(parts, i18n.Tf("网关 %s", strings.Join(a.Gateways, ", ")))
	}
	if len(parts) == 0 {
		return i18n.T("等待 aTrust 连接后读取内网网段和域名")
	}
	return strings.Join(parts, " · ")
}

// sourceName words an effective-settings source.
func sourceName(src string) string {
	switch src {
	case model.EffectiveLanflow:
		return i18n.T("由澜流接管")
	case model.EffectiveDefault:
		return i18n.T("跟随订阅（订阅未设置，使用内核默认值）")
	}
	return i18n.T("跟随订阅")
}

// dnsStatusText is the 代理状态 DNS line: source and resolution mode.
func dnsStatusText(d model.EffectiveDNS) string {
	if d.Source == model.EffectiveDefault {
		return sourceName(d.Source)
	}
	mode := i18n.T("真实 IP")
	if d.Settings.EnhancedMode == "fake-ip" {
		mode = "Fake-IP"
	}
	if d.Source == model.EffectiveSubscription && !d.Enabled {
		mode = i18n.T("内置 DNS 未启用")
	}
	return sourceName(d.Source) + " · " + mode
}
