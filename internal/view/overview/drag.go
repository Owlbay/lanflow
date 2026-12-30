// Draggable card ordering, desktop top-left 6-dot grip handle, mobile
// handle-less long-press drag with jiggle, smooth transitions, and responsive
// Bento packing for the 概览 page across desktop, tablet, and phone.

package overview

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Stable card identifiers persisted in model.UIState.OverviewOrder.
const (
	cardConnection = "connection"
	cardMode       = "mode"
	cardDown       = "down"
	cardUp         = "up"
	cardProxy      = "proxy"
	cardTUN        = "tun"
	cardSniffer    = "sniffer"
	cardCapture    = "capture"
	cardSplit      = "split"
	cardExits      = "exits"
	cardSub        = "subscription"
	cardConns      = "connections"
	cardMemory     = "memory"
	cardNodes      = "nodes"
	cardToday      = "today"
)

// gripIconSize is the 2×3 6-dot handle icon size in DIPs.
const gripIconSize = 10

// dragSlopCard is the minimum movement in DIPs before a drag starts floating
// visually.
const dragSlopCard = 4

// mobileHoldDelay is how long a touch press stays stationary after pointerDown
// before entering drag-and-jiggle mode (on top of MyGo's ~100ms scroll wait).
const mobileHoldDelay = 280 * time.Millisecond

// cardMatch pairs each card slot across row/band moves during layout
// transitions.
type cardMatch struct{ id string }

// cardPhase returns a deterministic phase offset and wobble period per card so
// adjacent cards jiggle organically out of sync instead of in lockstep.
func cardPhase(id string) (phase float32, period time.Duration) {
	var h uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		h ^= uint32(id[i])
		h *= 16777619
	}
	phase = float32(h%360) * math.Pi / 180
	period = 260*time.Millisecond + time.Duration(h%51)*time.Millisecond
	return phase, period
}

// cardSpec describes one draggable card on the 概览 page.
type cardSpec struct {
	id    string
	title string // accessible label for the desktop drag handle
	span  int    // 1 = small tile, 2 = wide card (4-col desktop / 2-col phone)
	build func() ui.Element
}

// defaultOrderDesktop is the canonical card order on desktop and tablet.
var defaultOrderDesktop = []string{
	cardConnection, cardDown, cardUp,
	cardMode, cardProxy, cardTUN, cardSniffer, cardCapture,
	cardExits, cardSub, cardConns, cardMemory, cardNodes, cardToday,
	cardSplit,
}

// defaultOrderNarrowDesktop is the canonical card order when a desktop or
// tablet window is narrower than wideDesktop/wideTouch.
var defaultOrderNarrowDesktop = []string{
	cardConnection, cardMode, cardProxy, cardTUN, cardSniffer, cardCapture,
	cardExits, cardDown, cardUp, cardSub, cardConns, cardMemory, cardNodes, cardToday,
	cardSplit,
}

// defaultOrderPhone is the canonical card order on a phone.
var defaultOrderPhone = []string{
	cardConnection, cardMode, cardDown, cardUp, cardSplit,
	cardSub, cardConns, cardMemory, cardNodes,
	cardExits, cardToday,
	cardProxy, cardTUN, cardSniffer, cardCapture,
}

// restoreOrder loads the saved overview card order once from UIState.
func (p *Page) restoreOrder() {
	if p.restored {
		return
	}
	p.restored = true
	if p.e.API != nil {
		p.order = slices.Clone(p.e.API.UIState().OverviewOrder)
	}
}

func (p *Page) saveOrder() {
	if p.e.API == nil {
		return
	}
	order := slices.Clone(p.order)
	p.e.SaveUIState("overview", func(u *model.UIState) {
		u.OverviewOrder = order
	})
}

func (p *Page) resetOrder() {
	p.order = nil
	p.saveOrder()
}

func defaultOrder(phone bool) []string {
	if phone {
		return defaultOrderPhone
	}
	return defaultOrderDesktop
}

// effectiveOrder merges saved order with defaults: known saved IDs keep their
// order (deduplicated), and missing default IDs are inserted at their default
// positions relative to remaining cards.
func effectiveOrder(saved, defaults []string) []string {
	valid := make(map[string]bool, len(defaults))
	for _, id := range defaults {
		valid[id] = true
	}
	seen := make(map[string]bool, len(defaults))
	out := make([]string, 0, len(defaults))
	for _, id := range saved {
		if valid[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range defaults {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (p *Page) hasCustomOrder(phone bool) bool {
	p.restoreOrder()
	if len(p.order) == 0 {
		return false
	}
	def := defaultOrder(phone)
	cur := effectiveOrder(p.order, def)
	return !slices.Equal(cur, def)
}

func orderCards(specs []cardSpec, order []string) []cardSpec {
	byID := make(map[string]cardSpec, len(specs))
	for _, s := range specs {
		byID[s.id] = s
	}
	out := make([]cardSpec, 0, len(specs))
	seen := make(map[string]bool, len(specs))
	for _, id := range order {
		if sp, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, sp)
		}
	}
	for _, sp := range specs {
		if !seen[sp.id] {
			out = append(out, sp)
		}
	}
	return out
}

func (p *Page) cardIDs(cards []cardSpec) []string {
	ids := make([]string, len(cards))
	for i, sp := range cards {
		ids[i] = sp.id
	}
	return ids
}

func (p *Page) moveCard(id string, delta int, visible []string) {
	p.restoreOrder()
	idx := slices.Index(visible, id)
	if idx < 0 {
		return
	}
	targetIdx := idx + delta
	if targetIdx < 0 || targetIdx >= len(visible) {
		return
	}
	p.reorderCard(id, visible[targetIdx], visible)
}

func (p *Page) reorderCard(fromID, toID string, visible []string) {
	if fromID == "" || toID == "" || fromID == toID {
		return
	}
	phone := env.PhoneUI && p.e.Phone
	def := p.baseOrder
	if len(def) == 0 {
		def = defaultOrder(phone)
	}
	order := effectiveOrder(p.order, def)
	fromIdx := slices.Index(order, fromID)
	toIdx := slices.Index(order, toID)
	if fromIdx < 0 || toIdx < 0 || fromIdx == toIdx {
		return
	}
	_ = visible
	order = slices.Delete(order, fromIdx, fromIdx+1)
	order = slices.Insert(order, toIdx, fromID)
	if slices.Equal(order, def) {
		p.order = nil
	} else {
		p.order = order
	}
	p.saveOrder()
}

func (p *Page) hitCard(cx, cy float32, visible []string) string {
	for _, id := range visible {
		if id == p.dragging {
			continue
		}
		b, ok := p.cardBoxes[id]
		if !ok || b.W <= 0 || b.H <= 0 {
			continue
		}
		if cx >= b.X && cx <= b.X+b.W && cy >= b.Y && cy <= b.Y+b.H {
			return id
		}
	}
	// Fall back to the nearest card center so dragging into a gap still picks a slot.
	bestID := ""
	bestDist := float64(math.MaxFloat64)
	for _, id := range visible {
		if id == p.dragging {
			continue
		}
		b, ok := p.cardBoxes[id]
		if !ok || b.W <= 0 || b.H <= 0 {
			continue
		}
		dx := float64(cx - (b.X + b.W/2))
		dy := float64(cy - (b.Y + b.H/2))
		d := dx*dx + dy*dy
		if d < bestDist {
			bestDist = d
			bestID = id
		}
	}
	return bestID
}

func (p *Page) currentScrollY() float32 {
	if p.e.PhoneScroll != nil {
		return p.e.PhoneScroll(env.Overview).Y
	}
	return 0
}

func (p *Page) startSettle(c *ui.Context, id string, dx, dy float32) {
	if (dx != 0 || dy != 0) && !c.Instant() && !c.Preferences().ReduceMotion {
		p.settleID = id
		p.settleAt = c.Now()
		p.settleDX = dx
		p.settleDY = dy
		return
	}
	p.settleID = ""
}

func (p *Page) settleOffset(c *ui.Context, id string) (dx, dy float32, settling bool) {
	if p.settleID != id {
		return 0, 0, false
	}
	if c.Instant() || c.Preferences().ReduceMotion {
		p.settleID = ""
		return 0, 0, false
	}
	elapsed := c.Now().Sub(p.settleAt)
	dur := env.MotionSegment.Duration
	if elapsed >= dur || dur <= 0 {
		p.settleID = ""
		return 0, 0, false
	}
	t := max(0, min(1, float32(elapsed)/float32(dur)))
	u := t
	if env.MotionSegment.Ease != nil {
		u = env.MotionSegment.Ease(t)
	}
	return p.settleDX * (1 - u), p.settleDY * (1 - u), true
}

func (p *Page) resetDrag() {
	p.dragging = ""
	p.dragTarget = ""
	p.dragMoved = false
	p.dragCaptured = false
	p.dragDX = 0
	p.dragDY = 0
	p.holdID = ""
}

func (p *Page) clickSuppressed(c *ui.Context, id string) bool {
	if p.suppressClickID != id {
		return false
	}
	if c.Now().Sub(p.suppressClickAt) > 200*time.Millisecond {
		p.suppressClickID = ""
		return false
	}
	p.suppressClickID = ""
	return true
}

// syncOrderTransition disables layout transitions for one frame when text
// scale or desktop/narrow breakpoint changes, so responsive reflow snaps
// immediately while card reordering always animates smoothly.
func (p *Page) syncOrderTransition(c *ui.Context, wide bool) {
	scale := env.TextScale(c)
	if p.lastTextScale == 0 || scale != p.lastTextScale || wide != p.lastWide {
		p.lastTextScale = scale
		p.lastWide = wide
		p.skipOrderAnim = true
		return
	}
	p.skipOrderAnim = false
}

func (p *Page) elevatedZ(cards ...cardSpec) int {
	for _, sp := range cards {
		if p.dragging != "" && sp.id == p.dragging {
			return 20
		}
	}
	for _, sp := range cards {
		if p.settleID != "" && sp.id == p.settleID {
			return 15
		}
	}
	return 0
}

// cardSlot wraps one card in a stable keyed slot with smooth layout/lift/settle
// transitions. On desktop it shows a top-left 6-dot grip handle on hover/focus;
// on touch devices there is no handle — holding a card briefly lifts it with a
// subtle jiggle and enables direct dragging.
func (p *Page) cardSlot(c *ui.Context, spec cardSpec, visible []string, grow bool, adjust func(ui.Element)) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	if p.cardBoxes == nil {
		p.cardBoxes = make(map[string]ui.Rect, len(visible))
	}
	box := ui.Column(c.Key("slot:" + spec.id)).MinWidth(0)
	if grow {
		box.Grow(1)
	}
	if !p.skipOrderAnim {
		box.Transition(ui.ElementTransition{
			Animation: &env.MotionSegment,
			Position:  true,
			Size:      true,
			Match:     cardMatch{id: spec.id},
		})
	}

	if p.e.Touch {
		box.ObserveInput(func(ev ui.InputEvent) {
			switch ev.Kind {
			case ui.InputPointerDown:
				p.suppressClickID = ""
				if ev.Button == 0 && p.dragging == "" && !p.view.swiping {
					at := ev.Time
					if at.IsZero() {
						at = c.Now()
					}
					p.holdID = spec.id
					p.holdAt = at
					p.holdBox = p.cardBoxes[spec.id]
					p.holdScrollY = p.currentScrollY()
				}
			case ui.InputPointerUp:
				if p.holdID == spec.id {
					p.holdID = ""
				}
				if p.dragging == spec.id && !p.dragCaptured {
					at := ev.Time
					if at.IsZero() {
						at = c.Now()
					}
					p.suppressClickID = spec.id
					p.suppressClickAt = at
					p.resetDrag()
				}
			}
		})
		if p.holdID == spec.id && p.dragging == "" {
			curBox := box.LayoutBounds()
			curScroll := p.currentScrollY()
			moved := p.holdBox.W > 0 && curBox.W > 0 &&
				(math.Abs(float64(curBox.X-p.holdBox.X)) > 1.5 || math.Abs(float64(curBox.Y-p.holdBox.Y)) > 1.5)
			if p.view.swiping || math.Abs(float64(curScroll-p.holdScrollY)) > 1.5 || moved {
				p.holdID = ""
			} else if elapsed := c.Now().Sub(p.holdAt); elapsed < mobileHoldDelay {
				c.After(mobileHoldDelay - elapsed)
			} else {
				p.holdID = ""
				p.dragging = spec.id
				p.dragCaptured = false
				p.dragMoved = false
				p.dragDX, p.dragDY = 0, 0
				p.dragStartBox = curBox
				p.dragTarget = spec.id
				env.Haptic(env.HapticLight)
			}
		}
	}

	active := p.dragging == spec.id
	isTarget := p.dragging != "" && p.dragMoved && p.dragTarget == spec.id && spec.id != p.dragging

	liftGoal := float32(0)
	if active && (p.e.Touch || p.dragMoved) {
		liftGoal = 1
	}
	lift := box.AnimateTo("lift", liftGoal, env.MotionSegment)
	liftPeak := float32(0.018)
	if p.e.Touch {
		liftPeak = 0.026
	}
	scale := 1 + liftPeak*lift

	targetGoal := float32(0)
	if isTarget {
		targetGoal = 1
	}
	targetAmt := box.AnimateTo("target", targetGoal, env.MotionCheck)
	scale *= 1 - 0.02*targetAmt

	var nudgeX, nudgeY float32
	if targetAmt > 0.005 && p.dragStartBox.W > 0 {
		if tb, ok := p.cardBoxes[spec.id]; ok && tb.W > 0 {
			dx := (p.dragStartBox.X + p.dragStartBox.W/2) - (tb.X + tb.W/2)
			dy := (p.dragStartBox.Y + p.dragStartBox.H/2) - (tb.Y + tb.H/2)
			if d := float32(math.Hypot(float64(dx), float64(dy))); d > 0 {
				step := min(4, d) * targetAmt
				nudgeX = dx / d * step
				nudgeY = dy / d * step
			}
		}
	}

	jiggleGoal := float32(0)
	if p.e.Touch && p.dragging != "" && !c.Preferences().ReduceMotion && !c.Instant() {
		jiggleGoal = 1
	}
	jiggleAmp := box.AnimateTo("jiggle-amp", jiggleGoal, env.MotionCheck)
	var jiggleDeg, jiggleY float32
	if jiggleAmp > 0.005 {
		phase, period := cardPhase(spec.id)
		prog := box.Loop("jiggle", period, ui.Linear)
		ang := float64(prog)*2*math.Pi + float64(phase)
		maxDeg := float32(1.1)
		if spec.span >= 2 {
			maxDeg = 0.6 // wide cards use a gentler angle so corner travel stays balanced
		}
		if active {
			maxDeg *= 0.45 // lifted card under finger has a subtler wobble
		}
		jiggleDeg = float32(math.Sin(ang)) * maxDeg * jiggleAmp
		jiggleY = float32(math.Cos(ang*1.3)) * 0.45 * jiggleAmp
	}

	tx, ty := nudgeX, nudgeY+jiggleY
	settling := false
	if active && p.dragMoved {
		tx += p.dragDX
		ty += p.dragDY
	} else if sx, sy, ok := p.settleOffset(c, spec.id); ok {
		tx += sx
		ty += sy
		settling = true
	}

	if tx != 0 || ty != 0 || scale != 1 || jiggleDeg != 0 {
		box.Transform(ui.Translation(tx, ty)).Scale(scale, scale).Rotate(jiggleDeg)
	}
	switch {
	case active:
		box.ZIndex(20)
	case settling || lift > 0.01:
		box.ZIndex(15)
	}

	box.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if settling {
			pt.AnimationFrame()
		}
		if active && (p.e.Touch || p.dragMoved) || (active && lift > 0.01) {
			pt.Stroke(r, k.Ring, z.CardRadius, k.RingWidth)
		} else if targetAmt > 0.01 {
			pt.Stroke(r, k.Accent.Alpha(targetAmt), z.CardRadius, k.RingWidth)
		}
	})

	box.Children(func() {
		content := ui.Column(c.Key("content")).Grow(1).MinWidth(0).IgnoreInput(p.e.Touch && active)
		content.Children(func() {
			el := spec.build()
			if adjust != nil {
				adjust(el)
			}
		})

		if p.e.Touch {
			if active {
				cap := ui.Box(c.Key("drag-cap")).Absolute().Top(0).Right(0).Bottom(0).Left(0).
					Draggable(nil, ui.DraggableOptions{Bounds: &ui.Rect{}, Rigid: true})
				if c.Shortcut(0, ui.KeyEscape) {
					p.startSettle(c, spec.id, p.dragDX, p.dragDY)
					p.resetDrag()
					c.Invalidate()
					return
				}
				dx, dy, held := cap.Dragged()
				if held {
					p.dragCaptured = true
					p.dragDX += dx
					p.dragDY += dy
					if !p.dragMoved && math.Hypot(float64(p.dragDX), float64(p.dragDY)) >= dragSlopCard {
						p.dragMoved = true
					}
					if p.dragMoved {
						cx := p.dragStartBox.X + p.dragStartBox.W/2 + p.dragDX
						cy := p.dragStartBox.Y + p.dragStartBox.H/2 + p.dragDY
						if target := p.hitCard(cx, cy, visible); target != "" && target != p.dragTarget {
							p.dragTarget = target
							env.Haptic(env.HapticSelect)
						}
					}
				} else if p.dragCaptured {
					if !cap.PressCanceled() && p.dragMoved && p.dragTarget != "" && p.dragTarget != spec.id {
						p.reorderCard(spec.id, p.dragTarget, visible)
						c.Invalidate()
					}
					p.startSettle(c, spec.id, p.dragDX, p.dragDY)
					p.resetDrag()
				}
			}
			return
		}

		// Desktop: top-left 6-dot grip handle, revealed on hover, focus, or active drag.
		handle := ui.Box(c.Key("grip")).Absolute().Top(13).Left(2).Padding(2).
			Center().Focusable().Role(ui.RoleSplitter).
			Label(i18n.Tf("拖动排序：%s", spec.title)).
			Tooltip(i18n.T("拖动调整顺序")).
			Draggable(nil, ui.DraggableOptions{Bounds: &ui.Rect{}, Rigid: true})
		dx, dy, held := handle.Dragged()
		cursor := ui.CursorGrab
		if held {
			cursor = ui.CursorGrabbing
		}
		handle.Cursor(cursor)
		shown := float32(0)
		if box.Hovered() || handle.Hovered() || handle.Focused() || active {
			shown = 1
		}
		handle.Opacity(handle.AnimateTo("grip", shown, env.MotionCheck))
		switch {
		case active:
			handle.TextColor(k.AccentText)
		case handle.Hovered() || handle.Focused():
			handle.TextColor(k.Text)
		default:
			handle.TextColor(k.Muted)
		}
		handle.Children(func() {
			ui.Icon(c, env.Icon("grip")).Size(gripIconSize, gripIconSize).AccessHidden(true)
		})
		if handle.Shortcut(0, ui.KeyUp) || handle.Shortcut(0, ui.KeyLeft) {
			p.moveCard(spec.id, -1, visible)
			c.Invalidate()
		}
		if handle.Shortcut(0, ui.KeyDown) || handle.Shortcut(0, ui.KeyRight) {
			p.moveCard(spec.id, 1, visible)
			c.Invalidate()
		}
		if active && c.Shortcut(0, ui.KeyEscape) {
			p.startSettle(c, spec.id, p.dragDX, p.dragDY)
			p.resetDrag()
			c.Invalidate()
			return
		}
		if held {
			if p.dragging != spec.id {
				p.dragging = spec.id
				p.dragDX, p.dragDY = 0, 0
				p.dragMoved = false
				p.dragStartBox = box.LayoutBounds()
				p.dragTarget = spec.id
			}
			p.dragDX += dx
			p.dragDY += dy
			if !p.dragMoved && math.Hypot(float64(p.dragDX), float64(p.dragDY)) >= dragSlopCard {
				p.dragMoved = true
			}
			if p.dragMoved {
				cx := p.dragStartBox.X + p.dragStartBox.W/2 + p.dragDX
				cy := p.dragStartBox.Y + p.dragStartBox.H/2 + p.dragDY
				if target := p.hitCard(cx, cy, visible); target != "" && target != p.dragTarget {
					p.dragTarget = target
					env.Haptic(env.HapticSelect)
				}
			}
		} else if p.dragging == spec.id {
			if !handle.PressCanceled() && p.dragMoved && p.dragTarget != "" && p.dragTarget != spec.id {
				p.reorderCard(spec.id, p.dragTarget, visible)
				c.Invalidate()
			}
			p.startSettle(c, spec.id, p.dragDX, p.dragDY)
			p.resetDrag()
		}
	})
	p.cardBoxes[spec.id] = box.LayoutBounds()
	return box
}

// cardRow renders one 4-column row of card slots with explicit column spans.
func (p *Page) cardRow(c *ui.Context, visible []string, cards []cardSpec, spans []int, adjust func(cardSpec, ui.Element)) ui.Element {
	g := ui.Grid(c).Columns(columns).Gap(env.Sizes(c).CardGap)
	if z := p.elevatedZ(cards...); z > 0 {
		g.ZIndex(z)
	}
	g.Children(func() {
		for i, sp := range cards {
			var adj func(ui.Element)
			if adjust != nil {
				adj = func(el ui.Element) { adjust(sp, el) }
			}
			cell := ui.Column(c.Key("cell:" + sp.id)).ColumnSpan(spans[i]).MinWidth(0)
			cell.Children(func() {
				p.cardSlot(c, sp, visible, true, adj)
			})
		}
	})
	return g
}

// packSubRows packs cards into up to maxRows sub-rows of at most 2 column-units
// each (for the 2-column stack beside the 出口 card).
func packSubRows(cards []cardSpec, maxRows int) ([][]cardSpec, int) {
	var rows [][]cardSpec
	i := 0
	for i < len(cards) && len(rows) < maxRows {
		if cards[i].id == cardExits {
			break
		}
		if cards[i].span >= 2 {
			rows = append(rows, []cardSpec{cards[i]})
			i++
			continue
		}
		if i+1 < len(cards) && cards[i+1].span == 1 && cards[i+1].id != cardExits {
			rows = append(rows, []cardSpec{cards[i], cards[i+1]})
			i += 2
			continue
		}
		rows = append(rows, []cardSpec{cards[i]})
		i++
	}
	return rows, i
}

// renderSideStack renders the 2-column stack paired with the 出口 card.
func (p *Page) renderSideStack(c *ui.Context, visible []string, subRows [][]cardSpec) {
	col := ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(env.Sizes(c).CardGap)
	var maxZ int
	for _, sr := range subRows {
		if z := p.elevatedZ(sr...); z > maxZ {
			maxZ = z
		}
	}
	if maxZ > 0 {
		col.ZIndex(maxZ)
	}
	col.Children(func() {
		for _, sr := range subRows {
			if len(sr) == 1 && sr[0].id == cardToday {
				p.cardSlot(c, sr[0], visible, true, func(el ui.Element) { el.Grow(1) })
				continue
			}
			spans := []int{2, 2}
			if len(sr) == 1 {
				spans = []int{4}
			}
			p.cardRow(c, visible, sr, spans, nil)
		}
	})
}

// layoutWide lays out cards in the 4-column desktop/tablet Bento grid.
func (p *Page) layoutWide(c *ui.Context, cards []cardSpec, roomH float32) {
	_ = roomH
	visible := p.cardIDs(cards)
	z := env.Sizes(c)
	i := 0
	for i < len(cards) {
		// Case 1: exits card starts a side-by-side band (left = exits, right = stacked cards).
		if cards[i].id == cardExits {
			ex := cards[i]
			subRows, used := packSubRows(cards[i+1:], 3)
			if len(subRows) == 0 {
				p.cardSlot(c, ex, visible, true, func(el ui.Element) { el.MinHeight(exitsAcross) })
				i++
				continue
			}
			band := ui.Row(c).Gap(z.CardGap).Grow(1).AlignItems(ui.Stretch)
			all := []cardSpec{ex}
			for _, sr := range subRows {
				all = append(all, sr...)
			}
			if ez := p.elevatedZ(all...); ez > 0 {
				band.ZIndex(ez)
			}
			band.Children(func() {
				p.cardSlot(c, ex, visible, true, func(el ui.Element) {
					el.Grow(1).MinHeight(exitsMinHeight)
				}).Basis(0)
				p.renderSideStack(c, visible, subRows)
			})
			i += 1 + used
			continue
		}
		// Case 2: exits card sits right after one sub-row -> put exits on the right half!
		if first, used1 := packSubRows(cards[i:], 1); used1 > 0 && i+used1 < len(cards) && cards[i+used1].id == cardExits {
			ex := cards[i+used1]
			moreRows, used2 := packSubRows(cards[i+used1+1:], 2)
			subRows := append(first, moreRows...)
			band := ui.Row(c).Gap(z.CardGap).Grow(1).AlignItems(ui.Stretch)
			all := []cardSpec{ex}
			for _, sr := range subRows {
				all = append(all, sr...)
			}
			if ez := p.elevatedZ(all...); ez > 0 {
				band.ZIndex(ez)
			}
			band.Children(func() {
				p.renderSideStack(c, visible, subRows)
				p.cardSlot(c, ex, visible, true, func(el ui.Element) {
					el.Grow(1).MinHeight(exitsMinHeight)
				}).Basis(0)
			})
			i += used1 + 1 + used2
			continue
		}
		// Normal 4-column row packing.
		var rowCards []cardSpec
		total := 0
		for i < len(cards) && cards[i].id != cardExits {
			sp := cards[i]
			if total > 0 && total+sp.span > columns {
				break
			}
			rowCards = append(rowCards, sp)
			total += sp.span
			i++
			if total >= columns {
				break
			}
		}
		if len(rowCards) == 0 {
			continue
		}
		spans := fitRowSpans(rowCards, total)
		p.cardRow(c, visible, rowCards, spans, nil)
	}
}

// fitRowSpans expands spans so every row cleanly fills all 4 columns.
func fitRowSpans(cards []cardSpec, total int) []int {
	spans := make([]int, len(cards))
	for i, sp := range cards {
		spans[i] = sp.span
	}
	if total == columns || len(cards) == 0 {
		return spans
	}
	// Mode + 1 small card -> mode spans 3 columns (e.g. Android tablet).
	if len(cards) == 2 && total == 3 {
		if cards[0].id == cardMode {
			return []int{3, 1}
		}
		if cards[1].id == cardMode {
			return []int{1, 3}
		}
	}
	switch len(cards) {
	case 1:
		spans[0] = columns
	case 2:
		spans[0], spans[1] = 2, 2
	case 3:
		spans[0] += columns - total
	}
	return spans
}

// layoutNarrow lays out cards when width is below wideDesktop/wideTouch.
func (p *Page) layoutNarrow(c *ui.Context, cards []cardSpec, roomW float32) {
	visible := p.cardIDs(cards)
	z := env.Sizes(c)
	roomy := roomW >= roomyWidth
	inner := roomW - 2*z.PagePad
	column := (inner - (columns-1)*z.CardGap) / columns
	i := 0
	for i < len(cards) {
		sp := cards[i]
		// Full-width wide cards (except mode, which tries pairing with adjacent switches).
		if sp.span >= 2 && sp.id != cardMode {
			var adj func(ui.Element)
			if sp.id == cardExits {
				adj = func(el ui.Element) { el.Grow(1).MinHeight(exitsAcross) }
			}
			p.cardSlot(c, sp, visible, sp.id == cardExits, adj)
			i++
			continue
		}
		// Mode card: pair with up to 2 immediately following small cards if it fits.
		if sp.id == cardMode {
			var sws []cardSpec
			for j := i + 1; j < len(cards) && len(sws) < 2 && cards[j].span == 1; j++ {
				sws = append(sws, cards[j])
			}
			if len(sws) == 0 {
				p.cardSlot(c, sp, visible, false, nil)
				i++
				continue
			}
			modeSpan := columns - len(sws)
			modeWidth := float32(modeSpan)*(column+z.CardGap) - z.CardGap
			if !roomy {
				n := float32(len(sws))
				modeWidth = (inner - n*z.CardGap) * 3 / (3 + 2*n)
			}
			rowCards := append([]cardSpec{sp}, sws...)
			if env.SegmentWidth(c, modeNames()) > modeWidth-2*modePad {
				p.cardSlot(c, sp, visible, false, nil)
				i++
				continue
			}
			if roomy {
				spans := make([]int, len(rowCards))
				spans[0] = modeSpan
				for k := 1; k < len(rowCards); k++ {
					spans[k] = 1
				}
				p.cardRow(c, visible, rowCards, spans, nil)
			} else {
				r := ui.Row(c).Gap(z.CardGap).AlignItems(ui.Stretch)
				if ez := p.elevatedZ(rowCards...); ez > 0 {
					r.ZIndex(ez)
				}
				r.Children(func() {
					p.cardSlot(c, sp, visible, true, nil).Grow(3).Basis(0)
					for _, sw := range sws {
						p.cardSlot(c, sw, visible, true, nil).Grow(2).Basis(0)
					}
				})
			}
			i += len(rowCards)
			continue
		}
		// Consecutive small cards: 4 in a row when roomy and all titles fit, else pairs.
		j := i
		for j < len(cards) && cards[j].span == 1 {
			j++
		}
		group := cards[i:j]
		if roomy && len(group) >= 4 && allSmallHeadsFit(c, group[:4], column) {
			p.cardRow(c, visible, group[:4], []int{1, 1, 1, 1}, nil)
			i += 4
			continue
		}
		if len(group) >= 2 {
			p.cardRow(c, visible, group[:2], []int{2, 2}, nil)
			i += 2
			continue
		}
		p.cardSlot(c, group[0], visible, false, nil)
		i++
	}
}

func (p *Page) smallHeadFits(c *ui.Context, id string, cardWidth float32) bool {
	switch id {
	case cardDown:
		return headFits(c, i18n.T("下载"), arrowSize, cardWidth)
	case cardUp:
		return headFits(c, i18n.T("上传"), arrowSize, cardWidth)
	case cardSub:
		return headFits(c, i18n.T("订阅"), linkSize, cardWidth)
	case cardConns:
		return headFits(c, i18n.T("连接"), linkSize, cardWidth)
	case cardMemory:
		return headFits(c, i18n.T("内存"), 0, cardWidth)
	case cardNodes:
		return headFits(c, i18n.T("节点|概览"), linkSize, cardWidth)
	default:
		return true
	}
}

func allSmallHeadsFit(c *ui.Context, cards []cardSpec, cardWidth float32) bool {
	for _, sp := range cards {
		var title string
		var arrow float32
		switch sp.id {
		case cardDown:
			title, arrow = i18n.T("下载"), arrowSize
		case cardUp:
			title, arrow = i18n.T("上传"), arrowSize
		case cardSub:
			title, arrow = i18n.T("订阅"), linkSize
		case cardConns:
			title, arrow = i18n.T("连接"), linkSize
		case cardMemory:
			title, arrow = i18n.T("内存"), 0
		case cardNodes:
			title, arrow = i18n.T("节点|概览"), linkSize
		default:
			continue
		}
		if !headFits(c, title, arrow, cardWidth) {
			return false
		}
	}
	return true
}

// layoutPhone lays out cards in a 2-column phone grid where wide cards span
// the full row and small cards pair when both titles fit.
func (p *Page) layoutPhone(c *ui.Context, cards []cardSpec, half float32) {
	visible := p.cardIDs(cards)
	if env.TextScale(c) >= 1.5 {
		for _, sp := range cards {
			var adj func(ui.Element)
			if sp.id == cardExits {
				adj = func(el ui.Element) { el.MinHeight(exitsAcross) }
			}
			p.cardSlot(c, sp, visible, false, adj)
		}
		return
	}
	i := 0
	for i < len(cards) {
		sp := cards[i]
		if sp.span >= 2 {
			var adj func(ui.Element)
			if sp.id == cardExits {
				adj = func(el ui.Element) { el.MinHeight(exitsAcross) }
			}
			p.cardSlot(c, sp, visible, false, adj)
			i++
			continue
		}
		if i+1 < len(cards) && cards[i+1].span == 1 &&
			p.smallHeadFits(c, sp.id, half) && p.smallHeadFits(c, cards[i+1].id, half) {
			p.cardRow(c, visible, []cardSpec{sp, cards[i+1]}, []int{2, 2}, nil)
			i += 2
			continue
		}
		p.cardSlot(c, sp, visible, false, nil)
		i++
	}
}
