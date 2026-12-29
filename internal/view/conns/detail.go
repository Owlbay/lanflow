package conns

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/rules/ruleform"
)

const detailWidth = 280

// panelWidth is the detail panel's width.
func (p *Page) panelWidth(c *ui.Context) float32 {
	if p.detailW <= 0 {
		return env.ClampDetail(c, detailWidth)
	}
	return env.ClampDetail(c, p.detailW)
}

// detail is the panel of the row chosen: beside the table, or, over, above its
// end, where Escape closes it as well.
func (p *Page) detail(c *ui.Context, cn model.Connection, active, over bool) {
	var panel ui.Element
	if over {
		k, s := env.Tokens(c), env.Sizes(c)
		panel = env.Elevate(c, ui.Column(c.Key("detail")).Background(k.Card).Radius(s.CardRadius), env.ElevPopup).
			Absolute().Top(0).Right(s.PagePad).Bottom(s.PagePad)
		if c.Shortcut(0, ui.KeyEscape) {
			p.sel = ""
			c.Invalidate()
		}
	} else {
		panel = env.Card(c.Key("detail")).FillHeight().Shrink(0)
	}
	panel.Children(func() {
		panel.Width(env.DetailEdge(c, &p.detailW, detailWidth))
		p.detailBody(c, cn, active, false)
	})
}

// detailBody is the detail's scrolling content: in the card beside the
// table on the desktop, in place of the list on a phone (phone.go), where
// the top bar has the host and a button back, and the actions are rows of a
// card.
func (p *Page) detailBody(c *ui.Context, cn model.Connection, active, phone bool) {
	s := env.Sizes(c)
	sc := ui.Scroll(c).Grow(1).Padding(s.CardPad).Gap(12)
	if phone {
		room := env.BarRoom(c)
		sc.Basis(0).MinHeight(0).Padding(0, s.PagePad, 24+room, s.PagePad)
	}
	sc.Children(func() {
		k := env.Tokens(c)
		meta, closed := strings.ToUpper(cn.Network), ""
		if cn.Type != "" {
			meta += " · " + cn.Type
		}
		if !cn.ClosedAt.IsZero() {
			closed = i18n.Tf(" · 已关闭 %s", env.FmtAgo(cn.ClosedAt))
		}
		if !phone {
			ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					env.Text(c, env.TextSection, cn.Host).Selectable()
					env.Text(c, env.TextCaption, meta+closed).TextColor(k.Muted)
				})
				env.Actions(c, func() {
					env.Button(c, env.Btn{Kind: env.Plain, Icon: "close", IconOnly: true, Label: i18n.T("关闭详情"), OnClick: func() {
						p.sel = ""
						c.Invalidate()
					}})
				})
			})
		}
		var info ui.Element
		if phone {
			info = env.Card(c).Padding(s.CardPad)
		} else {
			info = ui.Column(c)
		}
		info.Gap(6).Shrink(0).Selectable().Children(func() {
			kv := func(k, v string) { p.kv(c, k, v, "") }
			src := cn.SourceIP
			if cn.SourcePort != "" {
				src += ":" + cn.SourcePort
			}
			if phone {
				kv(i18n.T("协议"), meta)
			}
			kv(i18n.T("源地址"), src)
			kv(i18n.T("目标地址"), cn.Host)
			kv(i18n.T("目标 IP"), env.Dash(cn.DstIP))
			if cn.RemoteDestination != "" && cn.RemoteDestination != cn.DstIP {
				kv(i18n.T("实际连接"), cn.RemoteDestination)
			}
			p.kv(c, i18n.T("进程"), env.Dash(cn.Process), cn.ProcessPath)
			kv(i18n.T("规则"), ruleName(cn))
			kv(i18n.T("规则载荷"), env.Dash(cn.RulePayload))
			p.kvChain(c, i18n.T("链路"), chain(cn), p.connCountry(cn))
			kv(i18n.T("下行"), i18n.Tf("%s · 共 %s", env.FmtSpeed(cn.DownSpeed), env.FmtBytes(cn.Download)))
			kv(i18n.T("上行"), i18n.Tf("%s · 共 %s", env.FmtSpeed(cn.UpSpeed), env.FmtBytes(cn.Upload)))
			lasted := env.FmtDuration(duration(cn))
			if phone {
				lasted += closed
			}
			kv(i18n.T("时长"), lasted)
		})
		if phone {
			p.phoneActions(c, cn, active)
			return
		}
		ui.Column(c).Gap(8).Shrink(0).AlignItems(ui.Start).Children(func() {
			button := func(b env.Btn) {
				b.Kind, b.OnCard = env.Secondary, true
				env.Button(c, b)
			}
			button(env.Btn{Icon: "rules", Label: i18n.T("此域名始终走…"), OnClick: func() { p.addRuleForHost(cn) }})
			button(env.Btn{Icon: "rules", Label: i18n.T("此程序始终走…"), Disabled: cn.Process == "", OnClick: func() { p.addRuleForProcess(cn) }})
			if active && cn.ClosedAt.IsZero() {
				id := cn.ID
				button(env.Btn{Label: i18n.T("断开此连接"), OnClick: func() { p.closeConn(id) }})
			}
		})
	})
}

// kvWidth is the width of the detail's names.
const kvWidth = 84

func (p *Page) kvChain(c *ui.Context, k, v, code string) {
	muted := env.Tokens(c).Muted
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		env.Text(c, env.TextCaption, k).Width(kvWidth).Shrink(0).TextColor(muted).Unselectable()
		ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			if code != "" && env.HasFlag(code) {
				env.FlagIcon(c, code, phoneFlagSize)
			}
			env.Num(c, env.TextCaption, v).Shrink(1).MinWidth(0)
		})
	})
}

func (p *Page) kv(c *ui.Context, k, v, sub string) {
	muted := env.Tokens(c).Muted
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		env.Text(c, env.TextCaption, k).Width(kvWidth).Shrink(0).TextColor(muted).Unselectable()
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			env.Num(c, env.TextCaption, v)
			if sub != "" {
				env.Text(c, env.TextMini, sub).TextColor(muted)
			}
		})
	})
}

// closeConn closes one connection.
func (p *Page) closeConn(id string) {
	if p.sel == id {
		p.sel = ""
	}
	p.closeConns([]string{id})
}

// closeConns closes the connections of ids, stopping at the first that
// fails; the rows of those closed go.
func (p *Page) closeConns(ids []string) {
	e := p.e
	closed := map[string]bool{}
	e.Then(func() error {
		for _, id := range ids {
			if err := e.API.CloseConnection(id); err != nil {
				return err
			}
			closed[id] = true
		}
		return nil
	}, func(err error) {
		e.Failed(i18n.T("连接没有断开"), err)
		p.dropPaused(func(id string) bool { return closed[id] })
	})
}

// dropPaused takes the rows of closed connections from a paused list, which
// reads nothing new that would.
func (p *Page) dropPaused(gone func(id string) bool) {
	if !p.paused {
		return
	}
	p.frozen.active = slices.DeleteFunc(slices.Clone(p.frozen.active), func(cn model.Connection) bool { return gone(cn.ID) })
	p.gen++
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
