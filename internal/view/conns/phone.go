package conns

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 连接 page on a phone (docs/phone-ui.md): a list of two-line rows in
// place of the table, the detail in place of the list rather than beside
// it, and no topology. The desktop's layout is in page.go.

// phoneView draws the content area on a phone; the shell's top bar shows
// the title and the actions (PhoneActions), and its back button closes
// the detail (PhoneSub, PhonePop).
func (p *Page) phoneView(c *ui.Context, running bool, active, closed []model.Connection) {
	e := p.e
	if running && p.sel != "" {
		src := active
		if p.tab == 1 {
			src = closed
		}
		if cn, ok := find(src, p.sel); ok {
			p.selHost = cn.Host
			p.phoneDetail(c, cn, p.tab == 0)
			return
		}
		p.sel = ""
	}
	p.phoneTools(c, len(active), len(closed))
	if !running {
		p.stopped(c, e.API.Status())
		return
	}
	p.phoneList(c, active, closed)
}

// PhoneSub is env.PhoneStack: the detail is a page pushed over the list.
func (p *Page) PhoneSub() (string, string, bool) {
	if p.sel == "" {
		return "", "", false
	}
	return p.selHost, i18n.T("连接"), true
}

// PhonePop closes the detail.
func (p *Page) PhonePop() { p.sel = "" }

// PhoneActions are the top bar's: the search, 暂停 and ⋯ with 全部断开.
func (p *Page) PhoneActions(c *ui.Context) {
	e := p.e
	st := e.API.Status()
	running := st.Core == model.CoreRunning
	if env.IconButton(c, e.Kit, "search", i18n.T("筛选连接")).Expanded(p.searching).Clicked() {
		// A field with a query stays: it is why rows are missing.
		p.searching = !p.searching
		p.focusSearch = p.searching
		c.Invalidate()
	}
	pauseLabel, icon := i18n.T("暂停"), "pause"
	if p.paused {
		pauseLabel, icon = i18n.T("继续"), "play"
	}
	if env.IconButton(c, e.Kit, icon, pauseLabel).Disabled(!running).Clicked() {
		p.paused = !p.paused
		c.Invalidate()
	}
	n := st.Connections
	env.Menu(c, env.IconButton(c, e.Kit, "more", i18n.T("更多")), func(m *ui.Menu) {
		if env.Item(m, i18n.T("全部断开…")).Disabled(!running || n == 0).Danger().Chosen() {
			p.closeAll(n)
		}
	}, env.MenuOptions{End: true})
}

// phoneTools are under the title: the search field when asked for, and
// 活动 / 已关闭.
func (p *Page) phoneTools(c *ui.Context, nActive, nClosed int) {
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		p.searching, p.focusSearch = true, true
		c.Invalidate()
	}
	pad := env.Sizes(c).PagePad
	ui.Column(c).Gap(8).Padding(0, pad, 12, pad).Shrink(0).Children(func() {
		if p.searching || p.query != "" {
			f := env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索连接")).Bind(&p.search)
			if p.focusSearch {
				p.focusSearch = false
				p.search.Focus(c)
				f.ScrollIntoView()
			}
		}
		env.Segment(c.Key("tab"), []string{i18n.Tf("活动 %d", nActive), i18n.Tf("已关闭 %d", nClosed)}, p.tab, func(i int) {
			p.tab = i
			c.Invalidate()
		}).FillWidth().Label(i18n.T("连接列表"))
		p.protoChip(c)
	})
}

// phoneList is the list of connections, one card of two-line rows; a tap
// opens the detail.
func (p *Page) phoneList(c *ui.Context, active, closed []model.Connection) {
	src := active
	if p.tab == 1 {
		src = closed
	}
	rows := p.rows(src)
	if len(rows) == 0 {
		p.empty(c)
		return
	}
	p.plist.Key = func(i int) any { return rows[i].ID }
	p.plist.KeepOffset = true
	room := env.BarRoom(c) // the list runs on under the bar of tabs
	list := ui.List(c.Key("phone-list"), &p.plist, len(rows), func(i int) {
		p.phoneRow(c, rows[i], i == 0, i == len(rows)-1, room)
	}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(i18n.T("连接"))
	if p.e.PhoneScroll != nil {
		list.TrackScroll(p.e.PhoneScroll(env.Conns))
	}
}

// phoneRow is one connection of the list: a part of its card, rounded at
// the card's ends, and after the last the room the bar of tabs takes.
func (p *Page) phoneRow(c *ui.Context, cn model.Connection, first, last bool, room float32) {
	q := strings.TrimSpace(p.query)
	active := p.tab == 0
	k, s := env.Tokens(c), env.Sizes(c)
	below := float32(0)
	if last {
		below = room + 12
	}
	ui.Column(c).FillWidth().Padding(0, s.PagePad, below, s.PagePad).Children(func() {
		box := ui.Row(c).FillWidth().MinHeight(s.TableRow).AlignItems(ui.Center).PaddingX(4).Background(k.Card)
		env.CardPart(c, box, first, last)
		if !first {
			box.Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, k.Hair, 0)
			})
		}
		env.ContextMenu(c, box, func(m *ui.Menu) { p.rowMenu(c, m, cn, active) })
		box.Children(func() {
			open := ui.ButtonBase(c.Key("open")).Row().Grow(1).Shrink(1).Basis(0).MinWidth(0).MinHeight(env.TouchSize).
				Padding(10, phoneRowEnd, 10, 12).Gap(12).AlignItems(ui.Center).Label(cn.Host)
			if open.Pressed() {
				box.Background(k.Hover.Over(k.Card))
			}
			open.Children(func() {
				p.processTile(c, cn)
				ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
					env.OneLine(c, highlight(c, env.TextBodyStrong, cn.Host, q, k.Text)).MinWidth(0)
					node, _ := exitParts(cn)
					code := p.connCountry(cn)
					hasFlag := node != "" && code != "" && env.HasFlag(code)
					line, exit := ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0), float32(0)
					process, figures, whole := phoneSubtitle(c, cn, nodeName(node, cn), node != "" && !hasFlag, hasFlag)
					if env.TextScale(c) > 1 {
						line.Wrap().GapY(0) // the rest goes under the node
						exit = 1
					}
					line.Children(func() {
						cut := exit
						if !whole {
							cut = 1
						}
						ui.Row(c).Gap(4).AlignItems(ui.Center).MinWidth(0).Shrink(cut).Children(func() {
							if hasFlag {
								env.FlagIcon(c, code, phoneRowFlagSize)
							} else if node != "" {
								p.dot(c, node)
							}
							env.NodeName(c, highlight(c, env.TextCaption, nodeName(node, cn), q, k.Text)).Shrink(cut).MinWidth(0)
						})
						if exit > 0 {
							highlight(c, env.TextCaption, process+figures, q, k.Muted).FontFeatures("tnum").Shrink(1).MinWidth(0)
							return
						}
						rest := ui.Row(c).MinWidth(0).Shrink(1)
						if process == "" {
							rest.Shrink(0) // the node gives way
						}
						rest.Children(func() {
							if process != "" {
								highlight(c, env.TextCaption, process, q, k.Muted).SingleLine().Shrink(1).MinWidth(0)
							}
							highlight(c, env.TextCaption, figures, q, k.Muted).FontFeatures("tnum").SingleLine().Shrink(0)
						})
					})
				})
			})
			if open.Clicked() {
				p.sel = cn.ID
				c.Invalidate()
			}
			p.rowButton(c, cn, active)
		})
	})
}

// phoneRowEnd is the room between a row's texts and the ⋯, whose icon is
// narrower than its box.
const phoneRowEnd = 6

// processMin is the narrowest a process's name is cut to on a row's second
// line, a few letters of it.
const processMin = 44

// phoneFlagSize is the size of the round country flag before an exit node on
// a phone's connection detail; phoneRowFlagSize is the compact flag badge on
// the connection list's caption subtitle line.
const (
	phoneFlagSize    = 14
	phoneRowFlagSize = 12
)

// phoneSubtitle follows the node, whose name is exit, on a row's second line:
// the process, cut where there is no room for all, and after it " · traffic ·
// duration", which show whole or not at all. Without room for even the start
// of the process the duration goes, then the process; whole is false where
// the traffic alone leaves the node too little.
func phoneSubtitle(c *ui.Context, cn model.Connection, exit string, dot, flag bool) (process, figures string, whole bool) {
	const sep = " · "
	process = processDisplayName(cn)
	down := env.FmtBytes(cn.Download)
	figures = sep + down + sep + env.FmtDuration(duration(cn))
	if env.TextScale(c) > 1 {
		return process, figures, true // it wraps
	}
	// What phoneRow leaves the line beside the tile and the ⋯.
	s := env.Sizes(c)
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	room := w - left - right - 2*s.PagePad - 2*4 - 12 - phoneRowEnd - tileSize - 12 - s.Control
	size, weight := env.TextStyle(c, env.TextCaption)
	width := func(text string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: env.Shown(text), Size: size, Weight: weight, Features: "tnum"})
		return w
	}
	room -= width(exit) + 6
	if dot {
		room -= dotSize + 4
	}
	if flag {
		room -= phoneRowFlagSize + 4
	}
	least := min(width(process), processMin)
	if least+width(figures) <= room {
		return process, figures, true
	}
	if figures = sep + down; least+width(figures) <= room {
		return process, figures, true
	}
	return "", down, width(down) <= room
}

// phoneDetail shows one connection in place of the list; the shell's back
// button (and Android's back) goes back to it.
func (p *Page) phoneDetail(c *ui.Context, cn model.Connection, active bool) {
	ui.Column(c.Key("phone-detail")).Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
		p.detailBody(c, cn, active, true)
	})
}

// phoneActions are the detail's actions on a phone: rows of a card, 断开此
// 连接 in red.
func (p *Page) phoneActions(c *ui.Context, cn model.Connection, active bool) {
	k := env.Tokens(c)
	env.Card(c).FillWidth().Shrink(0).Clip().Dividers(1, k.Hair).Children(func() {
		if env.ActionRow(c, i18n.T("此域名始终走…"), false, false).Clicked() {
			p.addRuleForHost(cn)
		}
		if env.ActionRow(c, i18n.T("此程序始终走…"), false, cn.Process == "").Clicked() {
			p.addRuleForProcess(cn)
		}
		if active && cn.ClosedAt.IsZero() {
			id := cn.ID
			if env.ActionRow(c, i18n.T("断开此连接"), true, false).Clicked() {
				p.closeConn(id)
			}
		}
	})
}
