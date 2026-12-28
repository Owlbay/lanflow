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

var (
	flagMu sync.Mutex
	flags  = map[string]*ui.SVG{} // those shown so far; nil for a code without one
)

// flagOf is the flag of an ISO country code, nil where there is none.
func flagOf(code string) *ui.SVG {
	flagMu.Lock()
	defer flagMu.Unlock()
	f, ok := flags[code]
	if !ok {
		if b, err := flagFiles.ReadFile("flags/" + strings.ToLower(code) + ".svg"); err == nil {
			f, _ = ui.ParseSVG(b)
		}
		flags[code] = f
	}
	return f
}

// HasFlag reports whether an embedded round flag exists for the ISO country
// code.
func HasFlag(code string) bool { return code != "" && flagOf(code) != nil }

// Flag draws the round flag of an ISO country code, named for screen readers
// and in its tooltip. It reports false, and draws nothing, where there is none.
func Flag(c *ui.Context, code string, size float32) bool {
	f := flagOf(code)
	if f == nil {
		return false
	}
	name := CountryText(code)
	ui.Image(c, f).Size(size, size).Shrink(0).Label(name).Tooltip(name)
	return true
}

// FlagIcon draws the round flag of an ISO country code as decoration beside a
// node's name, hidden from screen readers and without a tooltip of its own. It
// reports false, and draws nothing, where there is none.
func FlagIcon(c *ui.Context, code string, size float32) bool {
	f := flagOf(code)
	if f == nil {
		return false
	}
	ui.Image(c, f).Size(size, size).Shrink(0).AccessHidden(true)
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
