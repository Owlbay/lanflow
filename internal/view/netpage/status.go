package netpage

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- local network & proxy status ----

// localSection is 本机网络. iOS and Android do not tell an app all of it: what
// they keep has no line there.
func (p *Page) localSection(c *ui.Context, n model.NetInfo) {
	ipv6 := n.IPv6
	if ipv6 == "" && (!p.e.Mobile || n.Interface != "") { // else nobody looked for one
		ipv6 = i18n.T("无公网地址")
	}
	iface := n.Interface
	if n.SSID != "" {
		iface = strings.TrimPrefix(iface+" · "+n.SSID, " · ")
	}
	card(c, i18n.T("本机网络"), nil, func() {
		lines(c, func() {
			for i, kv := range [][2]string{
				{i18n.T("网络接口"), iface},
				{i18n.T("局域网 IP"), n.LANIP},
				{i18n.T("网关"), n.Gateway},
				{i18n.T("系统 DNS"), strings.Join(n.DNS, ", ")},
				{"IPv6", ipv6},
			} {
				if p.e.Mobile && kv[1] == "" && i != 1 { // without a 局域网 IP there is no network
					continue
				}
				row := line(c, kv[0], func() { value(c, env.Dash(kv[1])) })
				if env.FormOf(c) == env.FormTablet {
					row.MinHeight(touchLineHigh) // level with 代理状态 beside it
				}
			}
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

// proxySection is 代理状态: each line links to where it is configured. iOS
// and Android show the system VPN in place of the system proxy and TUN,
// which they have not, and no aTrust.
func (p *Page) proxySection(c *ui.Context, st model.Status) {
	e := p.e
	p.effective()
	card(c, i18n.T("代理状态"), nil, func() {
		lines(c, func() {
			if e.Mobile {
				p.statusLine(c, "VPN", dotOf(st.Core == model.CoreRunning), onOff(st.Core == model.CoreRunning), "", "")
			} else {
				p.statusLine(c, i18n.T("系统代理"), dotOf(st.SystemProxy), onOff(st.SystemProxy), env.Settings, "proxy")
			}
			port := i18n.Tf("%d（HTTP + SOCKS5）", st.MixedPort)
			if st.AllowLAN {
				port += " · " + i18n.T("允许局域网连接")
			}
			p.statusLine(c, i18n.T("监听端口"), "", port, env.Settings, "proxy")
			if !e.Mobile {
				p.statusLine(c, i18n.T("TUN 模式"), dotOf(st.TUN), onOff(st.TUN), env.Settings, "tun")
			}
			// 嗅探 and DNS report the effective config (docs/design.md §5.7): the
			// subscription's sections in 跟随订阅 mode, Lanflow's when taken over.
			snf := onOff(p.snifferOn)
			if p.snifferOn {
				snf += " · " + sourceName(p.effSniffer.Source)
			}
			p.statusLine(c, i18n.T("嗅探"), dotOf(p.snifferOn), snf, env.Settings, "sniffer")
			off := p.effDNS.Source == model.EffectiveSubscription && !p.effDNS.Enabled
			p.statusLine(c, "DNS", dotOf(!off), dnsStatusText(p.effDNS), env.Settings, "dns")
			if a := st.ATrust; a.Running && !e.Mobile {
				p.statusLine(c, i18n.T("aTrust 兼容"), dotOf(true), i18n.T("已开启"), env.Settings, "tun")
				env.Text(c, env.TextCaption, atrustDetail(a)).TextColor(env.Tokens(c).Muted).Padding(6, 0).Selectable()
			}
		})
	})
}

func dotOf(on bool) string {
	if on {
		return "green"
	}
	return "gray"
}

func onOff(on bool) string {
	if on {
		return i18n.T("已开启")
	}
	return i18n.T("未开启")
}

// touchLineHigh is the least height of a line of 代理状态 for a finger, with
// room around its link.
const touchLineHigh = env.TouchSize + 12

// statusLine is one 代理状态 line: the label, a dot of the kind dot ("" for
// none), the value and the link to page (with arg) where it is configured;
// no link when page is "".
func (p *Page) statusLine(c *ui.Context, k, dot, v string, page env.Page, arg string) {
	row := line(c, k, func() {
		if dot != "" {
			dotted(c, dot, v)
		} else {
			value(c, v)
		}
		if page != "" {
			l := p.e.GoLink(c, i18n.T("更改"), i18n.Tf("更改%s", k), page, arg)
			if p.e.Touch {
				// A finger's height, and as much to each side as the
				// margins give back: the word ends where the values do.
				l.Padding(16, 6).Margin(-6, -6, -6, 0).MinWidth(env.TouchSize).TextAlign(ui.End)
			}
		}
	})
	if p.e.Touch {
		row.MinHeight(touchLineHigh) // with a link or without
	}
}

// dotted is value with a status dot of the kind before it, close to its words:
// text that wraps takes all the room there is, and its lines, which end at its
// end, may leave a part of that free at its start.
func dotted(c *ui.Context, kind, s string) {
	const dot, gap = 8, 8
	size, weight := env.TextStyle(c, env.TextCaption)
	col := env.ToneOf(c, kind).Dot
	value(c, s).PaddingStart(dot + gap).Draw(func(p *ui.Painter, r ui.Rect) {
		words, _ := p.MeasureText(r.W-dot-gap, ui.Span{Text: s, Size: size, Weight: weight, Features: "tnum"})
		p.Fill(ui.Rect{X: r.X + r.W - words - gap - dot, Y: r.Y + (r.H-dot)/2, W: dot, H: dot}, col, dot/2)
	})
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
		return i18n.T("由 Lanflow 接管")
	case model.EffectiveDefault:
		return i18n.T("内核默认值（订阅未设置）")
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
