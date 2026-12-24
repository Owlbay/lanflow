package env

import (
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
)

// The pictures of the old look are at most two, however often the user changes
// his mind, and the app itself gives them back: nothing here collects them.
func TestLookFreesPictures(t *testing.T) {
	var next string
	e := &Env{API: fake.NewInstant(), Look: &LookChange{Software: true}}
	tt := ui.NewTester(func(c *ui.Context) {
		ApplyThemeAs(c, FormDesktop, e.Look.Frame(c))
		ui.Box(c).Fill().Background(Tokens(c).Bg)
		if next != "" {
			e.ChangeLook(c, LookFrom{}, next)
			next = ""
		}
	}, 400, 300)
	var seen []weak.Pointer[ui.Canvas]
	note := func(cv *ui.Canvas) {
		p := weak.Make(cv)
		for _, s := range seen {
			if s == p {
				return
			}
		}
		if cv != nil {
			seen = append(seen, p)
		}
	}
	for i := range 6 {
		next = []string{"dark", "light"}[i%2]
		tt.Frame()
		tt.SetDark(i%2 == 0)
		tt.Advance(60 * time.Millisecond)
		if !e.Look.Changing() {
			t.Fatal("no change on its way")
		}
		note(e.Look.fx.old)
		note(e.Look.fx.spare)
	}
	if len(seen) != 2 {
		t.Errorf("%d pictures", len(seen))
	}
	tt.Advance(time.Second)
	if e.Look.Changing() {
		t.Fatal("does not end")
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		left := 0
		for _, p := range seen {
			if p.Value() != nil {
				left++
			}
		}
		if left == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d pictures stay", left)
		}
	}
	tt.Frame() // still there itself
}

// A change starts at the pointer, in the middle of a control the pointer is not
// on, and for a key in the window's corner.
func TestLookStart(t *testing.T) {
	var box ui.Rect
	var in, off, free, key ui.Point
	tt := ui.NewTester(func(c *ui.Context) {
		el := ui.Box(c).Absolute().Left(100).Top(50).Size(80, 40)
		box = el.Bounds()
		in = LookFrom{On: box}.start(c)
		off = LookFrom{On: ui.Rect{X: 200, Y: 200, W: 60, H: 20}}.start(c)
		free = LookFrom{}.start(c)
		key = LookFrom{On: box, Key: true}.start(c)
	}, 400, 300)
	tt.Move(110, 60)
	tt.Frame()
	at := ui.Point{X: 110, Y: 60}
	if in != at || free != at || off != (ui.Point{X: 230, Y: 210}) || key != (ui.Point{X: 400}) {
		t.Errorf("on %v: %v, beside a control %v, without one %v, by a key %v", box, in, off, free, key)
	}
}
