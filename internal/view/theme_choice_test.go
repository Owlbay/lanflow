package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/applogo"
	"lanflow/internal/view/env"
)

// chooseAccent changes to an accent as 设置 › 主题配置 does.
func (w *lookWin) chooseAccent(id string) {
	w.Helper()
	w.do = func(c *ui.Context) {
		w.s.env.ChangeAccent(c, env.LookFrom{}, id, func() {
			w.s.env.SaveUIState("theme-accent", func(u *model.UIState) { u.Theme.Accent = id })
		})
	}
	w.tt.Frame()
}

// accentIs reports whether the accent id is the current one.
func accentIs(id string) bool {
	now := env.TokensFor(false, false).Accent
	env.SetAccent(id)
	return env.TokensFor(false, false).Accent == now
}

// TestThemeAccentSpreads: an accent spreads as light and dark do, and ends as
// drawn in it all along.
func TestThemeAccentSpreads(t *testing.T) {
	t.Cleanup(func() { env.SetAccent("") })
	lc := lookCases[0]
	w := newLook(t, lc, false)
	w.themePage() // 概览 has a clock, which goes on between the two
	w.tt.Move(300, 300)
	w.chooseAccent("teal")
	w.settle()
	w.changing(true)
	w.run(time.Second)
	w.changing(false)
	if got := w.api.UIState().Theme.Accent; got != "teal" {
		t.Errorf("stored %q", got)
	}
	w.shows(lc, false, func(ref *lookWin) {
		ref.themePage()
		ref.tt.Move(300, 300)
	})
}

// TestThemeAccentAndAppearance: an accent and an appearance chosen one right
// after the other both count.
func TestThemeAccentAndAppearance(t *testing.T) {
	t.Cleanup(func() { env.SetAccent("") })
	for _, accentFirst := range []bool{true, false} {
		env.SetAccent("")
		w := newLook(t, lookCases[0], false)
		both := []func(c *ui.Context){
			func(c *ui.Context) { w.s.env.ChangeAccent(c, env.LookFrom{}, "plum", func() {}) },
			func(c *ui.Context) { w.s.env.ChangeLook(c, env.LookFrom{}, "dark") },
		}
		if !accentFirst {
			both[0], both[1] = both[1], both[0]
		}
		w.do = func(c *ui.Context) {
			both[0](c)
			both[1](c)
		}
		w.tt.Frame()
		w.run(time.Second)
		w.changing(false)
		if got := w.api.Settings().Appearance; !w.dark || got != "dark" || !accentIs("plum") {
			t.Errorf("accent first %v: dark %v, saved %q, or the accent is not plum", accentFirst, w.dark, got)
		}
	}
}

// TestBackgroundTheme: the tray's panel, in the service's process, follows
// what the window's stored.
func TestBackgroundTheme(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(model.Theme{}) })
	api := fake.NewInstant()
	b := NewBackground(api, BackgroundOptions{})
	if err := api.UpdateUIState(func(u *model.UIState) {
		u.Theme = model.Theme{Accent: "indigo", TextScale: 1.5, Font: "serif", Logo: "dark"}
	}); err != nil {
		t.Fatal(err)
	}
	b.applySettings(api.Settings())
	if !accentIs("indigo") || env.TextChosen() != (env.TextChoice{Scale: 1.5, Font: "serif"}) || applogo.Chosen() != "dark" {
		t.Errorf("the accent is not indigo, or text %+v, logo %q", env.TextChosen(), applogo.Chosen())
	}
}
