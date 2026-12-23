package env

import (
	"slices"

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
	// room is what the segments had to share in the frame painted last, if
	// that is less than their texts take; else 0.
	room float32
}

type span struct{ x, w float32 }

func (m *segmentMotion) mid(v float32) span {
	return span{lerp(m.from.x, m.to.x, v), lerp(m.from.w, m.to.w, v)}
}

// segmentWidths returns the least width of each item's segment, as wide as its
// text needs, and what they need together. In a room less than that (0 is
// enough) the longest are cut to one width.
func segmentWidths(c *ui.Context, items []string, room float32) (least []float32, need float32) {
	size, weight := TextStyle(c, TextSegment)
	for _, item := range items {
		w, _ := c.MeasureText(0, ui.Span{Text: item, Size: size, Weight: weight})
		least = append(least, w+2*segmentPad)
		need += w + 2*segmentPad
	}
	if room == 0 {
		return least, need
	}
	for i, w := range slices.Sorted(slices.Values(least)) {
		if share := room / float32(len(items)-i); w > share {
			for j := range least {
				least[j] = min(least[j], share)
			}
			break
		}
		room -= w
	}
	return least, need
}

// Segment is a segmented control showing items, of which sel is chosen: a
// slider moves to it. onPick gets another one the user chose, by a click or
// with the arrows; the slider goes once the next build's sel says so. Name
// it with Label. It is as wide as its items, or as FillWidth says, which
// they then share equally, but for one whose text needs more. Where there is
// no room for all their texts, the longest are cut, or wrap if enlarged.
func Segment(c *ui.Context, items []string, sel int, onPick func(int)) ui.Element {
	k, s := Tokens(c), Sizes(c)
	picked := sel
	parts := ui.SegmentedBase(c, &picked, len(items))
	track := parts.Track.Radius(RadiusFull).Background(k.Track).PaddingX(segmentInset).AlignItems(ui.Stretch).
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
	least, need := segmentWidths(c, items, m.room)
	var chosen ui.Element
	track.Children(func() {
		for i, item := range items {
			seg := parts.Segment(i).MinHeight(s.Control).Padding(4, segmentPad).Grow(1).Shrink(1).MinWidth(least[i]).
				Radius(RadiusFull).FocusRingOffset(-segmentInset).Cursor(ui.CursorPointer)
			fg := k.Muted
			if i == sel {
				chosen, fg = seg, k.Text
			}
			seg.Children(func() {
				OneLine(c, Text(c, TextSegment, item)).Shrink(1).MinWidth(0).TextAlign(ui.Center).TextColor(fg)
			})
		}
	})
	track.Draw(func(p *ui.Painter, r ui.Rect) {
		room := max(r.W-2*segmentInset, 1)
		if room > need-0.5 {
			room = 0
		}
		if room != m.room {
			m.room = room
			c.Invalidate() // fit the segments to it
		}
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
				p.Shadow(thumb, thumb.H/2, 0, sh.y, sh.blur, 0, sh.color)
			}
		}
		p.Fill(thumb, k.Thumb, thumb.H/2)
		if k.OutlineWidth > 0 {
			p.Stroke(thumb, k.Outline, thumb.H/2, k.OutlineWidth)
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
