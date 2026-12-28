package env

// Banners (DESIGN.md §5.2, specs/notifications §5): what a page says about its
// own state, on the *Soft ground of its level, with no border and no shadow.

import "github.com/egoist/mygo/ui"

// stackedScale is the text scale from which buttons go one above another, and
// stackedHeight the least they are high then.
const (
	stackedScale  = 1.5
	stackedHeight = 56
)

// stacks reports whether the text is so large that buttons go one above
// another.
func stacks(c *ui.Context) bool { return TextScale(c) >= stackedScale }

// bannerDepth is how many banners' buttons what is being built is in.
func bannerDepth(c *ui.Context) *int {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() int { return 0 })
}

// inBanner reports whether what is being built is among a banner's buttons.
func inBanner(c *ui.Context) bool { return *bannerDepth(c) > 0 }

// Banner draws an inline message of one text; NoteBanner is as it and has a
// title.
func Banner(c *ui.Context, kind, msg string, actions func()) ui.Element {
	return NoteBanner(c, kind, "", msg, actions)
}

// NoteBanner draws an inline message, a title and what explains it, which may
// be all there is; kind is "info", "warn" or "error", and
// actions, when not nil, builds two buttons at most, the main one last. On a
// computer and a tablet, and on a phone held sideways, they are at the end of
// the message's line; on an upright phone they are under it, at its end; with
// text one and a half times as large or more they go one above another, the
// main one on top. One that comes and goes while its page stays is built by
// NoteBannerSlot.
func NoteBanner(c *ui.Context, kind, title, detail string, actions func()) ui.Element {
	if title == "" || detail == "" { // one text is a title of its own, not a strong one
		title, detail = "", title+detail
	}
	tone, level := ToneOf(c, "accent"), "info"
	switch kind {
	case "warn":
		tone, level = ToneOf(c, "orange"), "todo"
	case "error":
		tone, level = ToneOf(c, "red"), "fail"
	}
	s, form := Sizes(c), FormOf(c)
	w, h := c.Size()
	stack := stacks(c)
	below := stack || form == FormPhone && h >= w

	var b ui.Element
	if below {
		b = ui.Column(c).Gap(NoteActionGap)
	} else {
		b = ui.Row(c).Gap(NoteGap).GapY(NoteActionGap).Wrap().Justify(ui.End).AlignItems(ui.Center)
	}
	b.Padding(s.NotePad).Radius(s.CardRadius).Background(tone.Soft).Shrink(0).Role(ui.RoleStatus)
	message := func() {
		size, _ := TextStyle(c, TextBody)
		// The icon stays with the first line.
		ui.Box(c).AlignSelf(ui.Start).Margin(max(0, (size*noteTitleLine-s.Icon)/2), 0, 0, 0).TextColor(tone.Text).Shrink(0).
			Children(func() { ui.Icon(c, LevelSVG(level, s.Icon, true)).Size(s.Icon, s.Icon) })
		if title != "" {
			NoteText(c, NoteWords{Title: title, Detail: detail})
			return
		}
		Text(c, TextBody, detail).Grow(1).Shrink(1).MinWidth(0)
	}
	buttons := func() {
		row := ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Wrap().Shrink(0).MaxWidthPercent(100)
		if stack {
			row = ui.Column(c).Gap(8).AlignItems(ui.Stretch).Shrink(0).Reverse()
		}
		row.Children(func() {
			depth := bannerDepth(c)
			*depth++
			defer func() { *depth-- }()
			actions()
		})
	}
	return b.Children(func() {
		if below {
			ui.Row(c).Gap(NoteGap).AlignItems(ui.Start).Children(message)
		} else {
			// Too narrow for both, the buttons go to a line of their own.
			ui.Row(c).Gap(NoteGap).AlignItems(ui.Center).Grow(1).Shrink(1).Basis(bannerText).MinWidth(0).Children(message)
		}
		if actions != nil {
			buttons()
		}
	})
}

// bannerText is the least a banner's message keeps beside its buttons.
const bannerText = 220

// BannerPlace is where a BannerSlot lies: Gap is that of the column it is in,
// which it takes back while it has no height, and the others are the room
// around the banner within it.
type BannerPlace struct{ Gap, Top, Side, Bottom float32 }

// slotSaid is what a slot showed last, which it keeps while it closes.
type slotSaid struct {
	place   BannerPlace
	content func()
}

// BannerSlot holds the place of a banner that comes and goes. Build it in
// every frame, whether show or not, with a key of its own (c.Key): as show
// changes it opens its height, with what lies under it moving along, and fades
// in, or closes with what it said last; where the system asks for less motion
// it only fades. A banner that is there as its page is first built is just
// there. One that closes with the keyboard focus in it keeps its place in the
// order of Tab, which goes on with the control after it.
func BannerSlot(c *ui.Context, show bool, place BannerPlace, kind, msg string, actions func()) {
	NoteBannerSlot(c, show, place, kind, "", msg, actions)
}

// NoteBannerSlot is a BannerSlot for a NoteBanner.
func NoteBannerSlot(c *ui.Context, show bool, place BannerPlace, kind, title, detail string, actions func()) {
	Slot(c, show, place, func() { NoteBanner(c, kind, title, detail, actions) })
}

// Slot is a BannerSlot for something else that comes and goes, which content
// builds.
func Slot(c *ui.Context, show bool, place BannerPlace, content func()) {
	slot := ui.Column(c).Shrink(0)
	said := ui.Local(slot, "said", func() slotSaid { return slotSaid{} })
	if show {
		*said = slotSaid{place, content}
	}
	to := float32(0)
	if show {
		to = 1
	}
	motion := ui.Animation{Duration: MotionBanner.Duration, Ease: ui.EaseOut}
	still := c.Preferences().ReduceMotion
	motion.NonMotion = true
	fade := slot.AnimateTo("fade", to, motion)
	motion.NonMotion = false
	tall := to
	if still && fade > 0 {
		tall = 1 // at once as it comes, and until it has faded as it goes
	}
	open := slot.AnimateTo("open", tall, motion)
	at := said.place
	// The focus rests on the slot itself, no stop of Tab's: what is after it
	// is built later, by whoever has the page.
	rests := slot.FocusWithin() && (!show || slot.Focused())
	if rests {
		slot.TabStop(false).FocusRing(false)
		if !show {
			slot.Focus(ui.FocusOptions{PreventScroll: true})
		}
	}
	if !show && open <= 0 && fade <= 0 {
		if rests {
			slot.Height(0).Margin(0, 0, -at.Gap, 0)
		} else {
			slot.Hidden(true)
		}
		return
	}
	slot.Opacity(fade)
	if open < 1 {
		slot.Clip().Margin(0, 0, -at.Gap*(1-open), 0)
	}
	slot.Children(func() {
		inner := ui.Column(c).Shrink(0).Padding(at.Top, at.Side, at.Bottom, at.Side).IgnoreInput(!show)
		if open < 1 {
			// As high as the content was laid out, so far; its first frame
			// does not know yet.
			slot.Height(open * inner.LayoutBounds().H)
		}
		inner.Children(said.content)
	})
}
