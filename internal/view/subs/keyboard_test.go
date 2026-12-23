package subs

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestDialogsAboveKeyboard: on a phone the import and edit dialogs stay
// between the status bar and the keyboard, their buttons in full, however
// much the dialog holds.
func TestDialogsAboveKeyboard(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	long := strings.Repeat("内核启动失败：无法启动系统 VPN。", 12)
	for _, sc := range []struct {
		name            string
		w, h            int
		top, keys, home float32
	}{
		{"iPhone", 402, 874, 62, 336, 34},
		{"iPhone SE", 375, 667, 20, 260, 0},
		{"Android", 360, 780, 24, 330, 24},
	} {
		for _, d := range []struct {
			name, submit string
			open         func(p *Page)
		}{
			{"import", "导入", func(p *Page) { p.imp = importDialog{open: true} }},
			{"import advanced", "导入", func(p *Page) { p.imp = importDialog{open: true, advanced: true} }},
			{"import failed", "导入", func(p *Page) {
				p.imp = importDialog{open: true, advanced: true, phase: phaseError, err: long}
			}},
			{"aggregate patterns", "保存", func(p *Page) { p.openAggregate(nil); p.agg.dlg.auto = true }},
			{"aggregate renames", "完成", func(p *Page) {
				p.openAggregate(nil)
				p.agg.dlg.batch, p.agg.dlg.renames = true, make([]model.RenameRule, 8)
			}},
			{"aggregate group", "保存", func(p *Page) { p.openAggregate(nil); p.agg.dlg.openGroup(p.agg.spec, -1) }},
			{"edit", "保存", func(p *Page) { p.edit = editDialog{open: true, isURL: true, name: "A", url: "https://a", err: long} }},
		} {
			t.Run(fmt.Sprintf("%s/%s", sc.name, d.name), func(t *testing.T) {
				e, _ := testEnv(fake.NewInstant())
				e.SetForm(env.FormPhone)
				p := New(e)
				d.open(p)
				tt := ui.NewTester(envtest.Themed(env.FormPhone, p.View), sc.w, sc.h)
				check := func(bottom float32) {
					t.Helper()
					tt.SetInsets(sc.top, 0, bottom, 0)
					for range 3 {
						tt.Frame()
						tt.Advance(time.Second)
					}
					inside := func(what string, b ui.Rect) {
						t.Helper()
						if b.Y < sc.top || b.Y+b.H > float32(sc.h)-bottom {
							t.Errorf("%s: %+v, outside %v–%v", what, b, sc.top, float32(sc.h)-bottom)
						}
					}
					for _, a := range tt.AccessAll() {
						// (The sheet's ground goes on under the home indicator
						// and the keyboard.)
						if a.Role == ui.RoleDialog && a.Bounds.Y < sc.top {
							t.Errorf("dialog: %+v, over the status bar", a.Bounds)
						}
					}
					for _, name := range []string{"取消", d.submit} {
						b, ok := tt.AccessByRole(ui.RoleButton, name)
						if !ok {
							t.Fatalf("no button %s", name)
						}
						inside(name, b.Bounds)
						if b.Bounds.H < env.TouchSize-0.5 {
							t.Errorf("%s is %v high", name, b.Bounds.H)
						}
					}
				}
				check(sc.home)
				check(sc.keys)
			})
		}
	}
}

// TestDialogErrorShows: an error under the fields scrolls into sight when it
// comes up, on a screen too low for the whole dialog.
func TestDialogErrorShows(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(env.FormPhone)
	p := New(e)
	p.imp = importDialog{open: true, advanced: true, url: "example.com"}
	tt := ui.NewTester(envtest.Themed(env.FormPhone, p.View), 375, 667)
	tt.SetInsets(20, 0, 260, 0)
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
		tt.Advance(time.Second)
	}
	msg, ok := tt.Find(p.imp.err)
	ok2 := false
	var button ui.Rect
	if a, found := tt.AccessByRole(ui.RoleButton, "导入"); found {
		button, ok2 = a.Bounds, true
	}
	if p.imp.err == "" || !ok || !ok2 || msg.H == 0 || msg.Y < button.Y+button.H || msg.Y+msg.H > 667-260 {
		t.Fatalf("error %q at %+v (%v), under the buttons at %+v and over the keyboard", p.imp.err, msg, ok, button)
	}
}

// TestDialogTapKeepsKeyboard: a tap on a dialog's button counts while the
// keyboard is up. Were the button to take the focus from the field, the
// keyboard would go as the finger comes down, and the dialog move the button
// from under it.
func TestDialogTapKeepsKeyboard(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	const w, h, top, keys, home = 402, 874, 62, 336, 34
	for _, d := range []struct {
		name string
		open func(p *Page) *bool
	}{
		{"import", func(p *Page) *bool { p.imp = importDialog{open: true}; return &p.imp.open }},
		{"edit", func(p *Page) *bool {
			p.edit = editDialog{open: true, isURL: true, name: "A", url: "https://a"}
			return &p.edit.open
		}},
	} {
		t.Run(d.name, func(t *testing.T) {
			e, _ := testEnv(fake.NewInstant())
			e.SetForm(env.FormPhone)
			p := New(e)
			open := d.open(p)
			tt := ui.NewTester(envtest.Themed(env.FormPhone, p.View), w, h)
			// The keyboard is up while a field takes text.
			follow := func() bool {
				up, _ := tt.TextInputActive()
				if up {
					tt.SetInsets(top, 0, keys, 0)
				} else {
					tt.SetInsets(top, 0, home, 0)
				}
				tt.Frame()
				tt.Advance(time.Second)
				return up
			}
			tt.Frame()
			tt.Advance(time.Second)
			if !follow() {
				t.Fatal("no field takes text")
			}
			tap := func(role ui.Role, name string) {
				t.Helper()
				b, ok := tt.AccessByRole(role, name)
				if !ok {
					t.Fatalf("no %s", name)
				}
				x, y := b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2
				tt.FingerDown(x, y)
				follow()
				// (A button shrinks a little while it is pressed.)
				if now, _ := tt.AccessByRole(role, name); math.Abs(float64(now.Bounds.Y-b.Bounds.Y)) > 1 {
					t.Errorf("%s went from %v to %v under the finger", name, b.Bounds.Y, now.Bounds.Y)
				}
				tt.FingerUp(x, y)
				tt.Frame()
			}
			if d.name == "import" {
				tap(ui.RoleSwitch, "导入后立即使用")
				if !p.imp.use {
					t.Error("the tap on the switch was lost")
				}
			}
			tap(ui.RoleButton, "取消")
			if *open {
				t.Fatal("the tap on 取消 was lost")
			}
			if follow() {
				t.Error("the keyboard stays without the dialog")
			}
		})
	}
}
