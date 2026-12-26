package view

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// serviceTUN is a Fake whose SetTUN reports itself and refuses another call as
// the service does, and takes until release gets its outcome.
type serviceTUN struct {
	*fake.Fake
	release chan error

	mu       sync.Mutex
	changing string
	switched int // calls that were let through
	refused  int
}

func (a *serviceTUN) Status() model.Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.Fake.Status()
	st.TUNChanging = a.changing
	return st
}

func (a *serviceTUN) SetTUN(on bool) error {
	a.mu.Lock()
	if a.changing != "" {
		a.refused++
		a.mu.Unlock()
		return app.ErrTUNChanging
	}
	a.switched++
	if a.changing = "off"; on {
		a.changing = "on"
	}
	a.mu.Unlock()
	err := <-a.release
	if err == nil {
		err = a.Fake.SetTUN(on)
	}
	a.mu.Lock()
	a.changing = ""
	a.mu.Unlock()
	return err
}

func (a *serviceTUN) count() (switched, refused int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.switched, a.refused
}

// TestTUNChanging: the window and the service process, two programs with one
// service, show TUN on its way whichever of them asked for that; nothing
// starts it again meanwhile, and nothing but a failure is told.
func TestTUNChanging(t *testing.T) {
	api := &serviceTUN{Fake: fake.NewInstant(), release: make(chan error)}
	if err := api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	s := New(api, Options{Mac: true})
	t.Cleanup(s.Close)
	window := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.navigate(env.Settings, "tun")

	b := NewBackground(api, BackgroundOptions{Mac: true, ShowWindow: func(arg string) { t.Errorf("opened the window for %q", arg) }})
	told := spySystem(b.sys).told
	b.jobs.tells = tellsBoth{api.Fake, b}
	flashed := make(chan string, 9)
	b.jobs.flash = func(text string) { flashed <- text }
	panel := newSketchTester(t, newTrayPanel(&tray{h: b}, b).View, trayPanelWidth, 550)

	switches := []struct {
		name, label string
		tt          *ui.Tester
	}{{"设置", "TUN 模式（增强模式）", window}, {"panel", "TUN 模式", panel}}
	look := func(i int) ui.AccessInfo {
		t.Helper()
		tt := switches[i].tt
		tt.Frame()
		tt.Frame()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T(switches[i].label))
		if !ok {
			t.Fatalf("no switch in %s: %q", switches[i].name, tt.Texts())
		}
		return sw
	}
	tap := func(i int) {
		t.Helper()
		r := look(i).Bounds
		switches[i].tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		switches[i].tt.Frame()
	}
	soon := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}

	for _, tc := range []struct {
		name  string
		start func()
		on    bool
		err   error
		done  string // beside the icon
	}{
		{"on in the panel", func() { tap(1) }, true, nil, "TUN 模式已开启"},
		{"off in 设置", func() { tap(0) }, false, nil, ""},
		{"on by the shortcut without a window", func() { b.keys.run(model.ShortcutTUN) }, true, errors.New("另一个 TUN 正在运行"), ""},
		{"on by an agent", func() { go func() { _ = api.SetTUN(true) }() }, true, nil, ""},
	} {
		was, _ := api.count()
		before := len(told())
		tc.start()
		soon(tc.name+": not started", func() bool { return api.Status().TUNChanging != "" })
		note := i18n.T("正在关闭…")
		if tc.on {
			note = i18n.T("正在开启…")
		}
		for i := range switches {
			if sw := look(i); sw.Value != note || !sw.Mixed || sw.Disabled {
				t.Errorf("%s: %s shows %+v, want %q", tc.name, switches[i].name, sw, note)
			}
			tap(i)
		}
		b.keys.run(model.ShortcutTUN)
		b.setTUN(!tc.on) // the menu of the tray
		s.runShortcut(model.ShortcutTUN)
		// Calls that were on their way when the other one came first.
		b.jobs.run("没有完成", func() error { return api.SetTUN(!tc.on) }, "refused")
		if n := len(told()); n != before {
			t.Errorf("%s: the tray tells of it: %q", tc.name, told()[before:])
		}
		time.Sleep(20 * time.Millisecond) // for another one to show
		if n, refused := api.count(); n-was != 1 || refused == 0 {
			t.Fatalf("%s: switched %d times", tc.name, n-was)
		}
		api.release <- tc.err
		soon(tc.name+": goes on", func() bool { return api.Status().TUNChanging == "" })
		if want := tc.on == (tc.err == nil); api.Status().TUN != want {
			t.Errorf("%s: TUN %v after it", tc.name, !want)
		}
		for i := range switches {
			soon(tc.name+": "+switches[i].name+" still shows it", func() bool { return look(i).Value != note })
			if sw := look(i); sw.Checked != api.Status().TUN {
				t.Errorf("%s: %s shows %+v after it", tc.name, switches[i].name, sw)
			}
		}
		want := before
		if tc.err != nil {
			want++
		}
		soon(tc.name+": wrong notifications", func() bool { return len(told()) == want })
		if tc.done != "" { // by the tray, which says so
			if got := <-flashed; got != i18n.T(tc.done) {
				t.Errorf("%s: beside the icon %q, want %q", tc.name, got, tc.done)
			}
		}
		if len(flashed) != 0 {
			t.Errorf("%s: beside the icon %q", tc.name, <-flashed)
		}
	}
	if window.HasText(app.ErrTUNChanging.Error()) {
		t.Errorf("the window tells of a refused call: %q", window.Texts())
	}
}

// TestTUNRefusedInWindow: when another program was first, a call of the window
// that was on its way ends without a word.
func TestTUNRefusedInWindow(t *testing.T) {
	api := &refusedTUN{Fake: fake.NewInstant()}
	if err := api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	env.SetTUN(s.env, true, func(err error) { t.Errorf("told of %v", err) })
	env.SetTUN(s.env, true, nil)
	tt.Frame()
	if api.calls != 2 || tt.HasText(app.ErrTUNChanging.Error()) || tt.HasText(i18n.T("TUN 模式已开启")) {
		t.Errorf("after %d calls: %q", api.calls, tt.Texts())
	}
	if _, busy := s.env.TUNTurning(); busy {
		t.Error("still on its way")
	}
}

type refusedTUN struct {
	*fake.Fake
	calls int
}

func (a *refusedTUN) SetTUN(bool) error { a.calls++; return app.ErrTUNChanging }
