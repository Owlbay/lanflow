package settings

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// TestLongDialogsInsidePhone: the override editor and the runtime config,
// as they open and enlarged, keep their buttons inside the panel and between
// the system's bars and the keyboard of a phone, upright and on its side.
func TestLongDialogsInsidePhone(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	for _, sc := range []struct {
		name                     string
		w, h                     int
		top, right, bottom, left float32
	}{
		{"iPhone", 402, 874, 62, 0, 34, 0},
		{"iPhone keyboard", 402, 874, 62, 0, 336, 0},
		{"iPhone on its side", 874, 402, 0, 62, 21, 62},
		{"Android", 360, 780, 24, 0, 24, 0},
		{"Android keyboard", 360, 780, 24, 0, 330, 0},
	} {
		for _, d := range []struct {
			name    string
			open    func(p *Page)
			buttons []string
		}{
			{"override", func(p *Page) { p.openOverride("global") }, []string{"取消", "保存"}},
			{"runtime", func(p *Page) { p.openRuntime() }, []string{"复制", "关闭"}},
		} {
			for _, full := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/full=%v", sc.name, d.name, full), func(t *testing.T) {
					e, _ := testEnv(fake.NewInstant())
					e.SetForm(env.FormPhone)
					p := New(e)
					p.requestTab(tabOverride)
					p.dlgFull = full
					d.open(p)
					tt := ui.NewTester(p.View, sc.w, sc.h)
					tt.SetInsets(sc.top, sc.right, sc.bottom, sc.left)
					for range 3 {
						tt.Frame()
					}
					dlg, ok := tt.AccessByRole(ui.RoleDialog, "")
					if !ok {
						t.Fatal("no dialog")
					}
					for _, name := range d.buttons {
						b, ok := tt.AccessByRole(ui.RoleButton, name)
						if !ok {
							t.Fatalf("no button %s", name)
						}
						in, r := b.Bounds, dlg.Bounds
						if in.X < r.X || in.Y < r.Y || in.X+in.W > r.X+r.W || in.Y+in.H > r.Y+r.H {
							t.Errorf("%s at %+v, outside the dialog at %+v", name, in, r)
						}
						if in.Y+in.H > float32(sc.h)-sc.bottom || in.X+in.W > float32(sc.w)-sc.right {
							t.Errorf("%s at %+v, off the usable screen", name, in)
						}
					}
				})
			}
		}
	}
}
