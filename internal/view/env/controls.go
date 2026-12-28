package env

// The controls every page is made of (DESIGN.md §5, specs/ui-redesign §4).
// Pages lay them out and give them no color, size or corner of their own.

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// ButtonKind is what a button is for, which decides how it looks.
type ButtonKind uint8

const (
	Primary   ButtonKind = iota // what the page is for: one at most, last in its header; a dialog's confirmation
	Secondary                   // everything else
	Plain                       // an icon without a face: ⋯, 测速
	Danger                      // only in a confirmation
)

// Btn is a button.
type Btn struct {
	Kind     ButtonKind
	Icon     string // a name Icon knows
	Label    string // an icon button needs it too: screen readers read it, and a computer shows it as a tip
	Tip      string // a computer shows it as a tip, after an icon button's Label: the shortcut (Env.KeyTip)
	IconOnly bool
	OnCard   bool // a Secondary on a card; it is white, with a shadow, on the page itself
	Chevron  bool // it opens a list to choose from; give it a menu
	Busy     bool // a spinner in the icon's place; still clicked, for what the caller makes of it
	Disabled bool
	OnClick  func()
	// Menu, when set, fills the menu a click opens in OnClick's place. It
	// lines up with the button's end; Menu, the function, has more options.
	Menu func(c *ui.Context, m *ui.Menu)
	// Pick, when set, is the list to search that a click opens, in place of
	// Menu. Folded into a header's ⋯, it opens out of that.
	Pick *PickOptions
	Cut  bool // the label stays on one line even with enlarged text
}

// KeyTip is a tip's text for the shortcut of key with ⌘, or Ctrl.
func (e *Env) KeyTip(key string) string {
	if e.Mac {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

// tip is what a computer shows as the pointer rests on b.
func (b *Btn) tip() string {
	switch {
	case !b.IconOnly:
		return b.Tip
	case b.Tip != "":
		return b.Label + " (" + b.Tip + ")"
	}
	return b.Label
}

// focusRingGap is the gap between a control and the ring around it that has
// the focus.
const focusRingGap = 2

// iconGap is the gap between a control's icon and its text.
const iconGap = 6

// Button draws b. The element's Clicked reports a click as OnClick does.
func Button(c *ui.Context, b Btn) ui.Element {
	k, s := Tokens(c), Sizes(c)
	el := ui.ButtonBase(c).MinHeight(s.Control).Gap(iconGap).Radius(RadiusFull).FocusRingOffset(focusRingGap).
		Cursor(ui.CursorPointer).Disabled(b.Disabled).Busy(b.Busy)
	fg, face, hover := k.Text, ui.Transparent, k.Hover
	switch b.Kind {
	case Primary:
		fg, face, hover = k.OnAccent, k.Accent, k.FillHover
	case Danger:
		fg, face, hover = k.OnDanger, k.BadFill, k.FillHover
	case Secondary:
		switch {
		case inBanner(c):
			face = k.BannerTrack
		case inSunk(c):
			face = k.SunkTrack
		case b.OnCard && (inDialog(c) || inNote(c)):
			face = k.FloatTrack
		case b.OnCard:
			face = k.Track
		default:
			face = k.Card
			Elevate(c, el, ElevButton)
		}
	default:
		if b.IconOnly {
			fg = k.Nav
		}
	}
	el.TextColor(fg)
	if face != ui.Transparent {
		el.Background(face)
	}
	if b.OnClick != nil && b.Menu == nil && b.Pick == nil {
		el.OnClick(b.OnClick)
	}
	pressable(c, el)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		// What is leaving, as a dialog closing, is drawn after it was built.
		if el.Valid() && (el.Hovered() || el.Pressed()) {
			p.Fill(r, hover, r.H/2)
		}
	})
	icon := s.IconInline
	if b.IconOnly {
		icon = s.Icon
		el.Width(s.Control).Label(b.Label)
	} else {
		el.Padding(4, s.ButtonPad)
		if TextScale(c) > 1 {
			el.MaxWidthPercent(100) // the label wraps
		}
		if (inBanner(c) || inNote(c)) && stacks(c) {
			el.MinHeight(stackedHeight)
		}
	}
	if tip := b.tip(); tip != "" && FormOf(c) == FormDesktop {
		el.Tooltip(Shown(tip))
	}
	el.Children(func() {
		switch {
		case b.Busy:
			ui.Box(c).Size(icon, icon).Shrink(0).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
				paintSpinner(p, r.X+r.W/2, r.Y+r.H/2, r.W-2, fg)
			})
		case b.Icon != "":
			drawIcon(c, b.Icon, icon)
		}
		if !b.IconOnly {
			label := OneLine(c, Text(c, TextControl, b.Label)).Shrink(1).TextAlign(ui.Center)
			if b.Cut {
				label.SingleLine().MinWidth(0)
			}
			if b.Chevron { // what is chosen, as a node
				NodeName(c, label)
			}
		}
		if b.Chevron {
			drawChevron(c)
		}
	})
	switch {
	case b.Pick != nil:
		Pick(c, el, *b.Pick)
	case b.Menu != nil:
		Menu(c, el, func(m *ui.Menu) { b.Menu(c, m) }, MenuOptions{End: true})
	}
	return el
}

// chevronSize is the arrow of a button that opens a list.
const chevronSize = 10

func drawChevron(c *ui.Context) {
	ui.Box(c).TextColor(Tokens(c).Muted).Shrink(0).Children(func() {
		ui.Icon(c, Icon("chevron")).Size(chevronSize, chevronSize).Rotate(90)
	})
}

// buttonWidth is how wide Button draws b.
func buttonWidth(c *ui.Context, b Btn) float32 {
	s := Sizes(c)
	if b.IconOnly {
		return s.Control
	}
	size, weight := TextStyle(c, TextControl)
	w, _ := c.MeasureText(0, ui.Span{Text: Shown(b.Label), Size: size, Weight: weight})
	w += 2 * s.ButtonPad
	if b.Icon != "" || b.Busy {
		w += s.IconInline + iconGap
	}
	if b.Chevron {
		w += chevronSize + iconGap
	}
	return w
}

// pressable has el shrink a little while it is pressed, but not where the
// system asks for less motion.
func pressable(c *ui.Context, el ui.Element) {
	if el.Pressed() && !c.Preferences().ReduceMotion {
		el.AnimatePose(ui.Pose{Scale: PressScale}, MotionPressIn)
	} else {
		el.AnimatePose(ui.Pose{}, MotionPressOut)
	}
}

// IconGroup holds the icon buttons (Plain) of a phone's header in one white
// capsule.
func IconGroup(c *ui.Context, fn func()) ui.Element {
	g := ui.Row(c).Shrink(0).Radius(RadiusFull).Background(Tokens(c).Card)
	return Elevate(c, g, ElevButton).Children(fn)
}

// Card is a column on a card's ground, with its corners and its shadow. It
// has no padding: CardPad for texts, none for rows (Dividers of CardHair). In
// a dialog or a sheet, whose ground is a card's already, it is a block sunk
// into it (Sunk) instead: flat.
func Card(c *ui.Context) ui.Element {
	if inDialog(c) {
		return Sunk(c)
	}
	k := Tokens(c)
	return Elevate(c, ui.Column(c).Radius(Sizes(c).CardRadius).Background(k.Card), ElevCard)
}

// Sunk is a column sunk into a dialog or a sheet: code, a group of rows.
// What is built in it knows where it lies (Groove, a button on a card).
func Sunk(c *ui.Context) ui.Element {
	k := Tokens(c)
	// The theme around it over again, told apart by its address.
	t := sunkTheme(c)
	if c.Theme() != t {
		*t = *c.Theme()
	}
	el := ui.Themed(c, t).Radius(SunkRadius).Background(k.FloatSunk)
	if k.OutlineWidth > 0 {
		el.Border(k.OutlineWidth, k.Outline)
	}
	return el
}

func sunkTheme(c *ui.Context) *ui.Theme {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() ui.Theme { return ui.Theme{} })
}

// inSunk reports whether what is being built is in a Sunk block of a dialog.
func inSunk(c *ui.Context) bool { return inDialog(c) && c.Theme() == sunkTheme(c) }

// CardHair is the color of the lines between a Card's rows.
func CardHair(c *ui.Context) ui.Color {
	if inDialog(c) {
		return Tokens(c).SunkHair
	}
	return Tokens(c).Hair
}

// CardPart shapes el, one row of a list whose rows together are one card (a
// long list builds only the rows in view): round where the card starts and
// ends, with the outline a card has under increased contrast.
func CardPart(c *ui.Context, el ui.Element, first, last bool) ui.Element {
	k := Tokens(c)
	var top, bottom, above, below float32
	if first {
		top, above = Sizes(c).CardRadius, k.OutlineWidth
	}
	if last {
		bottom, below = Sizes(c).CardRadius, k.OutlineWidth
	}
	el.Radius(top, top, bottom, bottom)
	if k.OutlineWidth > 0 {
		el.BorderWidth(above, k.OutlineWidth, below, k.OutlineWidth).BorderColor(k.Outline)
	}
	return el
}

// Groove is the ground of a field, a segmented control, a progress bar or a
// tile: Track on a page. In a dialog's sunk block it is FloatField, and on the
// dialog itself in the dark, whose color Track is, FloatSunk.
func Groove(c *ui.Context) ui.Color {
	k := Tokens(c)
	switch {
	case inSunk(c):
		return k.FloatField
	case inDialog(c) && c.Theme().Dark:
		return k.FloatSunk
	}
	return k.Track
}

// The square tile at the start of a row or a node's card.
const (
	tileSize   = 28
	tileRadius = 9
)

func tile(c *ui.Context, face, fg ui.Color) ui.Element {
	return ui.Row(c).Center().Size(tileSize, tileSize).Shrink(0).Radius(tileRadius).Background(face).TextColor(fg)
}

// Tile is a tile with a region's code, or a letter: decoration beside the
// name, which screen readers skip.
func Tile(c *ui.Context, code string) ui.Element {
	k := Tokens(c)
	return tile(c, Groove(c), k.Nav).AccessHidden(true).Children(func() { Text(c, TextCode, code).SingleLine() })
}

// IconTile is a Tile with an icon, in the accent color: what is no single
// node, as 自动选择.
func IconTile(c *ui.Context, icon string) ui.Element {
	k := Tokens(c)
	return tile(c, k.AccentSoft, k.AccentText).AccessHidden(true).Children(func() { drawIcon(c, icon, Sizes(c).IconInline) })
}

// Tone is a status's colors: of its dot, its text and the ground of its tag.
type Tone struct{ Dot, Text, Soft ui.Color }

// ToneOf returns the colors of kind: "green", "orange", "red", "accent",
// "nav" (connecting), or "gray" for any other.
func ToneOf(c *ui.Context, kind string) Tone {
	k := Tokens(c)
	switch kind {
	case "green":
		return Tone{k.Ok, k.OkText, k.OkSoft}
	case "orange":
		return Tone{k.Warn, k.WarnText, k.WarnSoft}
	case "red":
		return Tone{k.Bad, k.BadText, k.BadSoft}
	case "accent":
		return Tone{k.Accent, k.AccentText, k.AccentSoft}
	case "nav":
		return Tone{k.Nav, k.Nav, Groove(c)}
	}
	return Tone{k.Muted, k.Muted, Groove(c)}
}

// Tag is a word on a tint of its status (ToneOf).
func Tag(c *ui.Context, text, kind string) ui.Element {
	tone := ToneOf(c, kind)
	return OneLine(c, Text(c, TextMini, text).TextColor(tone.Text).Background(tone.Soft).Radius(RadiusFull).Padding(2, 8).Shrink(0).MaxWidthPercent(100))
}

// Delay is a latency in its color; while testing the old value breathes, or
// a spinner turns where there is none.
func Delay(c *ui.Context, ms int, testing bool) ui.Element {
	s, tone := FmtDelay(ms, false), ToneOf(c, DelayKind(ms))
	switch {
	case testing && ms == 0:
		return Spinner(c, Sizes(c).IconInline, i18n.T("测速中"))
	case testing:
		return breathingText(c, TextCaption, s, tone.Text).Description(i18n.T("测速中")).SingleLine().Shrink(0)
	}
	return Num(c, TextCaption, s).TextColor(tone.Text).SingleLine().Shrink(0)
}

// Edge is the color of the line around a box set into a card or a dialog
// (Frame), and under a table's head: Line, and Outline under increased
// contrast.
func Edge(c *ui.Context) ui.Color {
	k := Tokens(c)
	if inDialog(c) && k.OutlineWidth == 0 {
		return k.FloatLine
	}
	return k.edge()
}

func (k *TokenSet) edge() ui.Color {
	if k.OutlineWidth > 0 {
		return k.Outline
	}
	return k.Line
}

// Frame gives el, a box set into a card or a dialog, as an editor, a list or
// a diff, its corners and the line around it. An editor paints over a line of
// its own: frame a clipped box around it.
func Frame(c *ui.Context, el ui.Element) ui.Element {
	return el.Radius(Sizes(c).FieldRadius).Border(1, Edge(c))
}

// Progress is a bar filled to value, from 0 to 1, of what is done or used;
// a negative one shows that something goes on for as long as it takes.
// TextColor gives it another color, as Warn for a quota nearly used up.
func Progress(c *ui.Context, value float64, label string) ui.Element {
	k := Tokens(c)
	return ui.Progress(c, value).Label(label).Height(6).TextColor(k.Main).Background(Groove(c))
}
