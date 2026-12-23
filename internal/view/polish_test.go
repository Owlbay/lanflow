package view

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/view/env"
)

// TestConfirmDangerNotDefault checks that Enter cancels a dangerous
// confirmation rather than running it (docs/design.md §6.4), and runs one
// that is not dangerous.
func TestConfirmDangerNotDefault(t *testing.T) {
	for _, danger := range []bool{true, false} {
		_, s, tt := newTest(t)
		ran := false
		s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", danger: danger, onOK: func() { ran = true }})
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if ran == danger {
			t.Errorf("danger %v: Enter ran the action: %v", danger, ran)
		}
		if tt.HasText("说明") {
			t.Errorf("danger %v: the dialog is still open", danger)
		}
	}
}

// TestPhoneConfirm checks that a phone's confirmation has buttons of a
// finger's size, and that each does what it says.
func TestPhoneConfirm(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		for _, press := range []string{"取消", "执行"} {
			_, s, tt := newPhoneTest(t)
			ran := false
			s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", danger: true, onOK: func() { ran = true }})
			tt.Frame()
			for _, label := range []string{"取消", "执行"} {
				a, ok := tt.AccessByRole(ui.RoleButton, label)
				if !ok || a.Bounds.H < env.TouchSize {
					t.Errorf("button %q: found %v, height %v", label, ok, a.Bounds.H)
				}
			}
			click(t, tt, press)
			tt.Frame()
			if ran != (press == "执行") || tt.HasText("说明") {
				t.Errorf("%q: ran %v, open %v", press, ran, tt.HasText("说明"))
			}
		}
	}
}

// TestPhoneSegmentsFillTrack checks that a segment is as high as its track,
// not as its text.
func TestPhoneSegmentsFillTrack(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		i := 0
		tt := ui.NewTester(func(c *ui.Context) { env.Segmented(c, "t", &i, "一", "二") }, 300, 100)
		tt.Frame()
		for _, label := range []string{"一", "二"} {
			if a, ok := tt.AccessByRole(ui.RoleTab, label); !ok || a.Bounds.H < 30 {
				t.Errorf("segment %q: found %v, height %v", label, ok, a.Bounds.H)
			}
		}
	}
}

// TestMaterialBackgroundReachesEdges checks that the strip under Android's
// status bar has the page's color.
func TestMaterialBackgroundReachesEdges(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	for _, dark := range []bool{false, true} {
		_, _, tt := newPhoneTest(t)
		tt.SetDark(dark)
		tt.Frame()
		img := tt.Image()
		at := func(y int) color.RGBA { return img.RGBAAt(2, y) }
		if at(5) != at(60) {
			t.Errorf("dark %v: status bar strip %v, page %v", dark, at(5), at(60))
		}
	}
}
