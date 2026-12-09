package env

import "github.com/egoist/mygo/ui"

// Actions lays out the action buttons of a page header, a group's title
// row or a table row (DESIGN.md §5.1): in a toolbar, so that its
// buttons have no face of their own until hovered. A row of bordered
// buttons repeated on every group or line is what made a page look busy;
// a framed button is for a form or a settings row, where it is the one
// control on its line.
//
// It has no padding of its own: the buttons line up with the content
// edge as a framed one does. A row too narrow for them moves the last
// ones into the toolbar's overflow menu.
func Actions(c *ui.Context, fn func()) ui.Element {
	return ui.Toolbar(c, fn).Padding(0).Gap(2).Shrink(0)
}
