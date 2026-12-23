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

// Menu gives button a menu that build fills. What deletes goes last, with
// DeleteItem.
//
//	env.Menu(c, env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: "更多"}), func(m *ui.Menu) {
//		if m.Item("编辑…").Chosen() { … }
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

// DeleteItem ends a menu with the item that deletes: red, under a line.
func DeleteItem(m *ui.Menu, label string) *ui.MenuItem {
	m.Separator()
	return m.Item(label).Danger()
}

// Select is a button showing *value that opens a menu of options, the chosen
// one ticked. Changed reports a new choice.
func Select(c *ui.Context, label string, value *string, options []string) ui.Element {
	b := Button(c, Btn{Kind: Secondary, OnCard: true, Chevron: true, Label: *value}).Label(label).Value(*value)
	return Menu(c, b, func(m *ui.Menu) {
		for _, o := range options {
			if m.Item(o).Checked(o == *value).Chosen() && o != *value {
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
	p.Padding(menuPad).Radius(s.MenuRadius).Background(k.Card).Border(0, ui.Transparent).NoShadow().TextColor(k.Text)
	Elevate(c, p, ElevPopup)
	p.AttachEdgeMargin(8).AttachedOrigin().Transition(ui.ElementTransition{
		Duration: MotionMenu.Duration, Ease: ui.EaseOut,
		Enter: &ui.Motion{Scale: MenuScale}, Exit: &ui.Motion{Scale: MenuScale},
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
	size, _ := TextStyle(c, TextCaption)
	t.Accent, t.AccentText = k.Hover.Over(k.Card), k.Text
	t.SurfaceHover = t.Accent
	t.Danger = k.BadText
	t.Border = k.Hair
	t.FontSize = size + 1 // an item's second line is 1 smaller
	return func() { *t = saved }
}
