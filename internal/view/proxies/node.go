package proxies

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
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
		return pr.Type, false, false
	}
	return "", false, false
}

const sparkMaxSamples = 8

// delaySparkColor maps a latency sample (ms, <=0 = timeout) smoothly across
// success -> warning -> danger, matching env.DelayKind thresholds.
func delaySparkColor(t *ui.Theme, ms int) ui.Color {
	switch {
	case ms <= 0:
		return t.Danger
	case ms <= 150:
		return t.Success
	case ms <= 350:
		return t.Success.Mix(t.Warning, float32(ms-150)/200)
	case ms <= 800:
		return t.Warning.Mix(t.Danger, float32(ms-350)/450)
	default:
		return t.Danger
	}
}

// delaySparkline draws a compact mini bar sparkline for recent latency samples
// (newest last, <=0 = timeout). Pure painting with zero heap allocations.
func delaySparkline(c *ui.Context, history []int, compact bool) {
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
	t := c.Theme()
	w, h, gap := float32(34), float32(14), float32(1.5)
	if compact {
		w, h, gap = 23, 12, 1
	}
	ui.Box(c).Size(w, h).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		bw := (r.W - gap*float32(sparkMaxSamples-1)) / float32(sparkMaxSamples)
		if bw < 1 {
			bw = 1
		}
		startX := r.X + float32(sparkMaxSamples-n)*(bw+gap)
		for i := range n {
			x := startX + float32(i)*(bw+gap)
			d := samples[i]
			if d <= 0 {
				pt.Fill(ui.Rect{X: x, Y: r.Y, W: bw, H: r.H}, t.Danger.Alpha(0.8), 1)
				continue
			}
			frac := min(max(float32(d)/float32(maxOK), 0.18), 1.0)
			bh := max(2, r.H*frac)
			pt.Fill(ui.Rect{X: x, Y: r.Y + r.H - bh, W: bw, H: bh}, delaySparkColor(t, d), 1)
		}
	})
}

// pinBadge draws a subtle star indicator for pinned/favorite nodes.
func (p *Page) pinBadge(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "★").FontSize(11).TextColor(t.Warning).Tooltip(i18n.T("已置顶")).SingleLine().Shrink(0)
}

// fixButton 绘制非 selector 分组（url-test/fallback）节点右侧的固定图标按钮。
// 未固定时点击强制固定该节点；已固定时高亮显示，再次点击取消固定恢复自动选择。
func (p *Page) fixButton(c *ui.Context, g model.ProxyGroup, n, fixed string, iconSize float32) {
	t := c.Theme()
	k := p.e.Kit
	isFixed := fixed != "" && n == fixed
	label := i18n.Tf("固定选择 %s", n)
	tip := i18n.T("固定选择此节点")
	if isFixed {
		label = i18n.Tf("取消固定 %s", n)
		tip = i18n.T("取消固定，恢复自动选择")
	}
	size := float32(24)
	if env.PhoneUI && p.e.Phone {
		size = env.TouchSize // phone-ui.md：可点区域 ≥ 44pt
	}
	btn := ui.ButtonBase(c.Key("fix")).Size(size, size).Radius(6).Center().Shrink(0).
		Label(label).Tooltip(tip).Cursor(ui.CursorPointer)
	if isFixed {
		bgAlpha := float32(0.14)
		if btn.Hovered() {
			bgAlpha = 0.22
		}
		btn.Background(t.Accent.Alpha(bgAlpha)).TextColor(t.Accent)
	} else {
		btn.TextColor(t.TextMuted)
		if btn.Hovered() {
			btn.Background(t.SurfaceHover).TextColor(t.Text)
		}
	}
	btn.Children(func() { k.Icon(c, "pin", iconSize) })
	if btn.Clicked() {
		if isFixed {
			p.unfix(g.Name)
		} else {
			p.fix(g.Name, n)
		}
	}
}

// nodeContextMenu builds the desktop right-click menu for a node or group member:
// fix/unfix (for auto groups), pin/unpin, copy name, test delay, probe node, followed by chain actions.
func (p *Page) nodeContextMenu(c *ui.Context, m *ui.Menu, g model.ProxyGroup, n, fixed string, builtin, isGroup bool, px model.ProxySnapshot, names map[string]bool) {
	if g.CanFix() {
		isFixed := fixed != "" && n == fixed
		fixLabel := i18n.T("固定选择此节点")
		if isFixed {
			fixLabel = i18n.T("取消固定")
		}
		if m.Item(fixLabel).Chosen() {
			if isFixed {
				p.unfix(g.Name)
			} else {
				p.fix(g.Name, n)
			}
		}
		m.Separator()
	}
	pinLabel := i18n.T("收藏置顶")
	if p.isPinned(n) {
		pinLabel = i18n.T("取消置顶")
	}
	if m.Item(pinLabel).Chosen() {
		p.togglePin(n)
	}
	if m.Item(i18n.T("复制节点名")).Chosen() {
		c.WriteClipboard(n)
		p.e.Toast(i18n.T("已复制"), false)
	}
	if m.Item(i18n.T("测速")).Disabled(builtin).Chosen() {
		name := n
		p.e.Run(func() error { return p.e.API.TestProxyDelay(name) }, "")
	}
	if m.Item(i18n.T("探测该节点")).Disabled(builtin || isGroup || profile.IsReservedName(n)).Chosen() {
		p.e.Navigate(env.Probe, "ip:"+n)
	}
	p.nodeChainMenu(m, g, n, px, names)
}

// cell draws one member as a compact grid tile: name on top, protocol and
// delay below; the current member is tinted and gets the dot/标签 as in the
// list. Choosing the node and testing its delay are sibling buttons, not
// one inside the other.
func (p *Page) cell(c *ui.Context, g model.ProxyGroup, n, now, fixed string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
	t := c.Theme()
	k := p.e.Kit
	pr := px.Proxies[n]
	proto, isGroup, builtin := memberKind(n, px, names)
	cur := n == now
	isFixed := g.CanFix() && fixed != "" && n == fixed

	tile := ui.Row(c.Key("cell:"+n)).Radius(8).Border(1, t.Border).AlignItems(ui.Stretch).MinHeight(56).Clip().
		ContextMenu(func(m *ui.Menu) { p.nodeContextMenu(c, m, g, n, fixed, builtin, isGroup, px, names) })
	selHovered, selClicked := false, false
	tile.Children(func() {
		var sel ui.Element
		if selectable {
			sel = ui.ButtonBase(c.Key("sel")).Label(n).Cursor(ui.CursorPointer)
			selHovered = sel.Hovered()
		} else {
			sel = ui.Column(c.Key("sel"))
		}
		// Column(): a ButtonBase lays its children out in a row.
		sel.Column().Grow(1).Shrink(1).Padding(8, 4, 8, 10).Gap(4).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
				if selectable {
					radio := ui.Box(c).Size(10, 10).Radius(999).Shrink(0)
					if cur {
						radio.Border(3, t.Accent).Background(t.Background) // design-ok: 单选框的选中环
					} else {
						radio.Border(1.5, t.TextMuted.Alpha(0.6))
					}
				}
				if p.isPinned(n) {
					p.pinBadge(c)
				}
				ui.Text(c, n).FontSize(12).FontWeight(500).SingleLine().Shrink(1).Tooltip(n)
				if !selectable && (cur || isFixed) {
					ui.Spacer(c)
					switch {
					case isFixed && (cur || now == ""):
						k.Tag(c, i18n.T("已固定"), "accent")
					case isFixed:
						k.Tag(c, i18n.T("已固定 · 不可用"), "orange")
					default:
						k.Tag(c, i18n.T("当前"), "accent")
					}
				}
			})
			if proto != "" {
				ui.Text(c, proto).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
			}
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}
		// 右侧列：非 selector 分组顶部放置固定图标按钮，底部放置延迟。
		ui.Column(c).Justify(ui.End).AlignItems(ui.End).Padding(4, 6, 8, 0).Gap(2).Shrink(0).Children(func() {
			if g.CanFix() {
				p.fixButton(c, g, n, fixed, 12)
			}
			if builtin {
				ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted).Margin(0, 4, 2, 0)
				return
			}
			d := ui.ButtonBase(c.Key("delay")).Label(i18n.Tf("重新测速 %s", n)).
				Padding(1, 4).Radius(4).Gap(4).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if d.Hovered() {
				d.Background(t.SurfaceHover).Tooltip(delayTooltip(pr))
			}
			d.Children(func() {
				if len(pr.DelayHistory) >= 2 && !pr.Testing {
					delaySparkline(c, pr.DelayHistory, true)
				}
				k.Delay(c, pr.Delay, pr.Testing)
			})
			if d.Clicked() {
				name := n
				p.e.Run(func() error { return p.e.API.TestProxyDelay(name) }, "")
			}
		})
	})
	switch {
	case cur:
		tile.Background(t.Accent.Alpha(0.08)).Border(1, t.Accent.Alpha(0.5))
	case selHovered:
		tile.Background(t.SurfaceHover)
	}
	if reveal, tint := p.locating(c, g.Name, cur); tint {
		tile.Background(t.Accent.Alpha(0.28))
		if reveal {
			tile.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
		}
	}
	if selectable && selClicked && !cur {
		p.pick(g.Name, n)
	}
}

// node draws one member row with independent sibling buttons for node
// selection (left) and single-node latency testing (right).
func (p *Page) node(c *ui.Context, g model.ProxyGroup, n, now, fixed string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
	t := c.Theme()
	k := p.e.Kit
	pr := px.Proxies[n]
	proto, isGroup, builtin := memberKind(n, px, names)
	cur := n == now
	isFixed := g.CanFix() && fixed != "" && n == fixed

	row := ui.Row(c.Key("node:" + n)).Height(nodeRowH).AlignItems(ui.Stretch).Radius(6).Clip().
		ContextMenu(func(m *ui.Menu) { p.nodeContextMenu(c, m, g, n, fixed, builtin, isGroup, px, names) })
	selHovered := false
	selClicked := false

	row.Children(func() {
		var sel ui.Element
		if selectable {
			sel = ui.ButtonBase(c.Key("sel")).Label(n).Cursor(ui.CursorPointer)
			selHovered = sel.Hovered()
		} else {
			sel = ui.Row(c.Key("sel"))
		}
		sel.Row().Grow(1).Shrink(1).Padding(0, 6, 0, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			if selectable {
				radio := ui.Box(c).Size(14, 14).Radius(999).Shrink(0)
				if cur {
					radio.Border(4, t.Accent).Background(t.Background) // design-ok: 单选框的选中环
				} else {
					radio.Border(1.5, t.TextMuted.Alpha(0.6))
				}
			} else {
				ui.Box(c).Size(14, 14).Shrink(0)
			}
			if p.isPinned(n) {
				p.pinBadge(c)
			}
			ui.Text(c, n).FontSize(13).SingleLine().Shrink(1).Tooltip(n)
			if !selectable && (cur || isFixed) {
				switch {
				case isFixed && (cur || now == ""):
					k.Tag(c, i18n.T("已固定"), "accent")
				case isFixed:
					k.Tag(c, i18n.T("已固定 · 不可用"), "orange")
				default:
					k.Tag(c, i18n.T("当前"), "accent")
				}
			}
			if proto != "" {
				ui.Text(c, proto).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0)
			}
			ui.Spacer(c)
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}

		if builtin {
			ui.Box(c).Padding(0, 10, 0, 6).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted)
			})
		} else {
			ui.Box(c).Padding(0, 8, 0, 2).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				d := ui.ButtonBase(c.Key("delay")).Label(i18n.Tf("重新测速 %s", n)).
					Padding(2, 6).Radius(4).MinWidth(56).Gap(6).AlignItems(ui.Center).Justify(ui.End).Cursor(ui.CursorPointer)
				if d.Hovered() {
					d.Background(t.SurfaceHover).Tooltip(delayTooltip(pr))
				}
				d.Children(func() {
					if len(pr.DelayHistory) >= 2 && !pr.Testing {
						delaySparkline(c, pr.DelayHistory, false)
					}
					k.Delay(c, pr.Delay, pr.Testing)
				})
				if d.Clicked() {
					name := n
					p.e.Run(func() error { return p.e.API.TestProxyDelay(name) }, "")
				}
			})
		}
		if g.CanFix() {
			ui.Box(c).Padding(0, 6, 0, 0).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				p.fixButton(c, g, n, fixed, 13)
			})
		}
		if builtin {
			return
		}
		if mn, isManual := p.manualByName[n]; isManual {
			ui.Box(c).Padding(0, 4, 0, 0).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				env.Actions(c, func() {
					ui.Button(c, "").Label(i18n.Tf("更多 %s", n)).Tooltip(i18n.T("更多")).Children(func() { k.Icon(c, "more", 14) }).Menu(func(m *ui.Menu) {
						if m.Item(i18n.T("编辑…")).Chosen() {
							p.openManualNode(mn)
						}
						if m.Item(i18n.T("删除…")).Danger().Chosen() {
							p.askDeleteManualNode(mn)
						}
					})
				})
			})
		}
	})

	switch {
	case cur:
		row.Background(t.Accent.Alpha(0.08))
	case selHovered:
		row.Background(t.SurfaceHover)
	}
	if reveal, tint := p.locating(c, g.Name, cur); tint {
		row.Background(t.Accent.Alpha(0.28))
		if reveal {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
		}
	}
	if selectable && selClicked && !cur {
		p.pick(g.Name, n)
	}
}

func (p *Page) askDeleteManualNode(mn model.ManualNode) {
	p.e.Confirm(i18n.Tf("删除节点「%s」？", mn.Name), i18n.T("删除后会重新生成配置。"), i18n.T("删除"), true, func() {
		p.e.Run(func() error { return p.e.API.DeleteManualNode(mn.ID) }, i18n.T("节点已删除"))
	})
}
