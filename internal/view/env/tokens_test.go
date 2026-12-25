package env_test

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// linear undoes sRGB's gamma for one channel.
func linear(v uint8) float64 {
	s := float64(v) / 255
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

// luminance is WCAG's relative luminance of an opaque color.
func luminance(c ui.Color) float64 {
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func contrastOf(a, b ui.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// frame builds one frame of a window of form and calls view in it.
func frame(form env.Form, dark bool, p ui.Preferences, view func(c *ui.Context)) *ui.Tester {
	return ui.NewTesterWith(envtest.Themed(form, view), 400, 300, ui.TesterOptions{Dark: dark, Preferences: p})
}

// faintOn are the texts below 4.5:1 on a ground, by appearance, which are
// therefore not put there (DESIGN.md §2).
var faintOn = map[bool]map[string][]string{
	false: {
		"Muted":  {"Selected", "Selected+Hover", "Track+Hover"},
		"OkText": {"Selected", "Selected+Hover", "Track+Hover", "Bg+Hover"},
	},
	true: {"Muted": {"Selected+Hover"}},
}

// Every accent, in both appearances, with and without increased contrast:
// texts at 4.5:1, under the pointer too, what is drawn at 3:1.
func TestTokenContrast(t *testing.T) {
	env.EachAccent(func(id string) {
		for _, dark := range []bool{false, true} {
			for _, high := range []bool{false, true} {
				t.Run(fmt.Sprintf("accent=%q dark=%v high=%v", id, dark, high), func(t *testing.T) { tokenContrast(t, dark, high) })
			}
		}
	})
}

func tokenContrast(t *testing.T, dark, high bool) {
	var k env.TokenSet
	var th ui.Theme
	var ct editor.Theme
	frame(env.FormDesktop, dark, ui.Preferences{HighContrast: high}, func(c *ui.Context) {
		k, th, ct = *env.Tokens(c), *c.Theme(), *env.CodeTheme(c)
	})
	least := func(want float64, name string, col, on ui.Color) {
		t.Helper()
		if r := contrastOf(col, on); r < want {
			t.Errorf("%s is %.2f:1, want %v:1", name, r, want)
		}
	}
	check := func(name string, text, on ui.Color) { t.Helper(); least(4.5, name, text, on) }

	grounds := map[string]ui.Color{"Bg": k.Bg, "Card": k.Card, "Track": k.Track, "Selected": k.Selected}
	for bg, on := range maps.Clone(grounds) {
		grounds[bg+"+Hover"] = k.Hover.Over(on)
	}
	for bg, on := range grounds {
		for name, text := range map[string]ui.Color{
			"Text": k.Text, "Muted": k.Muted, "Nav": k.Nav, "AccentText": k.AccentText,
			"OkText": k.OkText, "WarnText": k.WarnText, "BadText": k.BadText,
		} {
			if !slices.Contains(faintOn[dark][name], bg) {
				check(name+" on "+bg, text, on)
			} else if r := contrastOf(text, on); !high && r >= 4.5 {
				t.Errorf("%s on %s is %.2f:1 now: allow it here and in DESIGN.md", name, bg, r)
			}
		}
		check("MarkText on Mark on "+bg, k.MarkText, k.Mark.Over(on))
		least(3, "Focus on "+bg, k.Focus, on)
	}
	// What floats over the page, and the buttons on it and on a banner.
	// Muted is too faint on a button's ground in the dark: it is not put there.
	for bg, on := range map[string]ui.Color{"Float": k.Float, "FloatSunk": k.FloatSunk, "FloatField": k.FloatField} {
		for name, text := range map[string]ui.Color{
			"Text": k.Text, "Muted": k.Muted, "Nav": k.Nav, "AccentText": k.AccentText,
			"OkText": k.OkText, "WarnText": k.WarnText, "BadText": k.BadText,
		} {
			check(name+" on "+bg, text, on)
			// In the light FloatSunk is Bg, with the same faint pairs.
			if dark || bg != "FloatSunk" || !slices.Contains(faintOn[dark][name], "Bg+Hover") {
				check(name+" on "+bg+"+Hover", text, k.Hover.Over(on))
			}
		}
		least(3, "Focus on "+bg, k.Focus, on)
	}
	check("Placeholder on FloatField", k.Placeholder, k.FloatField)
	check("Placeholder on FloatSunk", k.Placeholder, k.FloatSunk)
	for bg, on := range map[string]ui.Color{"FloatTrack": k.FloatTrack, "SunkTrack": k.SunkTrack} {
		check("Text on "+bg, k.Text, on)
		check("Text on "+bg+"+Hover", k.Text, k.Hover.Over(on))
	}
	for bg, on := range map[string]ui.Color{"AccentSoft": k.AccentSoft, "WarnSoft": k.WarnSoft, "BadSoft": k.BadSoft} {
		check("Text on "+bg, k.Text, on)
		check("Text on BannerTrack on "+bg, k.Text, k.BannerTrack.Over(on))
		check("Text on BannerTrack+Hover on "+bg, k.Text, k.Hover.Over(k.BannerTrack.Over(on)))
	}
	if high {
		for name, col := range map[string]ui.Color{"FloatHair": k.FloatHair, "SunkHair": k.SunkHair} {
			least(3, name+" on Float", col, k.Float)
			least(3, name+" on FloatSunk", col, k.FloatSunk)
		}
	} else if dark && (k.Float == k.Card || k.FloatHair == k.Float || k.SunkHair == k.FloatSunk) {
		t.Errorf("what floats is not told from a card: Float %v, Card %v", k.Float, k.Card)
	}

	check("Text on Thumb", k.Text, k.Thumb)
	check("AccentText on AccentSoft", k.AccentText, k.AccentSoft)
	check("OkText on OkSoft", k.OkText, k.OkSoft)
	check("WarnText on WarnSoft", k.WarnText, k.WarnSoft)
	check("BadText on BadSoft", k.BadText, k.BadSoft)
	check("OnAccent on Accent", k.OnAccent, k.Accent)
	check("OnAccent on Accent+FillHover", k.OnAccent, k.FillHover.Over(k.Accent))
	check("OnDanger on BadFill", k.OnDanger, k.BadFill)
	check("OnDanger on BadFill+FillHover", k.OnDanger, k.FillHover.Over(k.BadFill))
	check("OnToast on Toast", k.OnToast, k.Toast)
	check("Placeholder on Card", k.Placeholder, k.Card)
	check("Placeholder on Track", k.Placeholder, k.Track)

	// What is selected: code in an editor with the focus and without, and
	// what is typed in a field. The selection shows on its ground.
	shows := func(name string, sel, on ui.Color) {
		t.Helper()
		a, b := oklab(sel.Over(on)), oklab(on)
		if d := math.Hypot(math.Hypot(a[0]-b[0], a[1]-b[1]), a[2]-b[2]); d < 0.07 {
			t.Errorf("%s is only %.3f from its ground, want 0.07", name, d)
		}
	}
	for name, sel := range map[string]ui.Color{"Selection": ct.Selection, "InactiveSelection": ct.InactiveSelection} {
		if sel.A != 255 {
			t.Errorf("%s of code is translucent: %v", name, sel)
		}
		check("code on "+name, ct.Text, sel)
		for kind, s := range ct.Tokens {
			check(fmt.Sprintf("token %d on %s", kind, name), s.Color, sel)
		}
		shows(name+" of code", sel, ct.Background)
	}
	if th.Selection != k.Selection {
		t.Errorf("the theme's Selection is %v, want the tokens' %v", th.Selection, k.Selection)
	}
	for bg, on := range map[string]ui.Color{"Bg": k.Bg, "Card": k.Card, "Track": k.Track} {
		check("Text on Selection on "+bg, k.Text, k.Selection.Over(on))
		shows("Selection on "+bg, k.Selection, on)
	}

	// What is drawn.
	drawn := map[string]ui.Color{"Main": k.Main, "Up": k.Up, "Reject": k.Reject, "Other": k.Other}
	for i, col := range k.Routes {
		drawn[fmt.Sprintf("Routes[%d]", i)] = col
	}
	for name, col := range drawn {
		for bg, on := range map[string]ui.Color{"Card": k.Card, "Bg": k.Bg, "Track": k.Track, "Land": k.Land, "Sea": k.Sea} {
			least(3, name+" on "+bg, col, on)
		}
	}
	least(3, "Ring on Card", k.Ring, k.Card)
	least(3, "Ring on Bg", k.Ring, k.Bg)
	least(3, "Accent on Knob", k.Accent, k.Knob)
	if high {
		for name, col := range map[string]ui.Color{"Off": k.Off, "Line": k.Line, "Hair": k.Hair, "Direct": k.Direct, "Ok": k.Ok, "Warn": k.Warn} {
			least(3, name+" on Card", col, k.Card)
			least(3, name+" on Bg", col, k.Bg)
		}
		if k.Placeholder == k.Text {
			t.Error("an empty field looks filled in")
		}
	}

	// MyGo's own widgets and what has a theme alone.
	check("theme AccentText on Accent", th.AccentText, th.Accent)
	check("theme AccentText on AccentHover", th.AccentText, th.AccentHover)
	check("theme InverseText on Inverse", th.InverseText, th.Inverse)
	if th.Focus != k.Focus || th.AccentText != k.OnAccent || th.InverseText != k.OnToast {
		t.Errorf("the theme's Focus %v, AccentText %v and InverseText %v are not the tokens'", th.Focus, th.AccentText, th.InverseText)
	}
}

func TestHighContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var plain, high env.TokenSet
		var th ui.Theme
		tt := frame(env.FormDesktop, dark, ui.Preferences{}, func(c *ui.Context) {
			if c.Preferences().HighContrast {
				high, th = *env.Tokens(c), *c.Theme()
			} else {
				plain = *env.Tokens(c)
			}
			env.Elevate(c, ui.Box(c).Size(100, 60).Margin(20).Background(env.Tokens(c).Card), env.ElevCard)
		})
		edge := func() ui.Color {
			px := tt.Image().RGBAAt(20, 50)
			return ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}
		}
		if got := edge(); got != plain.Card {
			t.Errorf("dark=%v: a card's edge is %v, want its own color %v", dark, got, plain.Card)
		}
		if plain.OutlineWidth != 0 || plain.SwitchOutlineWidth != 0 || plain.RingWidth != 2 || plain.Ring != plain.Accent {
			t.Errorf("dark=%v: outlines without the preference: %+v", dark, plain)
		}
		tt.SetPreferences(ui.Preferences{HighContrast: true})
		tt.Frame()
		if high.Muted != high.Text || th.TextMuted != th.Text || th.Text != high.Text {
			t.Errorf("dark=%v: Muted %v (theme %v), want Text %v", dark, high.Muted, th.TextMuted, high.Text)
		}
		if high.OutlineWidth <= 0 || high.Outline != plain.Muted {
			t.Errorf("dark=%v: outline %v of %v, want > 0 of %v", dark, high.OutlineWidth, high.Outline, plain.Muted)
		}
		if high.SwitchOutlineWidth != 1.5 || high.SwitchOutline != high.Text || high.RingWidth != 3 || high.Ring != high.Text {
			t.Errorf("dark=%v: switch and ring outlines: %+v", dark, high)
		}
		if got := edge(); got != plain.Muted {
			t.Errorf("dark=%v: a card's edge is %v, want the outline %v", dark, got, plain.Muted)
		}
	}
}

func TestTextLevels(t *testing.T) {
	size := func(form env.Form, scale float32, l env.TextLevel) (size float32) {
		frame(form, false, ui.Preferences{TextScale: scale}, func(c *ui.Context) { size, _ = env.TextStyle(c, l) })
		return size
	}
	for _, tc := range []struct {
		form  env.Form
		scale float32
		level env.TextLevel
		want  float32
	}{
		{env.FormDesktop, 1, env.TextTitle, 24},
		{env.FormTablet, 1, env.TextTitle, 28},
		{env.FormPhone, 1, env.TextTitle, 32},
		{env.FormPhone, 1, env.TextControl, 17},
		{env.FormPhone, 1, env.TextSegment, 15},
		{env.FormDesktop, 1.5, env.TextCaption, 18},
		{env.FormDesktop, 3, env.TextBody, 26},   // 2 at most
		{env.FormDesktop, 0.5, env.TextBody, 13}, // 1 at least
		{env.FormPhone, 2, env.TextMini, 22},
		{env.FormPhone, 2, env.TextTabBar, 11},
		{env.FormPhone, 2, env.TextCode, 10},
	} {
		if got := size(tc.form, tc.scale, tc.level); got != tc.want {
			t.Errorf("form %d, scale %v, level %d: size %v, want %v", tc.form, tc.scale, tc.level, got, tc.want)
		}
	}

	// A line is cut at the usual size and wraps when enlarged.
	const long = "一段放不下的文字一段放不下的文字一段放不下的文字一段放不下的文字"
	height := func(scale float32) float32 {
		tt := frame(env.FormDesktop, false, ui.Preferences{TextScale: scale}, func(c *ui.Context) {
			ui.Column(c).Width(200).Children(func() { env.OneLine(c, env.Num(c, env.TextBody, long)) })
		})
		r, ok := tt.Find(long)
		if !ok {
			t.Fatal("text not found")
		}
		return r.H
	}
	if one, two := height(1), height(2); two < 3*one {
		t.Errorf("enlarged text is %v high, one line is %v: it did not wrap", two, one)
	}
}

// MyGo's own widgets take their size from the theme: it grows as far as the
// text levels, and no further.
func TestThemeTextScale(t *testing.T) {
	for scale, want := range map[float32]float32{0.8: 1, 1: 1, 1.5: 1.5, 2: 2, 2.5: 2} {
		var got, body float32
		frame(env.FormDesktop, false, ui.Preferences{TextScale: scale}, func(c *ui.Context) {
			got = c.Theme().FontSize / ui.LightTheme().FontSize
			body, _ = env.TextStyle(c, env.TextBody)
		})
		if got != want || body != 13*want {
			t.Errorf("text scale %v: the theme's text is %v times larger and body text %v, want %v and %v", scale, got, body, want, 13*want)
		}
	}
}

func TestSizesFollowForm(t *testing.T) {
	for form, want := range map[env.Form]float32{env.FormDesktop: 32, env.FormTablet: 44, env.FormPhone: 44} {
		var got float32
		frame(form, false, ui.Preferences{}, func(c *ui.Context) { got = env.Sizes(c).Control })
		if got != want {
			t.Errorf("form %d: controls %v high, want %v", form, got, want)
		}
	}
	// A page built without ApplyTheme has a desktop's.
	ui.NewTester(func(c *ui.Context) {
		if f := env.FormOf(c); f != env.FormDesktop {
			t.Errorf("form %d by default", f)
		}
	}, 400, 300)
}

func TestRouteColorsFor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var th ui.Theme
		var k env.TokenSet
		frame(env.FormDesktop, dark, ui.Preferences{}, func(c *ui.Context) { th, k = *c.Theme(), *env.Tokens(c) })
		exits := []model.ExitRoute{{Node: "B"}, {Node: "A", Main: true}, {Node: "DIRECT"}, {Node: "B"}, {Node: "C"}}
		got := env.RouteColorsFor(&th, exits, "D", "A", "E", "F", "REJECT-DROP")
		for node, want := range map[string]ui.Color{
			"A": k.Main, "B": k.Up, "C": k.Routes[0], "D": k.Routes[1], "E": k.Routes[2], "F": k.Up,
			"DIRECT": k.Direct, "REJECT": k.Reject,
		} {
			if got[node] != want {
				t.Errorf("dark=%v: %s is %v, want %v", dark, node, got[node], want)
			}
		}
		// A page that shows other nodes, in another order, agrees.
		other := env.RouteColorsFor(&th, exits, "C", "B")
		for _, node := range []string{"A", "B", "C"} {
			if other[node] != got[node] {
				t.Errorf("dark=%v: %s is %v on one page and %v on another", dark, node, got[node], other[node])
			}
		}
	}
}

// oklab returns c in the Oklab space, where the distance between two colors
// is about how different they look: 0.02 is barely visible.
func oklab(c ui.Color) [3]float64 {
	return oklabOf([3]float64{linear(c.R), linear(c.G), linear(c.B)})
}

func oklabOf(rgb [3]float64) [3]float64 {
	r, g, b := rgb[0], rgb[1], rgb[2]
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return [3]float64{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

// The folded nodes lie next to DIRECT in a chart's columns and its legend,
// and must not look like it, nor like any other route.
func TestRouteOtherStandsApart(t *testing.T) {
	var routes []model.StatsRouteTraffic
	for i := range env.MaxNamedRoutes + 2 {
		routes = append(routes, model.StatsRouteTraffic{Route: fmt.Sprint("Node-", i), Download: int64(100 - i)})
	}
	routes = append(routes, model.StatsRouteTraffic{Route: "DIRECT", Download: 50}, model.StatsRouteTraffic{Route: "REJECT", Download: 5})
	st := model.TrafficStats{Series: []model.StatsPoint{{Routes: routes}}}
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			var th ui.Theme
			frame(env.FormDesktop, dark, ui.Preferences{HighContrast: high}, func(c *ui.Context) { th = *c.Theme() })
			pal := env.NewRoutePalette(&th, st, model.StatsDevice, false, nil)
			i := slices.IndexFunc(pal.Entries, func(e env.RouteEntry) bool { return e.Other })
			if len(pal.Entries) != env.MaxNamedRoutes+3 || i < 0 {
				t.Fatalf("entries %+v, want the nodes named, the folded ones, DIRECT and REJECT", pal.Entries)
			}
			other := oklab(pal.Entries[i].Color.Over(th.Surface))
			for j, e := range pal.Entries {
				if j == i {
					continue
				}
				o := oklab(e.Color.Over(th.Surface))
				if d := math.Hypot(math.Hypot(o[0]-other[0], o[1]-other[1]), o[2]-other[2]); d < 0.15 {
					t.Errorf("dark=%v high=%v: %s and the folded nodes are only %.3f apart, want 0.15", dark, high, e.Key, d)
				}
			}
		}
	}
}

// Red-green color blindness as linear RGB (Machado et al. 2009, severity 1):
// protanopia and deuteranopia.
var blindness = map[string][3][3]float64{
	"full sight": {{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
	"no red":     {{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}},
	"no green":   {{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.011820, 0.042940, 0.968881}},
}

func seen(c ui.Color, m [3][3]float64) [3]float64 {
	in, out := [3]float64{linear(c.R), linear(c.G), linear(c.B)}, [3]float64{}
	for i, row := range m {
		out[i] = min(1, max(0, row[0]*in[0]+row[1]*in[1]+row[2]*in[2]))
	}
	return oklabOf(out)
}

// The routes' colors, those of direct, rejected and other traffic too, tell
// from one another whatever the eye, under every accent.
func TestRouteColorsApart(t *testing.T) {
	type look struct{ dark, high bool }
	// The least distance there was when the colors were chosen, rounded down.
	// Increased contrast moves Direct, for 3:1 on a card, nearer to the routes.
	least := map[look]map[string]float64{
		{false, false}: {"full sight": 0.138, "no red": 0.045, "no green": 0.076},
		{true, false}:  {"full sight": 0.117, "no red": 0.064, "no green": 0.061},
		{false, true}:  {"full sight": 0.126, "no red": 0.045, "no green": 0.048},
		{true, true}:   {"full sight": 0.117, "no red": 0.059, "no green": 0.061},
	}
	env.EachAccent(func(id string) {
		for l, floors := range least {
			k := env.TokensFor(l.dark, l.high)
			names := []string{"Main", "Up", "Routes[0]", "Routes[1]", "Routes[2]", "Reject", "Direct", "Other"}
			cols := []ui.Color{k.Main, k.Up, k.Routes[0], k.Routes[1], k.Routes[2], k.Reject, k.Direct, k.Other}
			for eye, m := range blindness {
				closest, pair := math.Inf(1), ""
				for i := range cols {
					for j := range i {
						a, b := seen(cols[i], m), seen(cols[j], m)
						d := math.Hypot(math.Hypot(a[0]-b[0], a[1]-b[1]), a[2]-b[2])
						if d < closest {
							closest, pair = d, names[j]+" and "+names[i]
						}
						if eye == "full sight" && names[i] == "Other" && d < 0.15 {
							t.Errorf("accent=%q %+v: %s and Other are only %.3f apart, want 0.15", id, l, names[j], d)
						}
					}
				}
				t.Logf("accent=%q %+v, %s: %s are %.4f apart", id, l, eye, pair, closest)
				if closest < floors[eye] {
					t.Errorf("accent=%q %+v, %s: %s are only %.4f apart, want %.3f", id, l, eye, pair, closest, floors[eye])
				}
			}
		}
	})
}
