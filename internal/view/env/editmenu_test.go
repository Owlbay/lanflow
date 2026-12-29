package env_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// phoneSystem is what a touch screen's system shows of an edit menu.
type phoneSystem struct {
	shows bool
	shown int // how often it came
}

func (s *phoneSystem) ShowEditMenu(float64, float64, []string) { s.shows = true; s.shown++ }
func (s *phoneSystem) HideEditMenu()                           { s.shows = false }
func (*phoneSystem) Haptic(string)                             {}
func (*phoneSystem) ShowMagnifier(float64, float64)            {}
func (*phoneSystem) HideMagnifier()                            {}
func (*phoneSystem) SetBackAvailable(bool)                     {}

// hidden is a field of tt's window, which MyGo's own tests use and it has
// nothing public for.
func hidden(t *testing.T, tt *ui.Tester, name string) reflect.Value {
	t.Helper()
	if h := reflect.ValueOf(tt).Elem().FieldByName("h"); h.IsValid() && h.Kind() == reflect.Pointer {
		if f := h.Elem().FieldByName(name); f.IsValid() {
			return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		}
	}
	t.Fatalf("MyGo's Tester has no h.%s any more: find what took its place", name)
	return reflect.Value{}
}

// systemOf gives tt's window a touch screen's system.
func systemOf(t *testing.T, tt *ui.Tester) *phoneSystem {
	t.Helper()
	s := &phoneSystem{}
	hidden(t, tt, "touch").Set(reflect.ValueOf(s))
	return s
}

// keyboardOf is what the system's keyboard is told: which one it is to be, the
// text it edits, and the caret in it.
func keyboardOf(t *testing.T, tt *ui.Tester) (kind any, text string, caret int) {
	t.Helper()
	ime := hidden(t, tt, "ime")
	client, ok := ime.FieldByName("Client").Interface().(interface {
		TextForRange(ui.TextInputRange) (string, ui.TextInputRange)
		Selection() ui.TextInputSelection
	})
	if !ok {
		t.Fatal("the keyboard has nothing to edit")
	}
	text, _ = client.TextForRange(ui.TextInputRange{End: 1 << 20})
	return ime.FieldByName("Traits").Interface(), text, client.Selection().Range.End
}

// menuForm is a dialog of a field that has the focus, and of things to press
// that leave it there.
type menuForm struct {
	*ui.Tester
	sys          *phoneSystem
	value        string
	pressed      []string
	focused      bool
	anchor, held int
}

func newMenuForm(t *testing.T, form env.Form, value string, lines, high int, disabled bool) *menuForm {
	t.Helper()
	m := &menuForm{value: value}
	open, on := true, false
	press := func(s string) func() { return func() { m.pressed = append(m.pressed, s) } }
	m.Tester = envtest.NewScaledTesterWith(t, envtest.Themed(form, func(c *ui.Context) {
		env.Dialog(c, &open, env.DialogOptions{Title: "编辑", OnCancel: press("取消"),
			OK: &env.Btn{Label: "保存", Disabled: disabled, OnClick: press("保存")}}, func() {
			env.RowGroup(c, func() {
				in := env.RowInput(c, &m.value, env.RowInputOptions{Label: "下载超时", Lines: lines,
					Button: &env.Btn{Label: "粘贴", OnClick: press("粘贴")}}).Keyboard(ui.KeyboardNumber)
				in.AutoFocus()
				m.focused = in.Focused()
				m.anchor, m.held = in.TextAnchorCaret()
				if env.RowSwitch(c, "自动更新", "", &on).Changed() {
					press("自动更新")()
				}
			})
		}, nil)
	}), 390, high, ui.TesterOptions{})
	m.sys = systemOf(t, m.Tester)
	m.rest()
	if !m.focused { // a phone brings no keyboard by itself
		m.tap(m.at(t, "下载超时"))
		m.rest()
	}
	if up, _ := m.TextInputActive(); !up || !m.focused {
		t.Fatal("the field has no focus")
	}
	return m
}

func (m *menuForm) rest() {
	for range 3 {
		m.Frame()
		m.Advance(400 * time.Millisecond)
	}
}

// at is the middle of what is called name.
func (m *menuForm) at(t *testing.T, name string) (x, y float32) {
	t.Helper()
	r, ok := m.Find(name)
	for _, role := range []ui.Role{ui.RoleButton, ui.RoleSwitch, ui.RoleHeading, ui.RoleTextField} {
		if a, is := m.AccessByRole(role, name); is {
			r, ok = a.Bounds, true
		}
	}
	if !ok {
		t.Fatalf("no %s", name)
	}
	return r.X + r.W/2, r.Y + r.H/2
}

func (m *menuForm) tap(x, y float32) { m.hold(x, y, 0) }

func (m *menuForm) hold(x, y float32, long time.Duration) {
	m.Advance(time.Second)
	m.FingerDown(x, y)
	m.Advance(long)
	m.FingerUp(x, y)
}

// TestTapBesideFieldNoEditMenu: a finger on what leaves the focus in a field
// brings no edit menu over it, however often and long it taps; the keyboard
// stays, and so does the caret.
func TestTapBesideFieldNoEditMenu(t *testing.T) {
	// Representative orthogonal coverage of form, value, lines, scroll height,
	// target control, and press duration (instead of the 288-case full product).
	type tapCase struct {
		form  env.Form
		value string
		lines int
		high  int
		on    string
		long  time.Duration
	}
	cases := []tapCase{
		// Every target control on phone (scrolling and non-scrolling, empty and non-empty).
		{env.FormPhone, "9999", 0, 800, "保存", 0},
		{env.FormPhone, "9999", 0, 800, "置灰的保存", 80 * time.Millisecond},
		{env.FormPhone, "", 0, 800, "取消", 300 * time.Millisecond},
		{env.FormPhone, "9999", 0, 800, "粘贴", 80 * time.Millisecond},
		{env.FormPhone, "9999", 0, 330, "自动更新", 300 * time.Millisecond},
		{env.FormPhone, "", 0, 330, "编辑", 0},
		// Multiline field and scrolling heights across press durations.
		{env.FormPhone, "9999", 3, 800, "保存", 80 * time.Millisecond},
		{env.FormPhone, "", 3, 330, "置灰的保存", 300 * time.Millisecond},
		{env.FormPhone, "9999", 3, 330, "粘贴", 0},
		{env.FormPhone, "9999", 3, 330, "编辑", 80 * time.Millisecond},
		// Tablet across controls, multiline, scrolling height, and durations.
		{env.FormTablet, "9999", 0, 800, "保存", 0},
		{env.FormTablet, "", 0, 330, "置灰的保存", 300 * time.Millisecond},
		{env.FormTablet, "9999", 0, 800, "取消", 80 * time.Millisecond},
		{env.FormTablet, "9999", 3, 800, "粘贴", 300 * time.Millisecond},
		{env.FormTablet, "9999", 3, 330, "自动更新", 80 * time.Millisecond},
		{env.FormTablet, "", 3, 330, "编辑", 0},
	}
	for _, tc := range cases {
		form, value, lines, high, on, long := tc.form, tc.value, tc.lines, tc.high, tc.on, tc.long
		t.Run(fmt.Sprintf("%v/%q/%d lines/%d high/%s/%v", form, value, lines, high, on, long), func(t *testing.T) {
			name := strings.TrimPrefix(on, "置灰的")
			m := newMenuForm(t, form, value, lines, high, name != on)
			if value != "" {
				m.Key(0, ui.KeyLeft)
				m.rest()
			}
			was, shown := m.held, m.sys.shown
			for i := range 2 {
				x, y := m.at(t, name)
				kind, _, _ := keyboardOf(t, m.Tester)
				m.Advance(time.Second)
				m.FingerDown(x, y)
				m.Advance(long)
				if now, _, _ := keyboardOf(t, m.Tester); now != kind {
					t.Fatalf("tap %d: another keyboard, %+v for %+v", i+1, now, kind)
				}
				m.FingerUp(x, y)
				up, _ := m.TextInputActive()
				if m.rest(); m.sys.shown != shown {
					t.Fatalf("tap %d brings the edit menu", i+1)
				}
				if still, _ := m.TextInputActive(); !up || !still || !m.focused {
					t.Fatalf("tap %d: keyboard %v, then %v, focus %v", i+1, up, still, m.focused)
				}
				if _, text, at := keyboardOf(t, m.Tester); text != value || at != was {
					t.Fatalf("tap %d: the keyboard is left with %q, the caret at %d", i+1, text, at)
				}
				if m.anchor != was || m.held != was {
					t.Fatalf("tap %d: the caret at %d is %d to %d", i+1, was, m.anchor, m.held)
				}
			}
			want := 2
			if name != on || on == "编辑" {
				want = 0
			}
			if len(m.pressed) != want {
				t.Errorf("pressed %q, want %d", m.pressed, want)
			}
			m.Type("7")
			m.rest()
			if want := value[:was] + "7" + value[was:]; m.value != want {
				t.Errorf("typed after it: %q, want %q", m.value, want)
			}
		})
	}
}

// TestEditMenuOfField: a finger on the field itself has the edit menu as ever,
// and right after it was on a button, too.
func TestEditMenuOfField(t *testing.T) {
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		for _, lines := range []int{0, 3} {
			for _, high := range []int{800, 330} {
				for _, how := range []string{"on the caret", "held"} {
					t.Run(fmt.Sprintf("%v/%d lines/%d high/%s", form, lines, high, how), func(t *testing.T) {
						m := newMenuForm(t, form, "9999", lines, high, false)
						x, y := m.at(t, "下载超时")
						if how == "held" {
							x -= 100 // on the text
						}
						ask := func() {
							t.Helper()
							if how == "held" {
								m.hold(x, y, 700*time.Millisecond)
								if m.rest(); m.anchor == m.held {
									t.Error("held: nothing is selected")
								}
							} else {
								m.tap(x, y) // places the caret
								m.rest()
								if !m.sys.shows {
									m.tap(x, y)
									m.rest()
								}
							}
							if !m.sys.shows {
								t.Fatal("no edit menu")
							}
						}
						ask()
						bx, by := m.at(t, "保存")
						m.hold(bx, by, 80*time.Millisecond)
						if m.rest(); m.sys.shows {
							t.Error("the menu stays as another thing is tapped")
						}
						m.tap(x, y) // the caret alone
						m.rest()
						if m.sys.shows {
							m.tap(x, y)
							m.rest()
						}
						ask()
					})
				}
			}
		}
	}
}

// TestTapInPickNoEditMenu: the rows of a list to choose several from, which
// leave the focus in its search, bring no edit menu over that either.
func TestTapInPickNoEditMenu(t *testing.T) {
	testTapInPickNoEditMenu(t)
	env.AsAndroid(true, func() { testTapInPickNoEditMenu(t) })
}

func testTapInPickNoEditMenu(t *testing.T) {
	t.Helper()
	longs := []time.Duration{0, 80 * time.Millisecond, 300 * time.Millisecond}
	texts := []string{"", "0"}
	pi := 0
	for _, at := range pickPlaces {
		if at.form == env.FormDesktop {
			continue
		}
		for ti, text := range texts {
			long := longs[(pi+ti)%len(longs)]
			t.Run(fmt.Sprintf("%s/%q/%v", at.name, text, long), func(t *testing.T) {
				p := newPickTest(at.form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.multi = at.inside, true })
				sys := systemOf(t, p.Tester)
				p.show(t)
				p.search(t, text)
				p.FingerCancel() // the mouse is gone
				p.settle()
				for _, name := range []string{"东京 001", "东京 003", "东京 001"} {
					b := p.item(t, name).Bounds
					x, y := b.X+b.W/2, b.Y+b.H/2
					kind, _, _ := keyboardOf(t, p.Tester)
					p.Advance(time.Second)
					p.FingerDown(x, y)
					p.Advance(long)
					if now, _, _ := keyboardOf(t, p.Tester); now != kind {
						t.Fatalf("another keyboard, %+v for %+v", now, kind)
					}
					p.FingerUp(x, y)
					up, _ := p.TextInputActive()
					if p.settle(); sys.shown != 0 {
						t.Fatal("a row brings the edit menu")
					}
					if still, _ := p.TextInputActive(); !up || !still {
						t.Fatalf("the keyboard is up: %v, then %v", up, still)
					}
					if _, had, at := keyboardOf(t, p.Tester); had != text || at != len(text) {
						t.Fatalf("the keyboard is left with %q, the caret at %d", had, at)
					}
				}
				if p.item(t, "东京 001").Checked || !p.item(t, "东京 003").Checked {
					t.Errorf("chose %q", p.values)
				}
				p.Type("0")
				p.settle()
				if a, _ := p.AccessByRole(ui.RoleTextField, "搜索"); a.Value != text+"0" {
					t.Errorf("typed after it, the search is %q", a.Value)
				}
			})
		}
		pi++
	}
}

// TestTitleOfFieldEditMenu: the title over a field of one line is part of the
// field, as MyGo has it: tapped again it brings the edit menu.
func TestTitleOfFieldEditMenu(t *testing.T) {
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		m := newMenuForm(t, form, "9999", 0, 800, false)
		r, ok := m.Find("下载超时")
		if !ok {
			t.Fatal("no title")
		}
		for range 2 {
			if m.sys.shows {
				break
			}
			m.tap(r.X+r.W/2, r.Y+r.H/2)
			m.rest()
		}
		if !m.sys.shows || !m.focused {
			t.Errorf("%v: the edit menu shows %v, focus %v", form, m.sys.shows, m.focused)
		}
	}
}

// TestFingerBesideFieldEnds: a finger that scrolls, slides off a button or is
// taken away, and a mouse, on a tablet, leave the field to the keyboard.
func TestFingerBesideFieldEnds(t *testing.T) {
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		for _, high := range []int{800, 330} {
			for _, how := range []string{"scrolls", "slides off", "taken", "mouse"} {
				t.Run(fmt.Sprintf("%v/%d high/%s", form, high, how), func(t *testing.T) {
					m := newMenuForm(t, form, "9999", 0, high, false)
					shown := m.sys.shown
					on := "保存"
					if how == "scrolls" {
						on = "自动更新"
					}
					x, y := m.at(t, on)
					m.Advance(time.Second)
					switch how {
					case "scrolls", "slides off":
						m.FingerDown(x, y)
						if how == "slides off" {
							m.Advance(200 * time.Millisecond)
						}
						for i := range 6 {
							m.FingerMove(x, y-20*float32(i+1))
							m.Advance(16 * time.Millisecond)
						}
						m.FingerUp(x, y-120)
					case "taken":
						m.FingerDown(x, y)
						m.Advance(200 * time.Millisecond)
						m.FingerCancel()
					case "mouse":
						m.ClickAt(x, y)
					}
					m.Compose("ab", 2)
					m.Type("7")
					m.rest()
					if _, text, _ := keyboardOf(t, m.Tester); text != "99997" {
						t.Errorf("the keyboard is left with %q", text)
					}
					m.Move(x, y-1) // it stays over the button
					m.rest()
					m.Compose("cd", 2)
					m.Type("8")
					if m.rest(); m.value != "999978" {
						t.Errorf("typed after it: %q", m.value)
					}
					if m.sys.shown != shown {
						t.Error("it brings the edit menu")
					}
				})
			}
		}
	}
}

// TestTapBesidePasswordNoEditMenu: MyGo tells the keyboard nothing of a
// password, not even where the caret is.
func TestTapBesidePasswordNoEditMenu(t *testing.T) {
	for _, value := range []string{"", "a", "secret"} {
		pass, saved := value, 0
		tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
			env.RowInput(c, &pass, env.RowInputOptions{Label: "密码",
				Button: &env.Btn{Label: "保存", OnClick: func() { saved++ }}}).Password().AutoFocus()
		}), 390, 400)
		sys := systemOf(t, tt)
		b, ok := tt.AccessByRole(ui.RoleButton, "保存")
		if !ok {
			t.Fatal("no button")
		}
		for range 3 {
			tt.Advance(time.Second)
			tt.FingerDown(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			tt.Advance(80 * time.Millisecond)
			tt.FingerUp(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			tt.Frame()
		}
		if up, _ := tt.TextInputActive(); sys.shown != 0 || saved != 3 || !up {
			t.Errorf("%q: the edit menu came %d times, saved %d times, the keyboard is up: %v", value, sys.shown, saved, up)
		}
	}
}
