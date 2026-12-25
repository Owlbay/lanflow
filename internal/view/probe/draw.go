package probe

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// The drawing: the verdict, then cards of lines, then cards of services; the
// same on every form, laid out for the room there is (layoutOf). phone.go has
// what only a phone's page has.

const (
	markGap     = 8
	titleGap    = 8 // between the exit's flag and its address
	chevronSize = 14
)

// twoColumns is the narrowest content that is laid out in two columns, the
// four figures beside the verdict; with enlarged text it is as much wider.
const twoColumns = 744

// layout is how the page is laid out in this frame.
type layout struct {
	phone   bool
	narrow  bool    // one column, the figures under the verdict
	tall    bool    // a line's name over its conclusion, a title over what is said beside it
	large   bool    // the system's text is enlarged by half or more
	tight   bool    // two columns with little room to spare
	cell    float32 // a figure beside the verdict at least, with cellPad before its words and cellEnd after
	cellPad float32
	cellEnd float32
	title   float32 // the room for the exit's flag and address
}

func (p *Page) layoutOf(c *ui.Context) layout {
	w, _ := c.Size()
	l := layout{phone: env.PhoneUI && p.e.Phone, large: env.TextScale(c) >= 1.5, cell: 140, cellPad: 12, cellEnd: 12}
	z, scale := env.Sizes(c), env.TextScale(c)
	content := w - env.NavWidth(c)
	l.narrow = l.phone || l.large || content < twoColumns*scale
	l.tall = l.phone || scale > 1
	l.tight = !l.narrow && content < 900*scale
	if l.tight {
		l.cell, l.cellPad, l.cellEnd = 114, 8, 2 // the words mostly end before
	}
	l.cell *= scale
	l.title = content - 2*z.PagePad - 2*z.CardPad
	if !l.narrow {
		l.title -= 4 * (l.cell + 1) // the figures, each after a line
	}
	return l
}

// byLang is zh in Chinese and wide in the other languages, whose texts are
// longer.
func byLang(zh, wide float32) float32 {
	if i18n.Lang() == i18n.ZH {
		return zh
	}
	return wide
}

// card is the face of the page's groups.
func card(c *ui.Context) ui.Element { return env.Card(c).MinWidth(0).Shrink(0).Clip() }

// indent is where a line's name starts.
func indent(c *ui.Context) float32 { return env.Sizes(c).CardPad + env.MarkSize + markGap }

// ---- the verdict ----

func (p *Page) drawVerdict(c *ui.Context, l layout, v verdict) {
	k, z := env.Tokens(c), env.Sizes(c)
	box := card(c.Key("verdict")).Role(ui.RoleGroup).Label(i18n.T("结论"))
	identity := func() ui.Element {
		return ui.Column(c).MinWidth(0).Padding(14, z.CardPad).Gap(6).Justify(ui.Center).Children(func() { p.drawIdentity(c, l, v) })
	}
	if !l.narrow {
		// A figure is as wide as its name needs, in a wider font than macOS's,
		// and then stays off the card's edge.
		size, weight := env.TextStyle(c, env.TextCaption)
		widths := make([]float32, len(v.cells))
		for i, x := range v.cells {
			widths[i] = l.cell
			if w := colwidth.Weighted(c, "", size, weight, l.cellPad+l.cellEnd, x.name); w > l.cell {
				widths[i] = w + 6
			}
			l.title -= widths[i] - l.cell
		}
		box.Children(func() {
			// As high as it mostly is with results, for the cards not to move then.
			ui.Row(c).MinHeight(100).AlignItems(ui.Stretch).Dividers(1, k.Hair).Children(func() {
				identity().Grow(1).Shrink(1).Basis(0)
				for i, x := range v.cells {
					ui.Column(c.Key(x.name)).Width(widths[i]).Shrink(0).Padding(14, l.cellEnd, 14, l.cellPad).Children(func() {
						lines := 3
						switch {
						case p.e.Touch: // no finger opens the tooltip with the rest
							lines = 0
						case x.more:
							lines = 4
						}
						drawCell(c, x, lines)
					})
				}
			})
		})
		return
	}
	inRow := len(v.cells)
	if l.phone || l.large {
		inRow = 2
	}
	box.Dividers(1, k.Hair).Children(func() {
		identity()
		for cells := range slices.Chunk(v.cells, inRow) {
			ui.Row(c.Key(cells[0].name)).AlignItems(ui.Stretch).Dividers(1, k.Hair).Children(func() {
				for _, x := range cells {
					ui.Column(c.Key(x.name)).Grow(1).Shrink(1).Basis(0).MinWidth(0).Padding(12, z.CardPad).Children(func() { drawCell(c, x, 0) })
				}
			})
		}
	})
}

// addressLevel is the largest level at which the address has one line, flag
// before it: an address broken between two digits reads as another one. size is
// the level's, or a little less where a wider font than macOS's needs it.
func (l layout) addressLevel(c *ui.Context, flag, address string) (level env.TextLevel, size float32) {
	need := func(size float32, weight int, flag string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: address, Size: size, Weight: weight, Features: "tnum"})
		if flag != "" {
			f, _ := c.MeasureText(0, ui.Span{Text: strings.TrimSpace(flag), Size: size, Weight: weight})
			w += f + titleGap
		}
		return w
	}
	for _, level := range []env.TextLevel{env.TextNumber, env.TextHero, env.TextSection} {
		size, weight := env.TextStyle(c, level)
		least := size
		switch {
		case level == env.TextSection: // the flag may go over it
			least, flag = size*0.85, ""
		case level == env.TextHero && l.tight:
			least *= 0.85
		case level == env.TextHero:
			least *= 0.92
		}
		for ; size >= least; size -= 0.25 {
			if need(size, weight, flag) <= l.title {
				return level, size
			}
		}
	}
	size, _ = env.TextStyle(c, env.TextSection)
	return env.TextSection, size
}

// drawIdentity draws the first part of the verdict: what the exit is.
func (p *Page) drawIdentity(c *ui.Context, l layout, v verdict) {
	k := env.Tokens(c)
	level, flag := env.TextSection, ""
	size, _ := env.TextStyle(c, level)
	line := ui.Row(c).Gap(titleGap).AlignItems(ui.Center)
	if v.address {
		flag = env.FlagPrefixFor(p.e.Mac || p.e.Mobile, v.country)
		if family(v.title) == "IPv4" { // the others are too long for a line
			level, size = l.addressLevel(c, flag, v.title)
			line.Wrap().GapY(0) // the flag over it, on a small phone with the largest text
		}
	}
	line.Children(func() {
		if flag != "" {
			env.Text(c, level, flag).FontSize(size).SingleLine().Shrink(0)
		}
		if v.busy {
			env.Spinner(c, chevronSize, "")
		}
		title := env.Num(c, level, v.title).FontSize(size).Shrink(1).MinWidth(0)
		if v.address {
			title.Selectable()
			if v.stale != "" {
				title.TextColor(k.Muted)
			}
		}
	})
	if v.sub != "" {
		env.Num(c, env.TextBody, v.sub).TextColor(k.Muted)
	}
	if v.stale != "" {
		env.Text(c, env.TextCaption, v.stale).TextColor(k.WarnText)
	}
	if len(v.tags) > 0 || v.partial != "" {
		ui.Row(c).Gap(6).GapY(4).Wrap().AlignItems(ui.Center).Children(func() {
			for _, g := range v.tags {
				p.e.Kit.Tag(c, g.text, g.kind)
			}
			if v.partial != "" {
				env.Text(c, env.TextCaption, v.partial).TextColor(k.Muted).Shrink(1).MinWidth(0)
			}
		})
	}
}

// drawCell draws one figure: its name, the figure and up to lines lines of
// what belongs to it, 0 for all.
func drawCell(c *ui.Context, l cell, lines int) {
	k := env.Tokens(c)
	ui.Column(c).Gap(2).Role(ui.RoleGroup).Label(l.label()).Children(func() {
		env.OneLine(c, env.Text(c, env.TextCaption, l.name)).TextColor(k.Muted)
		size, _ := env.TextStyle(c, env.TextSection)
		ui.Row(c).Gap(4).AlignItems(ui.Baseline).Wrap().MinHeight(size * 1.5).Children(func() {
			if l.busy {
				ui.Box(c).Height(size * 1.5).Center().Children(func() { env.Spinner(c, chevronSize, "") })
				return
			}
			value := env.Num(c, env.TextSection, l.value).SingleLine().Shrink(0)
			switch {
			case l.kind == "red":
				value.TextColor(k.BadText)
			case l.kind == "orange":
				value.TextColor(k.WarnText)
			case l.value == "—":
				value.TextColor(k.Muted)
			}
			if l.unit != "" {
				env.Num(c, env.TextCaption, l.unit).TextColor(k.Muted).Shrink(1).MinWidth(0)
			}
		})
		if l.note != "" {
			note := env.Num(c, env.TextCaption, l.note).TextColor(k.Muted)
			if lines > 0 {
				note.MaxLines(lines).Tooltip(l.note)
			}
		}
	})
}

// ---- the cards ----

// drawCards draws the groups. In two columns 出口 IP stands beside 本机泄漏
// and 稳定性与历史, the services under them the page's width; the columns end
// at one height when a line at most would be missing to it, else each where
// its lines do: no card is mostly empty. In one column they follow one
// another, on a phone the services before 稳定性与历史.
func (p *Page) drawCards(c *ui.Context, l layout, s state) {
	by := map[string]group{}
	for _, g := range s.groups() {
		by[g.id] = g
	}
	if l.narrow {
		order := []string{groupExit, groupLeak, groupMore, groupUnlock, groupReach}
		if l.phone {
			order = []string{groupExit, groupLeak, groupUnlock, groupReach, groupMore}
		}
		for _, id := range order {
			p.drawGroup(c, l, s, by[id])
		}
		return
	}
	z := env.Sizes(c)
	align := ui.Stretch
	if p.uneven {
		align = ui.Start
	}
	ui.Row(c).Gap(z.CardGap).AlignItems(align).Shrink(0).Children(func() {
		var left, leak, more float32 // as high as their lines, in the last frame
		ui.Column(c).Grow(59).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			box, h := p.drawGroup(c, l, s, by[groupExit])
			box.Grow(1)
			left = h
		})
		ui.Column(c).Grow(41).Shrink(1).Basis(0).MinWidth(0).Gap(z.CardGap).Children(func() {
			_, leak = p.drawGroup(c, l, s, by[groupLeak])
			box, h := p.drawGroup(c, l, s, by[groupMore])
			box.Grow(1)
			more = h
		})
		gap := left - (leak + z.CardGap + more)
		if uneven := max(gap, -gap) > z.TableRow+12; left > 0 && uneven != p.uneven {
			p.uneven = uneven
			c.Invalidate()
		}
	})
	p.drawGroup(c, l, s, by[groupUnlock])
	p.drawGroup(c, l, s, by[groupReach])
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
func (p *Page) drawGroup(c *ui.Context, l layout, s state, g group) (box ui.Element, height float32) {
	focus := p.passFocus(g)
	box = card(c.Key(g.id)).Role(ui.RoleGroup).Label(g.title)
	box.Children(func() {
		lines := ui.Column(c).Shrink(0).MinWidth(0).Dividers(1, env.Tokens(c).Hair)
		height = lines.LayoutBounds().H
		lines.Children(func() { p.drawLines(c, l, s, g, focus) })
	})
	return box, height
}

func (p *Page) drawLines(c *ui.Context, l layout, s state, g group, focus string) {
	p.drawTitle(c, l, s, g, focus == g.id)
	if g.notice != "" {
		p.drawNotice(c, g)
	}
	if g.id == groupUnlock || g.id == groupReach {
		p.drawTiles(c, l, g)
		return
	}
	beside := g.id == groupExit && !l.tall
	nameW := float32(0)
	if beside {
		nameW = exitNameWidth(c, g)
	}
	for _, r := range g.rows {
		p.drawRow(c, l, r, beside && !r.block, nameW, focus == r.id)
	}
}

// drawNotice draws what concerns all lines of g, over them.
func (p *Page) drawNotice(c *ui.Context, g group) {
	k, z := env.Tokens(c), env.Sizes(c)
	color, text := k.WarnText, k.Text
	if g.stale != "" { // it was so then
		color, text = k.Muted, k.Muted
	}
	ui.Row(c.Key("notice")).MinHeight(z.Control).Padding(10, z.CardPad).Gap(markGap).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(env.MarkSize).Center().Shrink(0).TextColor(color).Children(func() { p.e.Kit.Icon(c, "warn", env.MarkSize) })
		env.Text(c, env.TextCaption, g.notice).TextColor(text).Grow(1).Shrink(1).Basis(0).MinWidth(0).Role(ui.RoleStatus).Selectable()
	})
}

// drawTitle draws the title line of a card. focus gives the title the
// keyboard's focus.
func (p *Page) drawTitle(c *ui.Context, l layout, s state, g group, focus bool) {
	k, z := env.Tokens(c), env.Sizes(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(z.Control+12).Padding(6, 8, 6, z.CardPad).Children(func() {
		var words ui.Element
		if l.tall {
			words = ui.Column(c).Gap(2)
		} else {
			words = ui.Row(c).Gap(8).AlignItems(ui.Baseline)
		}
		words.Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			title := env.OneLine(c, env.Text(c, env.TextSection, g.name)).Shrink(0).MaxWidthPercent(100).Label(g.title)
			if !l.phone { // whose fingers pass no focus on
				title.TabStop(false)
				if focus {
					title.Focus()
				}
			}
			text := g.aside()
			if text == "" {
				return
			}
			aside := env.Num(c, env.TextCaption, text).TextColor(k.Muted).Shrink(1).MinWidth(0)
			if g.asks != "" {
				title.Tooltip(g.asks)
				aside.Tooltip(g.asks)
			}
			switch {
			case g.warn:
				aside.TextColor(k.WarnText)
			case g.failed:
				aside.TextColor(k.BadText)
			}
		})
		switch {
		case g.act != nil:
			p.drawAct(c, g.id, g.act)
		case g.single:
		case g.running:
			ui.Box(c).Size(z.Control, z.Control).Center().Shrink(0).Children(func() { env.Spinner(c, z.IconInline, i18n.T("检测中…")) })
		default:
			b := env.Button(c.Key("again"), env.Btn{Kind: env.Plain, Icon: "refresh", IconOnly: true, Label: i18n.Tf("只重新检测 %s", g.title),
				Disabled: g.blocked || s.run.Running, OnClick: func() { p.runGroup(g.id, s.target) }}).Shrink(0)
			if env.FormOf(c) == env.FormDesktop {
				b.Tooltip(i18n.T("只重新检测这一组"))
			}
		}
	})
}

// drawAct draws what a line or a group can do: a button at its end. id is the
// line's or the group's when the button goes once it was pressed (see
// passFocus), else "".
func (p *Page) drawAct(c *ui.Context, id string, l *link) {
	b := env.Button(c.Key("act"), env.Btn{Kind: env.Secondary, OnCard: true, Label: l.words(), Disabled: l.disabled, OnClick: func() { l.follow(p) }}).
		Label(l.label).Shrink(0)
	if id != "" && b.FocusVisible() { // with the mouse, nothing is to scroll or light up
		p.acting = id
	}
}

// actWidth is how wide drawAct draws l.
func actWidth(c *ui.Context, l *link) float32 {
	size, weight := env.TextStyle(c, env.TextControl)
	return colwidth.Weighted(c, "", size, weight, 2*env.Sizes(c).ButtonPad, l.words())
}

// words are the link's where there is little room.
func (l link) words() string {
	if l.short != "" {
		return l.short
	}
	return l.text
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
	size, weight := env.TextStyle(c, env.TextBodyStrong)
	return max(72, colwidth.Weighted(c, "", size, weight, 0, names...))
}

// drawLine draws the name of r and its conclusion, beside it in a column
// after nameW or under it. Neither is cut short: the line grows with them.
func (p *Page) drawLine(c *ui.Context, r row, beside bool, nameW float32) {
	k := env.Tokens(c)
	name := func() ui.Element {
		el := env.Num(c, env.TextBodyStrong, r.name)
		if r.old {
			el.TextColor(k.Muted)
		}
		return el
	}
	if !r.block {
		p.e.Kit.Mark(c, r.dot)
	}
	if beside {
		name().SingleLine().Width(nameW).Shrink(0)
		tx := env.Num(c, env.TextBody, r.line()).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		if r.hint || r.old {
			tx.TextColor(k.Muted)
		}
		if !r.opens() {
			tx.Selectable()
		}
		return
	}
	ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
		name()
		if !p.saidBelow(r, beside) && r.line() != "" {
			tx := env.Num(c, env.TextCaption, r.line()).TextColor(k.Muted)
			if !r.opens() { // else a press on it opens the line
				tx.Selectable()
			}
		}
	})
}

// saidBelow reports whether the conclusion of r is in its open details, where
// it can be selected, and so not in the line over them.
func (p *Page) saidBelow(r row, beside bool) bool {
	return !beside && r.opens() && *p.opened(r.id) && r.text != "" && !slices.Contains(r.notes, r.text)
}

// drawRow draws a line, which opens its details. The button at its end lies
// over it; on a phone the way to the fix is a row of its own under it, for
// both would leave no room for the text. focus gives the line the keyboard's
// focus.
func (p *Page) drawRow(c *ui.Context, l layout, r row, beside bool, nameW float32, focus bool) {
	k, z := env.Tokens(c), env.Sizes(c)
	end, id := r.act, ""
	switch {
	case r.act != nil:
		id = r.id
	case r.fix != nil && !l.phone:
		end = r.fix
	}
	ui.Column(c.Key(r.id)).Shrink(0).MinWidth(0).Children(func() {
		line := func(el ui.Element, chevron func()) float32 {
			el.FillWidth().MinWidth(0).Gap(markGap).Padding(8, z.CardPad).MinHeight(z.TableRow).AlignItems(ui.Center).Children(func() {
				p.drawLine(c, r, beside, nameW)
				if end != nil {
					ui.Box(c).Width(actWidth(c, end)).Shrink(0)
				}
				ui.Box(c).Size(chevronSize, chevronSize).Shrink(0).Children(chevron) // empty, the lines' ends align
			})
			return max(el.LayoutBounds().H, z.TableRow)
		}
		var height float32
		var parts ui.CollapsibleParts
		if r.opens() {
			parts = ui.CollapsibleBase(c.Key("coll"), p.opened(r.id))
			tr := parts.Trigger.Label(r.label())
			if focus {
				tr.Focus()
			}
			switch {
			case tr.Hovered(), tr.Pressed():
				tr.Background(k.Hover)
			case r.block:
				tr.Background(k.Bg)
			}
			height = line(tr, func() {
				ui.Box(c).TextColor(k.Muted).Children(func() { p.e.Kit.Icon(c, "chevron", chevronSize) }).Rotate(90 * parts.Progress())
			})
		} else {
			height = line(ui.Row(c), func() {})
		}
		if end != nil {
			ui.Row(c).Absolute().Top(0).Right(z.CardPad + chevronSize + markGap).Height(height).AlignItems(ui.Center).Children(func() { p.drawAct(c, id, end) })
		}
		if r.opens() {
			parts.Panel(func() { p.drawPanel(c, l, r, beside) })
		}
		if f := r.fix; f != nil && l.phone {
			p.linkRow(c, *f)
		}
	})
}

// drawPanel draws the details of r.
func (p *Page) drawPanel(c *ui.Context, l layout, r row, beside bool) {
	z := env.Sizes(c)
	end := float32(14)
	if p.e.Touch && len(r.links) > 0 {
		end = 0 // the links are high enough
	}
	ui.Column(c).MinWidth(0).Padding(2, z.CardPad, end, indent(c)).Gap(8).Children(func() {
		if p.saidBelow(r, beside) || r.brief != "" && r.text != "" {
			env.Num(c, env.TextCaption, r.text).Selectable()
		}
		if r.domain {
			label := i18n.T("附加对比的域名（可选）")
			ui.Column(c).MaxWidth(320 * env.TextScale(c)).Children(func() {
				env.Input(c.Key("leakdomain"), &p.leakDomain, "").Placeholder(label).Label(label).
					Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
			})
		}
		drawDetail(c, r, detailKeyWidth(c, r))
		if !p.e.Touch {
			for _, x := range r.links {
				p.drawLink(c, x)
			}
		}
	})
	if p.e.Touch {
		for _, x := range r.links {
			p.linkRow(c, x)
		}
	}
}

// drawLink is what the details offer, a line of text for the mouse.
func (p *Page) drawLink(c *ui.Context, l link) {
	b := env.LinkText(c, l.text, l.label).AlignSelf(ui.Start)
	if l.danger {
		b.TextColor(env.Tokens(c).BadText)
	}
	if b.Clicked() {
		l.follow(p)
	}
}

// linkRow is drawLink for a finger: a row of its height.
func (p *Page) linkRow(c *ui.Context, l link) {
	k, z := env.Tokens(c), env.Sizes(c)
	label := l.label
	if label == "" {
		label = l.text
	}
	row := ui.ButtonBase(c.Key("link:"+l.text)).Row().FillWidth().MinWidth(0).MinHeight(env.TouchSize).Padding(8, z.CardPad, 8, indent(c)).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Disabled(l.disabled).Cursor(ui.CursorPointer)
	if row.Pressed() {
		row.Background(k.Hover)
	}
	color := k.AccentText
	switch {
	case l.disabled:
		color = k.Muted
	case l.danger:
		color = k.BadText
	}
	row.Children(func() { env.Text(c, env.TextBodyStrong, l.text).TextColor(color).Shrink(1).MinWidth(0) })
	if row.Clicked() {
		l.follow(p)
	}
}

// detailKeyWidth is the column of the names in the details of r.
func detailKeyWidth(c *ui.Context, r row) float32 {
	var keys []string
	for _, d := range r.detail {
		keys = append(keys, d.k)
	}
	size, weight := env.TextStyle(c, env.TextCaption)
	least, most := 72*env.TextScale(c), 132*env.TextScale(c)
	return min(max(least, colwidth.Weighted(c, "", size, weight, 0, keys...)), most)
}

// drawDetail draws the key-value lines and the remarks of a row, the keys
// in a column keyW wide; enlarged text has them over the values.
func drawDetail(c *ui.Context, r row, keyW float32) {
	k := env.Tokens(c)
	if len(r.detail) > 0 {
		ui.Column(c).Gap(4).Children(func() {
			for _, d := range r.detail {
				if env.TextScale(c) > 1 {
					ui.Column(c).Children(func() {
						env.Text(c, env.TextCaption, d.k).TextColor(k.Muted)
						env.Num(c, env.TextCaption, d.v).Selectable()
					})
					continue
				}
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					env.Text(c, env.TextCaption, d.k).TextColor(k.Muted).Width(keyW).Shrink(0)
					env.Num(c, env.TextCaption, d.v).Grow(1).Shrink(1).Basis(0).MinWidth(0).Selectable()
				})
			}
		})
	}
	for _, n := range r.notes {
		env.Text(c, env.TextCaption, n).TextColor(k.Muted).Selectable()
	}
}

// ---- services ----

// tileColumns is how many services stand side by side.
func (l layout) tileColumns(id string) int {
	switch {
	case l.phone && l.large:
		return 1
	case l.phone, l.large:
		return 2
	case l.narrow:
		return 3
	case id == groupReach:
		return 4
	}
	return 5
}

// tilePad is the space at the sides of a service: less where the longest name
// is to be whole in a fifth of the smallest window.
func (l layout) tilePad() float32 {
	if l.tight {
		return 6
	}
	return 12
}

// drawTiles draws the services in rows of the same number, the details of the
// one that is open under its row, and under them all what is to be said of
// them (reasons).
func (p *Page) drawTiles(c *ui.Context, l layout, g group) {
	k, z := env.Tokens(c), env.Sizes(c)
	columns := l.tileColumns(g.id)
	for part := range slices.Chunk(g.rows, columns) {
		tiles := make([]ui.CollapsibleParts, len(part))
		ui.Row(c.Key(part[0].id)).AlignItems(ui.Stretch).Dividers(1, k.Hair).Shrink(0).Children(func() {
			for i, r := range part {
				if len(r.evidence) == 0 {
					p.drawTile(c, l, r, ui.Row(c.Key(r.id)).Role(ui.RoleGroup), nil)
					continue
				}
				open := p.opened(r.id)
				tiles[i] = ui.CollapsibleBase(c.Key(r.id), open)
				if tiles[i].Trigger.Changed() && *open { // one at a time
					for _, o := range g.rows {
						if o.id != r.id {
							*p.opened(o.id) = false
						}
					}
				}
				p.drawTile(c, l, r, tiles[i].Trigger, &tiles[i])
			}
			if rest := float32(columns - len(part)); rest > 0 { // the room of the tiles that are not there
				ui.Box(c).Grow(rest).Shrink(1).Basis(0).PaddingX(rest * l.tilePad())
			}
		})
		for i, r := range part {
			if len(r.evidence) > 0 {
				tiles[i].Panel(func() { drawEvidence(c.Key("evidence:"+r.id), r) })
			}
		}
	}
	if why := reasons(g.rows); len(why) > 0 {
		ui.Row(c).Wrap().Gap(16).GapY(4).Padding(12, z.CardPad).Children(func() {
			for _, w := range why {
				drawReason(c, w, len(g.rows))
			}
		})
	}
}

// drawEvidence draws the details of a service: what each of its requests got.
func drawEvidence(c *ui.Context, r row) {
	k, z := env.Tokens(c), env.Sizes(c)
	box := ui.Column(c).MinWidth(0).Padding(12, z.CardPad).Gap(8)
	if r.old {
		box.TextColor(k.Muted)
	}
	box.Children(func() {
		env.Text(c, env.TextBodyStrong, r.name)
		d := row{detail: r.evidence, notes: r.evidenceNotes}
		drawDetail(c, d, detailKeyWidth(c, d))
	})
}

func drawReason(c *ui.Context, w reason, all int) {
	k := env.Tokens(c)
	who := k.Text
	if w.aside {
		who = k.Muted
	}
	size, _ := env.TextStyle(c, env.TextCaption)
	_, strong := env.TextStyle(c, env.TextBodyStrong)
	ui.RichText(c, ui.Span{Text: w.who(all), Weight: strong, Color: who}, ui.Span{Text: i18n.T("：") + w.why, Color: k.Muted}).
		FontSize(size).Shrink(1).MinWidth(0).Selectable()
}

// drawTile draws a service in box: its name over the verdict and the region,
// once there is one, and at their end the arrow of parts, which box opens; nil
// = there are no details.
func (p *Page) drawTile(c *ui.Context, l layout, r row, box ui.Element, parts *ui.CollapsibleParts) {
	k, z := env.Tokens(c), env.Sizes(c)
	tip := join(r.name, r.text) // before a check: what it checks
	if !r.hint {
		tip = r.label()
		if r.millis > 0 {
			tip = join(tip, millis(r.millis))
		}
	}
	pad, gap := l.tilePad(), float32(6)
	if pad < 12 {
		gap = 4
	}
	box.Grow(1).Shrink(1).Basis(0).MinWidth(0).MinHeight(max(z.TableRow, 52)).Padding(8, pad).Gap(gap).AlignItems(ui.Center).Label(r.label())
	if parts != nil && (box.Hovered() || box.Pressed()) {
		box.Background(k.Hover)
	}
	if !l.phone {
		box.Tooltip(tip)
	}
	box.Children(func() {
		p.e.Kit.Mark(c, r.dot)
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			name := env.Text(c, env.TextBodyStrong, r.name)
			if r.old {
				name.TextColor(k.Muted)
			}
			text := r.tileText()
			if text == "" {
				return
			}
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
				env.Text(c, env.TextCaption, text).TextColor(r.tileColor(k)).Grow(1).Shrink(1).Basis(0).MinWidth(0)
				if parts != nil {
					ui.Box(c).Size(chevronSize, chevronSize).Shrink(0).TextColor(k.Muted).
						Children(func() { p.e.Kit.Icon(c, "chevron", chevronSize) }).Rotate(90 * parts.Progress())
				}
			})
		})
	})
}

// tileColor is that of the verdict in a tile.
func (r row) tileColor(k *env.TokenSet) ui.Color {
	switch r.dot {
	case "orange":
		return k.WarnText
	case "red":
		return k.BadText
	}
	return k.Muted
}

// tileText is the verdict and the region, and what else is said of a service
// that is fine when that is as short as an edition's name; "" before a check.
func (r row) tileText() string {
	if r.hint {
		if r.dot == "" { // on its way
			return r.word
		}
		return ""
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
