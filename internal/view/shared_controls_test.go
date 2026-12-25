package view

import (
	"fmt"
	"image"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/settings"
)

// TestSharedControls: outside env nothing draws what env has a control for.
func TestSharedControls(t *testing.T) {
	own := map[string]*regexp.Regexp{
		"env.TextArea":  regexp.MustCompile(`ui\.TextArea\(`),
		"env.Progress":  regexp.MustCompile(`ui\.Progress\(`),
		"env.Link":      regexp.MustCompile(`ui\.Link\(`),
		"env.Markdown":  regexp.MustCompile(`markdown\.View\(`),
		"env.ErrorText": regexp.MustCompile(`TextCaption, .*BadText\)\.Role\(ui\.RoleAlert\)`),
	}
	codeView := regexp.MustCompile(`editor\.(Diff)?View\(`)
	codeTheme := regexp.MustCompile(`\.Theme = .*env\.CodeTheme\(c\)`)
	inputs := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path == "env" {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(b)
		for control, re := range own {
			for _, m := range re.FindAllString(src, -1) {
				t.Errorf("%s: %s, use %s", path, m, control)
			}
		}
		// A field with a look of its own has the color of placeholders still,
		// and a view of code env's colors.
		for i, line := range strings.Split(src, "\n") {
			if strings.Contains(line, "ui.TextInput(") {
				inputs++
				if stmt := strings.Join(strings.Split(src, "\n")[i:min(i+4, strings.Count(src, "\n"))], "\n"); !strings.Contains(stmt, "PlaceholderColor(") {
					t.Errorf("%s:%d: a field without PlaceholderColor", path, i+1)
				}
			}
		}
		if views, themes := len(codeView.FindAllString(src, -1)), len(codeTheme.FindAllString(src, -1)); views != themes {
			t.Errorf("%s: %d views of code, %d given env.CodeTheme", path, views, themes)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if inputs == 0 {
		t.Error("no field found: the test reads the wrong files")
	}
}

// tokensOf are the tokens of a look.
func tokensOf(dark bool, p ui.Preferences) (k env.TokenSet) {
	ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) { k = *env.Tokens(c) }), 10, 10, ui.TesterOptions{Dark: dark, Preferences: p})
	return k
}

func pixel(img *image.RGBA, x, y float32) ui.Color {
	px := img.RGBAAt(int(x), int(y))
	return ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}
}

// eachLook runs f under each appearance, with and without increased contrast.
func eachLook(t *testing.T, f func(t *testing.T, dark bool, p ui.Preferences, k env.TokenSet)) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			p := ui.Preferences{HighContrast: high, ReduceMotion: true}
			t.Run(fmt.Sprintf("dark=%v high=%v", dark, high), func(t *testing.T) { f(t, dark, p, tokensOf(dark, p)) })
		}
	}
}

// TestCodeFollowsLook: the editor of an override and its diff take the tokens'
// colors, also when the appearance changes under them, within an Edge.
func TestCodeFollowsLook(t *testing.T) {
	eachLook(t, func(t *testing.T, dark bool, p ui.Preferences, k env.TokenSet) {
		_, s, tt := newSketch(t)
		tt.SetSize(1180, 780)
		tt.SetPreferences(p)
		tt.SetDark(!dark)
		s.navigate(env.Settings, "override:global")
		tt.Frame()
		s.getPage(env.Settings).(*settings.Page).SetOverrideText("log-level: warning\n")
		tt.Frame()
		check := func(what, btn string, dx float32) { // dx: from the button to under the code
			t.Helper()
			tt.SetDark(dark)
			pass(tt, time.Second)
			tt.Frame()
			// Down from the empty end of the box to the buttons under it.
			b, ok := tt.AccessByRole(ui.RoleButton, i18n.T(btn))
			if !ok {
				t.Fatalf("no %q: %q", btn, tt.Texts())
			}
			img := drawn(tt)
			x, y := b.Bounds.X+dx, b.Bounds.Y-60
			want, line := k.Card, k.FloatLine // the editor is in a dialog
			if dark {
				want = k.Bg
			}
			if p.HighContrast {
				line = k.Outline
			}
			if got := pixel(img, x, y); got != want {
				t.Errorf("%s: the ground is %v, want %v", what, got, want)
			}
			for ; y < b.Bounds.Y; y++ {
				if got := pixel(img, x, y); got != want {
					if got != line.Over(k.Card) && got != line.Over(want) {
						t.Errorf("%s: the line around is %v, want %v", what, got, line)
					}
					return
				}
			}
			t.Errorf("%s: no line around it", what)
		}
		check("editor", "预览差异", 300)
		click(t, tt, i18n.T("预览差异"))
		tt.SetDark(!dark)
		tt.Frame()
		tt.Frame()
		check("diff", "取消", -200)
	})
}

// TestTableHeadLine: the line under the heads of the tables is an Edge.
func TestTableHeadLine(t *testing.T) {
	eachLook(t, func(t *testing.T, dark bool, p ui.Preferences, k env.TokenSet) {
		for _, at := range []struct {
			page env.Page
			head string
		}{{env.Rules, "类型"}, {env.Conns, "主机"}, {env.Subs, "名称"}} {
			_, s, tt := newSketch(t)
			tt.SetSize(1180, 780)
			tt.SetPreferences(p)
			tt.SetDark(dark)
			s.navigate(at.page, "")
			tt.Frame()
			pass(tt, time.Second)
			r, ok := tt.Find(i18n.T(at.head))
			if !ok {
				t.Errorf("%v: no head %q: %.300q", at.page, at.head, tt.Texts())
				continue
			}
			want := k.Line
			if p.HighContrast {
				want = k.Outline
			}
			found, img := false, drawn(tt)
			var got []ui.Color
			for y := r.Y + r.H; y < r.Y+r.H+20; y++ {
				px := pixel(img, r.X+2, y)
				got = append(got, px)
				found = found || px == want.Over(k.Card) || px == want.Over(k.Bg)
			}
			if !found {
				t.Errorf("%v: no line of %v under the head: %v", at.page, want, got)
			}
		}
	})
}

// TestUpdateNotesFollowLook: links in the update notes are in the accent's
// text color of the appearance shown, changed while the dialog is open.
func TestUpdateNotesFollowLook(t *testing.T) {
	eachLook(t, func(t *testing.T, dark bool, p ui.Preferences, k env.TokenSet) {
		_, s, tt := newSketch(t)
		p.TextScale = 2
		tt.SetPreferences(p)
		tt.SetDark(!dark)
		page := withUpdate(s, &fakeAppUpdate{version: "9.2.0", notes: "[**IIIIIIII**](https://example.com/notes)"}, nil)
		page.CheckAppUpdate(true, nil)
		tt.Frame()
		s.showUpdateNotes()
		pass(tt, time.Second)
		tt.SetDark(dark)
		tt.Frame()
		pass(tt, time.Second)
		r, ok := tt.Find("IIIIIIII")
		if !ok {
			t.Fatalf("no link: %q", tt.Texts())
		}
		img := drawn(tt)
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				if pixel(img, x, y) == k.AccentText {
					return
				}
			}
		}
		t.Errorf("the link is not in AccentText %v", k.AccentText)
	})
}

// TestPhoneSectionRing: the section chosen on a phone has a ring of Ring,
// RingWidth wide.
func TestPhoneSectionRing(t *testing.T) {
	eachLook(t, func(t *testing.T, dark bool, p ui.Preferences, k env.TokenSet) {
		_, s, tt := newPhoneTest(t)
		tt.SetSize(390, 844)
		tt.SetPreferences(p)
		tt.SetDark(dark)
		s.navigate(env.Settings, "general")
		tt.Frame()
		pass(tt, time.Second)
		a, ok := tt.AccessByRole(ui.RoleTab, i18n.T("常规"))
		if !ok {
			t.Fatal("no section")
		}
		img, wide := tt.Image(), 0
		for x := a.Bounds.X - 1; x < a.Bounds.X+8; x++ {
			px := pixel(img, x, a.Bounds.Y+a.Bounds.H/2)
			if near(float32(px.R)/10, float32(k.Ring.R)/10) && near(float32(px.B)/10, float32(k.Ring.B)/10) { // but for the curve's antialiasing
				wide++
			}
		}
		if wide != int(k.RingWidth) {
			t.Errorf("the ring is %d wide in %v, want %v", wide, k.Ring, k.RingWidth)
		}
	})
}

// TestFieldsLinesFocus: with the keyboard on it, a field of several lines of
// the feedback dialog and of the aggregate editor has the ring of one of a
// single line.
func TestFieldsLinesFocus(t *testing.T) {
	for _, at := range []struct {
		name, area string
		field      string
		open       func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester)
	}{
		{"feedback", "问题描述", "联系方式", func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) { s.OpenFeedback("") }},
		{"aggregate", "节点链接", "订阅链接", aggregatePrep()},
	} {
		eachLook(t, func(t *testing.T, dark bool, p ui.Preferences, _ env.TokenSet) {
			api, s, tt := newSketch(t)
			tt.SetSize(1180, 780)
			tt.SetPreferences(p)
			tt.SetDark(dark)
			tt.Frame()
			at.open(t, api, s, tt)
			tt.Frame()
			pass(tt, time.Second)
			// edge is what is drawn over the middle of a field's top, which is
			// at the pixel nearest to where the fonts put it.
			edge := func(name string) (out [5]ui.Color) {
				t.Helper()
				a, ok := tt.AccessByRole(ui.RoleTextField, i18n.T(name))
				if !ok || a.Bounds.Y < 2 || a.Bounds.Y > 770 {
					t.Fatalf("%s: %q is not in the window: %v", at.name, name, a.Bounds)
				}
				img, top := drawn(tt), float32(math.Round(float64(a.Bounds.Y)))
				for i := range out {
					out[i] = pixel(img, a.Bounds.X+a.Bounds.W/2, top-2+float32(i))
				}
				return out
			}
			// ring is edge with the focus on the field.
			ring := func(name string) (out [5]ui.Color) {
				t.Helper()
				for range 60 {
					tt.Key(0, ui.KeyTab)
					tt.Frame()
					if a, ok := tt.AccessByRole(ui.RoleTextField, i18n.T(name)); ok && a.Focused {
						pass(tt, time.Second)
						return edge(name)
					}
				}
				var names []string
				for _, a := range tt.AccessAll() {
					if a.Role == ui.RoleTextField {
						names = append(names, a.Name)
					}
				}
				t.Fatalf("%s: no focus on %q: %q", at.name, name, names)
				return out
			}
			area, field := ring(at.area), ring(at.field)
			if area != field {
				t.Errorf("%s: the ring of several lines is %v, of one %v", at.name, area, field)
			}
			if rest := edge(at.area); rest == area { // the focus is on the other now
				t.Errorf("%s: the focus does not show: %v", at.name, area)
			}
		})
	}
}

// TestDetailButtons: the buttons beside a request's title do not overlap.
func TestDetailButtons(t *testing.T) {
	_, s, tt := newTest(t)
	tt.SetSize(1180, 780)
	s.navigate(env.Capture, "")
	tt.Frame()
	click(t, tt, "login.example.com/oauth/token")
	tt.Frame()
	end := float32(0)
	for _, name := range []string{"重新发送…", "放大窗口", "关闭详情"} {
		b, ok := tt.AccessByRole(ui.RoleButton, i18n.T(name))
		if !ok {
			t.Fatalf("no %q: %q", name, tt.Texts())
		}
		if b.Bounds.X < end {
			t.Errorf("%s starts at %v, in the one before, which ends at %v", name, b.Bounds.X, end)
		}
		end = b.Bounds.X + b.Bounds.W
	}
}
