package env

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Small helpers several pages share.

// Dash returns s, or "—" for an empty value.
func Dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// FlagPrefix returns the flag of a country code followed by a space, or
// "" for an unknown code, to put before a place's name.
func FlagPrefix(cc string) string {
	if f := geo.Flag(cc); f != "" {
		return f + " "
	}
	return ""
}

// FlagPrefixFor returns FlagPrefix(cc) on macOS, and "" on platforms whose
// system emoji font lacks regional-indicator flag glyphs (Windows renders raw
// ASCII country codes that duplicate English country labels).
func FlagPrefixFor(mac bool, cc string) string {
	if !mac {
		return ""
	}
	return FlagPrefix(cc)
}

// RevealInFolder opens path's enclosing folder in the system file manager,
// falling back to opening the parent directory when path itself does not exist.
func RevealInFolder(path string) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		_ = mygo.Shell.OpenPath(filepath.Dir(path))
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

// ModeName names a proxy mode: 规则, 全局 or 直连.
func ModeName(m model.Mode) string {
	switch m {
	case model.ModeGlobal:
		return i18n.T("全局")
	case model.ModeDirect:
		return i18n.T("直连")
	default:
		return i18n.T("规则")
	}
}

// Highlight draws text in color with the case-insensitive matches of q
// marked, for the rows a search filters.
func Highlight(c *ui.Context, text, q string, color ui.Color) ui.Element {
	if q == "" {
		return ui.Text(c, text).TextColor(color)
	}
	mark := Tokens(c).Warn.Alpha(0.35)
	lower, lq := strings.ToLower(text), strings.ToLower(q)
	if len(lower) != len(text) {
		// A case change altered the byte length (rare letters): mark nothing
		// rather than cut a character apart.
		return ui.Text(c, text).TextColor(color)
	}
	var spans []ui.Span
	for i := 0; i < len(text); {
		j := strings.Index(lower[i:], lq)
		if j < 0 {
			spans = append(spans, ui.Span{Text: text[i:], Color: color})
			break
		}
		if j > 0 {
			spans = append(spans, ui.Span{Text: text[i : i+j], Color: color})
		}
		spans = append(spans, ui.Span{Text: text[i+j : i+j+len(lq)], Color: color, Background: mark})
		i += j + len(lq)
	}
	return ui.RichText(c, spans...)
}

// StatusText returns the color small text takes for col, one of the theme's
// status colors: its *Text token, at 4.5:1 at least on the page, on a card
// and on the status's *Soft tint, where col itself is only bright enough for
// dots, icons and fills. TextMuted is a text color already; another color is
// mixed with the text's.
func StatusText(t *ui.Theme, col ui.Color) ui.Color {
	k := tokensOf(t)
	switch col {
	case t.Success:
		return k.OkText
	case t.Warning:
		return k.WarnText
	case t.Danger:
		return k.BadText
	case t.Accent:
		return k.AccentText
	case t.TextMuted:
		return col
	}
	return col.Mix(t.Text, 0.35)
}

// InfoCard is a card sharing its row with others: a title with right (tags,
// a spinner, a link) at its end, then body.
func InfoCard(c *ui.Context, title string, right func(), body func()) {
	Card(c).Grow(1).Basis(0).Padding(Sizes(c).CardPad).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(20).Children(func() {
			Text(c, TextSection, title).Grow(1)
			if right != nil {
				right()
			}
		})
		body()
	})
}

// KV is a key-value line: the key muted in a column labelW wide, the
// value (if any) selectable, and extra after it. A oneLine value is cut
// to one line; otherwise it wraps.
func KV(c *ui.Context, k, v string, labelW float32, oneLine bool, extra func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		key := Text(c, TextCaption, k).Width(labelW).Shrink(0).TextColor(Tokens(c).Muted)
		if oneLine {
			key.SingleLine()
		}
		if v != "" {
			val := Num(c, TextCaption, v).Selectable()
			if oneLine {
				val.SingleLine().Shrink(1)
			}
		}
		if extra != nil {
			extra()
		}
	})
}

// HorizontalWheel maps vertical mouse-wheel scrolling over a horizontal scroll
// strip to horizontal offset changes when the strip overflows, while letting
// vertical scroll pass through when there is no horizontal overflow.
func HorizontalWheel(el ui.Element, st *ui.ScrollState) ui.Element {
	if st == nil {
		return el
	}
	return el.TrackScroll(st).HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 || st.MaxX <= 0 {
			return false
		}
		st.X = max(0, min(st.X+ev.DY, st.MaxX))
		return true
	})
}
