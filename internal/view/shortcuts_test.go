package view

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/hotkey"
)

// Shortcut actions run against the API; before Attach the registrar only
// remembers the keys (no window, no system registration).
func TestShortcutActionsRun(t *testing.T) {
	api, s, tt := newTest(t)
	errs := s.RegisterShortcuts()
	t.Cleanup(func() { hotkey.SetRegistrar(nil) })
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	// Cycle: rule → global → direct → rule.
	for _, want := range []model.Mode{model.ModeGlobal, model.ModeDirect, model.ModeRule} {
		s.runShortcut(model.ShortcutCycleMode)
		if got := api.Status().Mode; got != want {
			t.Fatalf("cycle: mode = %s, want %s", got, want)
		}
	}
	s.runShortcut(model.ShortcutModeDirect)
	if api.Status().Mode != model.ModeDirect {
		t.Fatal("direct mode not set")
	}
	s.runShortcut(model.ShortcutModeRule)
	if api.Status().Mode != model.ModeRule {
		t.Fatal("rule mode not set")
	}
	s.runShortcut(model.ShortcutSystemProxy)
	if api.Status().SystemProxy {
		t.Fatal("system proxy not toggled off")
	}
	toFront(s, tt, true) // elsewhere it is told beside the tray's icon (TestTrayJobTold)
	s.runShortcut(model.ShortcutTestDelay)
	tt.Frame()
	if !tt.HasText("「节点选择」测速完成") {
		t.Fatalf("delay test toast missing: %q", tt.Texts())
	}
	s.runShortcut(model.ShortcutWindow) // no window: a no-op

	// The registrar remembers the keys and follows settings changes.
	if err := hotkey.Register(model.ShortcutTUN, "CmdOrCtrl+Alt+T"); err != nil {
		t.Fatal(err)
	}
	if got := s.keys.get(model.ShortcutTUN); got != "CmdOrCtrl+Alt+T" {
		t.Fatalf("bound = %q", got)
	}
	set := api.Settings().WithShortcut(model.ShortcutWindow, "CmdOrCtrl+Alt+L")
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if got := s.keys.get(model.ShortcutWindow); got != "CmdOrCtrl+Alt+L" {
		t.Fatalf("not followed: %q", got)
	}
	if err := api.SaveSettings(api.Settings().WithShortcut(model.ShortcutWindow, "")); err != nil {
		t.Fatal(err)
	}
	if s.keys.get(model.ShortcutWindow) != "" {
		t.Fatal("not unbound")
	}
}

// iOS and Android have no global shortcuts: none is registered, which would
// fail at every launch, neither then nor as the settings change.
func TestNoShortcutsOnPhone(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		api := fake.NewInstant()
		set := api.Settings().WithShortcut(model.ShortcutTUN, "CmdOrCtrl+Alt+T")
		set.GlobalShortcut = "CmdOrCtrl+Shift+S"
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		s := New(api, Options{Mobile: mobile, Sync: true})
		t.Cleanup(s.Close)
		t.Cleanup(func() { hotkey.SetRegistrar(nil) })
		if err := s.RegisterGlobalShortcut(); err != nil {
			t.Fatal(err)
		}
		if errs := s.RegisterShortcuts(); len(errs) != 0 {
			t.Fatal(errs)
		}
		if err := api.SaveSettings(set.WithShortcut(model.ShortcutWindow, "CmdOrCtrl+Alt+L")); err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{model.ShortcutSystemProxy, model.ShortcutTUN, model.ShortcutWindow} {
			if acc := s.keys.get(action); (acc == "") != mobile {
				t.Errorf("mobile %v: %s is bound to %q", mobile, action, acc)
			}
		}
	}
}

// fakeDesktop is the global shortcuts of a Wayland desktop.
type fakeDesktop struct {
	mu    sync.Mutex // 重试 registers off the test's goroutine
	bound map[string]mygo.GlobalShortcutOptions
	fail  error
	asked []string // the accelerators registered, in order
}

func (d *fakeDesktop) RegisterWith(acc string, o mygo.GlobalShortcutOptions, _ func()) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail != nil {
		return d.fail
	}
	d.bound[acc] = o
	d.asked = append(d.asked, acc)
	return nil
}
func (d *fakeDesktop) Unregister(acc string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.bound, acc)
}
func (d *fakeDesktop) IsRegistered(acc string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.bound[acc]
	return ok
}

// wayland has the test on a Wayland desktop, and returns what starts a run of
// Lanflow there: the service process's shortcuts and a desktop of its own.
func wayland(t *testing.T, api app.API) func() (*Background, *fakeDesktop) {
	t.Helper()
	was, desktop, main := perm.Wayland, shortcutSystem, onMain
	perm.Wayland, onMain = func() bool { return true }, func(fn func()) { fn() }
	t.Cleanup(func() {
		perm.Wayland, shortcutSystem, onMain = was, desktop, main
		for _, action := range model.ShortcutActions {
			perm.ShortcutForgotten(action)
		}
	})
	return func() (*Background, *fakeDesktop) {
		d := &fakeDesktop{bound: map[string]mygo.GlobalShortcutOptions{}}
		shortcutSystem = d
		for _, action := range model.ShortcutActions {
			perm.ShortcutForgotten(action)
		}
		b := NewBackground(api, BackgroundOptions{})
		b.started = true
		return b, d
	}
}

func confirmed(t *testing.T, api app.API, action, acc string) {
	t.Helper()
	for range 500 {
		if api.UIState().ShortcutsConfirmed[action] == acc {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%s: confirmed %q, want %q", action, api.UIState().ShortcutsConfirmed[action], acc)
}

// On Wayland binding a shortcut has the desktop ask, which only a click may
// do (specs/permission-on-use): by itself Lanflow binds what the desktop
// confirmed before, and nothing else.
func TestWaylandShortcutsWaitForTheUser(t *testing.T) {
	const proxy, tun, other = "CmdOrCtrl+Shift+S", "CmdOrCtrl+Alt+T", "CmdOrCtrl+Alt+Y"
	api := fake.NewInstant()
	set := api.Settings()
	set.GlobalShortcut = proxy
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	start := wayland(t, api)

	b, d := start()
	b.keys.sync(api.Settings(), true)
	if len(d.asked) != 0 {
		t.Fatalf("never turned on: %q", d.asked)
	}
	// The user's click, which the desktop declines.
	if err := b.SetShortcut(model.ShortcutSystemProxy, proxy); err != nil {
		t.Fatal(err)
	}
	d.bound[proxy].OnKeys("")
	confirmed(t, api, model.ShortcutSystemProxy, "")

	b, d = start()
	b.keys.sync(api.Settings(), true)
	if err := api.SaveSettings(api.Settings().WithShortcut(model.ShortcutTUN, tun)); err != nil {
		t.Fatal(err)
	}
	b.keys.sync(api.Settings(), true) // as after a sync or an import
	if len(d.asked) != 0 {
		t.Fatalf("declined or new, bound by itself: %q", d.asked)
	}
	if err := b.SetShortcut(model.ShortcutTUN, tun); err != nil {
		t.Fatal(err)
	}
	d.bound[tun].OnKeys("Ctrl+Alt+T")
	confirmed(t, api, model.ShortcutTUN, tun)

	b, d = start()
	b.keys.sync(api.Settings(), true)
	if !slices.Equal(d.asked, []string{tun}) {
		t.Fatalf("the confirmed one: %q", d.asked)
	}
	// Changed behind the page: the old keys go, the new ones wait.
	if err := api.SaveSettings(api.Settings().WithShortcut(model.ShortcutTUN, other)); err != nil {
		t.Fatal(err)
	}
	b.keys.sync(api.Settings(), true)
	if len(d.bound) != 0 || len(d.asked) != 1 {
		t.Fatalf("after the change: bound %v, asked %q", d.bound, d.asked)
	}
}

// 重试 is over as soon as the system refuses the registration, or when there
// is nothing to ask about; a refusal stays to be said.
func TestWaylandShortcutRetryThatFails(t *testing.T) {
	api := fake.NewInstant()
	start := wayland(t, api)
	b, d := start()
	set := api.Settings()
	set.GlobalShortcut = "CmdOrCtrl+Shift+S"
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	d.fail = errors.New("no portal")
	if err := b.SetShortcut(model.ShortcutSystemProxy, set.GlobalShortcut); err == nil {
		t.Fatal("no error")
	}
	item := perm.System()[perm.Shortcuts]
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for range 2 {
		if st, err := item.Request(ctx); st != perm.Denied || err != nil || ctx.Err() != nil {
			t.Fatalf("Request = %s, %v, %v", st, err, ctx.Err())
		}
	}
	// The refusal stays said as the settings are followed, until the
	// shortcut is cleared.
	state := func() perm.State { return item.Query(ctx) }
	d.fail = errors.New("no portal")
	b.keys.sync(api.Settings(), true)
	if st := state(); st != perm.Denied {
		t.Fatalf("followed: %s", st)
	}
	if err := b.SetShortcut(model.ShortcutSystemProxy, ""); err != nil {
		t.Fatal(err)
	}
	if st := state(); st == perm.Denied {
		t.Fatal("cleared, still refused")
	}
	// Asked, it is over at the desktop's answer and not before.
	d.fail = nil
	answer := make(chan perm.State)
	go func() {
		st, _ := item.Request(ctx)
		answer <- st
	}()
	select {
	case st := <-answer:
		t.Fatalf("over before the desktop answered: %s", st)
	case <-time.After(100 * time.Millisecond):
	}
	d.mu.Lock()
	keys := d.bound[set.GlobalShortcut].OnKeys
	d.mu.Unlock()
	keys("Ctrl+Shift+S")
	if st := <-answer; st != perm.Allowed {
		t.Fatalf("answered: %s", st)
	}
	confirmed(t, api, model.ShortcutSystemProxy, set.GlobalShortcut)
	d.asked = nil
	set.GlobalShortcut = ""
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if item.Request(ctx); ctx.Err() != nil || len(d.asked) != 0 {
		t.Fatalf("nothing to ask: %v, asked %q", ctx.Err(), d.asked)
	}
}

type rechecked struct {
	app.API
	n int
}

func (a *rechecked) RecheckPermissions() { a.n++ }

// Clearing a declined shortcut has the service look again.
func TestWaylandShortcutClearedRechecks(t *testing.T) {
	api := &rechecked{API: fake.NewInstant()}
	b, _ := wayland(t, api)()
	if err := b.SetShortcut(model.ShortcutTUN, "CmdOrCtrl+Alt+T"); err != nil {
		t.Fatal(err)
	}
	if err := b.SetShortcut(model.ShortcutTUN, ""); err != nil {
		t.Fatal(err)
	}
	if api.n != 1 {
		t.Fatalf("rechecks %d", api.n)
	}
}

// keysOf is what the desktop calls about acc.
func (d *fakeDesktop) keysOf(t *testing.T, acc string) func(string) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	o, ok := d.bound[acc]
	if !ok {
		t.Fatalf("%s is not registered", acc)
	}
	return o.OnKeys
}

// The desktop answers about every shortcut at once. GNOME says of all that
// none are bound when a question about a new one is called off: those it had
// confirmed stay so. Taken back without a question, or with the new one
// bound, they do not.
func TestWaylandCalledOffKeepsConfirmed(t *testing.T) {
	const proxy, tun = "CmdOrCtrl+Shift+S", "CmdOrCtrl+Alt+T"
	for name, c := range map[string]struct {
		proxySays, tunSays string // "-" = says nothing (unchanged, KDE)
		keeps              bool
	}{
		"GNOME calls off": {"", "", true},
		"KDE calls off":   {"-", "", true},
		"new one bound":   {"", "Ctrl+Alt+T", false},
	} {
		t.Run(name, func(t *testing.T) {
			api := fake.NewInstant()
			set := api.Settings()
			set.GlobalShortcut = proxy
			if err := api.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			start := wayland(t, api)
			b, d := start()
			if err := b.SetShortcut(model.ShortcutSystemProxy, proxy); err != nil {
				t.Fatal(err)
			}
			d.keysOf(t, proxy)("Ctrl+Shift+S")
			confirmed(t, api, model.ShortcutSystemProxy, proxy)
			if err := b.SetShortcut(model.ShortcutTUN, tun); err != nil {
				t.Fatal(err)
			}
			if err := api.SaveSettings(api.Settings().WithShortcut(model.ShortcutTUN, tun)); err != nil {
				t.Fatal(err)
			}
			proxyKeys, tunKeys := d.keysOf(t, proxy), d.keysOf(t, tun)
			if c.proxySays != "-" {
				proxyKeys(c.proxySays)
			}
			tunKeys(c.tunSays)
			if c.tunSays != "" {
				confirmed(t, api, model.ShortcutTUN, tun)
				confirmed(t, api, model.ShortcutSystemProxy, "")
				return
			}
			for i := 0; d.IsRegistered(tun) && i < 500; i++ {
				time.Sleep(2 * time.Millisecond)
			}
			if d.IsRegistered(tun) || !d.IsRegistered(proxy) {
				t.Fatalf("registered: %v", d.asked)
			}
			if got := api.UIState().ShortcutsConfirmed[model.ShortcutSystemProxy]; got != proxy {
				t.Fatalf("confirmed before, now %q", got)
			}
			if st := perm.System()[perm.Shortcuts].Query(context.Background()); st != perm.Denied {
				t.Fatalf("the new one is not on: %s", st)
			}
			// With nothing new waiting it is the user taking it back.
			proxyKeys("")
			confirmed(t, api, model.ShortcutSystemProxy, "")
		})
	}
}

// A refused shortcut that an import or a sync clears, or that was never saved,
// is not refused any more.
func TestWaylandRefusedThenGone(t *testing.T) {
	const acc = "CmdOrCtrl+Shift+S"
	for name, saved := range map[string]bool{"cleared behind the page": true, "never saved": false} {
		t.Run(name, func(t *testing.T) {
			api := fake.NewInstant()
			set := api.Settings()
			set.GlobalShortcut = ""
			if saved {
				set.GlobalShortcut = acc
			}
			if err := api.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			b, d := wayland(t, api)()
			d.fail = errors.New("no portal")
			if err := b.SetShortcut(model.ShortcutSystemProxy, acc); err == nil {
				t.Fatal("no error")
			}
			if saved {
				set.GlobalShortcut = ""
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				b.keys.sync(api.Settings(), true)
			}
			if st := perm.System()[perm.Shortcuts].Query(context.Background()); st == perm.Denied {
				t.Fatal("still refused")
			}
		})
	}
}
