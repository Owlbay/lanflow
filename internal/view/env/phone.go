package env

// What pages share on a phone (docs/phone-ui.md): the top bar's actions,
// icon buttons, cards without borders and the large titles of iOS.

import (
	"time"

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

// PhoneCard is a phone's card: the surface color on the background, no
// border on Cupertino, and tonal rounded container with hairline border on
// Material 3.
func PhoneCard(c *ui.Context) ui.Element {
	t := c.Theme()
	col := ui.Column(c).Background(t.Surface).Padding(PhoneGap).Gap(8)
	if Material() {
		return col.FillWidth().MinWidth(0).Clip().Radius(16).Border(1, t.Border.Alpha(MaterialCardBorderAlpha(t.Dark)))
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
	box := segmentTrack(c, "seg:"+key).Padding(3).Gap(3)
	box.Children(func() {
		for n, l := range labels {
			seg := segment(c, box, n, i, l).Grow(1).Basis(0)
			if Material() {
				seg.MinWidth(0).Clip()
			}
		}
	})
	return box
}

// SegmentStrip is a segmented control that scrolls sideways when its
// segments do not fit: Segmented's height, corners and colors, each segment
// as wide as its label, 64 at least. A newly chosen segment (or any, once
// the width changes) is scrolled into view; the finger may scroll it away
// afterwards. A side with more to scroll to fades into the track under a
// small chevron. Changed reports a new choice in *i.
func SegmentStrip(c *ui.Context, key string, i *int, scroll *ui.ScrollState, labels ...string) ui.Element {
	_, _, innerR, _ := segmentLook(c)
	// Padding 2, not Segmented's 3, leaves segments 34 high in a track of
	// the same height.
	box := segmentTrack(c, "segstrip:"+key).Padding(2)
	box.Children(func() {
		view := ui.ScrollHorizontal(c.Key("scroll")).Scrollbars(false).Row().Gap(3).AlignItems(ui.Stretch).
			Grow(1).MinWidth(0).Radius(innerR)
		left, right := fadeStrip(view, scroll)
		HorizontalWheel(view, scroll).Children(func() {
			for n, l := range labels {
				seg := segment(c, box, n, i, l).Shrink(0).MinWidth(64).PaddingX(12)
				if n == *i {
					revealSegment(c, view, seg, n, scroll)
				}
			}
		})
		if left {
			stripArrow(c, "left", chevronLeft).Left(0)
		}
		if right {
			stripArrow(c, "right", chevronRight).Right(0)
		}
	})
	return box
}

// stripFade is how wide a strip's fading edge is, the chevron's room
// included; stripArrowSize is the chevron's, which no label shows through.
const (
	stripFade      = 32
	stripArrowSize = 12
)

var (
	chevronLeft  = dialogSVG(`<path d="M10 3.5L5.5 8 10 12.5"/>`)
	chevronRight = dialogSVG(`<path d="M6 3.5L10.5 8 6 12.5"/>`)
)

// fadeStrip fades a side of a strip that has more to scroll to, and reports
// which sides do. A mask on the content, inside the track's border and
// corners, shows the track's own color through, translucent on iOS, and
// leaves the taps alone. It hides the chevron's room and fades in from there.
func fadeStrip(view ui.Element, scroll *ui.ScrollState) (left, right bool) {
	w := view.LayoutBounds().W
	left, right = scroll.X > 0.5, scroll.X < scroll.MaxX-0.5
	if w <= 0 || !left && !right {
		return false, false
	}
	full := ui.RGB(0, 0, 0)
	from, to := full, full
	if left {
		from = ui.Transparent
	}
	if right {
		to = ui.Transparent
	}
	f := min(stripFade/w, 0.5)
	a := min(stripArrowSize/w, f)
	view.MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: from, At: 0}, {Color: from, At: a}, {Color: full, At: f},
		{Color: full, At: 1 - f}, {Color: to, At: 1 - a}, {Color: to, At: 1},
	}})
	return left, right
}

// stripArrow is the chevron over a fading edge, for where the fade covers
// only the space around a label and would not show. It takes no taps, which
// reach the segment under it, and screen readers skip it. The caller puts it
// at a side of the track.
func stripArrow(c *ui.Context, key string, icon *ui.SVG) ui.Element {
	a := ui.Row(c.Key(key)).Absolute().Top(0).Bottom(0).AlignItems(ui.Center).
		IgnoreInput(true).AccessHidden(true).TextColor(c.Theme().TextMuted)
	a.Children(func() { ui.Icon(c, icon).Size(stripArrowSize, stripArrowSize).Shrink(0) })
	return a
}

// revealSegment scrolls a strip sideways to show its chosen segment clear of
// the fading edges, once for each choice and each width of the strip.
// ScrollIntoView would also scroll the page around the strip. It reads the
// previous frame's boxes, so it waits for a frame that drew the segment as
// chosen (bold, so wider).
func revealSegment(c *ui.Context, view, seg ui.Element, n int, scroll *ui.ScrollState) {
	type shown struct {
		n     int
		w     float32
		drawn bool
	}
	last := ui.Local(view, "shown", func() shown { return shown{n: -1} })
	v, r := view.LayoutBounds(), seg.LayoutBounds()
	if last.n == n && last.w == v.W && last.drawn {
		return
	}
	if last.n != n || last.w != v.W {
		*last = shown{n: n, w: v.W}
		c.AnimationFrame()
		return
	}
	if v.W == 0 || r.W == 0 {
		c.AnimationFrame()
		return
	}
	last.drawn = true
	// The container keeps X within the content, where an end has no fade.
	if d := r.X + r.W - (v.X + v.W - stripFade); d > 0 {
		scroll.X += d
		c.AnimationFrame()
	} else if d := v.X + stripFade - r.X; d > 0 && scroll.X > 0 {
		scroll.X = max(0, scroll.X-d)
		c.AnimationFrame()
	}
}

// segmentLook is the height, corners and track color of a phone's
// segmented controls.
func segmentLook(c *ui.Context) (h, outerR, innerR float32, trackBg ui.Color) {
	t := c.Theme()
	if Material() {
		return 40, 20, 17, t.Surface
	}
	return 38, 10, 8, t.TextMuted.Alpha(0.12)
}

// segmentTrack is the frame a segmented control's segments sit in.
func segmentTrack(c *ui.Context, key string) ui.Element {
	t := c.Theme()
	h, outerR, _, trackBg := segmentLook(c)
	box := ui.Row(c.Key(key)).FillWidth().Height(h).Radius(outerR).Background(trackBg).AlignItems(ui.Stretch).Role(ui.RoleTabList)
	if Material() {
		alpha := float32(0.55)
		if t.Dark {
			alpha = 0.8
		}
		box.MinWidth(0).Clip().Border(1, t.Border.Alpha(alpha))
	}
	return box
}

// segment is one segment of a segmented control, chosen when n is *i. A tap
// chooses it and marks box changed.
func segment(c *ui.Context, box ui.Element, n int, i *int, label string) ui.Element {
	t := c.Theme()
	material := Material()
	_, _, innerR, _ := segmentLook(c)
	on := n == *i
	seg := ui.ButtonBase(c.Key(n)).Radius(innerR).Center().Role(ui.RoleTab).Label(label).Selected(on).Cursor(ui.CursorPointer)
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
		txt := ui.Text(c, label).FontSize(14).TextColor(col).SingleLine()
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
	return seg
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
	btn := ui.ButtonBase(c.Key("m3pri:"+label)).FillWidth().MinWidth(0).MinHeight(48).PaddingX(16).Radius(14).Center().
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
	btn := ui.ButtonBase(c.Key("m3tonal:"+label)).FillWidth().MinWidth(0).MinHeight(48).PaddingX(16).Radius(14).Center().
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
