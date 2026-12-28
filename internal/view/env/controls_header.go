package env

import (
	"math"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// Tools are a page header's controls, in the one order all headers have
// (specs/ui-redesign §9): the search field, the secondary buttons, ⋯ and the
// primary button, at the end of the title's row, then Left and Right in a
// row under it, or in two where it is too narrow for both.
type Tools struct {
	Search  *HeaderSearch
	Buttons []Btn // Secondary; the header sets their Kind
	// More fills the ⋯ menu, under the buttons there is no room for; nil
	// when they are all it may hold.
	More    func(m *ui.Menu)
	Primary *Btn // its Kind is set too
	// Left switches what the page shows (Segment), Right sorts or filters it.
	Left, Right func()
}

// HeaderSearch is a header's search field, which ⌘F focuses.
type HeaderSearch struct {
	Query       *string
	Placeholder string
	Width       float32 // where there is room; 0 is 220
	OnChange    func()
}

// HeaderTools gives the header being drawn its controls: call it in the
// tools function of Kit.Header, once, and nothing beside it.
//
// Where the row is too narrow, the buttons go into ⋯, from the left, then
// the search field, 160 at least, becomes an icon that opens it under the
// title. A phone's header has icons only: the buttons without one are in ⋯.
func HeaderTools(c *ui.Context, t Tools) {
	if rec := headerTools(c); rec.drawing {
		rec.tools = &t
		return
	}
	// A Kit without PageHeader's layout (Basic).
	drawTools(c, &t, toolsFit{searchWidth: t.Search.width()}, new(bool))
	for _, fn := range []func(){t.Left, t.Right} {
		if fn != nil {
			fn()
		}
	}
}

// headerRecord is where HeaderTools leaves its controls for PageHeader,
// which knows the room there is.
type headerRecord struct {
	drawing bool
	tools   *Tools
}

func headerTools(c *ui.Context) *headerRecord {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() headerRecord { return headerRecord{} })
}

// headerState is what a header keeps from frame to frame.
type headerState struct {
	searching bool // the search field shows under the title
	field     ui.Handle
	window    float32 // the window's width the header was last fit for
}

// The space over and under a page header's title and controls, but on a phone.
const headerTop, headerBottom = 20, 16

// PageHeader is Kit.Header: title, a status after it, and the controls of
// tools at the end: HeaderTools, or plain controls in a toolbar (Actions).
// It stays put while the page scrolls, and drags a computer's window. On a phone the
// shell's top bar shows the title.
func PageHeader(c *ui.Context, title, status string, tools func()) {
	k, s := Tokens(c), Sizes(c)
	phone := FormOf(c) == FormPhone
	if phone && status == "" && tools == nil {
		return
	}
	col := ui.Column(c).Shrink(0)
	st := ui.Local(col, "header", func() headerState { return headerState{} })
	col.Children(func() {
		row := ui.Row(c).Gap(headerGap).AlignItems(ui.Center).MinHeight(s.Control)
		// The room for the controls, as wide as the header was in the last
		// frame; the window's on the first.
		room := row.Bounds().W
		if window, _ := c.Size(); room == 0 || window != st.window {
			if st.window = window; room == 0 {
				room = window
			}
			c.Invalidate()
		}
		room -= 2 * s.PagePad
		if phone {
			row.Padding(10, s.PagePad, 8, s.PagePad).Wrap()
		} else {
			// As high without buttons, for the titles of all pages to be at
			// the same height. (MinHeight counts the padding in.)
			row.Padding(headerTop, s.PagePad, headerBottom, s.PagePad).MinHeight(headerTop + s.Control + headerBottom)
			if FormOf(c) == FormDesktop {
				row.DragWindow()
			}
		}
		var t *Tools
		row.Children(func() {
			text := func(l TextLevel, x string) ui.Element {
				size, weight := TextStyle(c, l)
				w, _ := c.MeasureText(0, ui.Span{Text: x, Size: size, Weight: weight, Features: "tnum"})
				room -= w + headerGap
				return Num(c, l, x).SingleLine()
			}
			if !phone {
				text(TextTitle, title).Shrink(0).Role(ui.RoleHeading).Level(1)
			}
			if status != "" {
				text(TextCaption, status).TextColor(k.Muted).Shrink(1)
			}
			ui.Spacer(c)
			if tools == nil {
				return
			}
			rec := headerTools(c)
			*rec = headerRecord{drawing: true}
			var plain ui.Element
			if phone {
				plain = ui.Row(c).Gap(headerGap).Wrap().AlignItems(ui.Center).Shrink(1).Children(tools)
			} else {
				plain = Actions(c, tools)
			}
			t = rec.tools
			*rec = headerRecord{}
			if t == nil {
				return
			}
			plain.Hidden(true)
			fit := t.fit(c, room-headerGap-1) // the spacer's gap, and rounding
			searching := st.searching
			field := drawTools(c, t, fit, &st.searching)
			if t.Search == nil {
				return
			}
			if fit.searchWidth > 0 {
				field.Bind(&st.field)
			} else if st.searching && !searching {
				st.field.Focus(c)
			}
			if c.Shortcut(ui.Cmd, ui.KeyF) {
				st.searching = fit.searchWidth == 0
				st.field.Focus(c)
			}
			if fit.searchWidth > 0 || !st.searching && *t.Search.Query == "" {
				t.Search = nil // no field under the title
			}
		})
		if t == nil {
			return
		}
		if t.Search != nil {
			ui.Row(c.Key("search")).Padding(0, s.PagePad, 12, s.PagePad).Children(func() {
				t.Search.draw(c).Grow(1).Bind(&st.field)
			})
		}
		if t.Left != nil || t.Right != nil {
			ui.Row(c.Key("second")).Gap(headerGap).Wrap().AlignItems(ui.Center).Padding(0, s.PagePad, 14, s.PagePad).Children(func() {
				if t.Left != nil {
					t.Left()
				}
				// Without its gap it stays beside Left, however wide that
				// is, so that Right in a row of its own starts on the left.
				ui.Spacer(c).MarginStart(-headerGap)
				if t.Right != nil {
					t.Right()
				}
			})
		}
	})
}

// headerGap is the gap between a header's controls.
const headerGap = 8

func (h *HeaderSearch) width() float32 {
	if h == nil {
		return 0
	}
	if h.Width > 0 {
		return max(h.Width, SearchBoxMin)
	}
	return 220
}

func (h *HeaderSearch) draw(c *ui.Context) ui.Element {
	f := SearchBox(c.Key("search-field"), h.Query, h.Placeholder)
	if h.OnChange != nil && f.Changed() {
		h.OnChange()
	}
	return f
}

// toolsFit is what of a header's controls there is room for.
type toolsFit struct {
	folded      int     // how many buttons, from the first, are in ⋯
	searchWidth float32 // 0: its icon alone
}

func (t *Tools) fit(c *ui.Context, room float32) toolsFit {
	s := Sizes(c)
	phone := FormOf(c) == FormPhone
	gap := float32(headerGap)
	if phone {
		gap = 0 // in one capsule
	}
	widths := make([]float32, len(t.Buttons))
	least := 0
	for i, b := range t.Buttons {
		b.IconOnly = b.IconOnly || phone
		widths[i] = buttonWidth(c, b) + gap
		if b.IconOnly && b.Icon == "" {
			least = i + 1
		}
	}
	if t.Primary != nil {
		room -= headerGap + buttonWidth(c, t.primary(phone))
	}
	var search float32
	switch {
	case t.Search != nil && phone:
		room -= s.Control // always an icon
	case t.Search != nil:
		search = t.Search.width()
	}
	return fitTools(room, search, widths, least, t.More != nil, s.Control+gap, s.Control+gap)
}

// fitTools fits a search field up to search wide (0 for none, or for its
// icon alone) and buttons, whose widths take in the gap after each, in room,
// with ⋯, more wide, shown when shown or when it holds a button: the first
// least of them, and as many as need be. icon is how wide the search's icon
// is.
func fitTools(room, search float32, buttons []float32, least int, shown bool, more, icon float32) toolsFit {
	rest := func(folded int) float32 { // for the search field
		left := room
		for _, w := range buttons[folded:] {
			left -= w
		}
		if shown || folded > 0 {
			left -= more
		}
		return left
	}
	need := float32(0)
	if search > 0 {
		need = SearchBoxMin
	}
	for folded := least; folded <= len(buttons); folded++ {
		if left := rest(folded); left >= need {
			return toolsFit{folded, min(search, float32(math.Floor(float64(left))))}
		}
	}
	// Not even beside ⋯ alone: the icon leaves room for some again.
	for folded := least; folded < len(buttons); folded++ {
		if rest(folded) >= icon {
			return toolsFit{folded: folded}
		}
	}
	return toolsFit{folded: len(buttons)}
}

func (t *Tools) primary(phone bool) Btn {
	b := *t.Primary
	b.Kind = Primary
	b.IconOnly = b.IconOnly || phone && b.Icon != ""
	return b
}

// drawTools draws the first row's controls and returns the search field, if
// it shows whole.
func drawTools(c *ui.Context, t *Tools, fit toolsFit, searching *bool) (field ui.Element) {
	phone := FormOf(c) == FormPhone
	kind := Secondary
	if phone {
		kind = Plain
	}
	controls := func() {
		if t.Search != nil {
			if fit.searchWidth > 0 {
				field = t.Search.draw(c).Width(fit.searchWidth).Shrink(0)
			} else if Button(c.Key("search-icon"), Btn{Kind: kind, Icon: "search", IconOnly: true, Label: t.Search.Placeholder}).
				Expanded(*searching).Clicked() {
				*searching = !*searching
			}
		}
		for i, b := range t.Buttons[fit.folded:] {
			b.Kind, b.IconOnly = kind, b.IconOnly || phone
			Button(c.Key(fit.folded+i), b)
		}
		if t.More == nil && fit.folded == 0 {
			return
		}
		more := Button(c.Key("more"), Btn{Kind: kind, Icon: "more", IconOnly: true, Label: i18n.T("更多")})
		list := ui.Local(more, "list", func() int { return -1 }) // the button whose Pick ⋯ opened last
		opened := false
		Menu(c, more, func(m *ui.Menu) {
			for i, b := range t.Buttons[:fit.folded] {
				if b.Pick != nil {
					if Item(m, b.Label).Disabled(b.Disabled).Chosen() {
						*list, opened = i, true
					}
					continue
				}
				if b.Menu != nil {
					m.Submenu(b.Label, func(m *ui.Menu) { b.Menu(c, m) }).Disabled(b.Disabled)
					continue
				}
				if Item(m, b.Label).Disabled(b.Disabled).Chosen() && b.OnClick != nil {
					b.OnClick()
				}
			}
			if t.More != nil {
				if fit.folded > 0 {
					m.Separator()
				}
				t.More(m)
			}
		}, MenuOptions{End: true})
		// It stays open where there is room for the button again.
		if i := *list; i >= 0 && i < len(t.Buttons) && t.Buttons[i].Pick != nil && (opened || pickingOf(c).with(more.ID())) {
			pick(c, more, opened, *t.Buttons[i].Pick)
		}
	}
	if phone && (t.Search != nil || len(t.Buttons) > 0 || t.More != nil) {
		IconGroup(c, controls)
	} else {
		controls()
	}
	if t.Primary != nil {
		Button(c.Key("primary"), t.primary(phone))
	}
	return field
}
