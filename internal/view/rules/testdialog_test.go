package rules

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestTestResultEnglish: in the result of a test 命中 is a verb, not the title
// of the column of hits.
func TestTestResultEnglish(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for lang, verb := range map[string]string{i18n.ZH: "命中", i18n.EN: "hit"} {
		i18n.SetLang(lang)
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		tt := newTester(p, 1000, 800)
		p.testOpen, p.testHost = true, "www.google.com"
		p.runTest()
		tt.Frame()
		tt.Frame()
		line := strings.Join(tt.Texts(), " ")
		if !strings.Contains(line, "www.google.com "+verb+" ") {
			t.Errorf("%s: %q", lang, tt.Texts())
		}
	}
}

// TestTestSubmitsWhatIsComposed: 测试 is usable with an address that an input
// method still composes, tests it, and leaves the keyboard up.
func TestTestSubmitsWhatIsComposed(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.testOpen = true
	tt := ui.NewTester(envtest.Themed(env.FormTablet, p.View), 1180, 820)
	step := func() {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		if up, _ := tt.TextInputActive(); !up {
			t.Error("the keyboard goes")
		}
	}
	step()
	tt.Compose("www.google.com", 14)
	step()
	b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("测试"))
	if !ok || b.Disabled {
		t.Fatalf("the button: %+v", b)
	}
	x, y := b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2
	tt.FingerDown(x, y)
	step()
	tt.FingerUp(x, y)
	step()
	step()
	if p.testHost != "www.google.com" || !tt.HasText("DOMAIN-SUFFIX,google.com") {
		t.Errorf("tested %q: %q", p.testHost, tt.Texts())
	}
}

// TestStoppedOneMainButton: while the core does not run 添加规则 stays the
// page's one main button; 启动内核 is a plain one, as on 代理.
func TestStoppedOneMainButton(t *testing.T) {
	f := fake.NewInstant()
	if err := f.StopCore(); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(f)
	tt := newTester(New(e), 1000, 700)
	ground := func(label string) color.Color {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("no button %s: %q", label, tt.Texts())
		}
		return color.RGBAModel.Convert(tt.Image().At(int(b.Bounds.X+8), int(b.Bounds.Y+b.Bounds.H/2)))
	}
	if main, start := ground("添加规则"), ground("启动内核"); start == main || start != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("启动内核 is on %v, 添加规则 on %v", start, main)
	}
}
