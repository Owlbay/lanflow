package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// kit is the real env.Kit: the native-looking building blocks every page
// shares (docs/design.md §3).
type kit struct {
	// phone: the phone's look (docs/phone-ui.md): the shell's top bar
	// shows the page's title, rows are a finger's height.
	phone bool
}

// NewKit returns the shared component kit.
func NewKit() env.Kit { return kit{} }

func newKit(phone bool) env.Kit { return kit{phone: phone} }

// statusColor maps a status kind to the theme's color.
func statusColor(t *ui.Theme, kind string) ui.Color {
	switch kind {
	case "green":
		return t.Success
	case "orange":
		return t.Warning
	case "red":
		return t.Danger
	case "accent":
		return t.Accent
	default:
		return t.TextMuted
	}
}

// headerHeight is the least height of a page's header (Header).
const headerHeight = 60

// Header draws the page title row: 20 pt semibold title, muted subtitle,
// tools right-aligned. It stays put while the content below scrolls, and
// its background drags the window (the title bar is hidden on macOS);
// the tools in it keep their own clicks.
func (k kit) Header(c *ui.Context, title, subtitle string, tools func()) {
	t := c.Theme()
	if k.phone {
		k.phoneHeader(c, subtitle, tools)
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(20, 24, 12, 24).Shrink(0).MinHeight(headerHeight).DragWindow().Children(func() {
		ui.Text(c, title).FontSize(20).FontWeight(600).SingleLine().Shrink(0)
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(13).TextColor(t.TextMuted).SingleLine().Margin(0, 0, 0, 4).FontFeatures("tnum")
		}
		ui.Spacer(c)
		if tools != nil {
			env.Actions(c, tools)
		}
	})
}

// Section draws a group heading and a rounded box whose rows are
// separated by hairlines.
func (k kit) Section(c *ui.Context, title, note string, body func()) {
	t := c.Theme()
	materialPhone := k.phone && env.Material()
	sec := ui.Column(c).Gap(6).Shrink(0)
	if materialPhone {
		sec.Gap(8).FillWidth().MinWidth(0)
	}
	lit := env.Reveal(sec, title) // a jump from the global search (env/reveal.go)
	sec.Children(func() {
		if title != "" || note != "" {
			if materialPhone {
				ui.Column(c).Gap(2).Padding(0, 8).FillWidth().MinWidth(0).Children(func() {
					if title != "" {
						tx := ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(t.Accent).SingleLine().MinWidth(0)
						if lit {
							tx.TextColor(t.Accent)
						}
					}
					if note != "" {
						ui.Text(c, note).FontSize(12).TextColor(t.TextMuted).MinWidth(0)
					}
				})
			} else {
				ui.Row(c).Gap(8).AlignItems(ui.Baseline).Padding(0, 4).Children(func() {
					if title != "" {
						tx := ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine().Shrink(0)
						if lit {
							tx.TextColor(t.Accent)
						}
					}
					if note != "" {
						ui.Text(c, note).FontSize(11).TextColor(t.TextMuted).Shrink(1)
					}
				})
			}
		}
		box := GroupBox(c)
		if k.phone {
			// Inset grouped, as a phone's settings: no border, the
			// surface on the background, 12 pt corners.
			box.Border(0, ui.Transparent).Radius(env.PhoneRadius)
			if materialPhone {
				box.FillWidth().MinWidth(0).Radius(16).Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))).Dividers(0.5, env.MaterialDividerColor(t)) // design-ok: Android Material 3 手机端规范
			}
		}
		box.Children(body)
	})
}

// GroupBox returns the rounded group container pages put rows in; its
// children are separated by hairlines.
func GroupBox(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Column(c).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Dividers(1, t.Border)
}

// Row draws one settings-style row: label (+ muted description) on the
// left, control on the right.
func (k kit) Row(c *ui.Context, label, desc string, control func()) {
	t := c.Theme()
	materialPhone := k.phone && env.Material()
	row := ui.Row(c).MinHeight(40).Padding(6, 12).Gap(12).AlignItems(ui.Center)
	if k.phone {
		// A finger's height (44 pt). A control too wide to leave the
		// label phoneLabelWidth goes under it, rather than squeezing the
		// label into a column of a word a line.
		row.MinHeight(env.TouchSize).Padding(8, 14).Wrap().GapY(8) // design-ok: 手机行内边距按 phone-ui.md
		if materialPhone {
			row.FillWidth().MinWidth(0).MinHeight(52).Padding(12, 16) // design-ok: Android Material 3 手机端规范
		}
	}
	if env.Reveal(row, label) {
		row.Background(t.Accent.Alpha(0.12))
	}
	row.Children(func() {
		lc := ui.Column(c).Gap(2).Shrink(1)
		if k.phone {
			lc.Grow(1).Basis(phoneLabelWidth)
			if materialPhone {
				lc.Gap(3).MinWidth(0) // design-ok: Android Material 3 手机端规范
			}
		}
		size, small := float32(13), float32(11)
		if k.phone {
			size, small = 15, 12
		}
		lc.Children(func() {
			tx := ui.Text(c, label).FontSize(size)
			if materialPhone {
				tx.FontWeight(500)
			}
			if desc != "" {
				ui.Text(c, desc).FontSize(small).TextColor(t.TextMuted)
			}
		})
		ui.Spacer(c)
		if control != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(control)
		}
	})
}

// Empty draws a centered empty state.
func (k kit) Empty(c *ui.Context, icon, title, desc string, actions func()) {
	t := c.Theme()
	// Vertical padding stays small so the block also fits a short panel
	// (the leak-check card at the minimum window height).
	ui.Column(c).Grow(1).Shrink(1).Center().Gap(8).Padding(12, 24).Children(func() {
		if icon != "" {
			ui.Box(c).Margin(0, 0, 6, 0).TextColor(t.TextMuted).Children(func() { k.Icon(c, icon, 28) })
		}
		ui.Text(c, title).FontSize(15).FontWeight(600).TextAlign(ui.Center)
		if desc != "" {
			ui.Text(c, desc).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(440)
		}
		if actions != nil {
			ar := ui.Row(c).Gap(8).Margin(10, 0, 0, 0).AlignItems(ui.Stretch)
			if k.phone && env.Material() {
				ar.Wrap().Justify(ui.Center)
			}
			ar.Children(actions)
		}
	})
}

// Banner draws an inline message bar; kind is "info", "warn" or "error".
func (k kit) Banner(c *ui.Context, kind, msg string, actions func()) {
	t := c.Theme()
	col, icon := t.Accent, "info"
	switch kind {
	case "warn":
		col, icon = t.Warning, "warn"
	case "error":
		col, icon = t.Danger, "warn"
	}
	materialPhone := k.phone && env.Material()
	b := ui.Row(c).Gap(10).Padding(8, 12).Radius(8).Background(col.Alpha(0.10)).Border(1, col.Alpha(0.35)).
		AlignItems(ui.Center).Shrink(0).Role(ui.RoleStatus)
	if materialPhone {
		bgAlpha := float32(0.08)
		if t.Dark {
			bgAlpha = 0.16
		}
		b.FillWidth().MinWidth(0).Wrap().GapY(8).Radius(14).Padding(12, 14).Background(col.Alpha(bgAlpha)).Border(1, col.Alpha(0.28)) // design-ok: Android Material 3 手机端规范
	}
	b.Children(func() {
		ui.Box(c).TextColor(col).Shrink(0).Children(func() { k.Icon(c, icon, 16) })
		msgTxt := ui.Text(c, msg).FontSize(13).Grow(1)
		if materialPhone {
			msgTxt.Shrink(1).MinWidth(0)
		}
		if actions != nil {
			ar := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
			if materialPhone {
				ar.Wrap()
			}
			ar.Children(actions)
		}
	})
}

// Tag draws a small pill; kind is "accent", "gray", "green", "orange", "red".
func (kit) Tag(c *ui.Context, text, kind string) {
	t := c.Theme()
	col := statusColor(t, kind)
	ui.Text(c, text).FontSize(12).Padding(1, 6).Radius(999).Background(col.Alpha(0.14)).TextColor(env.StatusText(t, col)).SingleLine().Shrink(0)
}

// Delay draws a latency label colored by env.DelayKind, a spinner while testing.
func (kit) Delay(c *ui.Context, ms int, testing bool) {
	if testing {
		ui.Spinner(c).Label(i18n.T("测速中")).Size(14, 14)
		return
	}
	t := c.Theme()
	col := env.StatusText(t, statusColor(t, env.DelayKind(ms)))
	ui.Text(c, env.FmtDelay(ms, false)).FontSize(12).TextColor(col).FontFeatures("tnum").SingleLine().Shrink(0)
}

// Dot draws an 8 pt status dot.
func (kit) Dot(c *ui.Context, kind string) {
	ui.Box(c).Size(8, 8).Radius(999).Background(statusColor(c.Theme(), kind)).Shrink(0)
}

// Mark draws the outcome of a check in a box of env.MarkSize.
func (kit) Mark(c *ui.Context, kind string) {
	t := c.Theme()
	box := ui.Box(c).Size(env.MarkSize, env.MarkSize).Shrink(0).Center()
	if kind == "" {
		box.Children(func() { ui.Spinner(c).Size(12, 12) })
		return
	}
	col, on := statusColor(t, kind), t.Background
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		disc := func(d float32) ui.Rect { return ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d} }
		switch kind {
		case "green":
			p.StrokePolyline([][2]float32{{x - 4, y + 0.5}, {x - 1.25, y + 3.25}, {x + 4, y - 3}}, 1.5, col)
		case "orange":
			p.Fill(disc(14), col, 7)
			p.Fill(ui.Rect{X: x - 0.875, Y: y - 4, W: 1.75, H: 5}, on, 0.875)
			p.Fill(ui.Rect{X: x - 1, Y: y + 2, W: 2, H: 2}, on, 1)
		case "red":
			p.Fill(disc(14), col, 7)
			p.StrokePolyline([][2]float32{{x - 2.25, y - 2.25}, {x + 2.25, y + 2.25}}, 1.5, on)
			p.StrokePolyline([][2]float32{{x + 2.25, y - 2.25}, {x - 2.25, y + 2.25}}, 1.5, on)
		default:
			p.Stroke(disc(12), col.Alpha(0.7), 6, 1)
		}
	})
}

// Icon draws a monochrome line icon by name, in the text color.
func (kit) Icon(c *ui.Context, name string, size float32) {
	s := Icon(name)
	if s == nil {
		return
	}
	ui.Icon(c, s).Size(size, size).Shrink(0)
}

// phoneLabelWidth is the least width a settings row's label keeps beside
// its control on a phone.
const phoneLabelWidth = 150

// phoneHeader is the page's header on a phone: the shell's top bar shows
// the title, so only the subtitle and the tools remain, in a row that
// wraps rather than running off the narrow screen.
func (kit) phoneHeader(c *ui.Context, subtitle string, tools func()) {
	if subtitle == "" && tools == nil {
		return
	}
	t := c.Theme()
	ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Padding(10, 16, 8, 16).Shrink(0).Children(func() {
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(13).TextColor(t.TextMuted).FontFeatures("tnum").Shrink(1)
		}
		ui.Spacer(c)
		if tools != nil {
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Shrink(1).Children(tools)
		}
	})
}
