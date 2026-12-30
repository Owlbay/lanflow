package settings

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/applogo"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// themeTest is 主题配置 on a device of form; what it changes for the whole
// app is put back after the test.
func themeTest(t *testing.T, form env.Form) (*fake.Fake, *Page, *ui.Tester) {
	t.Helper()
	reset := func() {
		env.SetAccent("")
		env.SetText(env.TextChoice{})
		applogo.Set(applogo.Auto)
	}
	reset() // of the form before
	t.Cleanup(reset)
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.Mobile, e.Phone = form != env.FormDesktop, form == env.FormPhone
	p := New(e)
	tt := ui.NewTester(envtest.Themed(form, p.View), 1000, 1400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true}) // a phone's sheets are in place at once
	r.arg = "theme"
	tt.Frame()
	tt.Frame()
	return f, p, tt
}

// TestThemeNames: every accent and every look of the icon has a name, and the
// looks decode, small ones and the system's.
func TestThemeNames(t *testing.T) {
	for _, id := range env.Accents() {
		if accentNames[id] == "" {
			t.Errorf("accent %q has no name", id)
		}
	}
	for _, id := range applogo.Looks {
		if logoNames[id] == "" {
			t.Errorf("look %q has no name", id)
		}
		for _, dark := range []bool{false, true} {
			if applogo.Image(id, dark) == nil {
				t.Errorf("look %q, dark=%v, does not decode", id, dark)
			}
		}
		if _, err := ui.DecodeImage(applogo.System(id)); (err == nil) != (id != applogo.Auto) {
			t.Errorf("look %q for the system: %v", id, err)
		}
	}
}

func TestThemeAccent(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		f, _, tt := themeTest(t, form)
		clickRole(t, tt, ui.RoleRadio, i18n.T(accentNames["teal"]))
		tt.Frame()
		if got := f.UIState().Theme.Accent; got != "teal" {
			t.Fatalf("form %v: stored %q", form, got)
		}
		dot, ok := tt.AccessByRole(ui.RoleRadio, i18n.T(accentNames["teal"]))
		if !ok || !dot.Checked {
			t.Errorf("form %v: teal is not checked: %+v", form, dot)
		}
		want := env.TokensFor(false, false).Accent
		seen := false
		for x := dot.Bounds.X; x < dot.Bounds.X+dot.Bounds.W; x++ {
			seen = seen || tt.Image().RGBAAt(int(x), int(dot.Bounds.Y+dot.Bounds.H/2)) == color.RGBA{R: want.R, G: want.G, B: want.B, A: 255}
		}
		if !seen {
			t.Errorf("form %v: the page is not in the accent %v", form, want)
		}
	}
}

// TestThemeTextScale: 自定义 keeps the size shown and has a slider, whose value
// is applied and stored; 跟随系统 goes back to the system's.
func TestThemeTextScale(t *testing.T) {
	f, _, tt := themeTest(t, env.FormDesktop)
	label := i18n.T("文字大小")
	if _, ok := tt.AccessByRole(ui.RoleSlider, label); ok {
		t.Fatal("a slider while the system's size is followed")
	}
	if err := tt.Click(i18n.T("自定义")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := f.UIState().Theme.TextScale; got != 1 {
		t.Fatalf("自定义 stored %v, want what was shown", got)
	}
	s, ok := tt.AccessByRole(ui.RoleSlider, label)
	if !ok {
		t.Fatalf("no slider: %q", tt.Texts())
	}
	// Its right end, pressed: nothing moves before it is let go.
	x, y := s.Bounds.X+s.Bounds.W-2, s.Bounds.Y+s.Bounds.H/2
	tt.Press(x, y)
	tt.Frame()
	if got := env.TextChosen().Scale; got != 1 || !tt.HasText("200%") {
		t.Errorf("while dragged: scale %v, %q", got, tt.Texts())
	}
	tt.Release(x, y)
	tt.Frame()
	tt.Frame()
	if got := f.UIState().Theme.TextScale; got != 2 || env.TextChosen().Scale != 2 {
		t.Errorf("let go: stored %v, applied %v", got, env.TextChosen().Scale)
	}
	if err := tt.Click(i18n.T("跟随系统")); err != nil { // the first, of 外观
		t.Fatal(err)
	}
}

func TestThemeFont(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		f, p, tt := themeTest(t, form)
		p.theme.fonts.names, p.theme.fonts.loaded = []string{"Alpha Sans", "Beta Serif"}, true
		p.openFonts()
		tt.Frame()
		tt.Frame()
		clickRole(t, tt, ui.RoleTextField, i18n.T("搜索字体"))
		tt.Type("beta")
		tt.Frame()
		if tt.HasText("Alpha Sans") {
			t.Errorf("form %v: the search leaves %q", form, tt.Texts())
		}
		clickRole(t, tt, ui.RoleRadio, "Beta Serif")
		tt.Frame()
		if got := f.UIState().Theme.Font; got != "Beta Serif" || env.TextChosen().Font != got || p.theme.fonts.open {
			t.Errorf("form %v: stored %q, applied %q, still open %v", form, got, env.TextChosen().Font, p.theme.fonts.open)
		}
	}
}

// TestThemeLogo: a computer offers the looks of the icon; a phone, whose
// launcher keeps its own, does not.
func TestThemeLogo(t *testing.T) {
	f, _, tt := themeTest(t, env.FormDesktop)
	// The appearance has a 深色 too, above: the icon's is the last one.
	var look ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleRadio && a.Name == i18n.T(logoNames["dark"]) {
			look = a.Bounds
		}
	}
	tt.ClickAt(look.X+look.W/2, look.Y+look.H/2)
	tt.Frame()
	if got := f.UIState().Theme; got != (model.Theme{Logo: "dark"}) || applogo.Chosen() != "dark" {
		t.Errorf("stored %+v, shown %q", got, applogo.Chosen())
	}
	if _, _, tt := themeTest(t, env.FormPhone); tt.HasText(i18n.T("应用图标")) {
		t.Error("a phone offers the looks of the icon")
	}
}
