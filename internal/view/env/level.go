package env

// The icons of a notice's level (specs/notifications §5.3), which tell it by
// their shape too: done ✓, info i, todo !, fail ×. Their lines are 1.8 points
// wide at whatever size they are drawn.

import (
	"strconv"
	"sync"

	"github.com/egoist/mygo/ui"
)

// levelStroke is how wide a level icon's lines are, in points.
const levelStroke = 1.8

// levelShapes are each level's icon: alone, for a round ground of its own,
// and ringed, for where it has none. A dot is a line of no length.
var levelShapes = map[string]struct{ alone, ringed string }{
	"done": {`<path d="M2.5 8.5l3.7 3.7L13.5 4.5"/>`, `<circle cx="8" cy="8" r="6.2"/><path d="M5.2 8.2l2 2 3.6-4"/>`},
	"info": {`<path d="M8 7.2v6M8 3v.01"/>`, `<circle cx="8" cy="8" r="6.2"/><path d="M8 7.4v3.8M8 4.9v.01"/>`},
	"todo": {`<path d="M8 2.8v6.4M8 13v.01"/>`, `<circle cx="8" cy="8" r="6.2"/><path d="M8 4.8v3.8M8 11.1v.01"/>`},
	"fail": {`<path d="M4 4l8 8M12 4l-8 8"/>`, `<circle cx="8" cy="8" r="6.2"/><path d="M5.9 5.9l4.2 4.2M10.1 5.9l-4.2 4.2"/>`},
}

// levelSource is the SVG of a level's icon drawn size points wide: its view is
// 16 wide, so that its stroke is scaled back to levelStroke.
func levelSource(level string, size float32, ringed bool) string {
	shapes := levelShapes[level].alone
	if ringed {
		shapes = levelShapes[level].ringed
	}
	width := strconv.FormatFloat(float64(levelStroke*16/size), 'f', 3, 32)
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="` + width +
		`" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`
}

var levelIcons sync.Map // of levelSource to *ui.SVG

// LevelSVG is the icon of level, "done", "info", "todo" or "fail", to be drawn
// size points wide: ringed where it has no round ground of its own.
func LevelSVG(level string, size float32, ringed bool) *ui.SVG {
	src := levelSource(level, size, ringed)
	if v, ok := levelIcons.Load(src); ok {
		return v.(*ui.SVG)
	}
	v, _ := levelIcons.LoadOrStore(src, ui.MustParseSVG([]byte(src)))
	return v.(*ui.SVG)
}
