package env

// What pages share on a phone (docs/phone-ui.md): the top bar's actions,
// the room the bar of tabs takes, icon buttons and rows.

import (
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

// IconButton is a phone's icon button: a plain Button TouchSize square.
func IconButton(c *ui.Context, _ Kit, icon, label string) ui.Element {
	return Button(c.Key("iconbtn:"+label), Btn{Kind: Plain, Icon: icon, IconOnly: true, Label: label}).Size(TouchSize, TouchSize)
}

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
		st := e.PhoneScroll(p)
		sc.TrackScroll(st)
		land(c, sc, st)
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

// NavRow is a phone's list row that goes somewhere: k's Row of the label (and
// a smaller second line), with the current value muted and a chevron at the
// end. Clicked reports a tap.
func NavRow(c *ui.Context, k Kit, label, desc, value string) ui.Element {
	t, s := Tokens(c), Sizes(c)
	about := desc
	if value != "" {
		about = value
	}
	row := tapRow(c.Key("nav:"+label), label).Row().AlignItems(ui.Center).Justify(ui.Start).Description(about)
	if Reveal(row, label) { // Kit.Row's own highlight ends at the chevron
		row.Background(t.AccentSoft)
	}
	return row.Children(func() {
		// The chevron is beside Kit.Row, not in it: a value too long for the
		// label's line goes under it alone. Kit.Row's own end, 16, is the
		// chevron's, 8 from the value.
		ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Margin(0, -8, 0, 0).Children(func() {
			var end func()
			if value != "" {
				end = func() { RowValue(c, value) }
			}
			k.Row(c, label, desc, end)
		})
		ui.Box(c).TextColor(t.Muted).Shrink(0).Margin(0, 16, 0, 0).Children(func() { k.Icon(c, "chevron", s.IconInline-6) })
	})
}

// RowValue is a value at a row's end, as wide as the row leaves it. Kit.Row has
// it under the label, with the whole row to itself, where the two do not fit;
// any other row sees to its label's room itself.
func RowValue(c *ui.Context, value string) ui.Element {
	return OneLine(c, Num(c, TextBody, value)).TextColor(Tokens(c).Muted).Shrink(1).MinWidth(0)
}

// ActionRow is a phone's list row that does something: its label in the
// accent color (red when danger), the whole row tappable.
func ActionRow(c *ui.Context, label string, danger, disabled bool) ui.Element {
	return ActionRowNoted(c, label, "", danger, disabled)
}

// ActionRowNoted is an ActionRow with a line under its label on what doing it
// is for; note "" leaves it out.
func ActionRowNoted(c *ui.Context, label, note string, danger, disabled bool) ui.Element {
	t, s := Tokens(c), Sizes(c)
	col := t.AccentText
	switch {
	case disabled:
		col = t.Muted
	case danger:
		col = t.BadText
	}
	row := tapRow(c.Key("act:"+label), label).Row().MinHeight(s.SettingRow).Padding(8, 20).
		AlignItems(ui.Center).Justify(ui.Start).Disabled(disabled)
	return row.Children(func() {
		if note == "" {
			Text(c, TextBodyStrong, label).TextColor(col).Shrink(1).MinWidth(0)
			return
		}
		ui.Column(c).Gap(2).Shrink(1).MinWidth(0).Children(func() {
			Text(c, TextBodyStrong, label).TextColor(col)
			Text(c, TextCaption, note).TextColor(t.Muted)
		})
	})
}

// tapRow is a row of a card, as wide as it, that darkens under the finger.
func tapRow(c *ui.Context, label string) ui.Element {
	hover := Tokens(c).Hover
	row := ui.ButtonBase(c).FillWidth().MinWidth(0).Label(label).Cursor(ui.CursorPointer)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		// What is leaving, as a dialog closing, is drawn after it was built.
		if row.Valid() && (row.Hovered() || row.Pressed()) {
			p.Fill(r, hover, 0)
		}
	})
	return row
}
