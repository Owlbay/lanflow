package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// helperThenKeychain is a core that TUN restarts, and that lacks both.
type helperThenKeychain struct{ *trayAPI }

func (a helperThenKeychain) SetTUN(bool) error {
	for _, id := range []app.Permission{perm.Helper, perm.Keychain} {
		for _, st := range a.Permissions() {
			if st.ID == id && !st.State.Given() {
				return &app.AuthError{Permission: id, State: st.State}
			}
		}
	}
	return nil
}

// TestTrayNoteKeychain: the button of the line under TUN, in the panel, is as
// its switch: the window asks about the keychain, to turn TUN on, also when TUN
// was turned off there before. And the window asks about the helper once the
// panel is gone.
func TestTrayNoteKeychain(t *testing.T) {
	setup := func(t *testing.T) (*trayAPI, *panelTestHost, *trayWork, *trayPanel) {
		a := newTrayAPI(t)
		a.SetPermission(perm.Helper, perm.NotAsked, true)
		a.SetPermission(perm.Keychain, perm.Denied, false)
		h := &panelTestHost{api: helperThenKeychain{a}, macOS: true}
		w, p := newTrayWork(panelHostAdapter{h}), &trayPanel{}
		w.shows(p)
		return a, h, w, p
	}
	for _, tc := range []struct {
		name           string
		offFirst, shut bool // TUN was turned off there; the password box has the panel close
	}{{"button", false, false}, {"after off", true, false}, {"panel closed by the password box", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			a, h, w, p := setup(t)
			if tc.offFirst {
				a.SetPermission(perm.Helper, perm.Allowed, false)
				w.turnTUN(false)
				waitUntil(t, func() bool { w.drain(); return len(h.opened) > 0 })
				if !slices.Equal(h.opened, []string{OpenTUNOff}) {
					t.Fatalf("opened %q", h.opened)
				}
				h.opened = nil
				a.SetPermission(perm.Helper, perm.NotAsked, true)
			}
			n := w.e.TUNNote("", w.tunDone(true))
			if n.OnTap == nil {
				t.Fatalf("no button: %+v", n)
			}
			n.OnTap()
			waitUntil(t, func() bool { w.drain(); return p.tunAsk != nil })
			yes := p.tunAsk.onOK
			p.tunAsk = nil
			if tc.shut {
				w.shows(nil)
			}
			yes()
			waitUntil(t, func() bool { w.drain(); return p.tunAsk != nil || len(h.opened) > 0 })
			if p.tunAsk != nil || !slices.Equal(h.opened, []string{OpenTUN}) || len(h.failed) != 0 {
				t.Errorf("asked in the panel %v, opened %q, failed %q", p.tunAsk != nil, h.opened, h.failed)
			}
		})
	}
	t.Run("panel closed before the question", func(t *testing.T) {
		_, h, w, _ := setup(t)
		w.e.TUNNote("", w.tunDone(true)).OnTap()
		w.shows(nil)
		waitUntil(t, func() bool { w.drain(); return len(h.opened) > 0 })
		if !slices.Equal(h.opened, []string{OpenTUN}) {
			t.Errorf("opened %q", h.opened)
		}
	})
}

// countStarts counts how often the core is told to start.
type countStarts struct {
	recoveryNeedsKeychain
	n *int
}

func (c countStarts) StartCore() error { *c.n++; return c.recoveryNeedsKeychain.StartCore() }

// TestOneKeychainQuestion: whatever else needs the keychain while the question
// is up goes with it. One yes does all, and the core is started once.
func TestOneKeychainQuestion(t *testing.T) {
	f := fake.NewInstant()
	f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	no, n := false, 0
	s := New(countStarts{recoveryNeedsKeychain{f, &no}, &n}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	f.SetPendingRecovery(true)
	tt.Frame()
	answer(t, tt, "保持开启并启动内核")
	waitText(t, tt, keychainQuestion)
	s.Open(OpenConnect)
	s.Open(OpenProxy)
	tt.Frame()
	tt.Frame()
	if len(s.confirms) != 1 {
		t.Fatalf("%d questions", len(s.confirms))
	}
	asked := n // StartCore finds the keychain shut
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return f.Status().Core == model.CoreRunning && f.Status().SystemProxy })
	pass(tt, time.Second)
	for range 5 {
		tt.Frame()
	}
	if tt.HasText(keychainQuestion) || len(s.confirms) != 0 || f.Status().PendingRecovery {
		t.Errorf("asked again: %q", tt.Texts())
	}
	if n != asked { // ResolveRecovery's goes to the fake's by itself
		t.Errorf("the running core was started %d times more", n-asked)
	}
}

// TestKeychainQuestionCalledOff: what waited for a question that the user
// closed is not done upon the yes to a later one.
func TestKeychainQuestionCalledOff(t *testing.T) {
	f := fake.NewInstant()
	f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	s := New(f, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.Open(OpenProxy)
	waitText(t, tt, keychainQuestion)
	pass(tt, time.Second)
	tt.Key(0, ui.KeyEscape)
	waitUntil(t, func() bool { pass(tt, 100*time.Millisecond); tt.Frame(); return !tt.HasText(keychainQuestion) })
	s.Open(OpenConnect)
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return f.Status().Core == model.CoreRunning })
	for range 5 {
		tt.Frame()
	}
	if f.Status().SystemProxy {
		t.Error("the system proxy is on, which was called off")
	}
}

// shutKeychain is a system that says no as long as it is shut.
type shutKeychain struct {
	tunNeedsKeychain
	shut *bool
}

func (a shutKeychain) RequestPermissions(ids []app.Permission) error {
	if *a.shut {
		return &app.AuthError{Permission: ids[0], State: perm.Denied}
	}
	return a.Fake.RequestPermissions(ids)
}

func (a shutKeychain) RestartCore() error {
	for _, st := range a.Permissions() {
		if st.ID == perm.Keychain && !st.State.Given() {
			return &app.AuthError{Permission: perm.Keychain, State: st.State}
		}
	}
	return a.Fake.RestartCore()
}

// TestKeychainRefusedWhileRunning: the connection card says nothing of the
// keychain while the core runs, so that is told where the user is, with a
// button to do it again.
func TestKeychainRefusedWhileRunning(t *testing.T) {
	const refused, blocked = "钥匙串没有授权", "macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。"
	for _, tc := range []struct {
		name string
		do   func(e *env.Env)
		done func(st model.Status) bool
	}{
		{"TUN off", func(e *env.Env) { env.SetTUN(e, false, nil) }, func(st model.Status) bool { return !st.TUN }},
		{"TUN off, on a page", func(e *env.Env) { env.SetTUN(e, false, func(error) {}) }, func(st model.Status) bool { return !st.TUN }},
		{"restart", func(e *env.Env) { e.Run(e.RestartCore, "") }, nil},
	} {
		for _, state := range []perm.State{perm.Denied, perm.Blocked} {
			t.Run(tc.name+", "+string(state), func(t *testing.T) {
				f, shut := fake.NewInstant(), true
				api := shutKeychain{tunNeedsKeychain{f}, &shut}
				api.running(t)
				f.SetPermission(perm.Keychain, state, false)
				s := New(api, Options{Mac: true, Sync: true})
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
				tt.Frame()
				if tt.HasText(refused) {
					t.Fatalf("%q", tt.Texts())
				}
				tc.do(s.env)
				if state == perm.Denied {
					waitText(t, tt, keychainQuestion)
					questionYes(t, tt)
				}
				waitText(t, tt, refused)
				if tt.HasText(blocked) != (state == perm.Blocked) || !tt.HasText("重试") || !f.Status().TUN {
					t.Fatalf("%q, %+v", tt.Texts(), f.Status())
				}
				if tc.done == nil {
					return
				}
				shut = false
				f.SetPermission(perm.Keychain, perm.Denied, false)
				pass(tt, time.Second)
				click(t, tt, "重试")
				waitText(t, tt, keychainQuestion)
				questionYes(t, tt)
				waitUntil(t, func() bool { tt.Frame(); return tc.done(f.Status()) })
			})
		}
	}
}

// TestKeychainRefusedOnCard: with the core stopped the card says it, once.
func TestKeychainRefusedOnCard(t *testing.T) {
	f, shut := fake.NewInstant(), true
	f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	s := New(shutKeychain{tunNeedsKeychain{f}, &shut}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.Open(OpenConnect)
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitText(t, tt, "启动需要读取节点密码")
	pass(tt, time.Second)
	tt.Frame()
	if tt.HasText("钥匙串没有授权") {
		t.Errorf("%q", tt.Texts())
	}
}
