package probe

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// The desktop's drawing: the verdict, then cards of lines in two columns,
// then cards of services.

const (
	rowHeight    = 40 // DESIGN.md §4.3: a line, and a card's title
	tallHeight   = 52 // a line of two texts, and a service
	cardPad      = 12
	markGap      = 8
	chevronWidth = 12
	detailIndent = cardPad + env.MarkSize + markGap // where a line's name starts
)

func byLang(zh, en float32) float32 {
	if i18n.Lang() == i18n.EN {
		return en
	}
	return zh
}

// card is the face of the page's groups.
func card(e ui.Element, t *ui.Theme) ui.Element {
	return e.Radius(10).Background(t.Surface).Border(1, t.Border).Clip()
}

// ---- the verdict ----

func (p *Page) drawVerdict(c *ui.Context, t *ui.Theme, v verdict) {
	cellWidth := float32(140)
	if !env.TwoColumns(c) {
		cellWidth = 120
	}
	// As high as it mostly is with results, for the cards not to move then.
	card(ui.Row(c.Key("verdict")), t).Shrink(0).MinHeight(96).AlignItems(ui.Stretch).Dividers(1, t.Border).Role(ui.RoleGroup).Label(i18n.T("结论")).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Padding(cardPad).Gap(6).Justify(ui.Center).Children(func() { p.drawIdentity(c, t, v) })
		for _, l := range v.cells {
			ui.Column(c.Key(l.name)).Width(cellWidth).Shrink(0).Padding(cardPad).Children(func() {
				lines := 3
				if l.more {
					lines = 4
				}
				drawCell(c, t, l, lines)
			})
		}
	})
}

// drawIdentity draws the left part of the verdict, on a phone the upper one.
func (p *Page) drawIdentity(c *ui.Context, t *ui.Theme, v verdict) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		size := float32(22)
		switch {
		case !v.address:
			size = 17
		case family(v.title) == "IPv6": // four times as long
			size = 15
		}
		if flag := env.FlagPrefixFor(p.e.Mac || p.e.Mobile, v.country); v.address && flag != "" {
			ui.Text(c, flag).FontSize(size).SingleLine().Shrink(0)
		}
		if v.busy {
			ui.Spinner(c).Size(14, 14)
		}
		title := ui.Text(c, v.title).FontSize(size).FontWeight(600).FontFeatures("tnum").Shrink(1).MinWidth(0).MaxLines(2)
		if v.address {
			title.Selectable()
			if v.stale != "" {
				title.TextColor(t.TextMuted)
			}
		} else {
			title.Tooltip(v.title)
		}
	})
	if v.sub != "" {
		ui.Text(c, v.sub).FontSize(13).TextColor(t.TextMuted).FontFeatures("tnum").MaxLines(3).Tooltip(v.sub)
	}
	if v.stale != "" {
		ui.Text(c, v.stale).FontSize(12).TextColor(env.StatusText(t, t.Warning)).MaxLines(3).Tooltip(v.stale)
	}
	if len(v.tags) > 0 || v.partial != "" {
		ui.Row(c).Gap(6).GapY(4).Wrap().AlignItems(ui.Center).Children(func() {
			for _, g := range v.tags {
				p.e.Kit.Tag(c, g.text, g.kind)
			}
			if v.partial != "" {
				ui.Text(c, v.partial).FontSize(11).TextColor(t.TextMuted)
			}
		})
	}
}

// drawCell draws one figure: its name, the figure and lines lines of what
// belongs to it.
func drawCell(c *ui.Context, t *ui.Theme, l cell, lines int) {
	ui.Column(c).Gap(2).Role(ui.RoleGroup).Label(l.label()).Children(func() {
		ui.Text(c, l.name).FontSize(12).TextColor(t.TextMuted).SingleLine()
		ui.Row(c).Gap(4).AlignItems(ui.Baseline).MinHeight(26).Children(func() {
			if l.busy {
				ui.Box(c).Height(26).Center().Children(func() { ui.Spinner(c).Size(14, 14) })
				return
			}
			value := ui.Text(c, l.value).FontSize(20).FontWeight(600).FontFeatures("tnum").SingleLine().Shrink(0)
			switch {
			case l.kind == "red":
				value.TextColor(env.StatusText(t, t.Danger))
			case l.kind == "orange":
				value.TextColor(env.StatusText(t, t.Warning))
			case l.value == "—":
				value.TextColor(t.TextMuted)
			}
			if l.unit != "" {
				ui.Text(c, l.unit).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(1).MinWidth(0)
			}
		})
		if l.note != "" {
			ui.Text(c, l.note).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").MaxLines(lines).Tooltip(l.note)
		}
	})
}

// ---- the cards ----

// drawCards draws the groups: 出口 IP beside 本机泄漏 and 稳定性与历史, the
// services under them the page's width. The two columns end at one height
// when a line at most would be missing to it, else each where its lines do:
// no card is mostly empty.
func (p *Page) drawCards(c *ui.Context, t *ui.Theme, s state) {
	by := map[string]group{}
	for _, g := range s.groups() {
		by[g.id] = g
	}
	align := ui.Stretch
	if p.uneven {
		align = ui.Start
	}
	ui.Row(c).Gap(8).AlignItems(align).Shrink(0).Children(func() {
		var left, leak, more float32 // as high as their lines, in the last frame
		ui.Column(c).Grow(59).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			box, h := p.drawGroup(c, t, s, by[groupExit])
			box.Grow(1)
			left = h
		})
		ui.Column(c).Grow(41).Shrink(1).Basis(0).MinWidth(0).Gap(8).Children(func() {
			_, leak = p.drawGroup(c, t, s, by[groupLeak])
			box, h := p.drawGroup(c, t, s, by[groupMore])
			box.Grow(1)
			more = h
		})
		gap := left - (leak + 8 + more)
		if uneven := max(gap, -gap) > tallHeight; left > 0 && uneven != p.uneven {
			p.uneven = uneven
			c.Invalidate()
		}
	})
	p.drawGroup(c, t, s, by[groupUnlock])
	p.drawGroup(c, t, s, by[groupReach])
}

// passFocus names what of g takes the keyboard's focus because the button
// that had it is gone: 启用 goes once it has turned something on. That is
// the line itself (row.id), which opens and shuts, or else the title of the
// group (group.id), which does nothing. "" = nothing: the button is still
// there, or was not in g. Without it the next Tab would start from the top of
// the window. It must never be a button that asks for something, such as ↻:
// Enter clicks again and again while it is held down.
func (p *Page) passFocus(g group) string {
	if p.acted == "" {
		return ""
	}
	at := slices.IndexFunc(g.rows, func(r row) bool { return r.id == p.acted })
	switch {
	case at < 0 && (g.id != p.acted || g.act != nil), at >= 0 && g.rows[at].act != nil:
		return ""
	case at >= 0 && g.rows[at].opens():
		return p.acted
	}
	return g.id
}

// drawGroup draws g as a card and tells how high its lines were in the last
// frame, however high the card was.
func (p *Page) drawGroup(c *ui.Context, t *ui.Theme, s state, g group) (box ui.Element, height float32) {
	focus := p.passFocus(g)
	box = card(ui.Column(c.Key(g.id)), t).Shrink(0).Role(ui.RoleGroup).Label(g.title)
	box.Children(func() {
		lines := ui.Column(c).Shrink(0).Dividers(1, t.Border)
		height = lines.LayoutBounds().H + 2 // the card's border
		lines.Children(func() { p.drawLines(c, t, s, g, focus) })
	})
	return box, height
}

func (p *Page) drawLines(c *ui.Context, t *ui.Theme, s state, g group, focus string) {
	p.drawTitle(c, t, s, g, focus == g.id)
	if g.notice != "" {
		ui.Row(c.Key("notice")).MinHeight(rowHeight).Padding(8, cardPad).Gap(markGap).AlignItems(ui.Center).Children(func() { p.drawNotice(c, t, g) })
	}
	switch g.id {
	case groupUnlock, groupReach:
		p.drawTiles(c, t, g)
	case groupExit:
		nameW := exitNameWidth(c, g)
		for _, r := range g.rows {
			p.drawRow(c, t, r, rowHeight, focus == r.id, func() bool { return p.exitLine(c, t, r, nameW) })
		}
	default:
		for _, r := range g.rows {
			p.drawRow(c, t, r, tallHeight, focus == r.id, func() bool { return p.tallLine(c, t, r) })
		}
	}
}

// drawNotice draws what concerns all lines of g, over them.
func (p *Page) drawNotice(c *ui.Context, t *ui.Theme, g group) {
	color, text := t.Warning, t.Text
	if g.stale != "" { // it was so then
		color, text = t.TextMuted, t.TextMuted
	}
	ui.Box(c).Width(env.MarkSize).Center().Shrink(0).TextColor(color).Children(func() { p.e.Kit.Icon(c, "warn", 14) })
	ui.Text(c, g.notice).FontSize(12).TextColor(text).Grow(1).Shrink(1).Basis(0).MinWidth(0).Role(ui.RoleStatus).Selectable()
}

// drawTitle draws the title line of a card. focus gives the title the
// keyboard's focus.
func (p *Page) drawTitle(c *ui.Context, t *ui.Theme, s state, g group, focus bool) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Height(rowHeight).Padding(0, 6, 0, cardPad).Children(func() {
		title := ui.Text(c, g.name).FontSize(13).FontWeight(600).SingleLine().Shrink(0).TabStop(false).Label(g.title)
		if focus {
			title.Focus()
		}
		aside := ui.Text(c, g.aside()).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if g.asks != "" {
			title.Tooltip(g.asks)
			aside.Tooltip(g.asks)
		} else if aside.Truncated() {
			aside.Tooltip(g.aside())
		}
		switch {
		case g.warn: // a sentence: smaller, on two lines where one is too short
			aside.FontSize(11).MaxLines(2).TextColor(env.StatusText(t, t.Warning)).Tooltip(g.aside())
		case g.failed:
			aside.TextColor(env.StatusText(t, t.Danger)).Tooltip(g.hint)
		}
		switch {
		case g.act != nil:
			p.drawAct(c, t, g.id, g.act)
		case g.single:
		case g.running:
			ui.Box(c).Width(28).Center().Shrink(0).Children(func() { ui.Spinner(c).Size(12, 12).Label(i18n.T("检测中…")) })
		default:
			env.Actions(c, func() {
				b := ui.Button(c.Key("again"), "").PaddingX(0).Width(28).Justify(ui.Center).Disabled(g.blocked || s.run.Running).
					Label(i18n.Tf("只重新检测 %s", g.title)).Tooltip(i18n.T("只重新检测这一组"))
				b.Children(func() { p.e.Kit.Icon(c, "refresh", 13) })
				if b.Clicked() {
					p.runGroup(g.id, s.target)
				}
			})
		}
	})
}

// drawAct draws a line's link: a quiet button at its end. id is the line's or
// the group's when the button goes once it was pressed (see passFocus), else
// "".
func (p *Page) drawAct(c *ui.Context, t *ui.Theme, id string, l *link) {
	env.Actions(c, func() {
		b := ui.Button(c.Key("act"), l.words()).FontSize(12).PaddingX(8).Label(l.label).Disabled(l.disabled)
		if !l.disabled {
			b.TextColor(t.Accent)
		}
		if id != "" && b.FocusVisible() { // with the mouse, nothing is to scroll or light up
			p.acting = id
		}
		if b.Clicked() {
			l.follow(p)
		}
	})
}

// words are the link's where there is little room.
func (l link) words() string {
	if l.short != "" {
		return l.short
	}
	return l.text
}

// end is the button at the end of a line, nil when it has none: what it can
// do, or where what is wrong can be fixed.
func (r row) end() *link {
	if r.act != nil {
		return r.act
	}
	return r.fix
}

// ---- lines ----

// exitNameWidth is the column of the names in 出口 IP, wide enough for the
// widest in the font at hand.
func exitNameWidth(c *ui.Context, g group) float32 {
	var names []string
	for _, r := range g.rows {
		if !r.block { // an address, over the columns
			names = append(names, r.name)
		}
	}
	return max(72, colwidth.Weighted(c, "", 12, 400, 0, names...))
}

// exitLine is a line of 出口 IP: the name and the conclusion beside it. It
// reports whether the conclusion is cut short.
func (p *Page) exitLine(c *ui.Context, t *ui.Theme, r row, nameW float32) bool {
	if r.block {
		ui.Text(c, r.name).FontSize(13).FontWeight(600).TextColor(r.color(t)).FontFeatures("tnum").SingleLine().Shrink(0)
		return ui.Text(c, r.text).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(r.text).Truncated()
	}
	p.e.Kit.Mark(c, r.dot)
	ui.Text(c, r.name).FontSize(12).TextColor(t.TextMuted).SingleLine().Width(nameW).Shrink(0)
	tx := ui.Text(c, r.line()).FontSize(13).FontFeatures("tnum").Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(join(r.word, r.text))
	switch {
	case r.hint: // may be a sentence: smaller, on two lines where one is too short
		tx.FontSize(12).TextColor(t.TextMuted).MaxLines(2)
	case r.old:
		tx.TextColor(t.TextMuted)
	}
	return tx.Truncated()
}

// color is that of the row's name.
func (r row) color(t *ui.Theme) ui.Color {
	if r.old {
		return t.TextMuted
	}
	return t.Text
}

// tallLine is exitLine of the narrow column: the name over the conclusion.
func (p *Page) tallLine(c *ui.Context, t *ui.Theme, r row) (cut bool) {
	p.e.Kit.Mark(c, r.dot)
	ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
		ui.Text(c, r.name).FontSize(13).FontWeight(500).TextColor(r.color(t)).SingleLine()
		cut = ui.Text(c, r.line()).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Tooltip(join(r.word, r.text)).Truncated()
	})
	return cut
}

// drawRow draws a line, which opens its details; line draws what is in it
// and reports whether that is cut short: the details then begin with it.
// The button at its end lies over it. focus gives the line the keyboard's
// focus.
func (p *Page) drawRow(c *ui.Context, t *ui.Theme, r row, height float32, focus bool, line func() (cut bool)) {
	end, id, cut := r.end(), "", false
	if r.act != nil {
		id = r.id
	}
	ui.Column(c.Key(r.id)).Shrink(0).Children(func() {
		room := func() { // the button's
			if end != nil {
				ui.Box(c).Width(colwidth.Weighted(c, "", 12, 400, 16, end.words())).Shrink(0)
			}
		}
		var parts ui.CollapsibleParts
		if r.opens() {
			parts = ui.CollapsibleBase(c.Key("coll"), p.opened(r.id))
			tr := parts.Trigger.FillWidth().MinWidth(0).Gap(markGap).PaddingX(cardPad).Height(height).AlignItems(ui.Center).Label(r.label())
			if focus {
				tr.Focus()
			}
			switch {
			case tr.Hovered():
				tr.Background(t.SurfaceHover)
			case r.block:
				tr.Background(t.Background)
			}
			tr.Children(func() {
				cut = line()
				room()
				ui.Box(c).Size(chevronWidth, chevronWidth).Shrink(0).TextColor(t.TextMuted.Alpha(0.7)).
					Children(func() { p.e.Kit.Icon(c, "chevron", 12) }).Rotate(90 * parts.Progress())
			})
		} else {
			ui.Row(c).MinWidth(0).Gap(markGap).PaddingX(cardPad).Height(height).AlignItems(ui.Center).Children(func() {
				line()
				room()
				ui.Box(c).Width(chevronWidth).Shrink(0) // the lines' ends align
			})
		}
		if end != nil {
			ui.Row(c).Absolute().Top(0).Right(cardPad + chevronWidth + markGap/2).Height(height).AlignItems(ui.Center).Children(func() { p.drawAct(c, t, id, end) })
		}
		if !r.opens() {
			return
		}
		parts.Panel(func() {
			ui.Column(c).Padding(4, cardPad, cardPad, detailIndent).Gap(6).Children(func() {
				if cut || r.brief != "" {
					drawConclusion(c, r)
				}
				if r.domain {
					ui.TextInput(c.Key("leakdomain"), &p.leakDomain).Placeholder(i18n.T("附加对比的域名（可选）")).Label(i18n.T("附加对比的域名（可选）")).
						Font("monospace").MaxWidth(260).Tooltip(i18n.T("下次检测时与其他域名一起对比三路解析结果"))
				}
				drawDetail(c, t, r, detailKeyWidth(c, r))
				for _, l := range r.links {
					b := env.LinkText(c, l.text, l.label).FontSize(12).AlignSelf(ui.Start)
					if l.danger {
						b.TextColor(env.StatusText(t, t.Danger))
					}
					if b.Clicked() {
						l.follow(p)
					}
				}
			})
		})
	})
}

// detailKeyWidth is the column of the names in the details of r.
func detailKeyWidth(c *ui.Context, r row) float32 {
	var keys []string
	for _, d := range r.detail {
		keys = append(keys, d.k)
	}
	return min(max(72, colwidth.Weighted(c, "", 12, 400, 0, keys...)), 132)
}

// drawConclusion says the row's text over its details, whole and to be
// selected, where the line does not.
func drawConclusion(c *ui.Context, r row) {
	if r.text != "" && !slices.Contains(r.notes, r.text) {
		ui.Text(c, r.text).FontSize(12).FontFeatures("tnum").Selectable()
	}
}

// drawDetail draws the key-value lines and the remarks of a row, the keys
// in a column keyW wide.
func drawDetail(c *ui.Context, t *ui.Theme, r row, keyW float32) {
	if len(r.detail) > 0 {
		ui.Column(c).Gap(4).Children(func() {
			for _, d := range r.detail {
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Text(c, d.k).FontSize(12).TextColor(t.TextMuted).Width(keyW).Shrink(0)
					ui.Text(c, d.v).FontSize(12).FontFeatures("tnum").Grow(1).Shrink(1).Basis(0).MinWidth(0).Selectable()
				})
			}
		})
	}
	for _, n := range r.notes {
		ui.Text(c, n).FontSize(12).TextColor(t.TextMuted).Selectable()
	}
}

// ---- services ----

// drawTiles draws the services in rows of the same number, and under them
// what is to be said of them (reasons).
func (p *Page) drawTiles(c *ui.Context, t *ui.Theme, g group) {
	columns := 5
	if g.id == groupReach {
		columns = 4
	}
	p.drawTileRows(c, g.rows, columns, 1, t.Border, func(r row) { p.drawTile(c, t, r) })
	if why := reasons(g.rows); len(why) > 0 {
		ui.Row(c).Wrap().Gap(16).GapY(4).Padding(8, cardPad).Children(func() {
			for _, w := range why {
				drawReason(c, t, w, len(g.rows))
			}
		})
	}
}

// drawTileRows lays rows out in columns of one width, lines of the width and
// color given between them.
func (p *Page) drawTileRows(c *ui.Context, rows []row, columns int, line float32, color ui.Color, tile func(r row)) {
	for part := range slices.Chunk(rows, columns) {
		ui.Row(c.Key(part[0].id)).AlignItems(ui.Stretch).Dividers(line, color).Shrink(0).Children(func() {
			for _, r := range part {
				tile(r)
			}
			for range columns - len(part) {
				ui.Box(c).Grow(1).Basis(0)
			}
		})
	}
}

func drawReason(c *ui.Context, t *ui.Theme, w reason, all int) {
	who := t.Text
	if w.aside {
		who = t.TextMuted
	}
	ui.RichText(c, ui.Span{Text: w.who(all), Weight: 500, Color: who}, ui.Span{Text: i18n.T("：") + w.why, Color: t.TextMuted}).
		FontSize(12).Shrink(1).MinWidth(0).Selectable()
}

// drawTile draws a service: its name over the verdict and the region.
func (p *Page) drawTile(c *ui.Context, t *ui.Theme, r row) {
	tip := join(r.name, r.text) // before a check: what it checks
	if !r.hint {
		tip = r.label()
		if r.millis > 0 {
			tip = join(tip, millis(r.millis))
		}
	}
	pad, gap := float32(cardPad), float32(markGap)
	if !env.TwoColumns(c) { // the longest name whole in a fifth of the smallest window
		pad, gap = 7, 6
	}
	ui.Row(c.Key(r.id)).Grow(1).Shrink(1).Basis(0).MinWidth(0).Height(tallHeight).PaddingX(pad).Gap(gap).AlignItems(ui.Center).
		Role(ui.RoleGroup).Label(r.label()).Tooltip(tip).Children(func() {
		p.e.Kit.Mark(c, r.dot)
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, r.name).FontSize(13).FontWeight(500).TextColor(r.color(t)).SingleLine()
			ui.Text(c, r.tileText()).FontSize(12).TextColor(r.tileColor(t)).SingleLine()
		})
	})
}

// tileColor is that of the verdict in a tile.
func (r row) tileColor(t *ui.Theme) ui.Color {
	switch r.dot {
	case "orange":
		return env.StatusText(t, t.Warning)
	case "red":
		return env.StatusText(t, t.Danger)
	}
	return t.TextMuted
}

// tileText is the verdict and the region, and what else is said of a service
// that is fine when that is as short as an edition's name.
func (r row) tileText() string {
	if r.hint {
		return r.word
	}
	note := ""
	if r.noteShort() {
		note = r.text
	}
	return join(r.word, r.place(), note)
}

// noteShort reports whether the note of a service that is fine fits into its
// tile. A longer one is under the tiles.
func (r row) noteShort() bool {
	return r.fine && len([]rune(r.text)) <= int(byLang(4, 14))
}
