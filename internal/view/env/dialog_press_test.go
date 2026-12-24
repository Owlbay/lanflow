package env_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// keysTest is a window with a dialog whose field has the focus, and an
// on-screen keyboard that is up while one does.
type keysTest struct {
	tt   *ui.Tester
	open bool
	got  []string // what was chosen
}

func newKeysTest(form env.Form, w, h, rows int) *keysTest {
	k := &keysTest{open: true}
	on, choice := false, "甲"
	k.tt = ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
		chose := func(what string) { k.got = append(k.got, what) }
		env.Dialog(c, &k.open, env.DialogOptions{Title: "选择"}, func() {
			env.DialogFields(c, 12, func() {
				env.Input(c.Key("name"), new(string), "").Label("名称").AutoFocus()
				env.Button(c, env.Btn{Label: "按钮", OnClick: func() { chose("按钮") }})
				if env.Checkbox(c, &on, "勾选").Changed() {
					chose("勾选")
				}
				env.Select(c, "下拉", &choice, []string{"甲", "乙"})
				for i := range rows {
					if env.ClickableRow(c.Key(i), fmt.Sprint("行", i)).MinHeight(44).FillWidth().Clicked() {
						chose(fmt.Sprint("行", i))
					}
				}
			})
		}, func() {
			env.Button(c, env.Btn{Label: "完成", OnClick: func() { chose("完成") }})
		})
	}), w, h)
	k.settle()
	return k
}

func (k *keysTest) up() bool { on, _ := k.tt.TextInputActive(); return on }

// settle lets the keyboard come or go, and what follows it.
func (k *keysTest) settle() {
	for range 4 {
		bottom := float32(20)
		if k.up() {
			bottom = 380
		}
		k.tt.SetInsets(24, 0, bottom, 0)
		k.tt.Advance(200 * time.Millisecond)
	}
}

func (k *keysTest) at(t *testing.T, role ui.Role, label string) (x, y float32) {
	t.Helper()
	n, ok := k.tt.AccessByRole(role, label)
	if !ok {
		t.Fatalf("no %s: %q", label, k.tt.Texts())
	}
	return n.Bounds.X + n.Bounds.W/2, n.Bounds.Y + n.Bounds.H/2
}

var keysWindows = []struct {
	name string
	form env.Form
	w, h int
}{{"phone", env.FormPhone, 390, 844}, {"tablet", env.FormTablet, 834, 1194}, {"tablet on its side", env.FormTablet, 1194, 834}}

// TestDialogTapWithKeyboard: whatever is pressed in a dialog stays under the
// finger though the press sends the keyboard away; once it lifts, the dialog
// takes the keyboard's room.
func TestDialogTapWithKeyboard(t *testing.T) {
	for _, w := range keysWindows {
		for _, mouse := range []bool{false, true} { // as an iPad's trackpad
			for _, what := range []struct {
				role  ui.Role
				label string
			}{{ui.RoleButton, "按钮"}, {ui.RoleCheckBox, "勾选"}, {ui.RoleButton, "行0"}, {ui.RoleButton, "完成"}} {
				t.Run(fmt.Sprintf("%s/mouse %v/%s", w.name, mouse, what.label), func(t *testing.T) {
					k := newKeysTest(w.form, w.w, w.h, 1)
					if !k.up() {
						t.Fatal("no keyboard")
					}
					x, y := k.at(t, what.role, what.label)
					if mouse {
						k.tt.Press(x, y)
					} else {
						k.tt.FingerDown(x, y)
					}
					k.settle()
					if k.up() {
						t.Fatal("the keyboard stays: nothing is tested")
					}
					if _, now := k.at(t, what.role, what.label); now != y {
						t.Errorf("moves from %v to %v under the finger", y, now)
					}
					if mouse {
						k.tt.Release(x, y)
					} else {
						k.tt.FingerUp(x, y)
					}
					k.settle()
					if len(k.got) != 1 || k.got[0] != what.label {
						t.Errorf("chose %q", k.got)
					}
					if _, now := k.at(t, what.role, what.label); now <= y {
						t.Errorf("at %v after it, %v before: the keyboard's room stays empty", now, y)
					}
				})
			}
		}
	}
}

// TestDialogDragWithKeyboard: a press that turns into scrolling, or ends
// beside what it was on, chooses nothing and gives the keyboard's room back.
func TestDialogDragWithKeyboard(t *testing.T) {
	for _, w := range keysWindows {
		k := newKeysTest(w.form, w.w, w.h, 30)
		was, _ := k.tt.AccessByRole(ui.RoleButton, "完成")
		x, y := k.at(t, ui.RoleCheckBox, "勾选")
		k.tt.FingerDown(x, y)
		k.settle() // it rests, and presses
		if k.up() {
			t.Fatalf("%s: the keyboard stays", w.name)
		}
		for i := range 6 {
			k.tt.FingerMove(x, y-10*float32(i+1))
			k.tt.Advance(16 * time.Millisecond)
		}
		k.settle()
		if now, _ := k.tt.AccessByRole(ui.RoleButton, "完成"); now.Bounds.Y <= was.Bounds.Y {
			t.Errorf("%s: the dialog ends at %v while it scrolls, %v before", w.name, now.Bounds.Y, was.Bounds.Y)
		}
		k.tt.FingerUp(x, y-60)
		k.settle()
		if len(k.got) != 0 {
			t.Errorf("%s: a drag chose %q", w.name, k.got)
		}
	}
}

// TestDialogSelectWithKeyboard: a menu opened from a dialog takes the tap on
// its item, wherever the dialog went as the keyboard left.
func TestDialogSelectWithKeyboard(t *testing.T) {
	for _, w := range keysWindows {
		k := newKeysTest(w.form, w.w, w.h, 1)
		tap := func(label string) {
			t.Helper()
			r, ok := k.tt.Find(label)
			if !ok {
				t.Fatalf("%s: no %s: %q", w.name, label, k.tt.Texts())
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			k.tt.FingerDown(x, y)
			k.settle()
			k.tt.FingerUp(x, y)
			k.settle()
		}
		tap("甲")
		tap("乙")
		if _, ok := k.tt.Find("甲"); ok || !k.tt.HasText("乙") {
			t.Errorf("%s: chose nothing: %q", w.name, k.tt.Texts())
		}
	}
}
