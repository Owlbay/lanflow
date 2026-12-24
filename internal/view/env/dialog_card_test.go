package env_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestCardInDialog: a card in a dialog or a sheet is gray and flat, a card on
// the page next to it is not, and what lies on it stands out from it.
func TestCardInDialog(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, dark := range []bool{false, true} {
			for _, high := range []bool{false, true} {
				open, form := true, form
				var k env.TokenSet
				var in, info, before, after ui.Handle
				place := map[string]ui.Rect{} // as drawn last
				card := func(c *ui.Context, h *ui.Handle) {
					env.Card(c).Size(120, 60).Bind(h)
				}
				tt := frame(form, dark, ui.Preferences{HighContrast: high, ReduceMotion: true}, func(c *ui.Context) {
					k = *env.Tokens(c)
					for name, h := range map[string]ui.Handle{"in": in, "info": info, "before": before, "after": after} {
						if b := h.Bounds(c); b.W > 0 {
							place[name] = b
						}
					}
					ui.Column(c).Gap(30).Padding(10).Children(func() {
						card(c.Key("before"), &before)
						env.Dialog(c.Key("dialog"), &open, env.DialogOptions{Title: "对话框", Width: 300}, func() {
							card(c, &in)
							ui.Row(c).Children(func() {
								env.InfoCard(c.Key("info"), "卡片", func() { ui.Box(c).Size(1, 1).Bind(&info) }, func() {})
							})
						}, nil)
						card(c.Key("after"), &after)
					})
				})
				tt.SetSize(700, 700)
				tt.Frame()
				tt.Frame()
				at := func(name string, dx, dy float32) ui.Color {
					t.Helper()
					b, ok := place[name]
					if !ok {
						t.Fatalf("%s is not drawn", name)
					}
					px := tt.Image().RGBAAt(int(b.X+dx), int(b.Y+dy))
					return ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}
				}
				ground := at("in", 60, 30)
				if ground == k.Card || ground == k.Track {
					t.Errorf("form %d dark=%v high=%v: a card in a dialog is %v, as the dialog (%v) or its controls (%v)", form, dark, high, ground, k.Card, k.Track)
				}
				if got := at("info", -4, 0); got != ground {
					t.Errorf("form %d dark=%v high=%v: an InfoCard in a dialog is %v, want %v", form, dark, high, got, ground)
				}
				// Flat: the dialog's own color right under it.
				edge := at("in", 60, 61)
				if edge != k.Card {
					t.Errorf("form %d dark=%v high=%v: under the card is %v, want the dialog's %v", form, dark, high, edge, k.Card)
				}
				if high {
					if got := at("in", 60, 0.5); got != k.Outline {
						t.Errorf("form %d dark=%v: the card's edge is %v, want the outline %v", form, dark, got, k.Outline)
					}
				}
				for name, text := range map[string]ui.Color{
					"Text": k.Text, "Muted": k.Muted, "Nav": k.Nav, "AccentText": k.AccentText,
					"OkText": k.OkText, "WarnText": k.WarnText, "BadText": k.BadText,
				} {
					if r := contrastOf(text, ground); r < 4.5 {
						t.Errorf("dark=%v high=%v: %s on a card in a dialog is %.2f:1, want 4.5:1", dark, high, name, r)
					}
				}
				open = false
				tt.Frame()
				tt.Advance(time.Second) // the dialog leaves
				tt.Frame()
				for _, name := range []string{"before", "after"} {
					if got := at(name, 60, 30); got != k.Card {
						t.Errorf("form %d dark=%v high=%v: the page's card %s the dialog is %v, want %v", form, dark, high, name, got, k.Card)
					}
				}
			}
		}
	}
}
