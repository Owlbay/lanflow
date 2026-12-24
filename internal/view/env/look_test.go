package env_test

import (
	"image"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

func shows(img *image.RGBA, col ui.Color) bool {
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] == col.R && img.Pix[i+1] == col.G && img.Pix[i+2] == col.B {
			return true
		}
	}
	return false
}

// One frame in another look than the current one takes all its colors from
// that: the tokens, the theme and what has a theme alone. The next has the
// current look again.
func TestApplyThemeAs(t *testing.T) {
	odd := [4]ui.Color{ui.Hex("#7FA800"), ui.Hex("#000000"), ui.Hex("#4E6600"), ui.Hex("#D6F56B")}
	defer env.TryAccent("odd", odd, odd)()
	for _, high := range []bool{false, true} {
		as := &env.Look{Accent: "", Dark: true}
		var k *env.TokenSet
		var got env.Look
		var status ui.Color
		tt := ui.NewTesterWith(func(c *ui.Context) {
			if as != nil {
				env.ApplyThemeAs(c, env.FormPhone, *as)
			} else {
				env.ApplyTheme(c, env.FormPhone)
			}
			k, got = env.Tokens(c), env.LookOf(c)
			status = env.StatusText(c.Theme(), c.Theme().Accent)
			env.Button(c, env.Btn{Label: "连接"})
		}, 200, 100, ui.TesterOptions{Preferences: ui.Preferences{HighContrast: high}})
		tt.Frame()
		if got != *as || k.Accent != ui.Hex("#2F69F2") || k == env.TokensFor(true, high) {
			t.Errorf("high=%v: the look is %+v with accent %v, want the default's dark one", high, got, k.Accent)
		}
		if status != k.AccentText || !shows(tt.Image(), k.Accent) || !shows(tt.Image(), k.Bg) {
			t.Errorf("high=%v: status text %v, or the picture, is not of the look asked for", high, status)
		}
		as = nil
		tt.Frame()
		if want := (env.Look{Accent: "odd"}); got != want || k != env.TokensFor(false, high) || k.Accent != odd[0] || status != odd[2] {
			t.Errorf("high=%v: afterwards the look is %+v with accent %v, want %+v", high, got, k.Accent, want)
		}
		if !shows(tt.Image(), odd[0]) {
			t.Errorf("high=%v: the button is not in the current accent", high)
		}
	}
}

// An empty field's text is not as strong as what is typed, under increased
// contrast too; the rest of the window's gray text is.
func TestPlaceholderColor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var empty string
		var k *env.TokenSet
		var muted ui.Color
		field := func(c *ui.Context) { env.SearchBox(c, &empty, "███").Width(200) }
		tt := frame(env.FormDesktop, dark, ui.Preferences{HighContrast: true}, func(c *ui.Context) {
			k = env.Tokens(c)
			field(c)
			ui.Box(c).Size(10, 10).Draw(func(p *ui.Painter, _ ui.Rect) { muted = p.Theme().TextMuted })
		})
		for name, view := range map[string]func(c *ui.Context){
			"SearchBox": field,
			"Input":     func(c *ui.Context) { env.Input(c, &empty, "").Placeholder("██████") },
		} {
			field = view
			tt.Frame()
			// Past the search icon and inside the edge, whose colors are
			// Text and that of the placeholder.
			words := image.NewRGBA(image.Rect(0, 0, 100, 16))
			draw.Draw(words, words.Bounds(), tt.Image(), image.Pt(38, 8), draw.Src)
			if !shows(words, k.Placeholder) || shows(words, k.Text) {
				t.Errorf("dark=%v: %s does not show its placeholder in %v alone", dark, name, k.Placeholder)
			}
			if muted != k.Muted {
				t.Errorf("dark=%v: after %s gray text is %v, want %v", dark, name, muted, k.Muted)
			}
		}
	}
}

// Under the pointer the primary and the danger button get darker, not
// lighter: their text stays readable.
func TestFillHover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, kind := range []env.ButtonKind{env.Primary, env.Danger} {
			var k *env.TokenSet
			tt := frame(env.FormDesktop, dark, ui.Preferences{}, func(c *ui.Context) {
				k = env.Tokens(c)
				env.Button(c, env.Btn{Kind: kind, Label: "重置"})
			})
			b, _ := tt.AccessByRole(ui.RoleButton, "重置")
			tt.Move(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			tt.Frame()
			face := k.Accent
			if kind == env.Danger {
				face = k.BadFill
			}
			if want := k.FillHover.Over(face); !shows(tt.Image(), want) {
				t.Errorf("dark=%v: button %d under the pointer is not %v", dark, kind, want)
			}
		}
	}
}
