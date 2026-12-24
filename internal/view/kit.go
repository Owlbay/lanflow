package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// kit is the real env.Kit: the building blocks every page shares (DESIGN.md
// §5), sized for the window's form (env.FormOf).
type kit struct{}

// NewKit returns the shared component kit.
func NewKit() env.Kit { return kit{} }

// newKit is NewKit for the shell; the kit looks at the window's form itself.
func newKit(bool) env.Kit { return kit{} }

// Header draws the page title row (env.PageHeader), whose controls tools
// builds with env.HeaderTools.
func (kit) Header(c *ui.Context, title, subtitle string, tools func()) {
	env.PageHeader(c, title, subtitle, tools)
}

// Section draws a group heading and a card whose rows are separated by
// hairlines.
func (kit) Section(c *ui.Context, title, note string, body func()) {
	k := env.Tokens(c)
	sec := ui.Column(c).Gap(8).Shrink(0).MinWidth(0)
	lit := env.Reveal(sec, title) // a jump from the global search (env/reveal.go)
	sec.Children(func() {
		if title != "" || note != "" {
			head := ui.Row(c).Gap(8).AlignItems(ui.Baseline).Padding(0, 4)
			if env.TextScale(c) > 1 {
				head.Wrap().GapY(2)
			}
			head.Children(func() {
				if title != "" {
					tx := env.OneLine(c, env.Text(c, env.TextSection, title)).Shrink(0).MaxWidthPercent(100)
					if lit {
						tx.TextColor(k.AccentText)
					}
				}
				if note != "" {
					env.Text(c, env.TextCaption, note).TextColor(k.Muted).Shrink(1)
				}
			})
		}
		env.Card(c).MinWidth(0).Clip().Dividers(1, k.Hair).Children(body)
	})
}

// Row draws one settings-style row: label (+ muted description) on the
// left, control on the right.
func (kit) Row(c *ui.Context, label, desc string, control func()) {
	k, s := env.Tokens(c), env.Sizes(c)
	// On a phone, or with enlarged text, a control too wide to leave the
	// label labelWidth goes under it, rather than squeezing the label into a
	// column of a word a line.
	narrow := env.FormOf(c) == env.FormPhone || env.TextScale(c) > 1
	row := ui.Row(c).MinHeight(s.SettingRow).Padding(8, 16, 8, 20).Gap(12).AlignItems(ui.Center)
	if narrow {
		row.Wrap().GapY(8).AlignContent(ui.Center)
	}
	if env.Reveal(row, label) {
		row.Background(k.AccentSoft)
	}
	row.Children(func() {
		lc := ui.Column(c).Gap(2).Shrink(1)
		if narrow {
			// A label alone that needs less leaves the rest to the control.
			keep := float32(labelWidth)
			if desc == "" && env.TextScale(c) == 1 {
				size, weight := env.TextStyle(c, env.TextBodyStrong)
				w, _ := c.MeasureText(0, ui.Span{Text: label, Size: size, Weight: weight})
				keep = min(keep, w+1)
			}
			// No wider than the row: a long word, as a rule set's name,
			// breaks where even a line of its own has no room.
			lc.Grow(1).Basis(keep).MaxWidthPercent(100)
		}
		lc.Children(func() {
			env.Text(c, env.TextBodyStrong, label)
			if desc != "" {
				env.Text(c, env.TextCaption, desc).TextColor(k.Muted)
			}
		})
		ui.Spacer(c)
		if control != nil {
			// No wider than the row, for a segmented control to know its room.
			end := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).MaxWidthPercent(100)
			if narrow {
				end.Wrap()
			}
			end.Children(control)
		}
	})
}

// Empty draws a centered empty state.
func (kt kit) Empty(c *ui.Context, icon, title, desc string, actions func()) {
	k := env.Tokens(c)
	// Vertical padding stays small so the block also fits a short panel
	// (the leak-check card at the minimum window height).
	ui.Column(c).Grow(1).Shrink(1).Center().Gap(8).Padding(12, 24).Children(func() {
		if icon != "" {
			ui.Box(c).Margin(0, 0, 6, 0).TextColor(k.Muted).Children(func() { kt.Icon(c, icon, 28) })
		}
		env.Text(c, env.TextSection, title).TextAlign(ui.Center)
		if desc != "" {
			env.Text(c, env.TextBody, desc).TextColor(k.Muted).TextAlign(ui.Center).MaxWidth(440)
		}
		if actions != nil {
			ui.Row(c).Gap(8).Margin(10, 0, 0, 0).AlignItems(ui.Stretch).Justify(ui.Center).Wrap().Children(actions)
		}
	})
}

// Banner draws an inline message bar; kind is "info", "warn" or "error".
func (kt kit) Banner(c *ui.Context, kind, msg string, actions func()) {
	tone, icon := env.ToneOf(c, "accent"), "info"
	switch kind {
	case "warn":
		tone, icon = env.ToneOf(c, "orange"), "warn"
	case "error":
		tone, icon = env.ToneOf(c, "red"), "warn"
	}
	s, phone := env.Sizes(c), env.FormOf(c) == env.FormPhone
	b := ui.Row(c).Gap(10).Padding(8, 14).MinHeight(s.Control).Radius(s.MenuRadius).Background(tone.Soft).
		AlignItems(ui.Center).Shrink(0).Role(ui.RoleStatus)
	if phone {
		b.Wrap().GapY(8).AlignContent(ui.Center)
	}
	b.Children(func() {
		ui.Box(c).TextColor(tone.Text).Shrink(0).Children(func() { kt.Icon(c, icon, s.Icon) })
		text := env.Text(c, env.TextBody, msg).Grow(1).Shrink(1).MinWidth(0)
		if phone {
			text.Basis(labelWidth)
		}
		if actions != nil {
			end := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
			if phone {
				end.Wrap().MaxWidthPercent(100)
			}
			end.Children(actions)
		}
	})
}

// Tag draws a small pill; kind is "accent", "gray", "green", "orange", "red".
func (kit) Tag(c *ui.Context, text, kind string) { env.Tag(c, text, kind) }

// Delay draws a latency label colored by env.DelayKind; while testing, the
// old one breathes, or a spinner turns where there is none.
func (kit) Delay(c *ui.Context, ms int, testing bool) { env.Delay(c, ms, testing) }

// Mark draws the outcome of a check in a box of env.MarkSize.
func (kit) Mark(c *ui.Context, kind string) {
	box := ui.Box(c).Size(env.MarkSize, env.MarkSize).Shrink(0).Center()
	if kind == "" {
		box.Children(func() { env.Spinner(c, 12, i18n.T("进行中")) })
		return
	}
	col, on := env.ToneOf(c, kind).Dot, env.Tokens(c).Card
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
			p.Stroke(disc(12), col.Alpha(env.FadeMark), 6, 1)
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

// labelWidth is the least width a settings row's label keeps beside its
// control where the control may go under it.
const labelWidth = 150
