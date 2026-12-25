// The connection card: the state in words, the node in use, the switch that
// connects, and what to do where it did not work out (specs/ui-redesign §8.1).

package overview

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// connecting is what the big switch was asked to do and is not done with.
// UI thread only.
type connecting struct {
	goal     bool // what was asked last
	starting int  // StartCore calls under way
	stopping int  // StopCore and CancelStart calls under way

	portFor string // the port conflict that port was looked for
	port    int    // a free one instead, 0 while not known
}

// conn returns the state to show and where the big switch is: the core's, or
// where the user's last tap leads until that is done.
func (p *Page) conn(st model.Status) (env.ConnState, env.SwitchState) {
	s := env.ConnStateOf(st, p.e.Mobile)
	up, down := p.link.starting > 0, p.link.stopping > 0
	switch {
	case p.link.goal && up && (down || s == env.ConnOff || s == env.ConnError):
		s = env.ConnStarting
	case !p.link.goal && (up || down):
		if s == env.ConnStarting { // called off
			s = env.ConnOff
		}
		return s, env.SwitchTurningOff
	}
	switch s {
	case env.ConnStarting:
		return s, env.SwitchTurningOn
	case env.ConnOn, env.ConnIdle:
		return s, env.SwitchOn
	}
	return s, env.SwitchOff
}

// canCancel reports whether a tap calls off the start on show.
func (p *Page) canCancel(st model.Status) bool {
	st.Core = model.CoreStarting // a start just asked for counts
	return env.CanCancelStart(st, p.e.API.CoreDownload())
}

// tapConnect is a tap on the big switch. One while it is on its way turns it
// round: the last tap is what counts.
func (p *Page) tapConnect() {
	st := p.e.API.Status()
	switch _, sw := p.conn(st); sw {
	case env.SwitchOn:
		p.disconnect(p.e.API.StopCore)
	case env.SwitchTurningOn:
		if p.canCancel(st) {
			p.disconnect(p.e.API.CancelStart)
		}
	default:
		p.startCore(nil)
	}
}

// background runs job off the UI thread and then done on it. Unlike Env.Run
// and Env.Then it does not wait for a deletion that is being carried out:
// what connects, disconnects or calls that off happens now.
func (p *Page) background(job func() error, done func(err error)) {
	run := func() {
		err := job()
		p.e.OnUI(func() { done(err) })
	}
	if p.e.Go != nil {
		p.e.Go(run)
	} else {
		run()
	}
}

// startCore starts the core, and only that: the system proxy and TUN are
// switches of their own. prepare, if not nil, is done first.
func (p *Page) startCore(prepare func() error) {
	p.link.portFor = "" // look again, should another port not do either
	p.link.goal = true
	p.link.starting++
	start := func() { p.background(p.e.API.StartCore, p.connected) }
	if prepare == nil {
		start()
		return
	}
	p.background(prepare, func(err error) {
		if err != nil || !p.link.goal { // called off meanwhile
			p.connected(err)
			return
		}
		start()
	})
}

// connected is the end of a start. The card says how it went.
func (p *Page) connected(err error) {
	p.link.starting--
	if !p.link.goal { // called off
		p.failed(err)
		return
	}
	switch st := p.e.API.Status(); {
	case env.ConnStateOf(st, p.e.Mobile) == env.ConnError:
		env.Haptic(env.HapticError)
	case err != nil:
		env.Haptic(env.HapticError)
		p.failed(err)
	case st.Core == model.CoreRunning:
		env.Haptic(env.HapticSuccess)
	}
}

// disconnect has job, StopCore or CancelStart, end the connection.
func (p *Page) disconnect(job func() error) {
	p.link.goal = false
	p.link.stopping++
	p.background(job, func(err error) {
		p.link.stopping--
		p.failed(err)
	})
}

// failed notifies of err, unless the connection card gives the reason.
func (p *Page) failed(err error) {
	if err != nil && env.ConnStateOf(p.e.API.Status(), p.e.Mobile) != env.ConnError {
		p.e.Toast(err.Error(), true)
	}
}

// freePort is a port to use in place of the one another program holds; 0
// while it is looked for, or where there is none.
func (p *Page) freePort(st model.Status) int {
	conflict := st.CoreError
	if conflict == "" {
		conflict = st.CoreErrorKind
	}
	if p.link.portFor != conflict {
		p.link.portFor, p.link.port = conflict, 0
		port := 0
		p.background(func() (err error) {
			port, err = p.e.API.SuggestPort()
			return err
		}, func(err error) {
			if err == nil && p.link.portFor == conflict {
				p.link.port = port
			}
		})
	}
	return p.link.port
}

// changePort saves port as the proxy's and connects.
func (p *Page) changePort(port int) {
	p.startCore(func() error {
		err := app.EditSettings(p.e.API, func(s *model.Settings) { s.MixedPort = port })
		if err != nil { // the card still tells of the old port: say this too
			p.e.Toast(err.Error(), true)
		}
		return err
	})
}

// heroHeight is the least height of the connection card.
const heroHeight = 176

// heroCard is the connection card.
func (p *Page) heroCard(c *ui.Context, st model.Status, rs []route) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	state, sw := p.conn(st)
	health := p.checkNode(st)
	label, kind := connText(state, health)
	return env.Card(c.Key("connection")).MinHeight(heroHeight).Padding(z.CardPadWide).Gap(16).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(12).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Role(ui.RoleStatus).Children(func() {
					env.StatusDot(c, env.ToneOf(c, kind).Dot, state == env.ConnStarting)
					env.Text(c, env.TextBody, label).TextColor(k.Nav).Shrink(1)
				})
				p.heroNode(c, st, rs)
			})
			label := i18n.T("内核开关")
			if p.e.Mobile { // the core runs in the system VPN
				label = i18n.T("连接 VPN")
				if sw == env.SwitchOn || sw == env.SwitchTurningOff {
					label = i18n.T("断开 VPN")
				}
			}
			env.Switch(c, env.SwitchHero, sw, label, p.tapConnect).Shrink(0).
				Disabled(st.Core == model.CoreMissing && sw == env.SwitchOff)
		})
		// The buttons go under the facts where there is no room beside them.
		ui.Row(c).Gap(16).GapY(12).Wrap().Justify(ui.SpaceBetween).AlignItems(ui.End).MinHeight(z.Control).Children(func() {
			switch state {
			case env.ConnError:
				p.heroError(c, st)
				return
			case env.ConnStarting:
				hint := ui.Row(c).AlignSelf(ui.Center)
				if p.canCancel(st) {
					hint.Children(func() { env.Text(c, env.TextCaption, i18n.T("再点一次可取消")).TextColor(k.Muted) })
				}
			case env.ConnOn, env.ConnIdle:
				p.heroFacts(c, st, rs, state)
			}
			p.heroButtons(c, func() {
				if health == nodeDown {
					env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("重新测试"), OnClick: func() { p.testNode(p.nodeInUse(st)) }})
				}
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("切换节点"), OnClick: func() {
					p.e.Navigate(env.Proxies, p.mainGroup(st))
				}})
				if state == env.ConnIdle {
					turning := p.turning["proxy"] != env.SwitchOff
					env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("打开系统代理"), Busy: turning, Disabled: turning, OnClick: func() {
						p.setProxy(true)
					}})
				}
			})
		})
	})
}

// heroButtons holds the card's buttons, at its end.
func (p *Page) heroButtons(c *ui.Context, fn func()) {
	ui.Row(c).Gap(8).Wrap().Justify(ui.End).Shrink(1).MarginStart(ui.Auto).Children(fn)
}

// mainGroup is the group whose choice is the node in use.
func (p *Page) mainGroup(st model.Status) string {
	px := p.e.API.Proxies()
	if st.Mode == model.ModeGlobal {
		for _, g := range px.Groups {
			if g.Name == "GLOBAL" {
				return g.Name
			}
		}
	}
	return px.MainGroup
}

// mainRoute is the route of the main group, nil where there is none.
func mainRoute(rs []route) *route {
	for i := range rs {
		if rs[i].Main {
			return &rs[i]
		}
	}
	return nil
}

// heroTile is the size of the country's flag beside the node, or of the tile
// in its place.
const heroTile = 44

// heroNode is the node in use, with the flag of its country, its latency and
// the tags of its exit.
func (p *Page) heroNode(c *ui.Context, st model.Status, rs []route) {
	k, z := env.Tokens(c), env.Sizes(c)
	px := p.e.API.Proxies()
	px.MainGroup = p.mainGroup(st)
	node, _ := mainNode(px)
	name, code, delay := profile.DisplayName(node, p.e.API.ProxyChains()), "–", px.Proxies[node]
	switch {
	case st.Mode == model.ModeDirect, node == "DIRECT":
		name, delay = i18n.T("直连"), model.Proxy{}
	case node == "":
		name = "—"
	default:
		if rt := mainRoute(rs); rt != nil && rt.Node == node && rt.place != nil {
			code = rt.place.Country
		} else if at, ok := geo.FromName(node); ok {
			code = at.Country
		}
	}
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		if !env.Flag(c, code, heroTile) {
			ui.Row(c).Center().Size(heroTile, heroTile).Shrink(0).Radius(z.MenuRadius).Background(k.Track).AccessHidden(true).Children(func() {
				// The tile keeps its size, and so does what is in it.
				size, _ := env.TextStyle(c, env.TextBodyStrong)
				env.Text(c, env.TextBodyStrong, code).FontSize(size / env.TextScale(c)).TextColor(k.Nav).SingleLine()
			})
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
			t := env.NodeName(c, env.Text(c, env.TextHero, name))
			if name != node || t.Truncated() {
				t.Tooltip(node)
			}
			var tags []heroTag
			if state, _ := p.conn(st); state == env.ConnOn { // as the exit's address
				tags = p.exitTags(mainRoute(rs))
			}
			if delay.Delay == 0 && !delay.Testing && len(tags) == 0 {
				return
			}
			ui.Row(c).Gap(6).GapY(4).Wrap().AlignItems(ui.Center).Children(func() {
				switch {
				case delay.Delay > 0 && !delay.Testing: // what the node's card in 代理 colors
					env.Num(c, env.TextCaption, env.FmtDelay(delay.Delay, false)).TextColor(k.Muted).SingleLine()
				case delay.Delay != 0 || delay.Testing:
					env.Delay(c, delay.Delay, delay.Testing)
				}
				drawTags(c, tags)
			})
		})
	})
}

// heroFacts are the exit's address, how long the core runs and whose network
// the exit is in.
func (p *Page) heroFacts(c *ui.Context, st model.Status, rs []route, state env.ConnState) {
	k := env.Tokens(c)
	fact := func(label, value string) {
		if value == "" {
			return
		}
		ui.Column(c).Gap(2).Shrink(1).MinWidth(0).Children(func() {
			env.Text(c, env.TextCaption, label).TextColor(k.Muted).SingleLine()
			v := env.Num(c, env.TextBodyStrong, value).SingleLine()
			if v.Truncated() { // an IPv6 address, a long name
				v.Tooltip(value)
			}
		})
	}
	ip, uptime, org := "", "", ""
	if rt := mainRoute(rs); rt != nil && state == env.ConnOn {
		ip, org = rt.Exit.Exit.IP, rt.Exit.Exit.ISP
	}
	if !st.StartedAt.IsZero() {
		uptime = env.FmtDuration(time.Since(st.StartedAt))
	}
	ui.Row(c).Gap(16).GapY(8).Wrap().Shrink(1).MinWidth(0).Children(func() {
		fact(i18n.T("出口 IP"), ip)
		fact(i18n.T("已运行"), uptime)
		fact(i18n.T("组织"), org)
	})
}

// heroError is why there is no connection, and what to do about it.
func (p *Page) heroError(c *ui.Context, st model.Status) {
	k := env.Tokens(c)
	dl := p.e.API.CoreDownload()
	missing := st.Core == model.CoreMissing
	if missing && dl.Active {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			env.Spinner(c, env.Sizes(c).IconInline, i18n.T("正在下载内核"))
			env.Num(c, env.TextBody, env.CoreDownloadText(dl)).Shrink(1)
		})
		return
	}
	reason, port := env.ConnReason(st), 0
	switch {
	case missing:
		reason = missingReason(st, dl)
	case st.CoreErrorKind == model.CoreErrorPort:
		if port = p.freePort(st); port > 0 { // the line under it says what to do
			reason = firstSentence(reason)
		}
	}
	ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(heroReasonWidth).MinWidth(0).AlignSelf(ui.Center).Children(func() {
		env.Text(c, env.TextBodyStrong, reason).TextColor(k.BadText).Role(ui.RoleAlert).Selectable()
		if port > 0 {
			env.Num(c, env.TextCaption, i18n.Tf("可改用 %d，或退出占用它的程序", port)).TextColor(k.Muted)
		}
	})
	p.heroButtons(c, func() {
		switch {
		case missing:
			p.coreButtons(c)
		case port > 0:
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("换端口"), OnClick: func() { p.changePort(port) }})
		default:
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("查看日志"), OnClick: func() { p.e.Navigate(env.Logs, "") }})
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("重试"), OnClick: func() { p.startCore(nil) }})
		}
	})
}

// firstSentence is what s says first, in any of the languages: they end a
// sentence with 。 or a full stop.
func firstSentence(s string) string {
	s, _, _ = strings.Cut(s, ". ")
	if i := strings.IndexRune(s, '\u3002'); i >= 0 {
		s = s[:i]
	}
	return s
}

// heroReasonWidth is the room a reason needs beside its buttons.
const heroReasonWidth = 180

// missingReason tells why there is no core, or why downloading one failed.
func missingReason(st model.Status, dl model.CoreDownload) string {
	switch {
	case dl.Error != "":
		return dl.Error
	case st.CoreError != "":
		return i18n.Tf("未找到 Mihomo 内核：%s", st.CoreError)
	}
	return i18n.T("Mihomo 内核文件不存在或无法执行")
}
