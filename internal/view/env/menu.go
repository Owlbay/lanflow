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
}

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
	o := ui.PopoverMenuButtonOptions{Panel: func(p ui.Element) { menuPanel(c, p) }, Item: func(it ui.Element) { menuItem(c, it) }}
	for _, m := range options {
		o.Open = m.Open
		if m.End {
			o.At, o.Self = ui.AnchorBottomEnd, ui.AnchorTopEnd
		}
	}
	defer menuTheme(c)()
	return button.PopoverMenuButton(build, o)
}

// ContextMenu gives a row, or a card, the menu of its ⋯, on a secondary
// click or a long press: give both the same build.
func ContextMenu(c *ui.Context, row ui.Element, build func(m *ui.Menu)) ui.Element {
	defer menuTheme(c)()
	return row.PopoverMenu(build, ui.PopoverMenuOptions{
		Panel: func(p ui.Element) { menuPanel(c, p) },
		Item:  func(it ui.Element) { menuItem(c, it) },
	})
}

// Item adds an item to a menu. Every menu's items are made by it, not by
// ui.Menu's own Item, which cuts a label short of room at its end: enlarged
// text wraps.
func Item(m *ui.Menu, label string) *ui.MenuItem {
	return Explain(m.Item(label), label, "")
}

// Explain gives it, the item called label, a second line, which says more of it.
func Explain(it *ui.MenuItem, label, note string) *ui.MenuItem {
	return it.Subtitle(note).Content(func(x ui.MenuItemContent) {
		NodeName(x.Context, ui.Text(x.Context, label)) // or what is done to one
		if note != "" {
			OneLine(x.Context, Text(x.Context, TextCaption, note)).TextColor(x.Muted)
		}
	})
}

// DeleteItem ends a menu with the item that deletes: red, under a line.
func DeleteItem(m *ui.Menu, label string) *ui.MenuItem {
	m.Separator()
	return Item(m, label).Danger()
}

// Select is a button showing *value that opens a menu of options, the chosen
// one ticked. Changed reports a new choice.
func Select(c *ui.Context, label string, value *string, options []string) ui.Element {
	b := Button(c, Btn{Kind: Secondary, OnCard: true, Chevron: true, Label: *value}).Label(label).Value(*value)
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

// menuPanel is a menu's look and the way it comes and goes.
func menuPanel(c *ui.Context, p ui.Element) {
	k, s := Tokens(c), Sizes(c)
	p.Padding(menuPad).Radius(s.MenuRadius).Background(k.Float).Border(0, ui.Transparent).NoShadow().TextColor(k.Text)
	Elevate(c, p, ElevPopup)
	w, _ := c.Size()
	p.MaxWidth(w - 2*menuEdge) // longer items are cut, or wrap
	// Position alone: its colors change at once with the look.
	menuMore(p, k, s)
	p.AttachEdgeMargin(menuEdge).AttachedOrigin().Transition(ui.ElementTransition{
		Duration: MotionMenu.Duration, Ease: ui.EaseOut, Position: true,
		Enter: &ui.Motion{Scale: MenuScale}, Exit: &ui.Motion{Scale: MenuScale},
	})
}

// menuMore fades the last item in sight into the panel while items lie below
// it, out of the room the window has: whole at the edge, it would look like
// the menu's end. It all fits, or is scrolled to its end: nothing fades.
func menuMore(p ui.Element, k *TokenSet, s *SizeSet) {
	at := ui.Local(p, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	p.TrackScroll(at).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if at.Y >= at.MaxY-0.5 {
			return
		}
		line := max(k.OutlineWidth, 1) // around a panel under increased contrast, and in dark
		in := ui.Rect{X: r.X + line, Y: r.Y + line, W: r.W - 2*line, H: r.H - 2*line}
		fade := min(s.MenuItem*1.5, in.H/2)
		pt.Clip(in, s.MenuRadius-line, func() {
			pt.FillGradient(ui.Rect{X: in.X, Y: in.Y + in.H - fade, W: in.W, H: fade}, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: k.Float.Alpha(0), At: 0}, {Color: k.Float, At: 1},
			}}, 0)
		})
	})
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
