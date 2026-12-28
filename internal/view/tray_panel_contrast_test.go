package view

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/procicon"
)

// A group's black icon in the dark has a ground of the text's color in the
// tray panel too.
func TestTrayGroupIconGround(t *testing.T) {
	s, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect x="4" y="4" width="8" height="8" fill="#000000"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := newTrayPanel(nil, nil)
	p.icons["i"], p.iconInk["i"] = s, procicon.SVGInk(s, trayGroupIconPx)
	var text ui.Color
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		k := env.Tokens(c)
		text = k.Text
		ui.Row(c).Padding(10).Background(k.Card).Children(func() { p.groupIcon(c, "i", k.Card) })
	}), 60, 40)
	tt.SetDark(true)
	tt.Frame()
	// Inside the ground, outside the square the icon draws.
	if px := tt.Image().RGBAAt(10, 17); px.R != text.R || px.G != text.G || px.B != text.B {
		t.Errorf("no ground under the icon: %v", px)
	}
}

// TestTrayPanelDesignAlignment verifies the hero card surface/outline, decorative
// flags (hidden from accessibility), and OnCard secondary buttons on error.
func TestTrayPanelDesignAlignment(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, more := range []bool{false, true} {
			k := env.TokensFor(dark, more)
			sh := trayState("running")
			sh.os = "windows"
			sh.pref = ui.Preferences{HighContrast: more}
			tt := sh.open(t, dark)
			node, ok := tt.AccessByRole(ui.RoleButton, "当前节点，东京 03")
			if !ok {
				t.Fatalf("dark=%v more=%v: hero node button missing: %q", dark, more, tt.Texts())
			}
			// Hero sits inside a Card matching controls/nodes cards.
			cardX, cardY := trayPanelPad, int(node.Bounds.Y+node.Bounds.H/2)
			if more && !isColor(tt, cardX, cardY, k.Outline) {
				t.Errorf("dark=%v more=%v: hero card missing high-contrast outline at (%d,%d), got %v", dark, more, cardX, cardY, tt.Image().RGBAAt(cardX, cardY))
			}
			if !more && !isColor(tt, cardX+2, cardY, k.Card) {
				t.Errorf("dark=%v more=%v: hero card interior not Card color at (%d,%d), got %v want %v", dark, more, cardX+2, cardY, tt.Image().RGBAAt(cardX+2, cardY), k.Card)
			}
			// Flags are purely decorative and must not pollute accessibility tree labels.
			if slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleImage && a.Name == "日本" }) {
				t.Errorf("dark=%v more=%v: decorative flag leaked into accessibility tree", dark, more)
			}
			// Red quit button sits to the right of 打开 Lanflow in the footer.
			openBtn, okOpen := tt.AccessByRole(ui.RoleButton, "打开 Lanflow")
			quitBtn, okQuit := tt.AccessByRole(ui.RoleButton, "退出")
			if !okOpen || !okQuit {
				t.Fatalf("dark=%v more=%v: footer buttons missing (open=%v quit=%v): %q", dark, more, okOpen, okQuit, tt.Texts())
			}
			if quitBtn.Bounds.X < openBtn.Bounds.X+openBtn.Bounds.W {
				t.Errorf("dark=%v more=%v: quit button %+v is not to the right of open button %+v", dark, more, quitBtn.Bounds, openBtn.Bounds)
			}
			if !isColor(tt, int(quitBtn.Bounds.X)+6, int(quitBtn.Bounds.Y+quitBtn.Bounds.H/2), k.BadFill) {
				t.Errorf("dark=%v more=%v: quit button ground = %v, want BadFill %v", dark, more, tt.Image().RGBAAt(int(quitBtn.Bounds.X)+6, int(quitBtn.Bounds.Y+quitBtn.Bounds.H/2)), k.BadFill)
			}
		}
	}

	// Error buttons inside the hero card use Track (OnCard) rather than Card.
	sh := trayState("error")
	sh.os = "windows"
	tt := sh.open(t, false)
	k := env.TokensFor(false, false)
	btn, ok := tt.AccessByRole(ui.RoleButton, "查看日志")
	if !ok {
		t.Fatalf("error button 查看日志 missing: %q", tt.Texts())
	}
	if px := tt.Image().RGBAAt(int(btn.Bounds.X)+6, int(btn.Bounds.Y+btn.Bounds.H/2)); px.R != k.Track.R || px.G != k.Track.G || px.B != k.Track.B {
		t.Errorf("error button ground = %v, want Track %v", px, k.Track)
	}
	// Node row country flag check in pure Go via env.HasFlag.
	if !env.HasFlag(trayCountry("东京 03", "东京 03", model.Proxy{}, false)) {
		t.Error("expected embedded flag for 东京 03")
	}
	if c := trayCountry("直连", "DIRECT", model.Proxy{}, true); c != "" {
		t.Errorf("direct should have no flag, got %q", c)
	}
}
