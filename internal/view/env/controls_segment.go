package env

import (
	"iter"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	segmentInset = 3  // between a segmented control's edge and its slider
	segmentPad   = 14 // a segment's padding on the left and right
)

// segmentMotion is the slider of a segmented control on its way to the
// segment chosen. Its places are from the control's left.
type segmentMotion struct {
	sel      int
	from, to span // to as painted last
	way      glide
	// room is what the segments had to share in the last frame, if that is
	// less than their texts take, which is need; else 0.
	room, need float32
	// scroll is where one stands that scrolls for want of room.
	scroll ui.ScrollState
	chosen ui.Handle // the segment chosen
}

type span struct{ x, w float32 }

// share notes that the control is w wide, and reports whether that changes room.
func (m *segmentMotion) share(w float32) bool {
	room := max(w-2*segmentInset, 1)
	if room > m.need-0.5 {
		room = 0
	}
	was := m.room
	m.room = room
	return room != was
}

func (m *segmentMotion) mid(v float32) span {
	return span{lerp(m.from.x, m.to.x, v), lerp(m.from.w, m.to.w, v)}
}

// segmentWidths returns the least width of each item's segment, as wide as its
// text needs, and what they need together. In a room less than that (0 is
// enough) the longest are cut to one width, though enlarged ones, which wrap
// there, never to less than their longest word: ok is false where that is
// more than the room.
func segmentWidths(c *ui.Context, items []string, room float32) (least []float32, need float32, ok bool) {
	size, weight := TextStyle(c, TextSegment)
	width := func(s string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return w + 2*segmentPad
	}
	words, wordsNeed := make([]float32, len(items)), float32(0)
	for i, item := range items {
		w := width(item)
		least = append(least, w)
		need += w
		if TextScale(c) > 1 {
			for _, word := range strings.Fields(item) {
				words[i] = max(words[i], width(word))
			}
			wordsNeed += words[i]
		}
	}
	if room == 0 || wordsNeed > room {
		return least, need, room == 0
	}
	// The widest that all of them have room at.
	share, over := float32(0), room
	for range 20 {
		mid, sum := (share+over)/2, float32(0)
		for i, w := range least {
			sum += max(words[i], min(w, mid))
		}
		if sum > room {
			over = mid
		} else {
			share = mid
		}
	}
	for i, w := range least {
		least[i] = max(words[i], min(w, share))
	}
	return least, need, true
}

// SegmentWidth is how wide a Segment is that shows each of items on one line.
func SegmentWidth(c *ui.Context, items []string) float32 {
	_, need, _ := segmentWidths(c, items, 0)
	return need + 2*segmentInset
}

// clearEnds widens the outermost of a Segment's segments, least wide, that
// scroll in a view so wide. With one end at the view's edge, the segment cut off
// at the other may show less of itself than a finger needs (TouchSize): then the
// outermost grows by what shows, which pushes it out, under the chevron. It grows
// no wider than fits in the view with the slider's margins; the rest is the room
// to leave after the first and before the last.
func clearEnds(least []float32, view float32) (afterFirst, beforeLast float32) {
	most := view - 2*segmentInset - 2 // positions round
	first, last := sliver(slices.Values(least), view), sliver(backward(least), view)
	widen := func(w *float32, by float32) (rest float32) {
		grow := min(by, max(0, most-*w))
		*w += grow
		return by - grow
	}
	return widen(&least[0], first), widen(&least[len(least)-1], last)
}

// sliver is a little more than what shows, where that is less than TouchSize,
// of the segment that a view so wide cuts off, the first of widths at its edge.
func sliver(widths iter.Seq[float32], view float32) float32 {
	left := view - segmentInset
	for w := range widths {
		if w > left {
			if left < TouchSize {
				return max(left, 0) + 1 // positions round
			}
			return 0
		}
		left -= w
	}
	return 0
}

func backward(widths []float32) iter.Seq[float32] {
	return func(yield func(float32) bool) {
		for _, w := range slices.Backward(widths) {
			if !yield(w) {
				return
			}
		}
	}
}

// Segment is a segmented control showing items, of which sel is chosen: a
// slider moves to it. onPick gets another one the user chose, by a click or
// with the arrows; the slider goes once the next build's sel says so. Name
// it with Label. It is as wide as its items, or as FillWidth says, which
// they then share equally, but for one whose text needs more. Where there is
// no room for all their texts, the longest are cut; enlarged, they wrap, and
// where even their words have no room, it scrolls sideways as a SegmentStrip.
func Segment(c *ui.Context, items []string, sel int, onPick func(int)) ui.Element {
	return segments(c, items, items, sel, onPick, nil)
}

// SegmentStrip is a Segment as wide as what it is in that cuts and wraps
// nothing: it scrolls sideways where its items do not fit. A newly chosen one
// (or any, once the width changes) is scrolled into view; the finger may
// scroll it away afterwards. A side with more to scroll to fades into the
// track under a small chevron. Changed reports a new choice in *i.
func SegmentStrip(c *ui.Context, key string, i *int, scroll *ui.ScrollState, labels ...string) ui.Element {
	return NamedSegmentStrip(c, key, i, scroll, labels, labels)
}

// NamedSegment is a Segment whose items are short for names, which screen
// readers say.
func NamedSegment(c *ui.Context, items, names []string, sel int, onPick func(int)) ui.Element {
	return segments(c, items, names, sel, onPick, nil)
}

// NamedSegmentStrip is a SegmentStrip whose labels are short for names, which
// screen readers say.
func NamedSegmentStrip(c *ui.Context, key string, i *int, scroll *ui.ScrollState, labels, names []string) ui.Element {
	return segments(c.Key("segstrip:"+key), labels, names, *i, func(n int) { *i = n }, scroll).FillWidth()
}

// segments is NamedSegment, or, with a scroll, NamedSegmentStrip.
func segments(c *ui.Context, items, names []string, sel int, onPick func(int), scroll *ui.ScrollState) ui.Element {
	k, s := Tokens(c), Sizes(c)
	picked := sel
	parts := ui.SegmentedBase(c, &picked, len(items))
	ground := Groove(c)
	// A light sunk block's fields are white, as the slider is: its slot is a
	// page's. With increased contrast both have an outline.
	if inSunk(c) && !c.Theme().Dark && k.OutlineWidth == 0 {
		ground = k.Track
	}
	track := parts.Track.Radius(RadiusFull).Background(ground).AlignItems(ui.Stretch).
		Shrink(1).MinWidth(0).MaxWidthPercent(100)
	if k.OutlineWidth > 0 {
		track.Border(k.OutlineWidth, k.Outline)
	}
	m := ui.Local(track, "slider", func() segmentMotion { return segmentMotion{sel: sel} })
	if m.sel != sel {
		v, _ := m.way.at(c.Now(), MotionSegment)
		m.from, m.sel = m.mid(v), sel
		if m.to.w > 0 { // painted before
			m.way.set(c)
		}
	}
	if w := track.LayoutBounds().W; w > 0 && m.need > 0 && m.room == 0 {
		// Out of sight it is laid out, not painted. Were it to become a strip
		// only once the focus brings it into sight, the focus would be lost.
		if _, _, fits := segmentWidths(c, items, max(w-2*segmentInset, 1)); !fits {
			m.share(w)
		}
	}
	room := m.room
	if scroll != nil {
		room = 0 // each as wide as it needs
	}
	least, need, fits := segmentWidths(c, items, room)
	m.need = need
	strip := scroll != nil || !fits
	pads, sizes := make([]float32, len(items)), make([]float32, len(items)) // sizes: of the text, if not the usual one
	for i, item := range items {
		pads[i] = segmentPad
		if over := least[i] - m.room; strip && m.room > 0 && over > 0 { // as wide as the control
			pads[i] = max(pads[i]-over/2, segmentPad/2)
			least[i] -= 2 * (segmentPad - pads[i])
			if least[i] > m.room { // enlarged, its text is as much smaller as that needs
				size, weight := TextStyle(c, TextSegment)
				sizes[i] = FitText(c, size, weight, m.room-2*pads[i], item)
				w, _ := c.MeasureText(0, ui.Span{Text: item, Size: sizes[i], Weight: weight})
				least[i] = w + 2*pads[i]
			}
		}
	}
	edge := float32(stripFade)
	var afterFirst, beforeLast float32
	if scroll == nil {
		scroll, edge = &m.scroll, max(edge, TouchSize)
		if strip && m.room > 0 {
			afterFirst, beforeLast = clearEnds(least, m.room+2*segmentInset)
			edge += max(afterFirst, beforeLast) // what shows beyond that room is enough, too
		}
	}

	var chosen ui.Element
	build := func() {
		for i, item := range items {
			if i == len(items)-1 && beforeLast > 0 {
				ui.Box(c).Width(beforeLast).Shrink(0)
			}
			seg := parts.Segment(i).MinHeight(s.Control).Padding(4, pads[i]).Grow(1).Shrink(1).MinWidth(least[i]).
				Radius(RadiusFull).FocusRingOffset(-segmentInset).Cursor(ui.CursorPointer)
			if names[i] != item {
				seg.Label(names[i])
			}
			fg := k.Muted
			if i == sel {
				chosen, fg = seg, k.Text
			}
			seg.Children(func() {
				text := Text(c, TextSegment, item)
				if strip {
					text.SingleLine()
				}
				if sizes[i] > 0 {
					text.FontSize(sizes[i])
				}
				OneLine(c, text).Shrink(1).MinWidth(0).TextAlign(ui.Center).TextColor(fg)
			})
			if i == 0 && afterFirst > 0 {
				ui.Box(c).Width(afterFirst).Shrink(0)
			}
		}
	}
	slider := func(p *ui.Painter, r ui.Rect) {
		if sel < 0 || sel >= len(items) {
			return
		}
		// What is leaving, as a dialog closing, is drawn after it was built.
		if chosen.Valid() {
			b := chosen.LayoutBounds()
			m.to = span{b.X - r.X, b.W}
		}
		at := m.mid(m.way.paint(p, MotionSegment))
		// An overshoot stays inside the control.
		x0, x1 := max(at.x, 1), min(at.x+at.w, r.W-1)
		thumb := ui.Rect{X: r.X + x0, Y: r.Y + segmentInset, W: x1 - x0, H: r.H - 2*segmentInset}
		for _, sh := range k.shadows[ElevButton] {
			if !sh.inset {
				sh.paint(p, thumb, thumb.H/2)
			}
		}
		p.Fill(thumb, k.Thumb, thumb.H/2)
		if k.OutlineWidth > 0 {
			p.Stroke(thumb, k.Outline, thumb.H/2, k.OutlineWidth)
		}
	}
	if strip {
		track.Children(func() {
			view := ui.ScrollHorizontal(c.Key("scroll")).Scrollbars(false).Grow(1).MinWidth(0).Radius(RadiusFull)
			left, right := fadeStrip(c, view, scroll)
			HorizontalWheel(view, scroll).Children(func() {
				ui.Row(c).Shrink(0).MinWidthPercent(100).PaddingX(segmentInset).AlignItems(ui.Stretch).Children(build).Draw(slider)
			})
			if chosen.Valid() {
				revealSegment(c, view, chosen, sel, scroll, edge)
			}
			if left {
				stripArrow(c, "left", chevronLeft).Left(stripArrowSide)
			}
			if right {
				stripArrow(c, "right", chevronRight).Right(stripArrowSide)
			}
		})
	} else {
		track.PaddingX(segmentInset).Children(build)
	}
	chosen.Bind(&m.chosen)
	track.Draw(func(p *ui.Painter, r ui.Rect) {
		if m.share(r.W) {
			c.Invalidate() // fit the segments to it
		}
		if !strip {
			slider(p, r)
		}
	})
	if track.Changed() && picked != sel {
		Haptic(HapticSelect)
		if onPick != nil {
			onPick(picked)
		}
	}
	return track
}

// FocusSegment gives the focus to the chosen segment of seg, a Segment just
// built: what had it is gone.
func FocusSegment(c *ui.Context, seg ui.Element) {
	m := ui.Local(seg, "slider", func() segmentMotion { return segmentMotion{} })
	if chosen := c.Resolve(m.chosen); chosen.Valid() {
		chosen.Focus()
	}
}

// stripFade is how wide a strip's fading edge is, the chevron's room
// included; stripArrowSize is the chevron's, stripArrowSide in from the
// track's end, and no label shows through it.
const (
	stripFade      = 36
	stripArrowSize = 12
	stripArrowSide = 4
)

var (
	chevronLeft  = dialogSVG(`<path d="M10 3.5L5.5 8 10 12.5"/>`)
	chevronRight = dialogSVG(`<path d="M6 3.5L10.5 8 6 12.5"/>`)
)

// fadeStrip fades a side of a strip that has more to scroll to, and reports
// which sides do. A mask on the content shows the track's own color through,
// and leaves the taps alone. It hides the chevron's room and fades in from there.
func fadeStrip(c *ui.Context, view ui.Element, scroll *ui.ScrollState) (left, right bool) {
	w := view.LayoutBounds().W
	left, right = scroll.X > 0.5, scroll.X < scroll.MaxX-0.5
	if w <= 0 || !left && !right {
		return false, false
	}
	full := Tokens(c).Text // any opaque color
	from, to := full, full
	if left {
		from = ui.Transparent
	}
	if right {
		to = ui.Transparent
	}
	f := min(stripFade/w, 0.5)
	a := min((stripArrowSide+stripArrowSize)/w, f)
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
		IgnoreInput(true).AccessHidden(true).TextColor(Tokens(c).Muted)
	a.Children(func() { ui.Icon(c, icon).Size(stripArrowSize, stripArrowSize).Shrink(0) })
	return a
}

// revealSegment scrolls a strip sideways to show its chosen segment clear of
// the fading edges, or as far from them as edge says, once for each choice and each width of the strip.
// ScrollIntoView would also scroll the page around the strip. It reads the
// previous frame's boxes, so it waits for a frame that drew the segment as
// chosen.
func revealSegment(c *ui.Context, view, seg ui.Element, n int, scroll *ui.ScrollState, edge float32) {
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
	// One about as wide as it shows its start.
	if d := min(r.X+r.W-(v.X+v.W-edge), r.X-v.X-segmentInset); d > 0 {
		scroll.X += d
		c.AnimationFrame()
	} else if d := v.X + edge - r.X; d > 0 && scroll.X > 0 {
		scroll.X = max(0, scroll.X-d)
		c.AnimationFrame()
	}
}
