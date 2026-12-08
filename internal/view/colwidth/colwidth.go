// Package colwidth widens table columns whose widths were chosen for
// their Chinese titles, so a longer title in another language (状态 →
// "Status", 请求数 → "Requests") is not cut in its header.
package colwidth

import (
	"math"
	"sync"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

type measureKey struct {
	text   string
	font   string
	locale string
	size   float32
	weight int
}

var (
	measureMu    sync.Mutex
	measureCache = make(map[measureKey]float32, 128)
)

const maxMeasureCache = 512

func measureCached(c *ui.Context, text, font string, size float32, weight int) float32 {
	t := c.Theme()
	rf, rs := font, size
	if rf == "" {
		rf = t.Font
	}
	if rs == 0 {
		rs = t.FontSize
	}
	k := measureKey{text: text, font: rf, locale: c.Locale(), size: rs, weight: weight}
	measureMu.Lock()
	if w, ok := measureCache[k]; ok {
		measureMu.Unlock()
		return w
	}
	measureMu.Unlock()

	w, _ := c.MeasureText(0, ui.Span{Text: text, Font: font, Size: size, Weight: weight})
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
// needs in the header: the title in the header's weight and the header's
// padding (ui.Table: Space(2.5) on each side). The sort arrow is not
// counted, as the Chinese widths never counted it: a column wide enough
// keeps its width, so the Chinese layout does not change. cols is changed
// in place: pass a copy, as env.I18nColumns returns.
func Fit(c *ui.Context, cols []ui.TableColumn) []ui.TableColumn {
	t := c.Theme()
	pad := 2*t.Space(2.5) + 1
	for i := range cols {
		col := &cols[i]
		if col.Title == "" || (col.Width == 0 && col.MinWidth == 0) {
			continue
		}
		w := measureCached(c, col.Title, "", t.FontSize, 600)
		need := float32(math.Ceil(float64(w + pad)))
		switch {
		case col.Width > 0 && col.Width < need:
			col.Width = need
		case col.Width == 0 && col.MinWidth < need:
			col.MinWidth = need
		}
	}
	return cols
}

// Text returns the width in DIPs that the widest of texts takes in the
// font family at size, rounded up, with pad added: for a column of
// labels that must line up without a table.
func Text(c *ui.Context, family string, size, pad float32, texts ...string) float32 {
	var widest float32
	for _, s := range texts {
		if w := measureCached(c, s, family, size, 0); w > widest {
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
// locale, or relevant theme metrics (Font, FontSize, Spacing) change, or
// Invalidate is called. It is owned by a single view on the UI thread and
// requires no locking.
type FittedCols struct {
	valid   bool
	cols    []ui.TableColumn
	lang    string
	locale  string
	font    string
	size    float32
	spacing float32
}

// Get returns the cached fitted columns if the language, locale, and theme
// metrics match; otherwise it calls build to construct the translated column
// slice, fits it with Fit, caches the result, and returns it.
func (f *FittedCols) Get(c *ui.Context, build func() []ui.TableColumn) []ui.TableColumn {
	lang := i18n.Lang()
	locale := c.Locale()
	t := c.Theme()
	if f.valid && f.lang == lang && f.locale == locale && f.font == t.Font && f.size == t.FontSize && f.spacing == t.Spacing {
		return f.cols
	}
	f.cols = Fit(c, build())
	f.lang = lang
	f.locale = locale
	f.font = t.Font
	f.size = t.FontSize
	f.spacing = t.Spacing
	f.valid = true
	return f.cols
}

// Invalidate clears the cached columns so the next Get rebuilds and re-fits them.
func (f *FittedCols) Invalidate() {
	f.valid = false
	f.cols = nil
}
