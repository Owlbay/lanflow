package env

// What a transient notification is made of (specs/notifications §3, §5): its
// ground, the icon of its level, its × and its buttons. The shell puts them
// together (shell_toast.go).

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// noteDepth is how many notifications what is being built is in.
func noteDepth(c *ui.Context) *int {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() int { return 0 })
}

// inNote reports whether what is being built is in a notification.
func inNote(c *ui.Context) bool { return *noteDepth(c) > 0 }

// noteKeyed is whether a control of the notifications has shown the keyboard's
// focus since NoteKeyed.
func noteKeyed(c *ui.Context) *bool {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() bool { return false })
}

// NoteKeyed reports whether one of the notifications' controls has the focus of
// one who uses the keyboard or a screen reader. A finger or the mouse leaves the
// focus on what it pressed, too, which tells nothing of where the user is. Ask
// once in every build, after the notifications.
func NoteKeyed(c *ui.Context) bool {
	k := noteKeyed(c)
	was := *k
	*k = false
	return was
}

// noteControl notes for NoteKeyed whether el has the focus.
func noteControl(c *ui.Context, el ui.Element) ui.Element {
	if el.FocusVisible() {
		*noteKeyed(c) = true
	}
	if FormOf(c) != FormDesktop {
		el.KeepFocus() // the keyboard's going would move it from under the finger
	}
	return el
}

// NoteButton is a button in a notification.
func NoteButton(c *ui.Context, b Btn) ui.Element { return noteControl(c, Button(c, b)) }

// NoteStacks reports whether the text is so large that a notification's
// buttons go one above another, each as wide as it is.
func NoteStacks(c *ui.Context) bool { return stacks(c) }

// DialogShows reports whether a dialog or a sheet is open. Ask after the
// dialogs were built.
func DialogShows(c *ui.Context) bool { return lastPanel(c).Valid() }

// NoteGround makes el, with corners of radius, a notification's ground: its
// color, its shadow and what is around it. The shadow leaves out bar, when
// that shows, a phone's bar of tabs with corners of barRadius, and what is
// under it: the bar looks as it does without the notification.
func NoteGround(c *ui.Context, el ui.Element, radius float32, bar ui.Element, barRadius float32, fn func()) ui.Element {
	k := Tokens(c)
	el.Radius(radius).Background(k.Float).TextColor(k.Text)
	switch {
	case k.OutlineWidth > 0:
		el.Border(k.OutlineWidth, k.Outline)
	case k.popupLine.A > 0:
		el.Border(1, k.popupLine)
	}
	shadows := k.shadows[ElevPopup]
	if !bar.Valid() {
		for _, s := range shadows {
			el.Shadow(0, s.y, s.blur, 0, s.color)
		}
	} else {
		el.Draw(func(p *ui.Painter, r ui.Rect) {
			if !el.Valid() || !bar.Valid() {
				return
			}
			// Where the bar is in what el is drawn in, which moves with it.
			at, still, drawn := bar.Bounds(), el.LayoutBounds(), el.Bounds()
			at.X -= drawn.X - still.X
			at.Y -= drawn.Y - still.Y
			paint := func() {
				for _, s := range shadows {
					s.paint(p, r, min(radius, r.H/2))
				}
			}
			const far = 400 // further than any shadow
			wide := ui.Rect{X: r.X - far, W: r.W + 2*far}
			above := wide
			above.Y, above.H = r.Y-far, at.Y-(r.Y-far)
			p.Clip(above, 0, paint)
			if barRadius <= 0 {
				return // it takes the window's whole width
			}
			var around ui.Path
			around.FillRule(ui.EvenOdd)
			addRound(&around, ui.Rect{X: wide.X, Y: at.Y, W: wide.W, H: at.H}, 0)
			addRound(&around, at, min(barRadius, at.H/2))
			p.ClipPath(&around, paint)
			below := wide
			below.Y, below.H = at.Y+at.H, far
			p.Clip(below, 0, paint)
		})
	}
	return el.Children(func() {
		depth := noteDepth(c)
		*depth++
		defer func() { *depth-- }()
		fn()
	})
}

// addRound adds r with corners of radius to path.
func addRound(path *ui.Path, r ui.Rect, radius float32) {
	const k = 0.5523 // of a quarter circle
	x0, y0, x1, y1, q := r.X, r.Y, r.X+r.W, r.Y+r.H, radius*(1-k)
	path.MoveTo(x0+radius, y0)
	path.LineTo(x1-radius, y0)
	path.CubeTo(x1-q, y0, x1, y0+q, x1, y0+radius)
	path.LineTo(x1, y1-radius)
	path.CubeTo(x1, y1-q, x1-q, y1, x1-radius, y1)
	path.LineTo(x0+radius, y1)
	path.CubeTo(x0+q, y1, x0, y1-q, x0, y1-radius)
	path.LineTo(x0, y0+radius)
	path.CubeTo(x0, y0+q, x0+q, y0, x0+radius, y0)
	path.Close()
}

// NoteBehind is the edge of the cards under the one that shows, over whose
// top it reaches by NotePeek. Build it before the card, in what holds both.
func NoteBehind(c *ui.Context) ui.Element {
	k, s := Tokens(c), Sizes(c)
	el := ui.Box(c).Absolute().Left(12).Right(12).Top(0).Height(2 * s.CardRadius).AccessHidden(true).ZIndex(-1).
		Radius(s.CardRadius).Background(k.FloatBehind)
	if k.OutlineWidth > 0 {
		return el.Border(k.OutlineWidth, k.Outline)
	}
	return el.Border(1, k.Line)
}

// NotePeek is how much of NoteBehind shows.
const NotePeek = 6

// NoteWords are the texts of a notification or a banner: a title and what
// explains it, with the lines each has at most, 0 for as many as it takes.
type NoteWords struct {
	Title, Detail           string
	Count                   int // of the times it was told, said from two on
	TitleLines, DetailLines int
}

// The lines of the texts are as high as these times their size.
const (
	noteTitleLine  = 1.4
	noteDetailLine = 1.45
)

// NoteText builds w and reports, by what was laid out last, whether anything
// of it was cut, and whether of its title. That is cut in the middle: a node's
// number is at its end.
func NoteText(c *ui.Context, w NoteWords) (cut, cutTitle bool) {
	k := Tokens(c)
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(NoteTitleGap).Children(func() {
		spans := []ui.Span{{Text: Shown(w.Title)}}
		if w.Count > 1 {
			spans = append(spans, ui.Span{Text: " ×" + strconv.Itoa(w.Count), Weight: 400, Color: k.Muted})
		}
		size, weight := TextStyle(c, TextBodyStrong)
		title := ui.RichText(c, spans...).FontSize(size).FontWeight(weight).LineHeight(noteTitleLine)
		if w.TitleLines > 0 {
			title.MaxLines(w.TitleLines).TruncateMiddle()
			cutTitle = title.Truncated()
		}
		cut = cutTitle
		if w.Detail == "" {
			return
		}
		detail := Text(c, TextCaption, w.Detail).TextColor(k.Muted).LineHeight(noteDetailLine)
		if w.DetailLines > 0 {
			detail.MaxLines(w.DetailLines)
			cut = cut || detail.Truncated()
		}
	})
	return cut, cutTitle
}

// NoteTitleTop is how far below the top of a sign so high a title starts for
// its first line to be beside the sign's middle.
func NoteTitleTop(c *ui.Context, sign float32) float32 {
	size, _ := TextStyle(c, TextBodyStrong)
	return (sign - size*noteTitleLine) / 2
}

// LevelWord is what a level is called, for screen readers.
func LevelWord(l Level) string {
	switch l {
	case News:
		return i18n.T("消息")
	case Attention:
		return i18n.T("失败")
	case Todo, Ask:
		return i18n.T("需要处理")
	case Doing:
		return i18n.T("进行中")
	}
	return i18n.T("完成")
}

// levelTile is how large the round ground of a notification's icon is, and
// the icon on it.
func levelTile(c *ui.Context) (tile, icon float32) {
	s := Sizes(c)
	if stacks(c) {
		return s.LevelTile * 1.25, s.LevelIcon * 1.25
	}
	return s.LevelTile, s.LevelIcon
}

// LevelTileSize is how large LevelBadge is.
func LevelTileSize(c *ui.Context) float32 {
	tile, _ := levelTile(c)
	return tile
}

// Countdown is the time that is left of a notification, for LevelBadge.
type Countdown struct {
	Left, All time.Duration // Left as of the frame being built; All is 0 for none
	Runs      func() bool   // asked as it is drawn
}

// LevelBadge is the icon of a notification's level, on its round ground.
// Around it goes what is left of the time of a Deleted or an Ask, or, for
// Doing, a ring that turns; where the system asks for less motion the ring
// stands still, and the time left is a number of seconds in the icon's place.
func LevelBadge(c *ui.Context, l Level, count Countdown) ui.Element {
	k := Tokens(c)
	tile, size := levelTile(c)
	tone, shape := Tone{}, ""
	switch l {
	case Done:
		tone, shape = ToneOf(c, "green"), "done"
	case News, Ask:
		tone, shape = ToneOf(c, "accent"), "info"
	case Todo:
		tone, shape = ToneOf(c, "orange"), "todo"
	case Attention:
		tone, shape = ToneOf(c, "red"), "fail"
	}
	el := ui.Box(c).Size(tile, tile).Shrink(0).Center().Radius(RadiusFull)
	if l == Deleted {
		el.AccessHidden(true) // its title says so
	} else {
		el.Role(ui.RoleImage).Label(LevelWord(l))
	}
	if shape != "" {
		el.Background(tone.Soft).TextColor(tone.Text)
	} else {
		el.TextColor(k.Nav)
	}
	still := c.Preferences().ReduceMotion
	now := c.Now()
	if l == Doing || count.All > 0 && !still {
		ring := k.Ring
		if l == Deleted {
			ring = k.Muted
		}
		el.Draw(func(p *ui.Painter, r ui.Rect) {
			w := r.W * 2.2 / 36 // of the icon's own drawing
			x, y, d := r.X+r.W/2, r.Y+r.H/2, r.W/2-w/2
			paintArc(p, x, y, d, w, 0, 1, k.FloatLine)
			if l == Doing {
				paintArc(p, x, y, d, w, phase(p, spinTurn), 0.28, ring)
				return
			}
			left := count.Left
			if count.Runs() {
				left -= p.Now().Sub(now)
				p.After(idleFrame)
			}
			paintArc(p, x, y, d, w, 0, float32(max(0, left))/float32(count.All), ring)
		})
	}
	return el.Children(func() {
		switch {
		case count.All > 0 && still:
			Text(c, TextCaption, strconv.Itoa(int(math.Ceil(max(0, count.Left).Seconds())))).AccessHidden(true)
		case shape != "":
			ui.Icon(c, LevelSVG(shape, size, false)).Size(size, size)
		case l == Deleted:
			ui.Icon(c, Icon("trash")).Size(size, size)
		}
	})
}

// paintArc draws a part of the circle of radius r around (x, y): from the
// share from of a turn, 0 at the top, share turn onwards, clockwise.
func paintArc(p *ui.Painter, x, y, r, w, from, turn float32, col ui.Color) {
	if turn <= 0 {
		return
	}
	steps := max(2, int(64*turn))
	var path ui.Path
	for i := range steps + 1 {
		sin, cos := math.Sincos(2 * math.Pi * float64(from+turn*float32(i)/float32(steps)))
		px, py := x+r*float32(sin), y-r*float32(cos)
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	p.StrokePath(&path, w, col)
}

// NoteCloser is a notification's ×. It is touched in a larger area than it
// looks, which reaches into the room around it.
func NoteCloser(c *ui.Context, onClick func()) ui.Element {
	k, s := Tokens(c), Sizes(c)
	look, hit := s.NoteClose, s.Control
	if FormOf(c) == FormDesktop {
		hit = look
	}
	out := (hit - look) / 2
	el := ui.ButtonBase(c).Label(i18n.T("关闭")).Size(hit, hit).Margin(-out, -out-4, -out, -out).Shrink(0).Center().
		Radius(RadiusFull).FocusRingOffset(-out).Cursor(ui.CursorPointer).TextColor(k.Muted).OnClick(onClick)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		if el.Valid() && (el.Hovered() || el.Pressed()) {
			p.Fill(ui.Rect{X: r.X + out, Y: r.Y + out, W: look, H: look}, k.FloatTrack, look/2)
		}
	})
	pressable(c, el)
	return noteControl(c, el).Children(func() { ui.Icon(c, Icon("close")).Size(s.LevelIcon-2, s.LevelIcon-2) })
}

// NoteButtons are a notification's buttons, room wide at most, in a row at
// its end, the main one last. more, when not empty, says what else there is, at
// the row's start, and does onMore. Where all that does not fit in the row, more
// has one above it; where the buttons do not either, and with large text, they
// go one above another, the main one on top.
func NoteButtons(c *ui.Context, room float32, more string, onMore func(), btns ...Btn) ui.Element {
	const gap = 8
	wide := float32(0)
	for _, b := range btns {
		wide += buttonWidth(c, b) + gap
	}
	lead := func() { noteMore(c, more, onMore) }
	if stacks(c) || wide-gap > room {
		return ui.Column(c).Gap(gap).AlignItems(ui.Stretch).Children(func() {
			for i := range btns {
				NoteButton(c, btns[len(btns)-1-i])
			}
			if more != "" {
				ui.Row(c).Justify(ui.Center).Children(lead)
			}
		})
	}
	row := func(first func()) ui.Element {
		return ui.Row(c).Gap(gap).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if first != nil {
				ui.Row(c).Grow(1).Children(first)
			}
			for _, b := range btns {
				NoteButton(c, b).Shrink(0)
			}
		})
	}
	if more == "" {
		return row(nil)
	}
	size, weight := TextStyle(c, TextCaption)
	if w, _ := c.MeasureText(0, ui.Span{Text: more, Size: size, Weight: weight}); len(btns) == 0 || wide+max(w, Sizes(c).Control) <= room {
		return row(lead)
	}
	return ui.Column(c).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Children(lead)
		row(nil)
	})
}

// noteMore is what NoteButtons says besides its buttons.
func noteMore(c *ui.Context, text string, onClick func()) {
	k, s := Tokens(c), Sizes(c)
	if onClick == nil {
		Text(c, TextCaption, text).TextColor(k.Muted)
		return
	}
	noteControl(c, ui.ButtonBase(c.Key("more"))).MinHeight(s.Control).MinWidth(s.Control).Justify(ui.Start).Radius(RadiusFull).Cursor(ui.CursorPointer).TextColor(k.AccentText).
		OnClick(onClick).Children(func() { Text(c, TextCaption, text) })
}

// noteClear is what floats over the end of the page, for NoteOver.
func noteClear(c *ui.Context) *ui.Element {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() ui.Element { return ui.Element{} })
}

// KeepClear has the notifications stay above el, a button over the end of the
// page. Call it in every build that has el.
func KeepClear(c *ui.Context, el ui.Element) ui.Element {
	*noteClear(c) = el
	if el.LayoutBounds().H == 0 {
		c.Invalidate() // for where it is
	}
	return el
}

// NoteOver returns how far above the window's end the notifications end for
// what KeepClear named to be clear of them: room, or further where they would
// be over it and have the room above it. They are high together, start at left
// and are wide, 0 for in the middle of a phone. Call it in every build, after
// the page.
func NoteOver(c *ui.Context, room, high, left, wide float32) float32 {
	const gap = 12
	at := noteClear(c)
	el := *at
	*at = ui.Element{}
	if !el.Valid() || high <= 0 {
		return room
	}
	b := el.LayoutBounds()
	_, window := c.Size()
	top, _, _, _ := c.SafeArea()
	switch over := window - b.Y + gap; {
	case b.H == 0, wide > 0 && (b.X >= left+wide || b.X+b.W <= left):
	case window-room <= b.Y, window-room-high >= b.Y+b.H, window-over-high < top:
	default:
		return over
	}
	return room
}
