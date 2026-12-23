package conns

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/rules/ruleform"
)

const detailWidth = 280

func (p *Page) detail(c *ui.Context, t *ui.Theme, cn model.Connection, active bool) {
	panel := ui.Column(c.Key("detail")).FillHeight().Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(t.Border)
	panel.Children(func() {
		p.e.PaneSize(env.SizeConnsDetail, &p.detailW)
		panel.Width(env.DetailEdge(c, &p.detailW, detailWidth))
		p.detailBody(c, t, cn, active, false)
	})
}

// detailBody is the detail's scrolling content: in the panel beside the
// table on the desktop, in place of the list on a phone (phone.go), where
// the back button above it closes it and the buttons are a finger's size.
func (p *Page) detailBody(c *ui.Context, t *ui.Theme, cn model.Connection, active, phone bool) {
	e := p.e
	sc := ui.Scroll(c).Grow(1).Padding(12, 16).Gap(12)
	if phone {
		sc.Basis(0).MinHeight(0).Padding(12, 16, 24, 16).Gap(12)
	}
	sc.Children(func() {
		meta := strings.ToUpper(cn.Network)
		if cn.Type != "" {
			meta += " · " + cn.Type
		}
		if !cn.ClosedAt.IsZero() {
			meta += i18n.Tf(" · 已关闭 %s", env.FmtAgo(cn.ClosedAt))
		}
		ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, cn.Host).FontWeight(600).Selectable()
				ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted)
			})
			if !phone {
				env.Actions(c, func() {
					ui.Button(c, "").Label(i18n.T("关闭详情")).Tooltip(i18n.T("关闭")).Children(func() {
						e.Kit.Icon(c, "close", 13)
					}).OnClick(func() { p.sel = "" })
				})
			}
		})
		ui.Column(c).Gap(6).Selectable().Children(func() {
			kv := func(k, v string) { p.kv(c, t, k, v, "") }
			src := cn.SourceIP
			if cn.SourcePort != "" {
				src += ":" + cn.SourcePort
			}
			kv(i18n.T("源地址"), src)
			kv(i18n.T("目标地址"), cn.Host)
			kv(i18n.T("目标 IP"), env.Dash(cn.DstIP))
			if cn.RemoteDestination != "" && cn.RemoteDestination != cn.DstIP {
				kv(i18n.T("实际连接"), cn.RemoteDestination)
			}
			p.kv(c, t, i18n.T("进程"), env.Dash(cn.Process), cn.ProcessPath)
			kv(i18n.T("规则"), ruleName(cn))
			kv(i18n.T("规则载荷"), env.Dash(cn.RulePayload))
			kv(i18n.T("链路"), chain(cn))
			kv(i18n.T("下行"), i18n.Tf("%s · 共 %s", env.FmtSpeed(cn.DownSpeed), env.FmtBytes(cn.Download)))
			kv(i18n.T("上行"), i18n.Tf("%s · 共 %s", env.FmtSpeed(cn.UpSpeed), env.FmtBytes(cn.Upload)))
			kv(i18n.T("时长"), env.FmtDuration(duration(cn)))
		})
		if phone {
			p.phoneActions(c, cn, active)
			return
		}
		acts := ui.Column(c).Gap(6).AlignItems(ui.Start)
		acts.Children(func() {
			ui.Button(c, "").Children(func() {
				e.Kit.Icon(c, "rules", 13)
				ui.Text(c, i18n.T("此域名始终走…"))
			}).OnClick(func() { p.addRuleForHost(cn) })
			ui.Button(c, "").Disabled(cn.Process == "").Children(func() {
				e.Kit.Icon(c, "rules", 13)
				ui.Text(c, i18n.T("此程序始终走…"))
			}).OnClick(func() { p.addRuleForProcess(cn) })
			if active && cn.ClosedAt.IsZero() {
				id := cn.ID
				ui.Button(c, i18n.T("断开此连接")).OnClick(func() { p.closeConn(id) })
			}
		})
	})
}

func (p *Page) kv(c *ui.Context, t *ui.Theme, k, v, sub string) {
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Text(c, k).Width(84).Shrink(0).FontSize(12).TextColor(t.TextMuted).Unselectable()
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, v).FontSize(12).FontFeatures("tnum")
			if sub != "" {
				ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted)
			}
		})
	})
}

func (p *Page) closeConn(id string) {
	e := p.e
	if p.sel == id {
		p.sel = ""
	}
	e.Run(func() error { return e.API.CloseConnection(id) }, "")
}

func (p *Page) addRuleForHost(cn model.Connection) {
	host := hostOnly(cn.Host)
	r := model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: ruleform.SuffixOf(host), Target: p.defaultTarget(cn)}
	if isIP(host) {
		r.Type, r.Payload = "IP-CIDR", ruleform.CIDROf(host)
	}
	p.form.Open(r)
}

func (p *Page) addRuleForProcess(cn model.Connection) {
	p.form.Open(model.CustomRule{Type: "PROCESS-NAME", Payload: cn.Process, Target: p.defaultTarget(cn)})
}

// defaultTarget prefills the rule's target with the connection's first
// hop when it is a group, else the main group.
func (p *Page) defaultTarget(cn model.Connection) string {
	chains := cn.Chains
	if cn.CaptureLeg && len(cn.CaptureReturnChains) > 0 {
		chains = cn.CaptureReturnChains
	}
	if len(chains) > 0 && chains[0] != "DIRECT" && chains[0] != "REJECT" {
		return chains[0]
	}
	return p.e.API.Proxies().MainGroup
}
