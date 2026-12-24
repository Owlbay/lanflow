package settings

import (
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// 菜单栏显示: each option saves, and the speed choice keeps the older
// HideTraySpeed in step.
func TestMenuBarSection(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 1300)
	if !tt.HasText("菜单栏显示") || !tt.HasText("流量图") {
		t.Fatalf("section missing: %q", tt.Texts())
	}
	for _, label := range []string{"流量图", "当前节点", "代理模式"} {
		clickRole(t, tt, ui.RoleSwitch, label)
		tt.Frame()
	}
	s := f.Settings()
	if !s.TrayGraph || !s.TrayNode || !s.TrayMode {
		t.Fatalf("switches not saved: %+v", s)
	}
	if err := tt.Click("上下行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("不显示"); err != nil {
		t.Fatalf("%v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if s := f.Settings(); s.TraySpeed != model.TraySpeedOff || !s.HideTraySpeed {
		t.Fatalf("speed: %q hide=%v", s.TraySpeed, s.HideTraySpeed)
	}
	if out := os.Getenv("MENUBAR_PREVIEW"); out != "" {
		tt.SetScale(2)
		tt.Advance(time.Second)
		tt.Frame()
		w, _ := os.Create(out)
		png.Encode(w, tt.Image())
		w.Close()
	}
}

// The preview is drawn for the menu bar as the tray sees it, and in the
// window's appearance where nobody can tell.
func TestMenuBarPreviewAppearance(t *testing.T) {
	t.Cleanup(func() { SetMenuBarDark(nil) })
	for _, tc := range []struct {
		window, bar, known, want bool
	}{
		{window: false, bar: true, known: true, want: true},
		{window: true, bar: false, known: true, want: false},
		{window: true, known: false, want: true},
		{window: false, known: false, want: false},
	} {
		SetMenuBarDark(func() (bool, bool) { return tc.bar, tc.known })
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		tt := ui.NewTesterWith(p.View, 1000, 1300, ui.TesterOptions{Dark: tc.window})
		tt.Frame()
		if got := strings.HasSuffix(p.menuBar.key, "|dark"); p.menuBar.key == "" || got != tc.want {
			t.Errorf("%+v: the preview is dark: %v", tc, got)
		}
	}
}
