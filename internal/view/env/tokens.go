package env

// The look's only source of numbers (DESIGN.md, specs/ui-redesign §3):
// colors, text levels, sizes, shadows and motion. Pages name what they
// want — Tokens(c).Card, Text(c, TextBody, s), Sizes(c).CardGap — and never
// write a color, a font size, a radius or a shadow of their own
// (envtest.CheckDesign).

import (
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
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
	ApplyThemeAs(c, form, Look{Accent: palettes.Load().now.id, Dark: c.Theme().Dark})
}

// FormOf returns the form ApplyTheme was given, FormDesktop in a window it
// was not called for.
func FormOf(c *ui.Context) Form {
	if f := ui.Local(c.Root(), formKey{}, func() Form { return FormDesktop }); f != nil {
		return *f
	}
	return FormDesktop
}

// themeFor fills MyGo's theme from p's tokens, for MyGo's own widgets and for
// what reads c.Theme().
func themeFor(p *palette, dark bool, prefs ui.Preferences) *ui.Theme {
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	k := p.tokens(dark, prefs.HighContrast)
	t := base.WithAccent(k.Accent)
	// The selection is a shade of the accent, which tells made whose theme it is.
	t.AccentText, t.Focus, t.Selection = k.OnAccent, k.Focus, k.Selection
	t.AccentHover = k.FillHover.Over(k.Accent)
	t.AccentPressed = k.FillHover.Over(t.AccentHover)
	t.Background = k.Bg
	t.Surface = k.Card
	t.SurfaceHover = k.Hover.Over(k.Card)
	t.SurfacePressed = k.Hover.Over(t.SurfaceHover)
	t.Text, t.TextMuted = k.Text, k.Muted
	t.Success, t.Warning, t.Danger = k.Ok, k.Warn, k.Bad
	t.Inverse, t.InverseText = k.Tip, k.OnTip
	t.Radius = 10
	prefs.Accent = ui.Color{} // or the system's accent would replace the tokens'
	prefs.TextScale = textScale(prefs)
	t.Font = textChoice.Load().Font
	t = t.WithPreferences(prefs)
	t.Border = k.edge() // which the preferences would mix with the text's
	return t
}

// TokenSet is one appearance's colors and shadows (specs/ui-redesign §3.1,
// §3.3), in three groups (specs/appearance §1): the accent's, which with
// puts in, the grounds with their text, and the fixed ones, whose meaning no
// accent changes. AccentText here is accent-colored text; the text on an
// accent fill is OnAccent (ui.Theme's AccentText).
type TokenSet struct {
	// The accent.
	Accent, OnAccent       ui.Color // a fill, and the text on it
	AccentText, AccentSoft ui.Color // text, and a tint under it
	Focus                  ui.Color // the ring around what has the keyboard's focus
	Selection              ui.Color // laid over the ground of selected text; translucent
	// Ring goes around the chosen one of several cards.
	Ring      ui.Color
	RingWidth float32

	// The grounds.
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
	Tip      ui.Color // what a computer's pointer is told, as it rests on something
	OnTip    ui.Color // text on it

	// What floats over the content: menus, dialogs, sheets, pickers
	// (specs/notifications §5.1, specs/dialogs §3.1). In the dark it is a step
	// lighter than a card.
	Float         ui.Color // its ground
	FloatSunk     ui.Color // a block sunk into it: code, a group of rows
	FloatTrack    ui.Color // a button on it
	FloatHair     ui.Color // lines on it
	FloatField    ui.Color // a computer's input field on it
	SunkHair      ui.Color // lines in a sunk block
	SunkTrack     ui.Color // a button, a region's code, in a sunk block
	BannerTrack   ui.Color // a button on a banner's *Soft ground; translucent in the dark
	FloatLine     ui.Color // a frame around a box in what floats (Edge)
	FloatSelected ui.Color // the chosen item of a list in what floats
	FloatBehind   ui.Color // the edge of the toast cards under the one that shows

	Placeholder ui.Color // what an empty field says
	FillHover   ui.Color // laid over Accent and BadFill where the pointer is; translucent
	ImageGround ui.Color // under a picture, whose black and white both show on it

	Knob      ui.Color // a switch's
	KnobIcon  ui.Color // the power icon on it, while off
	KnobMuted ui.Color // the spinner on it

	Sea, Grid, Land, Rim ui.Color // the exit map

	// The fixed colors.
	Main                     ui.Color    // the main route, download, bars of what is used or goes through a node
	Up                       ui.Color    // upload, the second route
	Routes                   [3]ui.Color // the third route and on, in turn
	Direct                   ui.Color    // the direct route
	Reject                   ui.Color    // rejected traffic
	Other                    ui.Color    // traffic whose node is folded or not known, next to Direct in a chart
	Ok, OkText, OkSoft       ui.Color    // dot, text, a tag's tint
	Warn, WarnText, WarnSoft ui.Color
	Bad, BadText, BadSoft    ui.Color
	BadFill, OnDanger        ui.Color // a danger button, and the text on it
	Mark, MarkText           ui.Color // what a search found: its ground, translucent, and its text

	// Outline is drawn around cards, segmented controls, menus and dialogs,
	// and SwitchOutline inside a switch's edge, under the system's increased
	// contrast. Their widths are 0 otherwise.
	Outline            ui.Color
	OutlineWidth       float32
	SwitchOutline      ui.Color
	SwitchOutlineWidth float32

	shadows    [3][]shadow // by Elevation
	knobShadow shadow      // under a switch's knob
	popupLine  ui.Color    // the popup's edge in the dark

	// How much of Accent Selection has, and what is selected in an editor
	// without the focus.
	selected, unfocused float32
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

// The accents (specs/appearance §1). A new one is an entry of accents and
// nothing else; TestTokenContrast says whether its colors can be read.

// accentSet is what an accent changes, for one appearance.
type accentSet struct {
	Fill   ui.Color // primary buttons, switches that are on, the ring around what is chosen
	OnFill ui.Color // text on Fill
	Text   ui.Color // links and other accent-colored text, the focus ring
	Soft   ui.Color // a tint, under Text
}

type accent struct {
	ID          string // "" is the default, blue
	Light, Dark accentSet
}

var accents = []accent{
	{
		Light: accentSet{Fill: ui.Hex("#2B66F0"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#1F55D6"), Soft: ui.Hex("#E9F0FE")},
		Dark:  accentSet{Fill: ui.Hex("#2F69F2"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#8AB0FF"), Soft: ui.Hex("#1E2B4C")},
	},
	{
		ID:    "sky",
		Light: accentSet{Fill: ui.Hex("#0B74B8"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#0A5F98"), Soft: ui.Hex("#E3F1FB")},
		Dark:  accentSet{Fill: ui.Hex("#0D78BE"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#7CC4F8"), Soft: ui.Hex("#14303F")},
	},
	{
		ID:    "teal",
		Light: accentSet{Fill: ui.Hex("#017F7F"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#016868"), Soft: ui.Hex("#DFF3F2")},
		Dark:  accentSet{Fill: ui.Hex("#0A8282"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#5FD0CC"), Soft: ui.Hex("#12312F")},
	},
	{
		ID:    "indigo",
		Light: accentSet{Fill: ui.Hex("#5B55E0"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#4A43CB"), Soft: ui.Hex("#ECEBFE")},
		Dark:  accentSet{Fill: ui.Hex("#6661E8"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#B0ADFF"), Soft: ui.Hex("#28274D")},
	},
	{
		ID:    "purple",
		Light: accentSet{Fill: ui.Hex("#904BE4"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#7A35CC"), Soft: ui.Hex("#F3EBFD")},
		Dark:  accentSet{Fill: ui.Hex("#934FE8"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#CFAAFF"), Soft: ui.Hex("#33234A")},
	},
	{
		ID:    "plum",
		Light: accentSet{Fill: ui.Hex("#9D3F95"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#8A3283"), Soft: ui.Hex("#F9E9F7")},
		Dark:  accentSet{Fill: ui.Hex("#AA479F"), OnFill: ui.Hex("#FFFFFF"), Text: ui.Hex("#F0A6E6"), Soft: ui.Hex("#3A2138")},
	},
}

// lightBase and darkBase are an appearance but for the accent.
var lightBase = TokenSet{
	// The grounds.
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
	Tip:      ui.Hex("#232327"),
	OnTip:    ui.Hex("#FFFFFF"),

	Float:         ui.Hex("#FFFFFF"),
	FloatSunk:     ui.Hex("#F2F2F4"),
	FloatTrack:    ui.Hex("#EDEDF0"),
	FloatHair:     ui.Hex("#EEEEF1"),
	FloatField:    ui.Hex("#FFFFFF"),
	SunkHair:      ui.Hex("#E3E3E7"),
	SunkTrack:     ui.Hex("#FFFFFF"),
	BannerTrack:   ui.Hex("#FFFFFF"),
	FloatLine:     ui.Hex("#E3E3E7"),
	FloatSelected: ui.Hex("#E4E4E9"),
	FloatBehind:   ui.Hex("#F7F7F9"),

	Placeholder: ui.Hex("#66666E"),
	FillHover:   ui.RGBA(0, 0, 0, 0.10),
	ImageGround: ui.Hex("#808087"),

	Knob: ui.Hex("#FFFFFF"), KnobIcon: ui.Hex("#4B4B53"), KnobMuted: ui.Hex("#66666E"),
	knobShadow: shadow{y: 1, blur: 2, color: ui.RGBA(18, 18, 30, 0.07)},

	Sea: ui.Hex("#F3F5F9"), Grid: ui.Hex("#E6EAF1"), Land: ui.Hex("#D8DEE9"), Rim: ui.Hex("#D3DEF5"),

	// The fixed colors.
	Main:   ui.Hex("#2B66F0"),
	Up:     ui.Hex("#5F2E9E"),
	Routes: [3]ui.Color{ui.Hex("#CB45AB"), ui.Hex("#078577"), ui.Hex("#A05A08")},
	Direct: ui.Hex("#B4B4BD"), Reject: ui.Hex("#E0403F"), Other: ui.Hex("#4B4B53"),
	Ok: ui.Hex("#2FAE5B"), OkText: ui.Hex("#1C7A3E"), OkSoft: ui.Hex("#E5F5EA"),
	Warn: ui.Hex("#E5932A"), WarnText: ui.Hex("#8A5109"), WarnSoft: ui.Hex("#FCF1DF"),
	Bad: ui.Hex("#E0403F"), BadText: ui.Hex("#B3282B"), BadSoft: ui.Hex("#FCEAEA"),
	BadFill: ui.Hex("#D03434"), OnDanger: ui.Hex("#FFFFFF"),
	Mark: ui.RGBA(229, 147, 42, 0.35), MarkText: ui.Hex("#1B1B1F"),

	selected: 0.2, unfocused: 0.16,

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

var darkBase = TokenSet{
	// The grounds.
	Bg:       ui.Hex("#111113"),
	Card:     ui.Hex("#1D1D20"),
	Track:    ui.Hex("#2A2A2E"),
	Hair:     ui.Hex("#28282C"),
	Line:     ui.Hex("#323237"),
	Text:     ui.Hex("#F3F3F5"),
	Muted:    ui.Hex("#A0A0A9"),
	Nav:      ui.Hex("#C2C2CA"),
	Selected: ui.Hex("#34343A"),
	Hover:    ui.RGBA(255, 255, 255, 0.035),
	Scrim:    ui.RGBA(0, 0, 0, 0.55),
	Off:      ui.Hex("#45454C"),
	Thumb:    ui.Hex("#46464D"),
	Tip:      ui.Hex("#3A3A40"),
	OnTip:    ui.Hex("#FFFFFF"),

	Float:         ui.Hex("#2A2A2E"),
	FloatSunk:     ui.Hex("#1D1D20"),
	FloatTrack:    ui.Hex("#3E3E44"),
	FloatHair:     ui.Hex("#3A3A40"),
	FloatField:    ui.Hex("#2A2A2E"),
	SunkHair:      ui.Hex("#323237"),
	SunkTrack:     ui.Hex("#3E3E44"),
	BannerTrack:   ui.RGBA(255, 255, 255, 0.13),
	FloatLine:     ui.Hex("#3E3E44"),
	FloatSelected: ui.Hex("#414148"),
	FloatBehind:   ui.Hex("#232326"),

	Placeholder: ui.Hex("#A0A0A9"),
	FillHover:   ui.RGBA(0, 0, 0, 0.10),
	ImageGround: ui.Hex("#808087"),

	Knob: ui.Hex("#FFFFFF"), KnobIcon: ui.Hex("#4B4B53"), KnobMuted: ui.Hex("#66666E"),
	knobShadow: shadow{y: 1, blur: 2, color: ui.RGBA(18, 18, 30, 0.07)},

	Sea: ui.Hex("#1A1C22"), Grid: ui.Hex("#262932"), Land: ui.Hex("#30343F"), Rim: ui.Hex("#3A4358"),

	// The fixed colors.
	Main:   ui.Hex("#5B8CFF"),
	Up:     ui.Hex("#C9ADFF"),
	Routes: [3]ui.Color{ui.Hex("#D8529F"), ui.Hex("#2FB8A6"), ui.Hex("#E8A33C")},
	Direct: ui.Hex("#6B6B76"), Reject: ui.Hex("#F0605E"), Other: ui.Hex("#E4E4EA"),
	Ok: ui.Hex("#3CC46E"), OkText: ui.Hex("#77DB9B"), OkSoft: ui.Hex("#18301F"),
	Warn: ui.Hex("#F0A63E"), WarnText: ui.Hex("#F2BF75"), WarnSoft: ui.Hex("#36291A"),
	Bad: ui.Hex("#F0605E"), BadText: ui.Hex("#F79C9A"), BadSoft: ui.Hex("#3B2122"),
	BadFill: ui.Hex("#CF3B3B"), OnDanger: ui.Hex("#FFFFFF"),
	Mark: ui.RGBA(240, 166, 62, 0.35), MarkText: ui.Hex("#F3F3F5"),

	selected: 0.4, unfocused: 0.3,

	shadows: [3][]shadow{
		ElevCard:   {{y: 1, color: ui.RGBA(255, 255, 255, 0.045), inset: true}},
		ElevButton: {{y: 1, color: ui.RGBA(255, 255, 255, 0.05), inset: true}},
		ElevPopup:  {{y: 18, blur: 50, color: ui.RGBA(0, 0, 0, 0.6)}},
	},
	popupLine: ui.RGBA(255, 255, 255, 0.08),
}

// contrast is k under the system's increased contrast: what only a difference
// of ground set apart shows at 3:1 at least.
func (k TokenSet) contrast(dark bool) TokenSet {
	k.Outline, k.OutlineWidth = k.Muted, 1
	k.Muted = k.Text
	k.SwitchOutline, k.SwitchOutlineWidth = k.Text, 1.5
	k.Ring, k.RingWidth = k.Text, 3
	gray := ui.Hex("#787881")
	if !dark {
		gray = ui.Hex("#888891")
		k.Ok, k.Warn = ui.Hex("#258F4C"), ui.Hex("#B06F12")
	}
	k.Direct, k.Off, k.Line, k.Hair = gray, gray, gray, gray
	k.FloatHair, k.SunkHair, k.FloatLine = gray, gray, gray
	return k
}

// Tokens returns the colors of the theme around: read only, shared by all, so
// that their address tells whether what was made of them is still right.
func Tokens(c *ui.Context) *TokenSet {
	t := c.Theme()
	return paletteOf(t).tokens(t.Dark, c.Preferences().HighContrast)
}

// tokensOf is Tokens for what only has a theme.
func tokensOf(t *ui.Theme) *TokenSet { return paletteOf(t).tokens(t.Dark, t.TextMuted == t.Text) }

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
	return ui.Text(c, Shown(s)).FontSize(size).FontWeight(weight)
}

// SampleText is Text at scale instead of TextScale: how text would look.
func SampleText(c *ui.Context, l TextLevel, scale float32, s string) ui.Element {
	st := &textStyles[l]
	return ui.Text(c, s).FontSize(st.size[FormOf(c)] * scale).FontWeight(st.weight)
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

// TextScale is how many times larger than usual text is to be: what the user
// chose in the app (SetText), else what the system asks, from 1 to 2. Small
// cards side by side stack from 1.5 on.
func TextScale(c *ui.Context) float32 { return textScale(c.Preferences()) }

// textScale is also what the theme's font size follows, so that MyGo's own
// widgets grow as much as Text.
func textScale(p ui.Preferences) float32 {
	if chosen := textChoice.Load().Scale; chosen > 0 {
		return max(MinTextScale, min(chosen, MaxTextScale))
	}
	return max(1, min(p.TextScale, MaxTextScale))
}

// OneLine keeps el, a text, on one line, cut at its end; enlarged text wraps
// instead, to stay readable in full.
func OneLine(c *ui.Context, el ui.Element) ui.Element {
	if TextScale(c) > 1 {
		return el
	}
	return el.SingleLine()
}

// NodeName is OneLine for el, the name of a node or the way through several:
// one too long loses its middle, not the number at its end that tells it from
// the others. Give it el as a SingleLine to have enlarged text cut too.
func NodeName(c *ui.Context, el ui.Element) ui.Element {
	return OneLine(c, el).TruncateMiddle()
}

// FitNodeName is NodeName for a name that is a title, of level l where it fits
// in room: a longer one gets smaller step by step, down to least, and is cut
// only then; enlarged text wraps first, into two lines. line is the height of
// a line for its size, or what its font takes if that is more: of level l,
// however small a name on one line is, and of the size it has for one on two.
func FitNodeName(c *ui.Context, l, least TextLevel, room, line float32, name string) ui.Element {
	name = Shown(name)
	size, weight := TextStyle(c, l)
	low, _ := TextStyle(c, least)
	high, fits := size*line, false
	for ; ; size -= TextScale(c) {
		size = max(size, low)
		w, h := c.MeasureText(0, ui.Span{Text: name, Size: size, Weight: weight})
		high = max(high, h)
		if fits = w <= room; fits || size == low {
			break
		}
	}
	el := NodeName(c, ui.Text(c, name).FontSize(size).FontWeight(weight))
	if TextScale(c) > 1 {
		el.MaxLines(2)
		if !fits {
			return el.LineHeight(line)
		}
	}
	return el.FixedLineHeight(high)
}

// CutMiddle is NodeName's cut of s for where no element draws it: as much of
// its start and its end as fits says there is room for, between whole
// characters as they are seen, so that no flag or accent is taken apart.
func CutMiddle(s string, fits func(string) bool) string {
	if fits(s) {
		return s
	}
	runes := []rune(s)
	var seg segmenter.Segmenter
	seg.Init(runes)
	var at []int // where each character starts
	for it := seg.GraphemeIterator(); it.Next(); {
		at = append(at, it.Grapheme().Offset)
	}
	n := len(at)
	at = append(at, len(runes))
	cut := func(keep int) string {
		return strings.TrimSpace(string(runes[:at[keep/2]])) + "…" + strings.TrimSpace(string(runes[at[n-(keep+1)/2]:]))
	}
	return cut(sort.Search(n-1, func(i int) bool { return !fits(cut(i + 1)) }))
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
	SunkRadius  = 14  // a block sunk into what floats (FloatSunk)

	// Between the parts of a note: a toast, a banner, a dialog
	// (specs/notifications §5.3).
	NoteGap         = 10 // an icon and its text
	NoteTitleGap    = 2  // a title and its explanation
	DialogTitleGap  = 6  // the same in a dialog on a phone or a tablet
	NoteActionGap   = 12 // the text and the buttons
	DialogActionGap = 18 // the same in a dialog

	// How wide dialogs are (specs/notifications §5.5); a phone's
	// confirmation is narrower, and its forms are sheets.
	DialogConfirmWidth = 400
	DialogFormWidth    = 460
	DialogWideWidth    = 680 // code and long lists
	PhoneConfirmWidth  = 326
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

	NotePad      float32 // inside a toast and a banner
	LevelTile    float32 // the round ground of a toast's level icon
	LevelIcon    float32 // the icon on it
	DialogPad    float32 // around what a dialog holds, but for its top
	DialogPadTop float32
	NoteWidth    float32 // a toast card; at most this on a phone held sideways
	NotePill     float32 // height of a toast in one line
	NoteClose    float32 // how large a toast's × looks; it is touched as Control
	NoteBottom   float32 // under the toasts; over a phone's bar
	PanelWidth   float32 // the messages' panel; 0 on a phone, where it is a page
}

var formSizes = [3]SizeSet{
	FormDesktop: {
		Control: 32, ButtonPad: 14, CardRadius: 18, NodeRadius: 16, MenuRadius: 14, MenuItem: 34,
		Dialog: 22, FieldRadius: 10, Field: 36,
		CardGap: 14, CardPad: 16, CardPadWide: 20, PagePad: 24,
		TableRow: 44, SubRow: 74, SettingRow: 50, LogRow: 28,
		Icon: 16, IconInline: 14,
		NotePad: 14, LevelTile: 28, LevelIcon: 14, DialogPad: 22, DialogPadTop: 22, NoteWidth: 380, NotePill: 40, NoteClose: 28, NoteBottom: 20, PanelWidth: 400,
	},
	FormTablet: {
		Control: 44, ButtonPad: 20, CardRadius: 24, NodeRadius: 20, MenuRadius: 18, MenuItem: 44,
		Dialog: 22, FieldRadius: 14, Field: 44,
		CardGap: 14, CardPad: 20, CardPadWide: 20, PagePad: 24,
		TableRow: 54, SubRow: 84, SettingRow: 60, LogRow: 36,
		Icon: 20, IconInline: 20,
		NotePad: 16, LevelTile: 32, LevelIcon: 16, DialogPad: 20, DialogPadTop: 24, NoteWidth: 440, NotePill: 52, NoteClose: 32, NoteBottom: 24, PanelWidth: 440,
	},
	FormPhone: {
		Control: 44, ButtonPad: 20, CardRadius: 24, NodeRadius: 20, MenuRadius: 18, MenuItem: 44,
		Dialog: 30, FieldRadius: 14, Field: 48,
		CardGap: 12, CardPad: 16, CardPadWide: 20, PagePad: 16,
		TableRow: 68, SubRow: 68, SettingRow: 60, LogRow: 0,
		Icon: 20, IconInline: 20,
		NotePad: 16, LevelTile: 32, LevelIcon: 16, DialogPad: 20, DialogPadTop: 24, NoteWidth: 440, NotePill: 52, NoteClose: 32, NoteBottom: 12,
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
	MotionToast     = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.7, 0.2, 1)}
	MotionToastOut  = ui.Animation{Duration: 200 * time.Millisecond}
	MotionNoteSwap  = ui.Animation{Duration: 160 * time.Millisecond} // a toast's content changes
	MotionBanner    = ui.Animation{Duration: 180 * time.Millisecond} // opens its height, and closes it
	MotionFlatten   = ui.Animation{Duration: 500 * time.Millisecond} // the speed curves after disconnecting

	// Light and dark, or another accent: the circle the new look comes in.
	MotionLook = ui.Animation{Duration: 450 * time.Millisecond, Ease: ui.CubicBezier(0.4, 0, 0.3, 1)}
)

// How much of a color shows where it is faded, or laid over another one.
const (
	FadeOthers   = 0.35 // a chart's other bars, while one is pointed at
	FadeNone     = 0.45 // the dot of what a chart's bar has nothing of
	FadeDisabled = 0.55 // what cannot be used now
	FadeMark     = 0.7  // the ring of an outcome not known
	FadeDrop     = 0.88 // the page's color over the window, while files are dragged on it

	// The tray's panel.
	FadeMaterial = 0.74 // a card over the window's material
	FadeListEnd  = 0.12 // the end of its list, while more lies below

	// The speed curves.
	FadeArea = 0.12 // under a curve
	FadeIdle = 0.35 // a curve while nothing runs

	// The exit map.
	FadeRim    = 0.45 // the band of light around the globe
	FadeStart  = 0.35 // a route where it leaves 「你」; it is solid at the exit
	FadeRoutes = 0.15 // the other routes, while one is pointed at
	FadeDot    = 0.35 // Text over a route's color, in the dot that runs along it
	FadeName   = 0.5  // a place's name at the horizon, at least

	// The topology.
	FadeBand      = 0.3
	FadeBandLit   = 0.72
	FadeBandDim   = 0.08
	FadeBar       = 0.75 // Text, a node's bar
	FadeBarFolded = 0.6  // Muted, that of the folded nodes
	FadeBarDim    = 0.3  // a bar that is not lit
	FadeBarGlow   = 0.35 // around the bar pointed at
	FadeHalo      = 0.72 // Card under a label
	FadeIcon      = 0.5  // Card over an icon that is not lit

	// Of env's own controls.
	fadeTurning  = 0.75 // Accent, a switch on its way
	fadeSunk     = 0.5  // Track in Card, a card in a dialog
	fadeClear    = 0.5  // Muted, the button that clears a search
	fadeFound    = 0.7  // Mark under what the find bar finds
	fadeComment  = 0.2  // Text in Nav, comments in the dark
	fadeInserted = 0.1  // Text in OkText, lines a patch adds, in the light
)

// The scales these start from, or go to.
const (
	PressScale  = 0.96
	MenuScale   = 0.94
	DialogScale = 0.96
)
