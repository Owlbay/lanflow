package env

// What pages share on a phone (docs/phone-ui.md): the top bar's actions,
// the room the bar of tabs takes, icon buttons and rows.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// PhoneBar is a page that puts actions in the phone's top bar, at its
// trailing end: icon buttons (IconButton, Button with IconOnly), ⋯ last. The
// shell holds them in one capsule (IconGroup) and calls PhoneActions while it
// draws the bar, before the page's View.
type PhoneBar interface {
	PhoneActions(c *ui.Context)
}

// PhonePrimary is a page with a primary button, which the phone's top bar
// shows after the capsule, as every header has it last. nil shows none.
type PhonePrimary interface {
	PhonePrimary() *Btn
}

// Material reports whether the app runs on Android, or looks as if. The
// shell's bar of tabs has another form there, and Android has no 抓包 and
// settings of its own; all else looks the same on both.
func Material() bool { return mobile.Current() == mobile.Material }

// PhoneGap is the content's side margin on a phone, and the gap between
// its blocks.
const PhoneGap = 16

// PhoneRadius is the corner of a phone's cards.
const PhoneRadius = 12

// IconButton is a phone's icon button: a plain Button TouchSize square.
func IconButton(c *ui.Context, _ Kit, icon, label string) ui.Element {
	return Button(c.Key("iconbtn:"+label), Btn{Kind: Plain, Icon: icon, IconOnly: true, Label: label}).Size(TouchSize, TouchSize)
}

// MaterialCardBorderAlpha returns the border alpha for Material 3 surface cards.
func MaterialCardBorderAlpha(dark bool) float32 {
	if dark {
		return 0.80
	}
	return 0.55
}

// MaterialDividerColor returns the subtle hairline divider color for Material 3 lists.
func MaterialDividerColor(t *ui.Theme) ui.Color {
	return t.Border.Alpha(0.70)
}

// MaterialChip draws a compact rounded tonal badge used on Android Material 3 views.
func MaterialChip(c *ui.Context, text string, col ui.Color) ui.Element {
	t := c.Theme()
	alpha := float32(0.14)
	if t.Dark {
		alpha = 0.22
	}
	return ui.Row(c).Padding(3, 8).Radius(999).Background(col.Alpha(alpha)).AlignItems(ui.Center).Shrink(0).MinWidth(0).Clip().Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(col).SingleLine().Shrink(1).MinWidth(0).FontFeatures("tnum")
	})
}

// LargeTitle draws nothing: the shell's top bar draws every page's large
// title. It goes once no page calls it.
func LargeTitle(*ui.Context, string) {}

// LargeTitleHeight is how far a page scrolls before the top bar shows the
// small title in place of the large one, of which hardly a line is left then.
const LargeTitleHeight = 28

// Scroll returns the page's main scroll container on a phone: the top bar's
// title follows it (Env.PhoneScroll), and its content runs on under the bar
// of tabs where that floats, its Padding the room it leaves after its end
// (BarRoom). Elsewhere it is a plain Scroll.
func (e *Env) Scroll(c *ui.Context, p Page) ui.Element {
	sc := ui.Scroll(c.Key("phone-scroll:" + string(p)))
	if e.PhoneScroll != nil {
		sc.TrackScroll(e.PhoneScroll(p))
	}
	if room := BarRoom(c); room > 0 {
		sc.Padding(0, 0, room, 0)
	}
	return sc
}

// barRoom is what a phone's page has under the floating bar of tabs.
type barRoom struct {
	room float32 // how much of the page's end the bar covers
	used bool    // the page leaves it free itself (BarRoom)
}

func barRoomOf(c *ui.Context) *barRoom {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() barRoom { return barRoom{} })
}

// PhoneContent draws a phone's page, whose last room points the bar of tabs
// covers, and reports whether the page runs on under the bar, its last row
// clear of it. The shell ends any other page above the bar.
func PhoneContent(c *ui.Context, room float32, page func()) (under bool) {
	r := barRoomOf(c)
	*r = barRoom{room: room}
	page()
	under = r.used
	*r = barRoom{}
	return under
}

// BarRoom is how much a page whose main scroll container is not Env.Scroll,
// such as a List, leaves free after its last row; it then runs on under the
// bar of tabs too.
func BarRoom(c *ui.Context) float32 {
	r := barRoomOf(c)
	r.used = true
	return r.room
}

// PhoneStack is a page that pushes pages of its own on a phone (a setting's
// editor, a list of choices, a connection's detail): the shell shows its
// title and a back button to parent, and back pops it first.
type PhoneStack interface {
	// PhoneSub reports the pushed page's title and the name of the page
	// under it, ok false when none is pushed.
	PhoneSub() (title, parent string, ok bool)
	// PhonePop closes the pushed page.
	PhonePop()
}

// NavRow is a phone's list row that goes somewhere: the label (and a
// smaller second line), the current value muted and a chevron at the end,
// TouchSize high at least. Clicked reports a tap.
func NavRow(c *ui.Context, k Kit, label, desc, value string) ui.Element {
	t := c.Theme()
	material := Material()
	row := ui.ButtonBase(c.Key("nav:"+label)).Row().MinHeight(TouchSize).Padding(8, 14).Gap(10).AlignItems(ui.Center).FillWidth().
		Label(label).Cursor(ui.CursorPointer)
	if material {
		row.MinWidth(0).MinHeight(54).Padding(12, 16).Gap(12).Justify(ui.Start)
	}
	if row.Pressed() {
		row.Background(t.SurfaceHover)
	}
	if Reveal(row, label) { // a jump from a search
		row.Background(t.Accent.Alpha(0.12))
	}
	row.Children(func() {
		gap := float32(2)
		if material {
			gap = 3
		}
		ui.Column(c).Gap(gap).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			tx := ui.Text(c, label).FontSize(15)
			if material {
				tx.FontWeight(500)
			}
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if value != "" {
			val := ui.Text(c, value).FontSize(15).TextColor(t.TextMuted).SingleLine().Shrink(1).MaxWidth(170).FontFeatures("tnum")
			if material {
				val.FontSize(13).FontWeight(500).MinWidth(0).MaxWidth(140)
			}
		}
		chevAlpha := float32(0.7)
		chevSize := float32(13)
		if material {
			chevAlpha, chevSize = 0.65, 14
		}
		ui.Box(c).TextColor(t.TextMuted.Alpha(chevAlpha)).Shrink(0).Children(func() { k.Icon(c, "chevron", chevSize) })
	})
	return row
}

// ActionRow is a phone's list row that does something: its label in the
// accent color (red when danger), TouchSize high, the whole row tappable.
func ActionRow(c *ui.Context, label string, danger, disabled bool) ui.Element {
	t := c.Theme()
	material := Material()
	col := t.Accent
	if danger {
		col = t.Danger
	}
	if disabled {
		col = t.TextMuted
	}
	row := ui.ButtonBase(c.Key("act:"+label)).Row().MinHeight(TouchSize).Padding(8, 14).AlignItems(ui.Center).FillWidth().
		Label(label).Disabled(disabled).Cursor(ui.CursorPointer)
	if material {
		row.MinWidth(0).MinHeight(52).Padding(12, 16).Gap(10).Justify(ui.Start)
	}
	if row.Pressed() {
		if material && !disabled {
			row.Background(col.Alpha(0.10))
		} else {
			row.Background(t.SurfaceHover)
		}
	}
	row.Children(func() {
		tx := ui.Text(c, label).FontSize(15).TextColor(col)
		if material {
			tx.FontWeight(500).Grow(1).Shrink(1).MinWidth(0)
		}
	})
	return row
}

// MaterialPrimaryButton draws a full-width Material 3 filled primary action button.
func MaterialPrimaryButton(c *ui.Context, label string, disabled bool) ui.Element {
	t := c.Theme()
	btn := ui.ButtonBase(c.Key("m3pri:" + label)).FillWidth().MinWidth(0).MinHeight(48).PaddingX(16).Radius(14).Center().
		Label(label).Disabled(disabled).Cursor(ui.CursorPointer)
	bg, fg := t.Accent, t.AccentText
	if disabled {
		bg, fg = t.TextMuted.Alpha(0.16), t.TextMuted
	} else if btn.Pressed() {
		bg = t.Accent.Mix(ui.RGB(0, 0, 0), 0.14)
	}
	btn.Background(bg)
	btn.Children(func() {
		ui.Text(c, label).FontSize(15).FontWeight(600).TextColor(fg).SingleLine().Shrink(1).MinWidth(0)
	})
	return btn
}

// MaterialTonalButton draws a full-width Material 3 tonal action button.
func MaterialTonalButton(c *ui.Context, label string, danger, disabled bool) ui.Element {
	t := c.Theme()
	col := t.Accent
	if danger {
		col = t.Danger
	}
	if disabled {
		col = t.TextMuted
	}
	bgAlpha := float32(0.12)
	if t.Dark {
		bgAlpha = 0.18
	}
	btn := ui.ButtonBase(c.Key("m3tonal:" + label)).FillWidth().MinWidth(0).MinHeight(48).PaddingX(16).Radius(14).Center().
		Label(label).Disabled(disabled).Cursor(ui.CursorPointer)
	if disabled {
		btn.Background(t.TextMuted.Alpha(0.12)).Border(1, t.Border.Alpha(0.60))
	} else {
		if btn.Pressed() {
			bgAlpha = 0.24
		}
		btn.Background(col.Alpha(bgAlpha)).Border(1, col.Alpha(0.24))
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(15).FontWeight(600).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
	})
	return btn
}

// MaterialSwitchRow draws a full-row tappable Material 3 switch row backed by ui.SwitchBase.
// The row is one control to assistive technology, which reads desc as its
// description.
func MaterialSwitchRow(c *ui.Context, key, label, desc string, on *bool, disabled bool) bool {
	t := c.Theme()
	row := ui.SwitchBase(c.Key("sw:"+key), on).Row().FillWidth().MinWidth(0).MinHeight(54).
		Padding(12, 16).Gap(12).AlignItems(ui.Center).Justify(ui.Start).
		Label(label).Description(desc).Disabled(disabled).Cursor(ui.CursorPointer)
	if row.Pressed() && !disabled {
		row.Background(t.SurfaceHover)
	}
	if Reveal(row, label) {
		row.Background(t.Accent.Alpha(0.12))
	}
	target := float32(0)
	if *on {
		target = 1
	}
	pos := row.Animate("knob", target, 150*time.Millisecond)
	row.Children(func() {
		ui.Column(c).Gap(3).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			lbl := ui.Text(c, label).FontSize(15).FontWeight(500)
			if disabled {
				lbl.TextColor(t.TextMuted)
			}
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
			}
		})
		ui.Box(c).Size(48, 28).Radius(14).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
			offTrack := t.SurfaceHover.Mix(t.Border, 0.55)
			onTrack := t.Accent
			if disabled {
				offTrack = offTrack.Alpha(0.50)
				onTrack = onTrack.Alpha(0.42)
			}
			trackCol := offTrack.Mix(onTrack, pos)
			p.Fill(r, trackCol, r.H/2)
			if pos < 0.99 {
				borderCol := t.TextMuted.Alpha(0.55 * (1 - pos))
				if disabled {
					borderCol = borderCol.Alpha(0.50)
				}
				p.Stroke(r, borderCol, r.H/2, 1.5)
			}
			d := 16 + 4*pos
			pad := (r.H - d) / 2
			cx := pad + d/2 + pos*(r.W-r.H)
			knob := ui.Rect{X: r.X + cx - d/2, Y: r.Y + (r.H-d)/2, W: d, H: d}
			knobCol := t.TextMuted.Mix(t.AccentText, pos)
			if disabled {
				knobCol = knobCol.Alpha(0.75)
			}
			p.Fill(knob, knobCol, d/2)
		})
	})
	return row.Changed()
}

// SearchBar is a phone's search field: the system's look, a tinted
// rounded bar with no border, 36 pt high, the width it is given.
func SearchBar(c *ui.Context, key string, text *string, placeholder, label string) ui.Element {
	t := c.Theme()
	sb := ui.SearchField(c.Key(key), text).Placeholder(placeholder).Label(label).
		Height(36).Radius(10).Border(0, ui.Transparent).Background(t.TextMuted.Alpha(0.12)).Grow(1).Shrink(1).MinWidth(0)
	if Material() {
		sb.Height(44).Radius(22).Background(t.Surface).Border(1, t.Border.Alpha(0.65))
	}
	return sb
}
