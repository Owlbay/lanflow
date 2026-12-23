package env

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// The narrowest a header's search field gets: SearchMinWidth while it is
// empty, searchTypedWidth with a query, below which its input (never under
// 60 wide) pushes the clear button over the next control.
const (
	SearchMinWidth   = 76
	searchTypedWidth = 121
)

// SearchFit sizes the search field of a page's header that lays its controls
// out itself. HeaderTools does so for the others, and with it 160 at least;
// this goes once 连接 and 抓包 use it.
type SearchFit struct {
	// Tight reports that the header's status text does not fit even beside
	// the narrowest field: the controls after it give up spare (Fit).
	Tight bool
	w     float32
}

// Fit makes the search field widest, or as much narrower as the header needs
// to show its status text whole, down to its minimum (docs/design.md §4):
// only then is the status cut. The toolbar does not shrink its controls
// (those that do not fit go to its menu), so the room is worked out here,
// from the texts and the controls of the last frame. last is the header's
// last control; spare is how much narrower the controls are while Tight.
func (f *SearchFit) Fit(c *ui.Context, page ui.Element, title, status, query string, search, last ui.Element, widest, spare float32) {
	// PageHeader's padding, a gap after the title and around the spacer; and 1
	// for rounding.
	chrome := 2*Sizes(c).PagePad + 3*headerGap + 1
	widest = max(widest, SearchBoxMin)
	width, narrowest, tight := widest, float32(SearchMinWidth), f.Tight
	if query != "" {
		narrowest = searchTypedWidth
	}
	// What follows the field; unknown on the first frame.
	end, from := last.Bounds(), search.Bounds()
	if rest := end.X + end.W - (from.X + from.W); from.W > 0 && rest > 0 {
		size, weight := TextStyle(c, TextTitle)
		tw, _ := c.MeasureText(0, ui.Span{Text: title, Size: size, Weight: weight, Features: "tnum"})
		size, weight = TextStyle(c, TextCaption)
		sw, _ := c.MeasureText(0, ui.Span{Text: status, Size: size, Weight: weight, Features: "tnum"})
		room := page.Bounds().W - chrome - tw - sw - rest
		if f.Tight {
			room -= spare // as with the controls whole
		}
		if tight = spare > 0 && room < narrowest; tight {
			room += spare
		}
		width = min(widest, max(narrowest, float32(math.Floor(float64(room)))))
	}
	search.Width(width)
	if width != f.w || tight != f.Tight {
		f.w, f.Tight = width, tight
		c.Invalidate() // the controls move: fit again with their new places
	}
}
