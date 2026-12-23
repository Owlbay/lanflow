package capture

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 抓包 page on a phone (docs/phone-ui.md): the switch over a list of
// two-line rows, all of it scrolling together, the detail and the selection
// pushed over it. The desktop's layout is in page.go and list.go.

// phoneView draws the content under the shell's top bar, which shows the
// title and the actions (PhoneActions, PhoneSubActions) and whose back
// button closes what is pushed (PhoneSub, PhonePop).
func (p *Page) phoneView(c *ui.Context, st model.CaptureStatus) {
	z := env.Sizes(c)
	p.wide, p.panelW = false, 0
	if p.editing {
		end := z.PagePad + env.BarRoom(c)
		ui.Scroll(c.Key("phone-editor")).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(4, z.PagePad, end, z.PagePad).Gap(24).
			Children(func() { p.editorView(c, st) })
		return
	}
	p.paused.Store(st.Settings.NoRecord)
	rows := p.rows(st.Settings.NoRecord)
	if i := p.find(rows); i >= 0 {
		p.selTitle = rows[i].Host
		side := z.PagePad
		if p.turn.from == p.sel {
			p.phoneTurning(c, st)
		}
		env.Card(c.Key("phone-detail")).Grow(1).Basis(0).MinHeight(0).Margin(0, side).Clip().Children(func() {
			p.detailOf(c, rows[i], st)
		})
		return
	}
	if p.sel != 0 {
		p.sel = 0
		c.Invalidate() // the bar above still shows the detail's title
	}
	p.phoneSearch(c)
	if !p.switchInView(c) {
		p.phoneTurning(c, st)
	}
	p.phoneList(c, rows, st)
}

// phoneTurning says what the switch would where it does not show, over the
// detail the decryption was turned on from and over a list scrolled past the
// switch: that it is on its way, or why it failed.
func (p *Page) phoneTurning(c *ui.Context, st model.CaptureStatus) {
	if !p.turn.busy() && p.turn.err == "" {
		return
	}
	z := env.Sizes(c)
	ui.Column(c.Key("phone-turning")).Padding(0, z.PagePad, z.CardGap, z.PagePad).Shrink(0).Children(func() {
		if p.turn.busy() {
			p.e.Kit.Banner(c, "info", p.decryptNote(st), nil)
			return
		}
		p.e.Kit.Banner(c, "error", p.turn.err, nil)
	})
}

// switchInView reports whether the list shows what the switch's card, at its
// top, says: it is scrolled no further than the card's padding and the name
// over that line.
func (p *Page) switchInView(c *ui.Context) bool {
	if p.e.PhoneScroll == nil {
		return true
	}
	name, _ := env.TextStyle(c, env.TextBodyStrong)
	return p.e.PhoneScroll(env.Capture).Y <= switchPad+name
}

// PhoneSub is env.PhoneStack: the selection and a detail are pages pushed
// over the list.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	switch {
	case p.disabled(p.e.API.CaptureStatus()):
		return "", "", false
	case p.editing:
		return i18n.T("选择范围"), i18n.T("抓包"), true
	case p.sel != 0:
		return p.selTitle, i18n.T("抓包"), true
	}
	return "", "", false
}

// PhonePop goes back to the list, saving the selection as 完成 does.
func (p *Page) PhonePop() {
	if p.editing {
		p.doneEditing(p.e.API.CaptureStatus())
		return
	}
	p.sel = 0
}

// PhoneActions are the top bar's over the list: search, 暂停 and ⋯.
func (p *Page) PhoneActions(c *ui.Context) {
	e, st := p.e, p.e.API.CaptureStatus()
	if p.disabled(st) {
		return
	}
	if env.IconButton(c, e.Kit, "search", i18n.T("搜索")).Expanded(p.searching || p.query != "").Clicked() {
		p.toggleSearch()
		c.Invalidate() // the page is drawn already
	}
	pause := p.pauseButton(st)
	env.IconButton(c, e.Kit, pause.Icon, pause.Label).OnClick(pause.OnClick)
	env.Menu(c, env.IconButton(c, e.Kit, "more", i18n.T("更多")), func(m *ui.Menu) {
		if m.Item(i18n.T("选择范围…")).Chosen() {
			p.edit(st.Settings)
			c.Invalidate()
		}
		m.Separator()
		p.menu(m, st)
	}, env.MenuOptions{End: true})
}

// PhoneSubActions are the top bar's over what is pushed: 完成 over the
// selection, and what a row offers over a detail.
func (p *Page) PhoneSubActions(c *ui.Context) {
	e, st := p.e, p.e.API.CaptureStatus()
	if p.editing {
		if env.IconButton(c, e.Kit, "check", i18n.T("完成")).Clicked() {
			p.doneEditing(st)
			c.Invalidate()
		}
		return
	}
	rows := p.shown.rows
	i := p.find(rows)
	if i < 0 {
		i, rows = 0, []model.CaptureFlow{{ID: p.sel, Host: p.selTitle}} // going
	}
	f := rows[i]
	if f.Method != "" && env.IconButton(c, e.Kit, "edit", i18n.T("重新发送…")).Clicked() {
		p.openReplay(f.ID, false)
	}
	env.Menu(c, env.IconButton(c, e.Kit, "more", i18n.T("更多")), func(m *ui.Menu) { p.rowMenu(c, m, f, st) }, env.MenuOptions{End: true})
}

// toggleSearch shows the search field, or puts it away with what it looks
// for.
func (p *Page) toggleSearch() {
	if p.searching || p.query != "" {
		p.searching, p.query = false, ""
		return
	}
	p.searching, p.focus = true, true
}

// phoneSearch is the search field, once asked for in the top bar.
func (p *Page) phoneSearch(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		p.searching, p.focus = true, true
	}
	if !p.searching && p.query == "" {
		return
	}
	side := env.Sizes(c).PagePad
	ui.Row(c.Key("phone-search")).Padding(0, side, 12, side).Shrink(0).Children(func() {
		env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索")).Grow(1).Bind(&p.search)
		if p.focus {
			p.search.Focus(c)
			p.focus = false
		}
	})
}

// phoneList is the switch and the banners over the requests, or over why
// there are none. Rows are only built in view: each draws its part of the
// card they make up.
func (p *Page) phoneList(c *ui.Context, rows []model.CaptureFlow, st model.CaptureStatus) {
	z := env.Sizes(c)
	const head, none = "head", "none"
	l := &p.plist
	l.KeepOffset = true
	l.Key = func(i int) any {
		switch {
		case i == 0:
			return head
		case len(rows) == 0:
			return none
		}
		return rows[i-1].ID
	}
	l.Label = func(i int) string {
		if i == 0 || len(rows) == 0 {
			return ""
		}
		return rowLabel(rows[i-1])
	}
	el := ui.List(c.Key("phone-list"), l, 1+max(len(rows), 1), func(i int) {
		switch {
		case i == 0:
			ui.Column(c).FillWidth().Gap(z.CardGap).Padding(0, 0, z.CardGap, 0).Children(func() {
				p.decryptSwitch(c, st)
				p.banners(c, st)
			})
		case len(rows) == 0:
			ui.Column(c).FillWidth().Padding(48, 0).Children(func() { p.empty(c, st) })
		default:
			p.phoneRow(c, rows[i-1], i == 1, i == len(rows), st)
		}
	}).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(0, z.PagePad, z.PagePad+env.BarRoom(c), z.PagePad).Label(i18n.T("请求"))
	if p.e.PhoneScroll != nil {
		el.TrackScroll(p.e.PhoneScroll(env.Capture))
	}
}

// phoneRow is a request: its host over how it came out, its size and its
// time. A tap opens the detail; the ⋯ beside is a button of its own, which a
// screen reader would not find inside another.
func (p *Page) phoneRow(c *ui.Context, f model.CaptureFlow, first, last bool, st model.CaptureStatus) {
	k, z := env.Tokens(c), env.Sizes(c)
	var top, bottom float32
	if first {
		top = z.CardRadius
	}
	if last {
		bottom = z.CardRadius
	}
	row := ui.Row(c).FillWidth().MinHeight(z.TableRow).PaddingX(4).AlignItems(ui.Center).
		Background(k.Card).Radius(top, top, bottom, bottom)
	if !last {
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, k.Hair, 0)
		})
	}
	env.ContextMenu(c, row, func(m *ui.Menu) { p.rowMenu(c, m, f, st) })
	row.Children(func() {
		open := ui.ButtonBase(c.Key("open")).Row().Grow(1).Shrink(1).Basis(0).MinWidth(0).MinHeight(env.TouchSize).
			Padding(10, 12, 10, z.CardPad-4).Gap(12).AlignItems(ui.Center).Justify(ui.Start).Label(rowLabel(f))
		if open.Pressed() {
			row.Background(k.Hover.Over(k.Card))
		}
		open.Children(func() {
			p.appIcon(c, f)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
				env.OneLine(c, env.Text(c, env.TextBodyStrong, f.Host)).MinWidth(0)
				ui.Row(c).Gap(6).GapY(2).AlignItems(ui.Center).Wrap().Children(func() {
					p.result(c, f, st)
					env.Num(c, env.TextCaption, phoneFigures(f)).TextColor(k.Muted).SingleLine()
				})
			})
		})
		if open.Clicked() {
			p.sel, p.selTitle = f.ID, f.Host
			c.Invalidate() // the bar above still shows the list's title
		}
		p.rowButton(c, f, st)
	})
}

// phoneFigures are a row's size and how long it took, or, undecrypted, when
// it was.
func phoneFigures(f model.CaptureFlow) string {
	parts := []string{env.FmtBytes(f.RespSize)}
	switch {
	case f.Method == "":
		parts = append(parts, f.Start.Format("15:04"))
	case f.Done:
		parts = append(parts, fmtDur(f.DurationMs))
	default:
		parts = append(parts, i18n.T("进行中"))
	}
	return strings.Join(parts, " · ")
}
