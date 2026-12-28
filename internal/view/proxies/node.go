package proxies

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// delayTooltip builds the hover tooltip for a node's latency badge, appending
// recent samples, mean, jitter, and timeout ratio when multiple tests exist.
func delayTooltip(pr model.Proxy) string {
	base := i18n.T("单击重新测速")
	if len(pr.DelayHistory) < 2 {
		return base
	}
	parts := make([]string, 0, len(pr.DelayHistory))
	var sum, okCount, minD, maxD, timeouts int
	for _, d := range pr.DelayHistory {
		if d <= 0 {
			timeouts++
			parts = append(parts, i18n.T("超时"))
			continue
		}
		if okCount == 0 || d < minD {
			minD = d
		}
		if d > maxD {
			maxD = d
		}
		sum += d
		okCount++
		parts = append(parts, strconv.Itoa(d))
	}
	line := i18n.Tf("最近 %d 次：%s", len(pr.DelayHistory), strings.Join(parts, " → "))
	if okCount > 0 {
		avg := sum / okCount
		jitter := maxD - minD
		if timeouts > 0 {
			line += i18n.Tf("（均值 %d ms，抖动 %d ms，超时 %d/%d）", avg, jitter, timeouts, len(pr.DelayHistory))
		} else {
			line += i18n.Tf("（均值 %d ms，抖动 %d ms）", avg, jitter)
		}
	}
	return base + "\n" + line
}

// memberKind classifies a group member for display: builtin (DIRECT/REJECT),
// nested group (one of names), or node with its protocol.
func memberKind(n string, px model.ProxySnapshot, names map[string]bool) (proto string, isGroup, builtin bool) {
	if names[n] {
		return i18n.T("代理组|类型"), true, false
	}
	if n == "DIRECT" || n == "REJECT" {
		return i18n.T("内置"), false, true
	}
	if pr, known := px.Proxies[n]; known {
		return env.ProtoName(pr.Type), false, false
	}
	return "", false, false
}

const sparkMaxSamples = 8

// delaySparkTone is the color of a sample (ms, <=0 = timeout): that of the
// number beside, by env.DelayKind.
func delaySparkTone(c *ui.Context, ms int) ui.Color {
	if ms <= 0 {
		ms = -1 // in a history 0 is a timeout too
	}
	return env.ToneOf(c, env.DelayKind(ms)).Text
}

// delaySparkline draws a compact mini bar sparkline for recent latency samples
// (newest last, <=0 = timeout). Pure painting with zero heap allocations.
func delaySparkline(c *ui.Context, history []int) {
	n := len(history)
	if n < 2 {
		return
	}
	if n > sparkMaxSamples {
		history = history[n-sparkMaxSamples:]
		n = sparkMaxSamples
	}
	var samples [sparkMaxSamples]int
	copy(samples[:], history)
	maxOK := 150
	for i := range n {
		if samples[i] > maxOK {
			maxOK = samples[i]
		}
	}
	var colors [sparkMaxSamples]ui.Color
	for i := range n {
		colors[i] = delaySparkTone(c, samples[i])
	}
	const w, h, gap = 23, 12, 1
	ui.Box(c).Size(w, h).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		bw := (r.W - gap*(sparkMaxSamples-1)) / sparkMaxSamples
		if bw < 1 {
			bw = 1
		}
		startX := r.X + float32(sparkMaxSamples-n)*(bw+gap)
		for i := range n {
			x := startX + float32(i)*(bw+gap)
			d := samples[i]
			if d <= 0 {
				pt.Fill(ui.Rect{X: x, Y: r.Y, W: bw, H: r.H}, colors[i], 1)
				continue
			}
			frac := min(max(float32(d)/float32(maxOK), 0.18), 1.0)
			bh := max(2, r.H*frac)
			pt.Fill(ui.Rect{X: x, Y: r.Y + r.H - bh, W: bw, H: bh}, colors[i], 1)
		}
	})
}

// nodeItem is one member of a group as its card or its row shows it.
type nodeItem struct {
	name string
	model.Proxy
	kind             string  // its protocol, or what it is
	short            string  // what shows for kind where that has no room
	kindSize         float32 // the size kind is whole at, if not the usual one
	isGroup, builtin bool
	cur, fixed       bool
	locked           string // the ID of the manual node, whose password cannot be read
}

func (p *Page) nodeItem(v *groupView, n string, px model.ProxySnapshot) nodeItem {
	it := nodeItem{name: n, Proxy: px.Proxies[n], cur: n == v.now, fixed: v.CanFix() && v.fixed == n}
	it.kind, it.isGroup, it.builtin = memberKind(n, px, p.groupNameSet)
	if mn, ok := p.manualByName[n]; ok && !it.isGroup && p.unreadable.NodeLocked(mn.ID) {
		it.locked = mn.ID
	}
	return it
}

// nodeCountry is the ISO code of the country a node exits in, as the overview
// has it: where that was measured, else what its name says; "" for neither.
func nodeCountry(name string, px model.ProxySnapshot) string {
	if cc := px.Proxies[name].ExitCountry; cc != "" {
		return cc
	}
	at, _ := geo.FromName(name)
	return at.Country
}

// nodeTile is what is before a node's name: the flag of the country it exits
// in, that country's code where there is no flag, or an icon for a group.
func nodeTile(c *ui.Context, it nodeItem, px model.ProxySnapshot) {
	if it.isGroup {
		icon := "bolt"
		if slices.ContainsFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == it.name && g.Type == model.GroupSelect }) {
			icon = "layers"
		}
		env.IconTile(c, icon)
		return
	}
	code := ""
	if !it.builtin {
		code = nodeCountry(it.name, px)
	}
	env.FlagTile(c, cmp.Or(code, "–"))
}

// nodeName is a node's name, after a star when it is pinned.
func (p *Page) nodeName(c *ui.Context, it nodeItem) ui.Element {
	if p.isPinned(it.name) {
		env.Text(c, env.TextCaption, "★").TextColor(env.Tokens(c).WarnText).Label(i18n.T("已置顶")).Shrink(0)
	}
	return env.NodeName(c, env.Text(c, env.TextBodyStrong, it.name)).Shrink(1).MinWidth(0)
}

// checkSize is the mark of the member in use.
const checkSize = 18

// checkMark shows that a node is the one in use; it grows in as one is chosen.
func (p *Page) checkMark(c *ui.Context) ui.Element {
	k := env.Tokens(c)
	return ui.Row(c.Key("check")).Center().Size(checkSize, checkSize).Shrink(0).Radius(env.RadiusFull).Background(k.Accent).TextColor(k.OnAccent).
		IgnoreInput(true).Role(ui.RoleImage).Label(i18n.T("当前")).
		Transition(ui.ElementTransition{Animation: &env.MotionCheck, Position: true, Enter: &ui.Motion{Scale: 0.5}}).
		Children(func() { p.e.Kit.Icon(c, "check", 12) })
}

// delayButton is a node's delay, after its recent ones where there is room;
// a click tests the node again. It takes a finger's room of the space around
// it, padX to its sides and padY above and below.
func (p *Page) delayButton(c *ui.Context, it nodeItem, padX, padY float32, history bool) {
	k := env.Tokens(c)
	if it.builtin {
		return // they have none
	}
	if it.locked != "" {
		p.lockedButton(c, it, padX, padY)
		return
	}
	d := ui.ButtonBase(c.Key("delay")).Label(i18n.Tf("重新测速 %s", it.name)).Padding(padY, padX).Margin(-padY, -padX).
		Gap(6).AlignItems(ui.Center).Justify(ui.End).Shrink(0).Radius(env.RadiusFull).Cursor(ui.CursorPointer)
	if env.FormOf(c) != env.FormDesktop {
		d.MinHeight(env.TouchSize)
	}
	if d.Hovered() {
		d.Background(k.Hover).Tooltip(delayTooltip(it.Proxy))
	}
	d.Children(func() {
		if history && len(it.DelayHistory) >= 2 && !it.Testing {
			delaySparkline(c, it.DelayHistory)
		}
		if it.Delay == 0 && !it.Testing {
			env.Num(c, env.TextCaption, i18n.T("未测")).TextColor(k.Muted).SingleLine()
			return
		}
		env.Delay(c, it.Delay, it.Testing)
	})
	if d.Clicked() {
		p.testNode(it.name)
	}
}

// fixButton 绘制非 selector 分组（url-test/fallback）节点上的固定图标按钮。
// 未固定时点击强制固定该节点；已固定时高亮显示（filled 时带底色），再次点击取消固定恢复自动选择。
func (p *Page) fixButton(c *ui.Context, v *groupView, it nodeItem, filled bool) ui.Element {
	k := env.Tokens(c)
	label := i18n.Tf("固定选择 %s", it.name)
	if it.fixed {
		label = i18n.Tf("取消固定 %s", it.name)
	}
	btn := env.Button(c.Key("fix"), env.Btn{Kind: env.Plain, Icon: "pin", IconOnly: true, Label: label})
	if it.fixed {
		btn.TextColor(k.AccentText)
		if filled {
			btn.Background(k.AccentSoft)
		}
	}
	if btn.Clicked() {
		p.toggleFix(v, it)
	}
	return btn
}

func (p *Page) toggleFix(v *groupView, it nodeItem) {
	if it.fixed {
		p.unfix(v.Name)
	} else {
		p.fix(v.Name, it.name)
	}
}

// nodeMenu fills the menu of a node's card or row, by the secondary button
// or a long press.
func (p *Page) nodeMenu(c *ui.Context, m *ui.Menu, v *groupView, it nodeItem, px model.ProxySnapshot) {
	if v.CanFix() {
		label := i18n.T("固定选择此节点")
		if it.fixed {
			label = i18n.T("取消固定")
		}
		if env.Item(m, label).Chosen() {
			p.toggleFix(v, it)
		}
		m.Separator()
	}
	pin := i18n.T("收藏置顶")
	if p.isPinned(it.name) {
		pin = i18n.T("取消置顶")
	}
	if env.Item(m, pin).Chosen() {
		p.togglePin(it.name)
	}
	if env.Item(m, i18n.T("复制节点名")).Chosen() {
		c.WriteClipboard(it.name)
		p.e.Toast(i18n.T("已复制"), false)
	}
	if env.Item(m, i18n.T("测速")).Disabled(it.builtin).Chosen() {
		p.testNode(it.name)
	}
	if env.Item(m, i18n.T("探测该节点")).Disabled(it.builtin || it.isGroup || profile.IsReservedName(it.name)).Chosen() {
		p.e.Navigate(env.Probe, "ip:"+it.name)
	}
	p.nodeChainMenu(m, v.ProxyGroup, it.name, px, p.groupNameSet)
	if mn, ok := p.manualByName[it.name]; ok {
		m.Separator()
		p.manualNodeMenu(m, mn)
	}
}

// nodePick is the button that chooses the node, under all of box, its card
// or its row; the delay and the pin on it are buttons beside it, not in it.
// In a group that picks by itself it chooses nothing, and only names the
// node. box shows the pointer over it.
func (p *Page) nodePick(c *ui.Context, box ui.Element, v *groupView, it nodeItem) ui.Element {
	k := env.Tokens(c)
	if !v.selectable() {
		return ui.Box(c.Key("sel")).Absolute().Top(0).Right(0).Bottom(0).Left(0).ZIndex(-1).Role(ui.RoleGroup).Label(it.name)
	}
	sel := ui.ButtonBase(c.Key("sel")).Absolute().Top(0).Right(0).Bottom(0).Left(0).ZIndex(-1).
		Label(it.name).Cursor(ui.CursorPointer)
	if it.cur {
		sel.Description(i18n.T("当前"))
	}
	if sel.Hovered() || sel.Pressed() {
		box.Background(k.Hover.Over(k.Card))
	}
	if sel.Clicked() && !it.cur {
		p.pick(v.Name, it.name)
	}
	return sel
}

// ring draws the ring of the chosen one of several cards around el, outside
// its edge, so that it takes no room.
func ring(c *ui.Context, el ui.Element, radius float32) {
	k := env.Tokens(c)
	el.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		w := k.RingWidth
		pt.Stroke(ui.Rect{X: r.X - w, Y: r.Y - w, W: r.W + 2*w, H: r.H + 2*w}, k.Ring, radius+w, w)
	})
}

// Sizes of a node's card.
const (
	cardHigh      = 82
	cardHighTouch = 92
	cardPad       = 14
	cardPadY      = 12
	cardGap       = 8  // between its two parts
	tileHigh      = 28 // env.Tile's
	// The space after the tile, and between the parts of the lower line.
	tileGap      = 8
	tileGapPhone = 4
	kindGap      = 6
)

// nodeCard draws one member as a card of the grid: its region and name over
// its protocol and delay. The current one has a ring and a check mark, on a
// phone's narrow card at the protocol: in the corner it took the name's room.
func (p *Page) nodeCard(c *ui.Context, v *groupView, n string, px model.ProxySnapshot) {
	k, s := env.Tokens(c), env.Sizes(c)
	it := p.nodeItem(v, n, px)
	high, padY := float32(cardHigh), float32(8)
	roomy, phone := env.FormOf(c) == env.FormDesktop, env.FormOf(c) == env.FormPhone
	if !roomy {
		high, padY = cardHighTouch, 14
	}
	if phone {
		high = max(high, phoneCardHigh(c))
	}
	card := ui.Column(c.Key("cell:"+n)).Grow(1).Basis(0).MinWidth(0).MinHeight(high).Padding(cardPadY, cardPad).Gap(cardGap).
		Radius(s.NodeRadius).Background(k.Card)
	env.Elevate(c, card, env.ElevCard)
	env.ContextMenu(c, card, func(m *ui.Menu) { p.nodeMenu(c, m, v, it, px) })
	if p.located(c, v.Name) && it.cur {
		card.Background(k.AccentSoft)
	}
	if it.cur {
		ring(c, card, s.NodeRadius)
	}
	card.Children(func() {
		sel := p.nodePick(c, card, v, it)
		sel.Radius(s.NodeRadius)
		if it.cur {
			sel.FocusRingOffset(k.RingWidth + 2) // around the ring of the chosen one
		}
		// What the corner holds, over the card's padding: the pin, before it
		// the mark. A select group keeps the mark's room on every card, so
		// that no name moves as one is chosen.
		pin, inset := float32(0), (s.Control-s.Icon)/2 // the pin's icon lines up with the delay
		gap := float32(tileGap)
		if v.CanFix() {
			pin = s.Control - inset
			if !roomy {
				pin = s.Icon + 6
			}
		}
		if phone {
			gap = tileGapPhone
			if v.CanFix() {
				// The pin's icon is narrower than its box.
				pin, inset = s.Icon, inset+4
			}
		}
		room := pin
		if !phone && (v.selectable() || it.cur) {
			room += checkSize + 4
		}
		ui.Row(c).Gap(gap).AlignItems(ui.Center).MinHeight(tileHigh).PaddingRight(room).IgnoreInput(true).Children(func() {
			nodeTile(c, it, px)
			if p.nodeName(c, it).Truncated() {
				sel.Tooltip(env.Shown(n))
			}
		})
		if v.CanFix() {
			// A finger's button is as wide as half a name: it stays without a
			// background there, and the mark reaches over its empty part.
			p.fixButton(c, v, it, roomy).Absolute().Top(cardPadY + (tileHigh-s.Control)/2).Right(cardPad - inset)
		}
		if it.cur && !phone {
			p.checkMark(c).Absolute().Top(cardPadY + (tileHigh-checkSize)/2).Right(cardPad + pin)
		}
		if phone {
			p.phoneCardLow(c, card, v, it, padY)
			return
		}
		ui.Spacer(c).PassThrough()
		ui.Row(c).Gap(6).AlignItems(ui.Center).PassThrough().Children(func() {
			p.nodeKind(c, v, it)
			ui.Spacer(c).PassThrough()
			p.delayButton(c, it, cardPad, padY, true)
		})
	})
}

// phoneCardLow is the lower part of a node's card on a phone: the mark, the
// protocol and the delay. The protocol is never cut: it is shorter where the
// card is too narrow (shortKind), unless a slightly smaller size will do, as
// with a wider font than macOS's, and where even that does not fit the delay
// goes under it, for which the card has the height.
func (p *Page) phoneCardLow(c *ui.Context, card ui.Element, v *groupView, it nodeItem, padY float32) {
	card.Justify(ui.SpaceBetween)
	if it.locked != "" { // two lines, whatever the language
		ui.Column(c).Gap(2).MarginTop(-2).PassThrough().Children(func() { // the mark clear of the text, the card no higher
			lockedText(c)
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).PassThrough().Children(func() {
				if it.cur {
					p.checkMark(c).MarginY(-1)
				} else {
					ui.Box(c)
				}
				p.lockedButton(c, it, cardPad, padY)
			})
		})
		return
	}
	ui.Row(c).GapX(kindGap).Wrap().AlignItems(ui.Center).PassThrough().Children(func() {
		room := phoneCardRoom(c) - kindGap - delayWidth(c)
		if it.cur {
			p.checkMark(c).MarginY(-1) // no higher than the text, for two lines to fit
			room -= checkSize + kindGap
		}
		ui.Row(c).Shrink(0).MaxWidthPercent(100).PassThrough().Children(func() {
			size, weight := env.TextStyle(c, env.TextCaption)
			switch w := colwidth.Weighted(c, "", size, weight, 0, it.kind); {
			case w <= room || shortKind[it.kind] == "":
			case 0.9*w <= room:
				it.kindSize = size * (room - 0.5) / w
			default:
				it.short = shortKind[it.kind]
			}
			p.nodeKind(c, v, it)
		})
		ui.Row(c).Shrink(0).MarginStart(ui.Auto).PassThrough().Children(func() { p.delayButton(c, it, cardPad, padY, false) })
	})
}

// phoneCardHigh is the height of a phone's card with the delay under the
// protocol (phoneCardLow), which every card has, for the one in use to be no
// higher: more than cardHighTouch in a font with higher lines than macOS's.
// Enlarged text makes cards of unlike heights anyway.
func phoneCardHigh(c *ui.Context) float32 {
	if env.TextScale(c) > 1 {
		return 0
	}
	size, weight := env.TextStyle(c, env.TextCaption)
	_, line := c.MeasureText(0, ui.Span{Text: "ms " + i18n.T("超时"), Size: size, Weight: weight}) // a protocol, or a delay
	return 2*cardPadY + tileHigh + cardGap + 2*line
}

// shortKind are the protocols with a shorter name in use.
var shortKind = map[string]string{"Shadowsocks": "SS", "ShadowsocksR": "SSR"}

// phoneCardRoom is the width of the content of a card of a phone's grid.
func phoneCardRoom(c *ui.Context) float32 {
	w, _ := c.Size()
	w -= 2 * env.Sizes(c).PagePad
	cols := float32(min(gridColumnsFor(w, env.TextScale(c)), minGridColumns)) // as phoneList
	return (w-(cols-1)*gridGap)/cols - 2*cardPad
}

// delayWidth is the room of any delay, so that a protocol's name does not
// change with each test.
func delayWidth(c *ui.Context) float32 {
	size, weight := env.TextStyle(c, env.TextCaption)
	return colwidth.Weighted(c, "", size, weight, 0, "5000 ms", i18n.T("超时"), i18n.T("未测"))
}

// nodeKind is a node's protocol; the fixed node that does not work says so.
func (p *Page) nodeKind(c *ui.Context, v *groupView, it nodeItem) {
	if it.locked != "" {
		lockedText(c)
	} else if it.fixed && v.fixedDown() {
		env.Tag(c, i18n.T("固定不可用"), "orange").IgnoreInput(true)
	} else if it.short != "" {
		env.Text(c, env.TextCaption, it.short).Label(it.kind).TextColor(env.Tokens(c).Muted).SingleLine().Shrink(0).IgnoreInput(true)
	} else if it.kind != "" {
		tx := env.OneLine(c, env.Text(c, env.TextCaption, it.kind)).TextColor(env.Tokens(c).Muted).Shrink(1).MinWidth(0).IgnoreInput(true)
		if it.kindSize > 0 {
			tx.FontSize(it.kindSize)
		}
	}
}

// nodeRowHeight is the height of a row of the list.
func nodeRowHeight(c *ui.Context) float32 { return env.Sizes(c).TableRow * env.TextScale(c) }

// nodeRow draws the i-th member as a row of the list, on the card the list
// is.
func (p *Page) nodeRow(c *ui.Context, v *groupView, i int, px model.ProxySnapshot) ui.Element {
	k, s := env.Tokens(c), env.Sizes(c)
	n := v.nodes[i]
	it := p.nodeItem(v, n, px)
	phone := env.FormOf(c) == env.FormPhone
	row := ui.Row(c.Key("node:" + n)).Height(nodeRowHeight(c)).PaddingX(s.CardPad).Gap(10).AlignItems(ui.Center).Background(k.Card)
	env.ContextMenu(c, row, func(m *ui.Menu) { p.nodeMenu(c, m, v, it, px) })
	row.Children(func() {
		sel := p.nodePick(c, row, v, it)
		sel.FocusRingOffset(-3)
		if p.located(c, v.Name) && it.cur {
			row.Background(k.AccentSoft)
		}
		if i > 0 {
			ui.Box(c).Absolute().Top(0).Left(s.CardPad).Right(s.CardPad).Height(1).Background(k.Hair).IgnoreInput(true)
		}
		ui.Row(c).Shrink(0).IgnoreInput(true).Children(func() { nodeTile(c, it, px) })
		title := func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Shrink(1).PassThrough().Children(func() {
				name := p.nodeName(c, it).IgnoreInput(true)
				if name.Truncated() {
					sel.Tooltip(env.Shown(n))
				}
				if it.cur {
					p.checkMark(c)
				}
			})
		}
		if phone || it.locked != "" {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).PassThrough().Children(func() {
				title()
				p.nodeKind(c, v, it)
			})
		} else {
			title()
			p.nodeKind(c, v, it)
			ui.Spacer(c).PassThrough()
		}
		p.delayButton(c, it, 10, 14, !phone)
		if v.CanFix() {
			p.fixButton(c, v, it, true).MarginEnd(-8)
		}
	})
	return row
}
