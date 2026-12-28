package env

// Menus (DESIGN.md §5, specs/ui-redesign §5): drawn in the window, the same
// everywhere, growing out of the button that opens them. MyGo brings the
// keys (↑↓, Enter, Esc), the focus back to the button and the way up where
// there is no room below.

import "github.com/egoist/mygo/ui"

// MenuOptions place a button's menu, and let the page open and close it.
type MenuOptions struct {
	// End lines the menu up with the button's end rather than its start.
	End bool
	// Open, when set, is whether the menu shows.
	Open *bool
	// Height, when set, is told how high the menu is with room for all its
	// items, from its second frame on, and 0 while it does not show: for a
	// window that makes the room.
	Height *float32
}

// MenuMost is how many choices a menu is for: of more, a Select and a RowChoice
// are a Pick, and a phone's pushed list has a search.
const MenuMost = 8

// How wide a menu is (specs/dialogs §3.2).
const menuMaxWidth = 280

var menuMinWidth = [3]float32{FormDesktop: 176, FormTablet: 200, FormPhone: 200}

// menuPad is the room around a menu's items.
const menuPad = 6

// menuEdge is the least room between a menu and the window's edges.
const menuEdge = 8

// Menu gives button a menu that build fills. What deletes goes last, with
// DeleteItem.
//
//	env.Menu(c, env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: "更多"}), func(m *ui.Menu) {
//		if env.Item(m, "编辑…").Chosen() { … }
//		if env.DeleteItem(m, "删除").Chosen() { … }
//	})
func Menu(c *ui.Context, button ui.Element, build func(m *ui.Menu), options ...MenuOptions) ui.Element {
	var height *float32
	o := ui.PopoverMenuButtonOptions{Item: func(it ui.Element) { menuItem(c, it) }, Panel: func(p ui.Element) {
		at := menuPanel(c, p)
		if height == nil {
			return
		}
		if h := p.LayoutBounds().H; h > 0 {
			*height = h + at.MaxY
		} else {
			c.Invalidate() // it is laid out by then
		}
	}}
	for _, m := range options {
		if o.Open, height = m.Open, m.Height; height != nil {
			*height = 0
		}
		if m.End {
			o.At, o.Self = ui.AnchorBottomEnd, ui.AnchorTopEnd
		}
	}
	defer menuTheme(c)()
	shows, built := menuBack(c, button)
	style := o.Panel
	o.Panel = func(p ui.Element) {
		shows()
		style(p)
	}
	button.PopoverMenuButton(build, o)
	built()
	return button
}

// ContextMenu gives a row, or a card, the menu of its ⋯, on a secondary
// click or a long press: give both the same build.
func ContextMenu(c *ui.Context, row ui.Element, build func(m *ui.Menu)) ui.Element {
	defer menuTheme(c)()
	shows, built := menuBack(c, row)
	row.PopoverMenu(build, ui.PopoverMenuOptions{
		Panel: func(p ui.Element) {
			shows()
			menuPanel(c, p)
		},
		Item: func(it ui.Element) { menuItem(c, it) },
	})
	built()
	return row
}

// floatBack covers the window, unseen, under a menu or a list that is open: a
// press beside that closes it, and does nothing to what is there.
//
// It is that of what floats, of, and is to be built as long as pressed says: the
// menu closes as the finger lands, and Android may yet take that finger for its
// back gesture, which has then closed the menu already (BackShortcut).
func floatBack(c *ui.Context, of floating) ui.Element {
	p := floatPressOf(c)
	w, _ := c.Size()
	back := ui.Box(c.Key(of)).Absolute().Left(0).Top(0).Right(0).Bottom(0).AccessHidden(true).
		HandleInput(func(ev ui.InputEvent) bool {
			switch {
			case ev.Kind == ui.InputPointerDown && ev.Button == 0:
				p.on, p.edge = of, ev.X < gestureEdge || ev.X > w-gestureEdge
			case ev.Kind == ui.InputPointerUp && p.on == of:
				p.ended = true
			}
			return false
		})
	// Without a click it moved, or the system took it: MyGo tells neither.
	if clicked := back.Clicked(); p.on == of && p.ended {
		*p = floatPress{gesture: p.edge && !clicked}
		c.Invalidate()
	}
	return back
}

// gestureEdge is how far from a side of the window Android's back gesture may
// begin, at its most sensitive.
const gestureEdge = 48

// floating is a menu, or the list of a Pick. One button may have both, as the ⋯
// of a header does.
type floating struct {
	button uint64 // what it is of
	list   bool
}

// floatPress is a press beside a menu or a list.
type floatPress struct {
	on      floating // whose floatBack it is on, none for the zero value
	edge    bool     // at a side of the window
	ended   bool     // since the last build
	gesture bool     // the last one may have been the back gesture, and no other came since
}

func floatPressOf(c *ui.Context) *floatPress {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() floatPress { return floatPress{} })
}

// pressed reports whether the press that closed of goes on.
func (p *floatPress) pressed(of floating) bool { return p.on == of }

// menuOpen is the menu of the window that is open: one at a time.
type menuOpen struct {
	of        uint64 // what it is the menu of; 0 for none
	secondary bool   // the press that goes on now is one of the secondary button
}

// menuBack is the floatBack of el's menu, to be built before it. MyGo tells of
// the menu alone as it builds its panel, which is to call shows; built goes
// after it all.
func menuBack(c *ui.Context, el ui.Element) (shows, built func()) {
	type key struct{}
	st, id, open := ui.Local(c.Root(), key{}, func() menuOpen { return menuOpen{} }), el.ID(), false
	if st.of == id || floatPressOf(c).pressed(floating{button: id}) {
		ui.Overlay(c, func() {
			st.secondary = false
			// The focus stays in the menu, and so goes back to what had it.
			floatBack(c, floating{button: id}).KeepFocus().
				// The secondary button goes on to open the menu of another row.
				// It is seen here before MyGo asks what it is on.
				ObserveInput(func(ev ui.InputEvent) {
					if ev.Kind == ui.InputPointerDown {
						st.secondary = ev.Button == 1
					}
				}).
				HitTest(func(_, _ float32, _ ui.Rect) bool { return !st.secondary })
		})
	}
	return func() { open = true }, func() {
		switch {
		case open == (st.of == id):
			return
		case open:
			st.of = id
		default:
			st.of = 0
		}
		c.Invalidate()
	}
}

// Item adds an item to a menu. Every menu's items are made by it, not by
// ui.Menu's own Item, which cuts a label short of room at its end: these wrap.
func Item(m *ui.Menu, label string) *ui.MenuItem {
	return Explain(m.Item(label), label, "")
}

// MenuText adds a text to a menu that is no item: what the row the menu is of
// has no room for, at its top. It is read, and cannot be chosen.
func MenuText(m *ui.Menu, text string) {
	m.Item(text).Disabled(true).Content(func(x ui.MenuItemContent) {
		Text(x.Context, TextCaption, text).TextColor(x.Muted)
	})
}

// Explain gives it, the item called label, a second line, which says more of it.
func Explain(it *ui.MenuItem, label, note string) *ui.MenuItem {
	return it.Subtitle(note).Content(func(x ui.MenuItemContent) {
		// They wrap: no menu is wide enough for all of them in every language.
		ui.Text(x.Context, Shown(label))
		if note != "" {
			Text(x.Context, TextCaption, note).TextColor(x.Muted)
		}
	})
}

// DeleteItem ends a menu with the item that deletes: red, under a line.
func DeleteItem(m *ui.Menu, label string) *ui.MenuItem {
	m.Separator()
	return Item(m, label).Danger()
}

// Select is a button showing *value that opens a menu of options, the chosen
// one ticked, or a Pick where there are more than MenuMost: a list that is open
// stays one however many are left. Changed reports a new choice.
func Select(c *ui.Context, label string, value *string, options []string) ui.Element {
	b := Button(c, Btn{Kind: Secondary, OnCard: true, Chevron: true, Label: *value}).Label(label).Value(*value)
	if len(options) > MenuMost || pickingOf(c).with(b.ID()) {
		items := make([]PickItem, len(options))
		for i, o := range options {
			items[i].Label = o
		}
		return Pick(c, b, PickOptions{Title: label, Items: items, Value: value})
	}
	return Menu(c, b, func(m *ui.Menu) {
		for _, o := range options {
			if Item(m, o).Checked(o == *value).Chosen() && o != *value {
				*value = o
				b.SetChanged()
				c.Invalidate() // the button is drawn already
			}
		}
	})
}

// menuPanel is a menu's look and the way it comes and goes. It returns how far
// the menu is scrolled.
func menuPanel(c *ui.Context, p ui.Element) *ui.ScrollState {
	k, s, form := Tokens(c), Sizes(c), FormOf(c)
	p.Padding(menuPad).Radius(s.MenuRadius).Background(k.Float).Border(0, ui.Transparent).NoShadow().TextColor(k.Text)
	Elevate(c, p, ElevPopup)
	w, _ := c.Size()
	most := min(menuMaxWidth, w-2*menuEdge)
	p.MinWidth(min(menuMinWidth[form], most)).MaxWidth(most) // longer items wrap
	// Position alone: its colors change at once with the look.
	line := max(k.OutlineWidth, 1) // around it under increased contrast, and in dark
	at := menuMore(p, k.Float, s.MenuItem, line, s.MenuRadius-line)
	p.AttachEdgeMargin(menuEdge).AttachedOrigin().Transition(ui.ElementTransition{
		Duration: MotionMenu.Duration, Ease: ui.EaseOut, Position: true,
		Enter: &ui.Motion{Scale: MenuScale}, Exit: &ui.Motion{Scale: MenuScale},
	})
	return at
}

// menuMore fades the last item in sight, item high, into the ground of p, a
// menu's panel or a list, while items lie below it, out of the room the window
// has: whole at the edge, it would look like the end. It all fits, or is
// scrolled to its end: nothing fades. line is how wide p's border is, and
// radius that of the corners within. It returns where p is scrolled to.
func menuMore(p ui.Element, ground ui.Color, item, line, radius float32) *ui.ScrollState {
	at := ui.Local(p, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	p.TrackScroll(at).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if item == 0 || at.Y >= at.MaxY-0.5 {
			return
		}
		in := ui.Rect{X: r.X + line, Y: r.Y + line, W: r.W - 2*line, H: r.H - 2*line}
		fade := min(item*1.5, in.H/2)
		pt.Clip(in, radius, func() {
			pt.FillGradient(ui.Rect{X: in.X, Y: in.Y + in.H - fade, W: in.W, H: fade}, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: ground.Alpha(0), At: 0}, {Color: ground, At: 1},
			}}, 0)
		})
	})
	return at
}

func menuItem(c *ui.Context, it ui.Element) {
	s := Sizes(c)
	size, _ := TextStyle(c, TextBody)
	it.MinHeight(s.MenuItem).Padding(4, 12).Gap(iconGap + 2).Radius(s.MenuRadius - menuPad).FontSize(size)
}

// menuTheme has the theme give a menu's own parts, its ticks, icons, lines
// and second texts, the tokens' colors while the menu is built: MyGo takes
// them from the theme alone, and its highlight, the accent under white, is
// what a pointed row is nowhere else in the app. The function it returns
// puts the theme back.
func menuTheme(c *ui.Context) (restore func()) {
	t, k := c.Theme(), Tokens(c)
	saved := *t
	hover := k.Hover.Over(k.Float)
	t.Accent, t.AccentText, t.SurfaceHover = hover, k.Text, hover
	t.Danger = k.BadText
	t.Border = k.FloatHair
	return func() { *t = saved }
}
