package env_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestDialogSubmitsWhatIsComposed: a dialog's button submits all that the
// field shows, also what an input method still composes; the focus stays in
// the field, and the keyboard up, all along.
func TestDialogSubmitsWhatIsComposed(t *testing.T) {
	for _, form := range []env.Form{env.FormPhone, env.FormTablet, env.FormDesktop} {
		for _, finger := range []bool{true, false} {
			if finger && form == env.FormDesktop {
				continue
			}
			for _, empty := range []bool{true, false} { // the button waits for a name
				t.Run(fmt.Sprintf("%v/finger %v/empty %v", form, finger, empty), func(t *testing.T) {
					open, name, taken, got := true, "", "", []string(nil)
					if !empty {
						name = "家里"
					}
					tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
						// As a page does, it submits what it knew as it was built.
						now := name
						env.Dialog(c, &open, env.DialogOptions{Title: "重命名", OK: &env.Btn{Label: "保存",
							Disabled: strings.TrimSpace(name) == "", OnClick: func() { got = append(got, now); taken = "已有这个名称" }}}, func() {
							env.Input(c.Key("other"), new(string), "").Label("备注")
							env.Input(c.Key("name"), &name, taken).Label("名称").AutoFocus()
						}, nil)
					}), 600, 800)
					step := func() {
						t.Helper()
						tt.Frame()
						tt.Advance(time.Second)
						if up, _ := tt.TextInputActive(); !up {
							t.Error("the keyboard goes")
						}
					}
					if form == env.FormPhone { // a form of several fields brings no keyboard
						tt.Frame()
						tt.Advance(time.Second)
						tt.Frame()
						if up, _ := tt.TextInputActive(); up {
							t.Error("the keyboard comes by itself")
						}
						if err := tt.Click("名称"); err != nil {
							t.Fatal(err)
						}
						tt.Key(0, ui.KeyEnd)
					}
					step()
					tt.Compose("机场", 2)
					step()
					want := name + "机场"
					if empty && name != "" || !empty && name != "家里" {
						t.Fatalf("the value is %q while composing", name)
					}
					tap := func() {
						t.Helper()
						b, ok := tt.AccessByRole(ui.RoleButton, "保存")
						if !ok {
							t.Fatal("no button")
						}
						x, y := b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2
						if !finger {
							tt.ClickAt(x, y)
							step()
							return
						}
						tt.FingerDown(x, y)
						step()
						tt.FingerUp(x, y)
						step()
					}
					tap()
					if len(got) != 1 || got[0] != want {
						t.Fatalf("submitted %q, want %q once", got, want)
					}
					// The field has the focus: typing goes on there.
					tt.Type("2")
					step()
					if name != want+"2" {
						t.Errorf("typed after it: %q", name)
					}
					tap()
					if len(got) != 2 || got[1] != want+"2" {
						t.Errorf("submitted %q then", got)
					}
				})
			}
		}
	}
}

// TestSubmitMovesUnderPointer: what is composed is submitted by one press
// wherever it is on the button, though committing it takes an error away and
// the button moves; a press that leaves the button, or that the system takes,
// submits nothing.
func TestSubmitMovesUnderPointer(t *testing.T) {
	for _, w := range []struct {
		form   env.Form
		finger bool
	}{{env.FormPhone, true}, {env.FormTablet, true}, {env.FormTablet, false}, {env.FormDesktop, false}} {
		for _, at := range []float32{0.05, 0.5, 0.95} { // of the button's height
			for _, end := range []string{"let go", "slid off", "taken"} {
				t.Run(fmt.Sprintf("%v/finger %v/%v/%s", w.form, w.finger, at, end), func(t *testing.T) {
					open, name, taken, got := true, "家里", "已有这个名称", []string(nil)
					tt := ui.NewTester(envtest.Themed(w.form, func(c *ui.Context) {
						env.Dialog(c, &open, env.DialogOptions{Title: "重命名", OK: &env.Btn{Label: "保存", OnClick: func() { got = append(got, name) }}}, func() {
							if env.Input(c.Key("name"), &name, taken).Label("名称").AutoFocus().Changed() {
								taken = ""
								c.Invalidate()
							}
						}, nil)
					}), 600, 800)
					settle := func() {
						for range 3 {
							tt.Frame()
							tt.Advance(200 * time.Millisecond)
						}
						if up, _ := tt.TextInputActive(); !up {
							t.Error("the keyboard goes")
						}
					}
					button := func() ui.Rect {
						b, ok := tt.AccessByRole(ui.RoleButton, "保存")
						if !ok {
							t.Fatal("no button")
						}
						return b.Bounds
					}
					settle()
					tt.Compose("机场", 2)
					settle()
					was := button()
					x, y := was.X+was.W/2, was.Y+was.H*at
					down, move, up, cancel := tt.Press, tt.Move, tt.Release, tt.CancelPress
					if w.finger {
						down, move, up, cancel = tt.FingerDown, tt.FingerMove, tt.FingerUp, tt.FingerCancel
					}
					down(x, y)
					settle()
					if now := button(); taken != "" || now.Y == was.Y {
						t.Fatalf("error %q, the button at %v and then %v: nothing is tested", taken, was.Y, now.Y)
					}
					want := []string{"家里机场"}
					switch end {
					case "let go":
						up(x, y)
					case "slid off":
						want = nil
						move(x-200, y)
						settle()
						up(x-200, y)
					case "taken":
						want = nil
						cancel()
					}
					settle()
					if !slices.Equal(got, want) {
						t.Errorf("submitted %q, want %q", got, want)
					}
					tt.Type("2")
					settle()
					if name != "家里机场2" {
						t.Errorf("typed after it: %q", name)
					}
				})
			}
		}
	}
}

// TestComposingFieldGone: a field that goes while an input method composes in
// it leaves the buttons as they were.
func TestComposingFieldGone(t *testing.T) {
	open, field, clicks := true, true, 0
	tt := ui.NewTester(envtest.Themed(env.FormTablet, func(c *ui.Context) {
		env.Dialog(c, &open, env.DialogOptions{Title: "重命名", OK: &env.Btn{Label: "保存", Disabled: true, OnClick: func() { clicks++ }}}, func() {
			if field {
				env.Input(c.Key("name"), new(string), "").Label("名称").AutoFocus()
			}
		}, nil)
	}), 600, 800)
	enabled := func() bool {
		for range 3 {
			tt.Frame()
			tt.Advance(time.Second)
		}
		b, _ := tt.AccessByRole(ui.RoleButton, "保存")
		return !b.Disabled
	}
	tt.Compose("机场", 2)
	if !enabled() {
		t.Error("the button waits for the text that is composed")
	}
	field = false
	if enabled() {
		t.Error("the button is usable without a field")
	}
	if clicks != 0 {
		t.Errorf("%d clicks", clicks)
	}
}

// TestInputErrorShows: a new error comes into view with its field, and in
// full where there is no room for both, as on a phone held sideways with the
// keyboard up; so does one that is there again after the button, whether it
// is above what shows or below.
func TestInputErrorShows(t *testing.T) {
	const w, h, keys = 844, 390, 210
	long := strings.Repeat("无法连接到服务器，请检查网络。", 14) // four lines in any font
	const around = 24                             // the dialog's gap and padding about its fields
	for _, text := range []string{"请填写名称。", long} {
		// The window h high, with keys of it under the keyboard; settle draws it.
		window := func(h int, keys float32) (tt *ui.Tester, settle func()) {
			open, name, err := true, "", ""
			tt = ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
				env.Dialog(c, &open, env.DialogOptions{Title: "编辑", OK: &env.Btn{Label: "保存", OnClick: func() { err = text }}}, func() {
					env.Input(c.Key("a"), &name, "").Label("名称").AutoFocus()
					for i := range 4 {
						env.Input(c.Key(i), new(string), "").Label(fmt.Sprint("其他", i))
					}
					env.Input(c.Key("z"), new(string), err).Label("超时")
					for i := range 4 {
						env.Input(c.Key(10+i), new(string), "").Label(fmt.Sprint("更多", i))
					}
				}, nil)
			}), w, h)
			tt.SetInsets(0, 0, keys, 0)
			settle = func() {
				for range 3 {
					tt.Frame()
					tt.Advance(time.Second)
				}
			}
			settle()
			return tt, settle
		}
		save := func(tt *ui.Tester, settle func()) {
			t.Helper()
			if e := tt.Click("保存"); e != nil {
				t.Fatal(e)
			}
			settle()
		}
		// What Find and Access return is cut to what shows, so the heights in
		// full are those in a window with room for all.
		tall, drawn := window(2000, 0)
		save(tall, drawn)
		full, _ := tall.Find(text)
		field, _ := tall.AccessByRole(ui.RoleTextField, "超时")

		tt, settle := window(h, keys)
		button, _ := tt.AccessByRole(ui.RoleButton, "保存")
		room := h - keys - (button.Bounds.Y + button.Bounds.H) - around
		if full.H == 0 || full.H > room || (field.Bounds.H+full.H <= room) != (text != long) {
			t.Fatalf("%v of error and its field, %v, in %v", full.H, field.Bounds.H, room)
		}
		check := func(when string) {
			t.Helper()
			if msg, _ := tt.Find(text); msg.H < full.H-0.5 {
				t.Errorf("%s: %v of the error shows, of %v", when, msg.H, full.H)
			}
			if f, _ := tt.AccessByRole(ui.RoleTextField, "超时"); text != long && f.Bounds.H < field.Bounds.H-0.5 {
				t.Errorf("%s: %v of its field shows, of %v", when, f.Bounds.H, field.Bounds.H)
			}
		}
		save(tt, settle)
		check("new")
		for _, by := range []float32{-4000, 4000} { // to the start, then to the end
			tt.Scroll(w/2, h-keys-20, 0, by)
			settle()
			if msg, _ := tt.Find(text); msg.H > 0 {
				t.Fatalf("scrolled by %v: still in view, at %+v", by, msg)
			}
			save(tt, settle)
			check(fmt.Sprint("scrolled by ", by))
		}
	}
}

// TestFieldsDropComposedSpaces: a form's fields hold what an input method
// composed without its narrow spaces, and not before it is through; the caret
// stays where it was in the text. A text of several lines that is only shown
// keeps its own.
func TestFieldsDropComposedSpaces(t *testing.T) {
	for _, area := range []bool{false, true} {
		t.Run(fmt.Sprintf("area %v", area), func(t *testing.T) {
			text, composing := "ab", false
			tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
				if area {
					composing = env.TextArea(c, &text, false, "").AutoFocus().Composing()
				} else {
					composing = env.Input(c, &text, "").AutoFocus().Composing()
				}
			}), 400, 400)
			step := func() {
				tt.Frame()
				tt.Advance(time.Second)
			}
			step()
			tt.Key(0, ui.KeyLeft) // between a and b
			tt.Compose("su\u2006b", 4)
			step()
			if text != "ab" {
				t.Fatalf("composing, it holds %q", text)
			}
			tt.Type("su\u2006b") // committed as it was, and on it goes at once
			tt.Compose("x\u2006y", 3)
			step()
			step()
			if !composing {
				t.Fatalf("the second composition is cut short, with %q", text)
			}
			tt.Type("x\u2006y")
			step()
			if text != "asubxyb" {
				t.Errorf("it holds %q", text)
			}
			tt.Type("1")
			step()
			if text != "asubxy1b" {
				t.Errorf("typed after it: %q", text)
			}
		})
	}
	body := "10\u2006000"
	tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) { env.TextArea(c, &body, true, "") }), 400, 400)
	tt.Frame()
	if body != "10\u2006000" {
		t.Errorf("shown, the text became %q", body)
	}

	// Composing over a selection edits the text, and is not cut short by it.
	text, composing := "10\u2006000x", false
	tt = ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
		composing = env.TextArea(c, &text, false, "").AutoFocus().Composing()
	}), 400, 400)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Compose("ni", 2)
	tt.Frame()
	if !composing {
		t.Errorf("composing over a selection is cut short: %q", text)
	}
}
