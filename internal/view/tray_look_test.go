package view

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/trayart"
)

// The service process, which has the tray, applies the appearance setting as
// it starts and as it changes, whichever process changed it. The single
// process does so in its Shell.
func TestAppearanceReachesTray(t *testing.T) {
	api := fake.NewInstant()
	set := func(appearance string) {
		base := api.Settings()
		s := base
		s.Appearance = appearance
		if err := api.UpdateSettings(base, s); err != nil {
			t.Fatal(err)
		}
	}
	set("dark")
	b := NewBackground(api, BackgroundOptions{})
	got := make(chan string, 8)
	b.appearance = func(a string) { got <- a }
	want := func(when, appearance string) {
		t.Helper()
		waitUntil(t, func() bool { return len(got) > 0 })
		if a := <-got; a != appearance {
			t.Errorf("%s: applied %q, want %q", when, a, appearance)
		}
	}
	// Both then wait for the main thread, which no app runs here: they stay
	// behind when the test ends.
	go b.Start()
	want("start", "dark")
	set("light")
	go b.onChange(app.TopicSettings)
	want("change", "light")
}

// The menu shows a delay in the colors the pages do, by the menu's own
// appearance: on macOS it can be light under a dark menu bar.
func TestTrayMenuColors(t *testing.T) {
	if menuDark("darwin", true, false) || !menuDark("darwin", false, true) || !menuDark("linux", true, false) {
		t.Error("the menu is as dark as the app on macOS, as the desktop on Linux")
	}
	for _, contrast := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			// The menu bar is the other way round.
			k := env.TokensFor(menuDark("darwin", !dark, dark), contrast)
			page := map[int]env.Tone{}
			ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
				for _, ms := range []int{-1, 80, 300, 301, 600, 700, 800, 801} {
					page[ms] = env.ToneOf(c, env.DelayKind(ms))
				}
			}), 100, 100, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{HighContrast: contrast}})
			for ms, tone := range page {
				bg, fg := delayBadgeColors(ms, k)
				if bg != cssColor(tone.Soft) || fg != cssColor(tone.Text) {
					t.Errorf("dark=%v contrast=%v: %d ms is %s on %s in the menu, %s on %s on a page", dark, contrast, ms, fg, bg, cssColor(tone.Text), cssColor(tone.Soft))
				}
				if r := contrastOf(ui.Hex(fg), ui.Hex(bg)); r < 4.5 {
					t.Errorf("dark=%v contrast=%v: a badge of %d ms has %.2f:1", dark, contrast, ms, r)
				}
			}
			for _, state := range []model.CoreState{model.CoreRunning, model.CoreStarting, model.CoreError, model.CoreStopped} {
				img, err := png.Decode(bytes.NewReader(trayart.StatusDotPNG(state, k)))
				if err != nil {
					t.Fatal(err)
				}
				dot := color.NRGBAModel.Convert(img.At(15, 10)).(color.NRGBA) // on the ring too
				if r := contrastOf(ui.RGB(dot.R, dot.G, dot.B), k.Card); dot.A != 255 || r < 3 {
					t.Errorf("dark=%v contrast=%v: the dot of %v is %v, %.2f:1", dark, contrast, state, dot, r)
				}
			}
			icon, err := png.Decode(bytes.NewReader(menuIconPNG([]byte(`<svg viewBox="0 0 8 8"><path fill="currentColor" d="M0 0h8v8H0z"/></svg>`), 8, color.NRGBA{k.Text.R, k.Text.G, k.Text.B, 255})))
			if err != nil {
				t.Fatal(err)
			}
			if px := color.NRGBAModel.Convert(icon.At(4, 4)).(color.NRGBA); px.R != k.Text.R || px.G != k.Text.G || px.B != k.Text.B {
				t.Errorf("dark=%v contrast=%v: a one-color icon is %v, want %v", dark, contrast, px, k.Text)
			}
		}
	}
}

// macOS builds the menu as it opens: one built in the other appearance is not
// shown again, with its colors.
func TestTrayMenuFollowsAppearance(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	k := env.TokensFor(false, false)
	tr := &tray{h: testTrayHost{api: api}, colors: func() *env.TokenSet { return k }}
	tr.refreshMenu(false)
	light := tr.menu
	tr.refreshMenu(false)
	if tr.menu != light {
		t.Fatal("rebuilt with nothing changed")
	}
	k = env.TokensFor(true, false)
	tr.refreshMenu(false)
	if tr.menu == light {
		t.Fatal("the light menu is kept in the dark")
	}
	if tr.menu.ItemByID("status").Icon == light.ItemByID("status").Icon {
		t.Error("the status dot is still the light menu's")
	}
}

// GNOME's top bar is dark in the light appearance too.
func TestTrayIconOnGNOME(t *testing.T) {
	for _, tc := range []struct {
		desktop string
		dark    bool
	}{
		{"GNOME", true},
		{"ubuntu:GNOME", true},
		{"GNOME-Classic:GNOME", false},
		{"KDE", false},
		{"X-Cinnamon", false},
		{"MATE", false},
		{"XFCE", false},
		{"", false},
	} {
		if got := iconInk("linux", tc.desktop, false); got.Dark != tc.dark || got.Windows {
			t.Errorf("%q in the light: %+v, want Dark %v", tc.desktop, got, tc.dark)
		}
		if !iconInk("linux", tc.desktop, true).Dark {
			t.Errorf("%q in the dark: a dark icon", tc.desktop)
		}
	}
	if iconInk("darwin", "GNOME", false).Dark {
		t.Error("only Linux has GNOME's top bar")
	}
}
