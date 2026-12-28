package view

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// Heights of the lines of the head and of what TUN's helper is, for their
// size: 30 for 24, 18 for 13, 16 for 12.
const (
	trayNameLine    = 30. / 24
	trayBodyLine    = 18. / 13
	trayCaptionLine = 16. / 12
	trayHeroFlag    = 20
	trayHeroGap     = 8
)

// trayCountry returns the ISO country code of the node pr, as the page 代理 has
// it: where its exit was measured, else what its name says; "" for direct,
// reject, or unrecognized nodes.
func trayCountry(name, raw string, pr model.Proxy, direct bool) string {
	if direct || raw == "" || raw == "DIRECT" || raw == "REJECT" {
		return ""
	}
	if pr.ExitCountry != "" {
		return pr.ExitCountry
	}
	if at, ok := geo.FromName(name); ok {
		return at.Country
	}
	if name != raw {
		if at, ok := geo.FromName(raw); ok {
			return at.Country
		}
	}
	return ""
}

// hero is the panel's head (specs/tray-panel §3): how the connection stands,
// through which node, and the switch of the core; when it fails, why and what
// helps.
func (p *trayPanel) hero(c *ui.Context, st model.Status, px model.ProxySnapshot, pc *bool) {
	conn, sw, cancel := p.coreState(st, pc)
	tk := env.Tokens(c)
	p.card(c.Key("hero")).Padding(6, trayCardPad).Shrink(0).Children(func() {
		// Reversed: the switch is on the right, and the first to have the focus and
		// to be read (specs/tray-panel §4).
		ui.Row(c).Reverse().Gap(12).AlignItems(ui.Start).Children(func() {
			p.heroSwitch(c, st, sw, cancel)
			ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).MinHeight(18).Gap(6).AlignItems(ui.Center).Children(func() {
					env.StatusDot(c, env.ToneOf(c, conn.Kind()).Dot, conn == env.ConnStarting)
					env.Text(c, env.TextBody, conn.Label()).TextColor(tk.Nav).Shrink(1).MinWidth(0).Role(ui.RoleStatus)
				})
				if conn == env.ConnError {
					p.heroError(c, st)
					return
				}
				run := st.Core == model.CoreRunning
				main, node := trayNode(px, st)
				if !run && p.tr != nil && !p.tr.ranWith(st.CurrentSubscription) {
					node = "" // the groups are those of the subscription used before
				}
				p.heroNode(c, st, px, main, node, run)
				switch {
				case conn == env.ConnOff && st.NeedsKeychain:
					p.heroKeychain(c)
				case cancel:
					env.Text(c, env.TextCaption, i18n.T("再点一次可取消")).TextColor(tk.Nav).LineHeight(trayCaptionLine)
				case run:
					p.heroFacts(c, st, px.Proxies[node].Delay)
				}
			})
		})
	})
}

// heroSwitch is the switch of the core. A start is given up with a second
// click on it.
func (p *trayPanel) heroSwitch(c *ui.Context, st model.Status, sw env.SwitchState, cancel bool) {
	api := p.h.hostAPI()
	el := env.Switch(c.Key("core"), env.SwitchHero, sw, i18n.T("内核开关"), func() {
		switch sw {
		case env.SwitchTurningOn:
			if cancel {
				p.cancelStart()
			}
		case env.SwitchOn:
			p.coreCall(false, api.StopCore)
		default: // off, or on its way there: the last click counts
			p.startCore()
		}
	}).MarginTop(4).Shrink(0).
		Disabled(st.Core == model.CoreMissing || st.Core == model.CoreStarting && sw == env.SwitchTurningOn && !cancel)
	if cancel {
		el.Tooltip(i18n.T("再点一次可取消"))
	}
}

// heroNode is the node the traffic goes through; while the core runs, a click
// has the list show it.
func (p *trayPanel) heroNode(c *ui.Context, st model.Status, px model.ProxySnapshot, main, node string, run bool) {
	tk, s := env.Tokens(c), env.Sizes(c)
	direct := st.Mode == model.ModeDirect || node == "DIRECT"
	name := "—"
	switch {
	case direct:
		name = i18n.T("直连")
	case node != "":
		name = profile.DisplayName(node, p.h.hostAPI().ProxyChains())
	case !run:
		return // none is known yet
	}
	room := float32(trayNameRoom)
	var badge func()
	if env.TextScale(c) == 1 {
		if direct {
			room -= trayHeroFlag + trayHeroGap
			badge = func() {
				ink := tk.Nav
				if !run {
					ink = tk.Muted
				}
				ui.Row(c).Center().Size(trayHeroFlag, trayHeroFlag).Shrink(0).Radius(env.RadiusFull).Background(tk.Track).AccessHidden(true).
					Children(func() { ui.Icon(c, env.Icon("conns")).Size(12, 12).TextColor(ink) })
			}
		} else if code := trayCountry(name, node, px.Proxies[node], false); env.HasFlag(code) {
			room -= trayHeroFlag + trayHeroGap
			badge = func() {
				box := ui.Box(c).Size(trayHeroFlag, trayHeroFlag).Shrink(0).AccessHidden(true)
				if !run {
					box.Opacity(env.FadeDisabled)
				}
				box.Children(func() { env.FlagIcon(c, code, trayHeroFlag) })
			}
		}
	}
	if !run {
		if badge != nil {
			ui.Row(c).Gap(trayHeroGap).AlignItems(ui.Center).MaxWidthPercent(100).Children(func() {
				badge()
				p.heroName(c, name, room).TextColor(tk.Muted).Tooltip(env.Shown(name))
			})
			return
		}
		p.heroName(c, name, room).TextColor(tk.Muted).Tooltip(env.Shown(name))
		return
	}
	el := ui.ButtonBase(c.Key("node")).AlignSelf(ui.Start).MaxWidthPercent(100).Radius(s.FieldRadius).Cursor(ui.CursorPointer).
		Label(i18n.Tf("当前节点，%s", name)).Tooltip(env.Shown(name))
	switch d := px.Proxies[node].Delay; {
	case st.Mode == model.ModeDirect || d == 0:
	case d < 0:
		el.Value(env.FmtDelay(d, false))
	default:
		el.Value(i18n.Tf("%s 毫秒", strconv.Itoa(d)))
	}
	el.Children(func() {
		if badge != nil {
			ui.Row(c).Gap(trayHeroGap).AlignItems(ui.Center).MaxWidthPercent(100).Children(func() {
				badge()
				t := p.heroName(c, name, room)
				if el.Hovered() {
					t.TextColor(tk.AccentText)
				}
			})
			return
		}
		t := p.heroName(c, name, room)
		if el.Hovered() {
			t.TextColor(tk.AccentText)
		}
	})
	if el.Clicked() && main != "" {
		p.selectGroup(main)
	}
}

// heroName is name as large as it fits in room beside the switch.
func (p *trayPanel) heroName(c *ui.Context, name string, room float32) ui.Element {
	return env.FitNodeName(c, env.TextHero, env.TextDialog, room, trayNameLine, name).MinWidth(0)
}

// heroFacts is the delay of the node, orange or red only when it is slow, and
// the speeds.
func (p *trayPanel) heroFacts(c *ui.Context, st model.Status, delay int) {
	tk := env.Tokens(c)
	ui.Row(c).MinHeight(16).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
		if delay != 0 && st.Mode != model.ModeDirect {
			d := env.Num(c, env.TextCaption, env.FmtDelay(delay, false)).TextColor(tk.Nav).SingleLine()
			switch env.DelayKind(delay) {
			case "orange":
				d.TextColor(tk.WarnText)
			case "red":
				d.TextColor(tk.BadText)
			}
		}
		speed := func(icon string, ink ui.Color, val int64) {
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, env.Icon(icon)).Size(12, 12).TextColor(ink).AccessHidden(true)
				env.Num(c, env.TextCaption, env.FmtSpeed(val)).TextColor(tk.Nav).SingleLine()
			})
		}
		speed("down", tk.Main, st.Down)
		speed("up", tk.Up, st.Up)
	})
}

// heroError is why there is no connection, with the buttons 概览 has for it.
func (p *trayPanel) heroError(c *ui.Context, st model.Status) {
	tk := env.Tokens(c)
	api := p.h.hostAPI()
	dl := api.CoreDownload()
	missing := st.Core == model.CoreMissing
	if missing && dl.Active {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			env.Spinner(c, env.Sizes(c).IconInline, i18n.T("正在下载内核"))
			env.Num(c, env.TextCaption, env.CoreDownloadText(dl)).TextColor(tk.Nav).Shrink(1).MinWidth(0)
		})
		return
	}
	reason, port, looking := env.ConnReason(st), 0, false
	switch {
	case missing:
		reason = trayMissingReason(st, dl)
	case st.CoreErrorKind == model.CoreErrorPort:
		if port, looking = p.freePort(st); port > 0 { // the line under it says what to do
			reason = firstSentence(reason)
		}
	}
	env.Text(c, env.TextBodyStrong, reason).TextColor(tk.BadText).LineHeight(trayBodyLine).MarginTop(2).Role(ui.RoleAlert)
	if port > 0 {
		env.Num(c, env.TextCaption, i18n.Tf("可改用 %d，或退出占用它的程序", port)).TextColor(tk.Nav).LineHeight(trayCaptionLine)
	}
	ui.Row(c).Gap(8).Wrap().MarginTop(6).Children(func() {
		switch {
		case missing:
			env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("下载内核"), OnClick: func() {
				p.runWithClear(i18n.T("内核安装没有完成"), func() error { return api.DownloadCore("") }, i18n.T("Mihomo 内核已下载完成"), nil)
			}})
		case port > 0 || looking:
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("换端口"), Disabled: looking, OnClick: func() { p.changePort(port) }})
		default:
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("查看日志"), OnClick: func() { p.openWindow(OpenLogs) }})
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("重试"), OnClick: p.startCore})
		}
	})
}

// heroKeychain says that the core waits for the keychain. The window asks for
// it: the system's prompt would close the panel, and its question with it.
func (p *trayPanel) heroKeychain(c *ui.Context) {
	n := p.work.e.KeychainNote(p.startCore)
	env.Text(c, env.TextBodyStrong, n.Text).LineHeight(trayBodyLine).MarginTop(2).Role(ui.RoleAlert)
	if n.Button != "" {
		ui.Row(c).MarginTop(6).Children(func() {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: n.Button, Busy: n.Busy, OnClick: n.OnTap})
		})
	}
}

// noSubscription is the head without a subscription: there is nothing to
// connect with yet.
func (p *trayPanel) noSubscription(c *ui.Context) {
	card := p.card(c.Key("hero")).AlignItems(ui.Start).Shrink(0)
	if env.TextScale(c) >= trayLarge {
		card.Padding(4, 8).Gap(6)
	} else {
		card.Padding(10, trayCardPad).Gap(8)
	}
	card.Children(func() {
		env.Text(c, env.TextHero, i18n.T("还没有订阅|面板")).LineHeight(trayNameLine)
		env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("导入订阅"), OnClick: func() { p.openWindow("") }})
	})
}

// freePort is a port to use in place of the one another program holds; 0 when
// there is none, or, with looking, not yet.
func (p *trayPanel) freePort(st model.Status) (port int, looking bool) {
	w := p.work
	conflict := st.CoreError
	if conflict == "" {
		conflict = st.CoreErrorKind
	}
	if w.portFor != conflict {
		w.portFor, w.port, w.portBusy = conflict, 0, true
		go func() {
			port, err := p.h.hostAPI().SuggestPort()
			w.post(func() {
				if w.portFor != conflict {
					return
				}
				if w.portBusy = false; err == nil {
					w.port = port
				}
			})
		}()
	}
	return w.port, w.portBusy
}

func (p *trayPanel) changePort(port int) {
	api := p.h.hostAPI()
	p.work.portFor = "" // look again, should this one not do either
	p.coreCall(true, func() error {
		if err := app.EditSettings(api, func(s *model.Settings) { s.MixedPort = port }); err != nil {
			return err
		}
		if !p.coreWanted() { // called off meanwhile
			return nil
		}
		return p.start()
	})
}

func (p *trayPanel) startCore() {
	p.work.portFor = ""
	p.coreCall(true, p.start)
}

// start is StartCore for a job. When that takes the keychain, the window asks
// for it.
func (p *trayPanel) start() error {
	return askInWindow(p.h.hostAPI().StartCore(), p.askWindow, OpenConnect)
}

// askWindow is openWindow for askInWindow, off the UI thread: the window takes
// the panel's place.
func (p *trayPanel) askWindow(arg string) error {
	p.work.post(func() {
		if p.close != nil {
			p.close()
		}
	})
	return p.h.startWindow(arg)
}

// trayNode follows the choice of the main group, which it returns too, through
// the groups to a node; "" when there is none.
func trayNode(px model.ProxySnapshot, st model.Status) (main, node string) {
	g, ok := mainGroup(px, st)
	if !ok {
		return "", ""
	}
	groups := make(map[string]model.ProxyGroup, len(px.Groups))
	for _, g := range px.Groups {
		groups[g.Name] = g
	}
	main, node = g.Name, g.Now
	for range 8 { // the way through them may be a circle
		next, ok := groups[node]
		if !ok {
			break
		}
		node = next.Now
	}
	return main, node
}

// firstSentence is s up to its first full stop.
func firstSentence(s string) string {
	s, _, _ = strings.Cut(s, ". ")
	if i := strings.IndexRune(s, '\u3002'); i >= 0 {
		s = s[:i]
	}
	return s
}

// trayMissingReason tells why there is no core, or why downloading one failed.
func trayMissingReason(st model.Status, dl model.CoreDownload) string {
	switch {
	case dl.Error != "":
		return dl.Error
	case st.CoreError != "":
		return i18n.Tf("未找到 Mihomo 内核：%s", st.CoreError)
	}
	return i18n.T("Mihomo 内核文件不存在或无法执行")
}
