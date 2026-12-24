package env

import "github.com/egoist/mygo/ui"

// TableHead sets the titles of the columns of a ui.Table with list in the
// size of TextCaption, on every platform. more, if not nil, does what else a
// title's cell needs. Call it before the table, in every build.
func TableHead(c *ui.Context, list *ui.ListState, more func(cell ui.Element, col int)) {
	size, _ := TextStyle(c, TextCaption)
	list.HeaderCell = func(cell ui.Element, col int) {
		cell.FontSize(size)
		if more != nil {
			more(cell, col)
		}
	}
}
