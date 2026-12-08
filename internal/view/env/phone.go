package env

// What pages share on a phone (docs/phone-ui.md): the top bar's actions,
// icon buttons, cards without borders and the large titles of iOS.

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// PhoneBar is a page that puts actions in the phone's top bar, at its
// trailing end: icon buttons (IconButton), a ⋯ menu. The shell calls
// PhoneActions while it draws the bar, before the page's View.
type PhoneBar interface {
	PhoneActions(c *ui.Context)
}

// PhoneLargeTitle is a page whose content starts with LargeTitle on iOS:
// the shell's top bar leaves its title out until the page scrolls the
// large one away (the page's scroll container tracks Env.PhoneScroll).
type PhoneLargeTitle interface {
	PhoneLargeTitle() bool
}

// Material reports whether the phone's look is Material (Android): top
// bars with the title at the start and no large titles. Cupertino (iOS)
// otherwise.
func Material() bool { return mobile.Current() == mobile.Material }

// PhoneGap is the content's side margin on a phone, and the gap between
// its blocks.
const PhoneGap = 16

// PhoneRadius is the corner of a phone's cards.
const PhoneRadius = 12

// IconButton is a phone's icon button: TouchSize square, no border, the
// icon in the accent color, label for screen readers.
func IconButton(c *ui.Context, k Kit, icon, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("iconbtn:"+label)).Size(TouchSize, TouchSize).Radius(TouchSize / 2).Center().
		Label(label).TextColor(t.Accent).Cursor(ui.CursorPointer)
	if b.Pressed() {
		b.Background(t.Accent.Alpha(0.12))
	}
	b.Children(func() { k.Icon(c, icon, 20) })
	return b
}

// PhoneCard is a phone's card: the surface color on the background, no
// border on Cupertino, and tonal rounded container with hairline border on
// Material 3.
func PhoneCard(c *ui.Context) ui.Element {
	t := c.Theme()
	col := ui.Column(c).Background(t.Surface).Padding(PhoneGap).Gap(8)
	if Material() {
		alpha := float32(0.55)
		if t.Dark {
			alpha = 0.8
		}
		return col.FillWidth().MinWidth(0).Clip().Radius(16).Border(1, t.Border.Alpha(alpha))
	}
	return col.Radius(PhoneRadius)
}

// MaterialPhoneTheme adapts the Material 3 theme palette for Android light
// and dark appearances, keeping card surfaces and contrast distinct in both.
func MaterialPhoneTheme(base *ui.Theme) *ui.Theme {
	if base == nil {
		base = ui.LightTheme()
	}
	u := *base
	if u.Dark {
		u.Background = ui.Hex("#111318")
		u.Surface = ui.Hex("#1c1f26")
		u.SurfaceHover = ui.Hex("#262a34")
		u.SurfacePressed = ui.Hex("#303542")
		u.Border = ui.Hex("#2e3340")
		u.Text = ui.Hex("#f1f5f9")
		u.TextMuted = ui.Hex("#94a3b8")
		lum := (int(u.Accent.R)*299 + int(u.Accent.G)*587 + int(u.Accent.B)*114) / 1000
		if lum < 135 {
			u = *u.WithAccent(u.Accent.Mix(ui.RGB(255, 255, 255), 0.35))
		}
	} else {
		u.Background = ui.Hex("#f4f6fa")
		u.Surface = ui.Hex("#ffffff")
		u.SurfaceHover = ui.Hex("#eef2f7")
		u.SurfacePressed = ui.Hex("#e2e8f0")
		u.Border = ui.Hex("#e2e6ef")
		u.Text = ui.Hex("#111827")
		u.TextMuted = ui.Hex("#64748b")
	}
	return &u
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

// LargeTitle draws iOS's large title at the top of a page's scroll
// content (34 pt bold); nothing on Material, whose top bar shows it.
func LargeTitle(c *ui.Context, title string) {
	if Material() {
		return
	}
	ui.Text(c, title).FontSize(32).Bold().Padding(4, 0, 6, 0).Role(ui.RoleHeading).Level(1).SingleLine()
}

// LargeTitleHeight is how far a page scrolls before the top bar shows the
// small title in place of the large one.
const LargeTitleHeight = 44

// Scroll returns the page's scroll container on a phone, tracking the
// state the shell reads for the large title (Env.PhoneScroll); a plain
// Scroll elsewhere.
func (e *Env) Scroll(c *ui.Context, p Page) ui.Element {
	sc := ui.Scroll(c.Key("phone-scroll:" + string(p)))
	if e.PhoneScroll != nil {
		sc.TrackScroll(e.PhoneScroll(p))
	}
	return sc
}

// Segmented is a phone's segmented control: the screen's width, equal
// segments TouchSize high less the frame's, the chosen one raised on
// iOS and tinted on Material. Changed reports a new choice in *i.
func Segmented(c *ui.Context, key string, i *int, labels ...string) ui.Element {
	t := c.Theme()
	material := Material()
	h, outerR, innerR := float32(38), float32(10), float32(8)
	trackBg := t.TextMuted.Alpha(0.12)
	if material {
		h, outerR, innerR = 40, 20, 17
		trackBg = t.Surface
	}
	box := ui.Row(c.Key("seg:" + key)).FillWidth().Height(h).Padding(3).Gap(3).Radius(outerR).Background(trackBg).Role(ui.RoleTabList)
	if material {
		alpha := float32(0.55)
		if t.Dark {
			alpha = 0.8
		}
		box.MinWidth(0).Clip().Border(1, t.Border.Alpha(alpha))
	}
	box.Children(func() {
		for n, l := range labels {
			on := n == *i
			seg := ui.ButtonBase(c.Key(n)).Grow(1).Basis(0).Radius(innerR).Center().Role(ui.RoleTab).Label(l).Selected(on).Cursor(ui.CursorPointer)
			if material {
				seg.MinWidth(0).Clip()
			}
			col := t.TextMuted
			if on {
				col = t.Text
				if material {
					alpha := float32(0.16)
					if t.Dark {
						alpha = 0.24
					}
					seg.Background(t.Accent.Alpha(alpha))
					col = t.Accent
				} else {
					seg.Background(t.Background).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.12))
				}
			}
			seg.Children(func() {
				txt := ui.Text(c, l).FontSize(14).TextColor(col).SingleLine()
				if material {
					txt.Shrink(1).MinWidth(0)
				}
				if on {
					txt.FontWeight(600)
				}
			})
			if seg.Clicked() && !on {
				*i = n
				box.SetChanged()
			}
		}
	})
	return box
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
	row := ui.ButtonBase(c.Key("nav:"+label)).Row().MinHeight(TouchSize).Padding(8, 14).Gap(10).AlignItems(ui.Center).FillWidth().
		Label(label).Cursor(ui.CursorPointer)
	if row.Pressed() {
		row.Background(t.SurfaceHover)
	}
	if Reveal(row, label) { // a jump from a search
		row.Background(t.Accent.Alpha(0.12))
	}
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(15)
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if value != "" {
			val := ui.Text(c, value).FontSize(15).TextColor(t.TextMuted).SingleLine().Shrink(1).MaxWidth(170).FontFeatures("tnum")
			if Material() {
				val.MinWidth(0).MaxWidth(135)
			}
		}
		ui.Box(c).TextColor(t.TextMuted.Alpha(0.7)).Children(func() { k.Icon(c, "chevron", 13) })
	})
	return row
}

// ActionRow is a phone's list row that does something: its label in the
// accent color (red when danger), TouchSize high, the whole row tappable.
func ActionRow(c *ui.Context, label string, danger, disabled bool) ui.Element {
	t := c.Theme()
	col := t.Accent
	if danger {
		col = t.Danger
	}
	if disabled {
		col = t.TextMuted
	}
	row := ui.ButtonBase(c.Key("act:"+label)).Row().MinHeight(TouchSize).Padding(8, 14).AlignItems(ui.Center).FillWidth().
		Label(label).Disabled(disabled).Cursor(ui.CursorPointer)
	if row.Pressed() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() { ui.Text(c, label).FontSize(15).TextColor(col) })
	return row
}

// SearchBar is a phone's search field: the system's look, a tinted
// rounded bar with no border, 36 pt high, the width it is given.
func SearchBar(c *ui.Context, key string, text *string, placeholder, label string) ui.Element {
	t := c.Theme()
	return ui.SearchField(c.Key(key), text).Placeholder(placeholder).Label(label).
		Height(36).Radius(10).Border(0, ui.Transparent).Background(t.TextMuted.Alpha(0.12)).Grow(1).Shrink(1).MinWidth(0)
}
