// Package colwidth widens table columns whose widths were chosen for
// their Chinese titles, so a longer title in another language (状态 →
// "Status", 请求数 → "Requests") is not cut in its header.
package colwidth

import (
	"math"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

type measureKey struct {
	text   string
	font   string
	locale string
	size   float32
	weight int
	tnum   bool
}

var (
	measureMu    sync.Mutex
	measureCache = make(map[measureKey]float32, 128)
)

const maxMeasureCache = 512

func measureCached(c *ui.Context, text, font string, size float32, weight int, tnum bool) float32 {
	t := c.Theme()
	rf, rs := font, size
	if rf == "" {
		rf = t.Font
	}
	if rs == 0 {
		rs = t.FontSize
	}
	k := measureKey{text: text, font: rf, locale: c.Locale(), size: rs, weight: weight, tnum: tnum}
	measureMu.Lock()
	if w, ok := measureCache[k]; ok {
		measureMu.Unlock()
		return w
	}
	measureMu.Unlock()

	span := ui.Span{Text: text, Font: font, Size: size, Weight: weight}
	if tnum {
		span.Features = "tnum"
	}
	w, _ := c.MeasureText(0, span)
	measureMu.Lock()
	if len(measureCache) >= maxMeasureCache {
		clear(measureCache)
	}
	measureCache[k] = w
	measureMu.Unlock()
	return w
}

// Fit returns cols, already translated (env.I18nColumns), with each
// fixed-width or minimum-width column at least as wide as its title
// needs in the header: the title in the header's size (env.TableHead) and weight, and the header's
// padding (ui.Table: Space(2.5) on each side). The sort arrow is not
// counted, as the Chinese widths never counted it: a column wide enough
// keeps its width, so the Chinese layout does not change. cols is changed
// in place: pass a copy, as env.I18nColumns returns.
func Fit(c *ui.Context, cols []ui.TableColumn) []ui.TableColumn {
	for i := range cols {
		col := &cols[i]
		if col.Title == "" || (col.Width == 0 && col.MinWidth == 0) {
			continue
		}
		need := titleWidth(c, col.Title)
		switch {
		case col.Width > 0 && col.Width < need:
			col.Width = need
		case col.Width == 0 && col.MinWidth < need:
			col.MinWidth = need
		}
	}
	return cols
}

// titleWidth is what a column's title needs in the header.
func titleWidth(c *ui.Context, title string) float32 {
	size, _ := env.TextStyle(c, env.TextCaption) // env.TableHead
	return float32(math.Ceil(float64(measureCached(c, title, "", size, 600, false) + 2*c.Theme().Space(2.5) + 1)))
}

// Figures widens, in place, the fixed-width columns whose figures do not
// fit: samples holds the widest text of a column by its ID. The widths are
// chosen in the system font of macOS; that of Linux is larger and wider.
func Figures(c *ui.Context, cols []ui.TableColumn, samples map[string]string) []ui.TableColumn {
	t := c.Theme()
	for i := range cols {
		if s := samples[cols[i].ID]; s != "" && cols[i].Width > 0 {
			w := measureCached(c, s, "", t.FontSize, 0, true) + 2*t.Space(2.5)
			cols[i].Width = max(cols[i].Width, float32(math.Ceil(float64(w))))
		}
	}
	return cols
}

// Shrink narrows, in place, the columns ids until cols take no more than
// room, each in proportion to what it has beyond its title: for columns of
// texts, which are cut with a tooltip rather than wrong as a cut figure is.
func Shrink(c *ui.Context, cols []ui.TableColumn, room float32, ids ...string) []ui.TableColumn {
	spare := make([]float32, len(cols))
	var excess, total float32
	for i, col := range cols {
		w := max(col.Width, col.MinWidth)
		excess += w
		if slices.Contains(ids, col.ID) {
			spare[i] = max(w-titleWidth(c, col.Title), 0)
			total += spare[i]
		}
	}
	excess -= room
	if excess <= 0 || total <= 0 {
		return cols
	}
	part := min(excess/total, 1)
	for i := range cols {
		cut := min(float32(math.Ceil(float64(spare[i]*part))), spare[i])
		if cols[i].Width > 0 {
			cols[i].Width -= cut
		} else {
			cols[i].MinWidth -= cut
		}
	}
	return cols
}

// Text returns the width in DIPs that the widest of texts takes in the
// font family at size, rounded up, with pad added: for a column of
// labels that must line up without a table.
func Text(c *ui.Context, family string, size, pad float32, texts ...string) float32 {
	return Weighted(c, family, size, 0, pad, texts...)
}

// Weighted is Text for labels drawn in the font weight given.
func Weighted(c *ui.Context, family string, size float32, weight int, pad float32, texts ...string) float32 {
	var widest float32
	for _, s := range texts {
		if w := measureCached(c, s, family, size, weight, false); w > widest {
			widest = w
		}
	}
	return float32(math.Ceil(float64(widest))) + pad
}

// MeasureCacheLen returns the number of entries currently held in the
// process-wide text measurement cache. Intended for diagnostics and tests.
func MeasureCacheLen() int {
	measureMu.Lock()
	defer measureMu.Unlock()
	return len(measureCache)
}

// FittedCols caches the result of Fit across frames until the UI language,
// locale, relevant theme metrics (Font, FontSize, Spacing) or the size of the
// titles change, or
// Invalidate is called. It is owned by a single view on the UI thread and
// requires no locking.
type FittedCols struct {
	valid   bool
	cols    []ui.TableColumn
	lang    string
	locale  string
	font    string
	size    float32
	caption float32 // the titles' size
	spacing float32
}

// Get returns the cached fitted columns if the language, locale, and theme
// metrics match; otherwise it calls build to construct the translated column
// slice, fits it with Fit, caches the result, and returns it.
func (f *FittedCols) Get(c *ui.Context, build func() []ui.TableColumn) []ui.TableColumn {
	lang := i18n.Lang()
	locale := c.Locale()
	t := c.Theme()
	caption, _ := env.TextStyle(c, env.TextCaption)
	if f.valid && f.caption == caption && f.lang == lang && f.locale == locale && f.font == t.Font && f.size == t.FontSize && f.spacing == t.Spacing {
		return f.cols
	}
	f.cols = Fit(c, build())
	f.lang = lang
	f.locale = locale
	f.font = t.Font
	f.size, f.caption = t.FontSize, caption
	f.spacing = t.Spacing
	f.valid = true
	return f.cols
}

// Invalidate clears the cached columns so the next Get rebuilds and re-fits them.
func (f *FittedCols) Invalidate() {
	f.valid = false
	f.cols = nil
}
