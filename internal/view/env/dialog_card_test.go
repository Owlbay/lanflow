package env_test

import (
	"image/color"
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
				var in, before, after ui.Handle
				place := map[string]ui.Rect{} // as drawn last
				card := func(c *ui.Context, h *ui.Handle) {
					env.Card(c).Size(120, 60).Bind(h)
				}
				tt := frame(form, dark, ui.Preferences{HighContrast: high, ReduceMotion: true}, func(c *ui.Context) {
					k = *env.Tokens(c)
					for name, h := range map[string]ui.Handle{"in": in, "before": before, "after": after} {
						if b := h.Bounds(c); b.W > 0 {
							place[name] = b
						}
					}
					ui.Column(c).Gap(30).Padding(10).Children(func() {
						card(c.Key("before"), &before)
						env.Dialog(c.Key("dialog"), &open, env.DialogOptions{Title: "对话框", Width: 300}, func() {
							card(c, &in)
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
				if ground == k.Float || ground == k.Track {
					t.Errorf("form %d dark=%v high=%v: a card in a dialog is %v, as the dialog (%v) or its controls (%v)", form, dark, high, ground, k.Float, k.Track)
				}
				// Flat: the dialog's own color right under it.
				edge := at("in", 60, 61)
				if edge != k.Float {
					t.Errorf("form %d dark=%v high=%v: under the card is %v, want the dialog's %v", form, dark, high, edge, k.Float)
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

// TestDialogGrounds: the fields, the segmented controls, the buttons on a card
// and the long texts of a dialog stand out from what they lie on, the dialog
// itself or a block sunk into it.
func TestDialogGrounds(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, dark := range []bool{false, true} {
			open := true
			var k env.TokenSet
			handles := map[string]*ui.Handle{}
			places := map[string]ui.Rect{}
			text := ""
			var edge, hair ui.Color
			bind := func(name string, el ui.Element) {
				h := handles[name]
				if h == nil {
					h = &ui.Handle{}
					handles[name] = h
				}
				el.Bind(h)
			}
			controls := func(c *ui.Context, where string) {
				bind(where+"input", env.Input(c.Key("in"), &text, "").Label(where+"input"))
				bind(where+"segment", env.Segment(c.Key("seg"), []string{"甲", "乙"}, 1, func(int) {}))
				bind(where+"button", env.Button(c.Key("btn"), env.Btn{Kind: env.Secondary, OnCard: true, Label: "按钮"}))
			}
			tt := frame(form, dark, ui.Preferences{ReduceMotion: true}, func(c *ui.Context) {
				k = *env.Tokens(c)
				for name, h := range handles {
					if b := h.Bounds(c); b.W > 0 {
						places[name] = b
					}
				}
				env.Dialog(c.Key("dialog"), &open, env.DialogOptions{Title: "对话框", Width: 340}, func() {
					ui.Column(c.Key("plain")).Gap(8).AlignItems(ui.Start).Children(func() {
						controls(c, "")
						edge = env.Edge(c)
						bind("long", ui.Column(c).Width(200).Children(func() { env.LongText(c, "长文", false) }))
					})
					env.Card(c).Padding(12).Gap(8).AlignItems(ui.Start).Children(func() {
						controls(c, "sunk ")
						hair = env.CardHair(c)
						bind("sunk plain button", env.Button(c, env.Btn{Kind: env.Secondary, Label: "按钮"}))
					})
				}, nil)
			})
			tt.SetSize(700, 800)
			tt.Frame()
			tt.Frame()
			check := func(name string, ground ui.Color) {
				t.Helper()
				b, ok := places[name]
				if !ok {
					t.Fatalf("%s is not drawn", name)
				}
				// Inside its left edge, halfway down: its ground and no text.
				px := tt.Image().RGBAAt(int(b.X+5), int(b.Y+b.H/2))
				if got := (ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}); got == ground {
					t.Errorf("form %d dark=%v: %s is %v, as what it lies on", form, dark, name, got)
				}
			}
			// The slider of a segmented control, the second of its two chosen,
			// against its slot beside it.
			for _, name := range []string{"segment", "sunk segment"} {
				b := places[name]
				at := func(x float32) color.RGBA { return tt.Image().RGBAAt(int(x), int(b.Y+b.H/2)) }
				if slot, slider := at(b.X+5), at(b.X+b.W-8); slot == slider {
					t.Errorf("form %d dark=%v: the %s's slider is %v, as its slot", form, dark, name, slider)
				}
			}
			// The lines: around a box in the dialog, between a card's rows.
			if dark {
				if r := contrastOf(edge, k.Float); r < 1.32 {
					t.Errorf("form %d: an edge in a dialog is %.2f:1", form, r)
				}
				if r := contrastOf(hair, k.FloatSunk); r < 1.2 {
					t.Errorf("form %d: a line in a dialog's card is %.2f:1", form, r)
				}
			}
			for _, name := range []string{"input", "segment", "button", "long"} {
				check(name, k.Float)
			}
			for _, name := range []string{"sunk input", "sunk segment", "sunk button", "sunk plain button"} {
				check(name, k.FloatSunk)
			}
		}
	}
}
