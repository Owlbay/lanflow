package env

// The look's only source of numbers (DESIGN.md, specs/ui-redesign §3):
// colors, text levels, sizes, shadows and motion. Pages name what they
// want — Tokens(c).Card, Text(c, TextBody, s), Sizes(c).CardGap — and never
// write a color, a font size, a radius or a shadow of their own
// (envtest.CheckDesign).

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Form is the kind of device the window is laid out for; sizes and text
// levels depend on it, colors do not.
type Form uint8

const (
	FormDesktop Form = iota
	FormTablet
	FormPhone
)

// formKey keeps the window's Form on its root element.
type formKey struct{}

// ApplyTheme gives the window its theme: the tokens' colors for the
// system's appearance, text scale and contrast, never its accent color. It
// also remembers form for Sizes and the text levels. Each window calls it
// first thing in its view: the shell, the tray panel, and a test that
// builds a page by itself (envtest.Themed).
func ApplyTheme(c *ui.Context, form Form) {
	if f := ui.Local(c.Root(), formKey{}, func() Form { return form }); f != nil {
		*f = form
	}
	c.SetTheme(themeFor(c.Theme().Dark, c.Preferences()))
}

// FormOf returns the form ApplyTheme was given, FormDesktop in a window it
// was not called for.
func FormOf(c *ui.Context) Form {
	if f := ui.Local(c.Root(), formKey{}, func() Form { return FormDesktop }); f != nil {
		return *f
	}
	return FormDesktop
}

// themeFor fills MyGo's theme from the tokens, for its own widgets and for
// what reads c.Theme().
func themeFor(dark bool, p ui.Preferences) *ui.Theme {
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	k := tokensFor(dark, p.HighContrast)
	// WithAccent also sets the hover, pressed, selection and focus shades,
	// and white as the text on the accent.
	t := base.WithAccent(k.Accent)
	t.Background = k.Bg
	t.Surface = k.Card
	t.SurfaceHover = k.Hover.Over(k.Card)
	t.SurfacePressed = k.Hover.Over(t.SurfaceHover)
	t.Border = k.Line
	t.Text, t.TextMuted = k.Text, k.Muted
	t.Success, t.Warning, t.Danger = k.Ok, k.Warn, k.Bad
	t.Inverse, t.InverseText = k.Toast, k.OnFill
	t.Radius = 10
	p.Accent = ui.Color{} // or the system's accent would replace the tokens'
	p.TextScale = textScale(p)
	return t.WithPreferences(p)
}

// TokenSet is one appearance's colors and shadows (specs/ui-redesign §3.1,
// §3.3). AccentText here is accent-colored text; the text on an accent fill
// is OnFill (ui.Theme's AccentText).
type TokenSet struct {
	Bg       ui.Color // the page, the sidebar
	Card     ui.Color // cards, a page header's secondary buttons
	Track    ui.Color // grooves, secondary buttons in a card, inputs, icon tiles
	Hair     ui.Color // lines between a card's rows
	Line     ui.Color // structure that must show more than Hair
	Text     ui.Color
	Muted    ui.Color // explanations, table heads, units
	Nav      ui.Color // navigation not selected
	Selected ui.Color // the selected item of the sidebar
	Hover    ui.Color // laid over what the pointer is on; translucent
	Scrim    ui.Color // behind dialogs and sheets; translucent
	Off      ui.Color // a switch that is off, a hollow dot
	Thumb    ui.Color // the segmented control's slider
	Toast    ui.Color // the toast, under OnFill text
	OnFill   ui.Color // text on Accent, BadFill and Toast

	Accent, AccentText, AccentSoft ui.Color // fill, text, tint
	Up                             ui.Color // upload, the second route
	Direct                         ui.Color // the direct route
	Other                          ui.Color // traffic whose node is folded or not known, next to Direct in a chart
	Ok, OkText, OkSoft             ui.Color // dot, text, a tag's tint
	Warn, WarnText, WarnSoft       ui.Color
	Bad, BadText, BadSoft          ui.Color
	BadFill                        ui.Color // a danger button

	Sea, Grid, Land, Rim ui.Color // the exit map

	// Ring goes around the chosen one of several cards.
	Ring      ui.Color
	RingWidth float32
	// Outline is drawn around cards, segmented controls, menus and dialogs,
	// and SwitchOutline inside a switch's edge, under the system's increased
	// contrast. Their widths are 0 otherwise.
	Outline            ui.Color
	OutlineWidth       float32
	SwitchOutline      ui.Color
	SwitchOutlineWidth float32

	shadows   [3][]shadow // by Elevation
	popupLine ui.Color    // the popup's edge in the dark
}

type shadow struct {
	y, blur float32
	color   ui.Color
	inset   bool
}

// paint draws s, an outer shadow, under r, which has corners of radius.
func (s shadow) paint(p *ui.Painter, r ui.Rect, radius float32) {
	p.Shadow(r, radius, 0, s.y, s.blur, 0, s.color)
}

var lightTokens = TokenSet{
	Bg:       ui.Hex("#F2F2F4"),
	Card:     ui.Hex("#FFFFFF"),
	Track:    ui.Hex("#EDEDF0"),
	Hair:     ui.Hex("#EEEEF1"),
	Line:     ui.Hex("#E3E3E7"),
	Text:     ui.Hex("#1B1B1F"),
	Muted:    ui.Hex("#66666E"),
	Nav:      ui.Hex("#4B4B53"),
	Selected: ui.Hex("#E4E4E9"),
	Hover:    ui.RGBA(20, 20, 30, 0.045),
	Scrim:    ui.RGBA(20, 20, 28, 0.32),
	Off:      ui.Hex("#D3D3DA"),
	Thumb:    ui.Hex("#FFFFFF"),
	Toast:    ui.Hex("#232327"),
	OnFill:   ui.Hex("#FFFFFF"),

	Accent: ui.Hex("#2B66F0"), AccentText: ui.Hex("#1F55D6"), AccentSoft: ui.Hex("#E9F0FE"),
	Up:     ui.Hex("#7A5AF0"),
	Direct: ui.Hex("#B4B4BD"), Other: ui.Hex("#4B4B53"),
	Ok: ui.Hex("#2FAE5B"), OkText: ui.Hex("#1C7A3E"), OkSoft: ui.Hex("#E5F5EA"),
	Warn: ui.Hex("#E5932A"), WarnText: ui.Hex("#8A5109"), WarnSoft: ui.Hex("#FCF1DF"),
	Bad: ui.Hex("#E0403F"), BadText: ui.Hex("#B3282B"), BadSoft: ui.Hex("#FCEAEA"),
	BadFill: ui.Hex("#D03434"),

	Sea: ui.Hex("#F3F5F9"), Grid: ui.Hex("#E6EAF1"), Land: ui.Hex("#D8DEE9"), Rim: ui.Hex("#D3DEF5"),

	Ring: ui.Hex("#2B66F0"), RingWidth: 2,

	shadows: [3][]shadow{
		ElevCard: {
			{y: 1, blur: 2, color: ui.RGBA(18, 18, 30, 0.04)},
			{y: 6, blur: 20, color: ui.RGBA(18, 18, 30, 0.045)},
		},
		ElevButton: {{y: 1, blur: 2, color: ui.RGBA(18, 18, 30, 0.07)}},
		ElevPopup: {
			{y: 2, blur: 6, color: ui.RGBA(18, 18, 30, 0.08)},
			{y: 16, blur: 44, color: ui.RGBA(18, 18, 30, 0.18)},
		},
	},
}

var darkTokens = TokenSet{
	Bg:       ui.Hex("#111113"),
	Card:     ui.Hex("#1D1D20"),
	Track:    ui.Hex("#2A2A2E"),
	Hair:     ui.Hex("#28282C"),
	Line:     ui.Hex("#323237"),
	Text:     ui.Hex("#F3F3F5"),
	Muted:    ui.Hex("#A0A0A9"),
	Nav:      ui.Hex("#C2C2CA"),
	Selected: ui.Hex("#2A2A2E"),
	Hover:    ui.RGBA(255, 255, 255, 0.06),
	Scrim:    ui.RGBA(0, 0, 0, 0.55),
	Off:      ui.Hex("#45454C"),
	Thumb:    ui.Hex("#46464D"),
	Toast:    ui.Hex("#3A3A40"),
	OnFill:   ui.Hex("#FFFFFF"),

	Accent: ui.Hex("#2F69F2"), AccentText: ui.Hex("#8AB0FF"), AccentSoft: ui.Hex("#1E2B4C"),
	Up:     ui.Hex("#A08BFF"),
	Direct: ui.Hex("#6B6B76"), Other: ui.Hex("#C2C2CA"),
	Ok: ui.Hex("#3CC46E"), OkText: ui.Hex("#77DB9B"), OkSoft: ui.Hex("#18301F"),
	Warn: ui.Hex("#F0A63E"), WarnText: ui.Hex("#F2BF75"), WarnSoft: ui.Hex("#36291A"),
	Bad: ui.Hex("#F0605E"), BadText: ui.Hex("#F79C9A"), BadSoft: ui.Hex("#3B2122"),
	BadFill: ui.Hex("#CF3B3B"),

	Sea: ui.Hex("#1A1C22"), Grid: ui.Hex("#262932"), Land: ui.Hex("#30343F"), Rim: ui.Hex("#3A4358"),

	Ring: ui.Hex("#2F69F2"), RingWidth: 2,

	shadows: [3][]shadow{
		ElevCard:   {{y: 1, color: ui.RGBA(255, 255, 255, 0.045), inset: true}},
		ElevButton: {{y: 1, color: ui.RGBA(255, 255, 255, 0.05), inset: true}},
		ElevPopup:  {{y: 18, blur: 50, color: ui.RGBA(0, 0, 0, 0.6)}},
	},
	popupLine: ui.RGBA(255, 255, 255, 0.08),
}

// routeHues color the third route and on, in turn, in both appearances: the
// first two take Accent and Up.
var routeHues = [...]ui.Color{ui.Hex("#FF2D55"), ui.Hex("#30B0C7"), ui.Hex("#FF9500")}

var lightContrastTokens, darkContrastTokens = lightTokens.contrast(), darkTokens.contrast()

// contrast is k under the system's increased contrast.
func (k TokenSet) contrast() TokenSet {
	k.Outline, k.OutlineWidth = k.Muted, 1
	k.Muted = k.Text
	k.SwitchOutline, k.SwitchOutlineWidth = k.Text, 1.5
	k.Ring, k.RingWidth = k.Text, 3
	return k
}

func tokensFor(dark, contrast bool) *TokenSet {
	switch {
	case dark && contrast:
		return &darkContrastTokens
	case dark:
		return &darkTokens
	case contrast:
		return &lightContrastTokens
	}
	return &lightTokens
}

// Tokens returns the colors of the theme around: read only, shared by all.
func Tokens(c *ui.Context) *TokenSet {
	return tokensFor(c.Theme().Dark, c.Preferences().HighContrast)
}

// tokensOf is Tokens for what only has a theme.
func tokensOf(t *ui.Theme) *TokenSet { return tokensFor(t.Dark, t.TextMuted == t.Text) }

// Elevation is how far above the page something lies.
type Elevation uint8

const (
	ElevCard   Elevation = iota // cards
	ElevButton                  // white buttons on the page's color
	ElevPopup                   // menus, dialogs, sheets
)

// Elevate gives el the shadow of its elevation — in the dark a lit upper
// edge, and a thin line around popups — and, under increased contrast, the
// outline cards and popups then have.
func Elevate(c *ui.Context, el ui.Element, e Elevation) ui.Element {
	k := Tokens(c)
	for _, s := range k.shadows[e] {
		if s.inset {
			el.InsetShadow(0, s.y, s.blur, 0, s.color)
		} else {
			el.Shadow(0, s.y, s.blur, 0, s.color)
		}
	}
	switch {
	case e == ElevButton:
	case k.OutlineWidth > 0:
		el.Border(k.OutlineWidth, k.Outline)
	case e == ElevPopup && k.popupLine.A > 0:
		el.Border(1, k.popupLine)
	}
	return el
}

// TextLevel names what a text is; its size and weight follow (§3.2).
type TextLevel uint8

const (
	TextTitle       TextLevel = iota // a page's title
	TextHero                         // the current node on 概览
	TextNumber                       // a card's key number, one per card at most
	TextNumberLarge                  // the download and upload speeds
	TextSection                      // a section's title
	TextDialog                       // a dialog's title
	TextBody                         // body text
	TextBodyStrong                   // a row's main text
	TextControl                      // buttons
	TextSegment                      // segmented controls
	TextCaption                      // explanations, table heads, units
	TextMini                         // tags, chart ticks: the smallest text
	TextTabBar                       // the bottom bar's labels, which never scale
	TextCode                         // the region code in a tile, which never scales
	textLevels
)

type textStyle struct {
	size   [3]float32 // by Form
	weight int
	fixed  bool // keeps its size under the system's text scale
}

var textStyles = [textLevels]textStyle{
	TextTitle:       {size: [3]float32{24, 28, 32}, weight: 700},
	TextHero:        {size: [3]float32{24, 24, 24}, weight: 600},
	TextNumber:      {size: [3]float32{26, 26, 26}, weight: 600},
	TextNumberLarge: {size: [3]float32{30, 30, 30}, weight: 600},
	TextSection:     {size: [3]float32{14, 17, 17}, weight: 600},
	TextDialog:      {size: [3]float32{17, 17, 17}, weight: 600},
	TextBody:        {size: [3]float32{13, 15, 17}, weight: 400},
	TextBodyStrong:  {size: [3]float32{13, 15, 17}, weight: 500},
	TextControl:     {size: [3]float32{13, 15, 17}, weight: 500},
	TextSegment:     {size: [3]float32{13, 15, 15}, weight: 500},
	TextCaption:     {size: [3]float32{12, 13, 13}, weight: 400},
	TextMini:        {size: [3]float32{11, 11, 11}, weight: 500},
	TextTabBar:      {size: [3]float32{11, 11, 11}, weight: 500, fixed: true},
	TextCode:        {size: [3]float32{10, 10, 10}, weight: 600, fixed: true},
}

// Text draws s at a level, in the color around it.
func Text(c *ui.Context, l TextLevel, s string) ui.Element {
	size, weight := TextStyle(c, l)
	return ui.Text(c, s).FontSize(size).FontWeight(weight)
}

// Num is Text for a number that changes: its digits are of one width, so
// that it does not jitter.
func Num(c *ui.Context, l TextLevel, s string) ui.Element {
	return Text(c, l, s).FontFeatures("tnum")
}

// TextStyle returns a level's size, scaled as the system asks, and weight,
// for text that is drawn (Painter) or typed in rather than built by Text.
func TextStyle(c *ui.Context, l TextLevel) (size float32, weight int) {
	st := &textStyles[l]
	size = st.size[FormOf(c)]
	if !st.fixed {
		size *= TextScale(c)
	}
	return size, st.weight
}

// TextScale is how many times larger than usual the system asks text to be,
// from 1 to 2. Small cards side by side stack from 1.5 on.
func TextScale(c *ui.Context) float32 { return textScale(c.Preferences()) }

// textScale is also what the theme's font size follows, so that MyGo's own
// widgets grow as much as Text.
func textScale(p ui.Preferences) float32 { return max(1, min(p.TextScale, 2)) }

// OneLine keeps el, a text, on one line, cut at its end; enlarged text wraps
// instead, to stay readable in full.
func OneLine(c *ui.Context, el ui.Element) ui.Element {
	if TextScale(c) > 1 {
		return el
	}
	return el.SingleLine()
}

// FitText is the size at which each of pieces, texts asked for at size, is one
// line room wide: smaller where the system enlarges text, though never under
// the usual size. A title on one line is one piece, one that wraps a piece a
// word.
func FitText(c *ui.Context, size float32, weight int, room float32, pieces ...string) float32 {
	usual := size / TextScale(c)
	// Again, as the letters of a smaller font are not narrower in proportion.
	for range 3 {
		var widest float32
		for _, s := range pieces {
			w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
			widest = max(widest, w)
		}
		if widest <= room || size <= usual {
			break
		}
		size = max(usual, size*(room-0.5)/widest)
	}
	return size
}

const (
	RadiusFull  = 999 // rounds an element into a circle or a capsule
	SheetRadius = 34  // the two upper corners of a phone's sheet
	TabIcon     = 23  // an icon of the phone's bottom bar
)

// SizeSet is one form's sizes (§3.3), in points.
type SizeSet struct {
	Control     float32 // height of buttons, segmented controls, search fields
	ButtonPad   float32 // a button's padding on the left and right
	CardRadius  float32
	NodeRadius  float32 // a node's card
	MenuRadius  float32
	MenuItem    float32 // height of a menu's item
	Dialog      float32 // corners of a dialog, on a phone a confirmation's
	FieldRadius float32
	Field       float32 // height of an input field
	CardGap     float32 // between cards
	CardPad     float32 // inside a card
	CardPadWide float32 // inside a card with room to spare
	PagePad     float32 // left and right of a page
	TableRow    float32 // a table's row; a phone's list row, at least
	SubRow      float32 // a subscription's row; at least on a phone
	SettingRow  float32 // a setting's row, at least
	LogRow      float32 // a log's row; 0 on a phone, where it is as high as its text
	Icon        float32
	IconInline  float32 // an icon within a row
}

var formSizes = [3]SizeSet{
	FormDesktop: {
		Control: 32, ButtonPad: 14, CardRadius: 18, NodeRadius: 16, MenuRadius: 14, MenuItem: 34,
		Dialog: 22, FieldRadius: 10, Field: 36,
		CardGap: 14, CardPad: 16, CardPadWide: 20, PagePad: 24,
		TableRow: 44, SubRow: 74, SettingRow: 50, LogRow: 28,
		Icon: 16, IconInline: 14,
	},
	FormTablet: {
		Control: 44, ButtonPad: 20, CardRadius: 24, NodeRadius: 20, MenuRadius: 18, MenuItem: 44,
		Dialog: 22, FieldRadius: 14, Field: 44,
		CardGap: 14, CardPad: 20, CardPadWide: 20, PagePad: 24,
		TableRow: 54, SubRow: 84, SettingRow: 60, LogRow: 36,
		Icon: 20, IconInline: 20,
	},
	FormPhone: {
		Control: 44, ButtonPad: 20, CardRadius: 24, NodeRadius: 20, MenuRadius: 18, MenuItem: 44,
		Dialog: 30, FieldRadius: 14, Field: 48,
		CardGap: 12, CardPad: 16, CardPadWide: 20, PagePad: 16,
		TableRow: 68, SubRow: 68, SettingRow: 60, LogRow: 0,
		Icon: 20, IconInline: 20,
	},
}

// Sizes returns the sizes of the window's form: read only, shared by all.
func Sizes(c *ui.Context) *SizeSet { return &formSizes[FormOf(c)] }

// Motion (§3.4). Where the system asks for less, MyGo's animations go
// straight to their end.
var (
	MotionPressIn   = ui.Animation{Duration: 60 * time.Millisecond}
	MotionPressOut  = ui.Animation{Duration: 180 * time.Millisecond}
	MotionSwitch    = ui.Animation{Duration: 320 * time.Millisecond, Ease: ui.CubicBezier(0.3, 1.25, 0.4, 1)}
	MotionSegment   = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(0.3, 1.1, 0.4, 1)}
	MotionCheck     = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}
	MotionMenu      = ui.Animation{Duration: 180 * time.Millisecond}
	MotionDialogIn  = ui.Animation{Duration: 240 * time.Millisecond}
	MotionDialogOut = ui.Animation{Duration: 180 * time.Millisecond}
	MotionSheetIn   = ui.Animation{Duration: 320 * time.Millisecond}
	MotionSheetOut  = ui.Animation{Duration: 220 * time.Millisecond}
	MotionToast     = ui.Animation{Duration: 300 * time.Millisecond}
	MotionFlatten   = ui.Animation{Duration: 500 * time.Millisecond} // the speed curves after disconnecting
)

// The scales these start from, or go to.
const (
	PressScale  = 0.96
	MenuScale   = 0.94
	DialogScale = 0.96
)
