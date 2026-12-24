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

// ChosenCell outlines the chosen row of a table under increased contrast, each
// cell its part: box is the cell, first and last in its row where it is, and
// pad how far the row goes on past it on each side.
func ChosenCell(c *ui.Context, box ui.Element, pad float32, first, last bool) {
	k := Tokens(c)
	if k.OutlineWidth <= 0 {
		return
	}
	box.DrawOver(func(p *ui.Painter, r ui.Rect) {
		x, w, line := r.X-pad, r.W+2*pad, k.OutlineWidth
		p.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: line}, k.Outline, 0)
		p.Fill(ui.Rect{X: x, Y: r.Y + r.H - line, W: w, H: line}, k.Outline, 0)
		if first {
			p.Fill(ui.Rect{X: x, Y: r.Y, W: line, H: r.H}, k.Outline, 0)
		}
		if last {
			p.Fill(ui.Rect{X: x + w - line, Y: r.Y, W: line, H: r.H}, k.Outline, 0)
		}
	})
}
