package env

import (
	"embed"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// The flags are part of the app: Windows has none in its fonts, and none is
// ever loaded from the net. They are round, from circle-flags (MIT).
//
//go:embed flags/*.svg
var flagFiles embed.FS

const flagBitmapSize = 128

var (
	flagMu      sync.Mutex
	flagSVGs    = map[string]*ui.SVG{}    // parsed SVGs, keyed by uppercase ISO code
	flagBitmaps = map[string]*ui.Bitmap{} // rasterized bitmaps, keyed by uppercase ISO code; nil for a code without one
)

// flagSVGOf parses and caches the embedded round flag SVG for an ISO country code.
func flagSVGOf(code string) *ui.SVG {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil
	}
	flagMu.Lock()
	defer flagMu.Unlock()
	s, ok := flagSVGs[code]
	if !ok {
		if b, err := flagFiles.ReadFile("flags/" + strings.ToLower(code) + ".svg"); err == nil {
			s, _ = ui.ParseSVG(b)
		}
		flagSVGs[code] = s
	}
	return s
}

// flagOf returns a pre-rasterized bitmap for an ISO country code, nil where there
// is none. Using *ui.Bitmap routes flags through the same GPU texture pipeline
// as app icons and the globe ground, avoiding SVG <mask> re-rasterization and
// fractional-DPR cache thrashing on real mobile devices.
func flagOf(code string) *ui.Bitmap {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil
	}
	flagMu.Lock()
	bm, ok := flagBitmaps[code]
	flagMu.Unlock()
	if ok {
		return bm
	}
	s := flagSVGOf(code)
	if s != nil {
		bm = ui.NewBitmap(s.Image(flagBitmapSize, flagBitmapSize, nil))
	}
	flagMu.Lock()
	if existing, exists := flagBitmaps[code]; exists {
		flagMu.Unlock()
		return existing
	}
	flagBitmaps[code] = bm
	flagMu.Unlock()
	return bm
}

// HasFlag reports whether an embedded round flag exists for the ISO country
// code.
func HasFlag(code string) bool { return flagSVGOf(code) != nil }

// Flag draws the round flag of an ISO country code, named for screen readers
// and in its tooltip. It reports false, and draws nothing, where there is none.
func Flag(c *ui.Context, code string, size float32) bool {
	bm := flagOf(code)
	if bm == nil {
		return false
	}
	name := CountryText(strings.ToUpper(strings.TrimSpace(code)))
	ui.Image(c, bm).Size(size, size).Shrink(0).Label(name).Tooltip(name)
	return true
}

// FlagIcon draws the round flag of an ISO country code as decoration beside a
// node's name, hidden from screen readers and without a tooltip of its own. It
// reports false, and draws nothing, where there is none.
func FlagIcon(c *ui.Context, code string, size float32) bool {
	bm := flagOf(code)
	if bm == nil {
		return false
	}
	ui.Image(c, bm).Size(size, size).Shrink(0).AccessHidden(true)
	return true
}

// FlagTile is the flag of a country at the start of a row, or a Tile with
// code where there is none.
func FlagTile(c *ui.Context, code string) {
	if !Flag(c, code, tileSize) {
		Tile(c, code)
	}
}

// IPKindText names a kind of address (model.IPKind*).
func IPKindText(kind string) string {
	switch kind {
	case model.IPKindDatacenter:
		return i18n.T("机房")
	case model.IPKindResidential:
		return i18n.T("住宅")
	case model.IPKindISP:
		return i18n.T("运营商网络|类型")
	case model.IPKindMobile:
		return i18n.T("移动网络")
	case model.IPKindConflict:
		return i18n.T("来源不一致")
	}
	return i18n.T("未知")
}

// CountryText names a country for the UI: the Chinese name in Chinese,
// the ISO code in the other languages (the geo tables carry only Chinese
// names).
func CountryText(cc string) string {
	if cc == "" {
		return "—"
	}
	if i18n.Lang() != i18n.ZH {
		return cc
	}
	if n := geo.CountryName(cc); n != "" {
		return n
	}
	return cc
}
