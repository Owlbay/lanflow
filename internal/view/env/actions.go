package env

import "github.com/egoist/mygo/ui"

// Actions lays out the actions of a group's title row or a table row: in a
// toolbar, which is one stop of Tab, with the arrows between its buttons.
// Buttons there are Plain icons; MyGo's own, which pages not yet on Button
// still use, have no face until hovered. A page header's go through
// HeaderTools.
//
// It has no padding of its own. A row too narrow for the buttons moves the
// last ones into the toolbar's overflow menu.
func Actions(c *ui.Context, fn func()) ui.Element {
	return ui.Toolbar(c, fn).Padding(0).Gap(2).Shrink(0)
}
