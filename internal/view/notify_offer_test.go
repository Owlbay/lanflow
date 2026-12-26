package view

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// offerNotifications has 概览 offer the notifications of the system.
func offerNotifications(_ *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	api.SetPermission(perm.Notifications, perm.NotAsked, false)
	tt.Frame()
}

// refuseNotifications has the user say no to the system.
func refuseNotifications(_ *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	api.SetPermission(perm.Notifications, perm.Blocked, false)
	tt.Frame()
}

// closeChannels has two kinds of notifications turned off in Android's settings.
func closeChannels(_ *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	api.SetPermission(perm.Notifications, perm.Allowed, false)
	api.SetAndroidChannels(model.AndroidChannels{SubsOff: true, StatusOff: true})
	tt.Frame()
}

// connWindow is a window over a system that asks about notifications.
type connWindow struct {
	*connPerms
	s  *Shell
	tt *ui.Tester
}

// connPerms can be connected or not.
type connPerms struct {
	*envtest.Perms
	core model.CoreState
}

func (a *connPerms) Status() model.Status {
	st := a.Perms.Status()
	st.Core, st.SystemProxy, st.TUN = a.core, true, false
	return st
}

// TestNotifyOffer: once the user is connected 概览 offers the notifications of
// the system. Nothing but its button has the system ask; once it is closed it
// does not come back, in the next run neither, and no other page asks instead.
func TestNotifyOffer(t *testing.T) {
	desk := Options{Mac: true}
	for _, form := range []struct {
		name   string
		opts   Options
		w, h   int
		look   mobile.Look
		button string
		detail string
	}{
		{"desktop", desk, DefaultWidth, DefaultHeight, mobile.Automatic, "开启", "不开启时，只在应用内显示"},
		{"tablet", Options{Mobile: true}, 1180, 820, mobile.Cupertino, "开启", "不开启时，只在应用内显示"},
		{"iphone", Options{Mobile: true}, 390, 844, mobile.Cupertino, "开启通知", "不开启时，只在应用内显示"},
		{"android", Options{Mobile: true}, 390, 844, mobile.Material, "开启通知", "也会在通知栏显示连接状态和停止按钮"},
	} {
		t.Run(form.name, func(t *testing.T) {
			t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
			mobile.SetLook(form.look)
			const title = "断线时通知你"
			f := fake.NewInstant()
			f.SetPermission(perm.Notifications, perm.NotAsked, false)
			open := func(core model.CoreState) *connWindow {
				w := &connWindow{connPerms: &connPerms{Perms: envtest.PermsOver(f), core: core}}
				opts := form.opts
				opts.Sync = true
				w.s = New(w.connPerms, opts)
				t.Cleanup(w.s.Close)
				w.tt = newSketchTester(t, w.s.View, form.w, form.h)
				w.settle()
				return w
			}
			w := open(model.CoreStopped)
			if w.tt.HasText(title) {
				t.Fatal("offered before the first connection")
			}
			w.set(model.CoreRunning)
			if !w.tt.HasText(title) || !w.tt.HasText(form.detail) || !w.tt.HasText(form.button) {
				t.Fatalf("not offered: %q", w.tt.Texts())
			}
			w.set(model.CoreStopped)
			if !w.tt.HasText(title) {
				t.Fatal("gone with the connection")
			}
			if got := w.asked(); len(got) != 0 {
				t.Fatalf("asked for %q before a click", got)
			}

			// Off before, by a click on one switch of 常规 at a time without the
			// permission: this turns on all there are here.
			was := f.Settings()
			set := was
			set.Notify = model.NotifySettings{ConnOff: true, SubsOff: true, AgentOff: true}
			if err := f.UpdateSettings(was, set); err != nil {
				t.Fatal(err)
			}
			click(t, w.tt, form.button)
			for _, c := range w.s.env.NotifyCategories() {
				if !app.NotifyOn(f.Settings(), c) {
					t.Errorf("%s is off", c)
				}
			}
			if got := w.asked(); !slices.Equal(got, []string{"request notifications"}) {
				t.Fatalf("the button asked for %q", got)
			}
			w.settle()
			if w.tt.HasText(title) {
				t.Fatal("still offered once allowed")
			}
			f.SetPermission(perm.Notifications, perm.NotAsked, false)
			w.SetWaiting(perm.Notifications, true) // the button calls it off
			w.settle()
			if !w.tt.HasText("等待系统授权…") {
				t.Fatalf("does not say that it waits: %q", w.tt.Texts())
			}
			w.press(t, form.button)
			if got := w.asked(); !slices.Equal(got, []string{"cancel notifications"}) {
				t.Fatalf("the button asked for %q while waiting", got)
			}
			w.SetWaiting(perm.Notifications, false)
			w.settle()

			// Refused, for now or for good, or nothing to ask.
			for _, st := range []perm.State{perm.Denied, perm.Blocked, perm.Allowed, perm.Unknown, perm.Unsupported, perm.NotNeeded} {
				f.SetPermission(perm.Notifications, st, false)
				w.settle()
				if w.tt.HasText(title) {
					t.Errorf("offered at %s", st)
				}
			}
			f.SetPermission(perm.Notifications, perm.NotAsked, false)
			w.settle()

			w.press(t, "不再显示")
			w.settle()
			if w.tt.HasText(title) {
				t.Fatal("still there once closed")
			}
			for end := time.Now().Add(10 * time.Second); !f.UIState().NotificationOfferClosed; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("not remembered")
				}
			}
			w.set(model.CoreStopped)
			w.set(model.CoreRunning)
			if w.tt.HasText(title) {
				t.Fatal("back with the next connection")
			}

			next := open(model.CoreRunning)
			for _, page := range slices.Concat([]env.Page{env.Settings, env.Capture}, phonePages) {
				next.s.navigate(page, "")
				next.settle()
				if next.tt.HasText(title) {
					t.Errorf("offered on %s in the next run", page)
				}
			}
			for _, x := range []*connWindow{w, next} {
				if got := x.asked(); len(got) != 0 {
					t.Errorf("asked for %q once closed", got)
				}
			}
		})
	}
}

// asked are the calls so far but the looks, which show nothing.
func (w *connWindow) asked() []string {
	return slices.DeleteFunc(w.Calls(), func(c string) bool { return c == "recheck" })
}

func (w *connWindow) settle() {
	for range 3 {
		pass(w.tt, time.Second)
		w.tt.Frame()
	}
}

func (w *connWindow) set(core model.CoreState) {
	w.core = core
	w.settle()
}

// press clicks the button called name, a drawn one too.
func (w *connWindow) press(t *testing.T, name string) {
	t.Helper()
	for _, a := range w.tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name {
			w.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			w.tt.Frame()
			return
		}
	}
	t.Fatalf("no button %q", name)
}

// unsaved is a connPerms on a disk that takes nothing.
type unsaved struct{ *connPerms }

func (unsaved) UpdateUIState(func(*model.UIState)) error { return errors.New("disk full") }
func (unsaved) SaveUIState(model.UIState) error          { return errors.New("disk full") }

// TestNotifyOfferIsEverySwitch: its button is a click on each switch of 常规,
// which 重试 there is about once the system says no.
func TestNotifyOfferIsEverySwitch(t *testing.T) {
	f := fake.NewInstant()
	f.SetPermission(perm.Notifications, perm.NotAsked, false)
	w := &connWindow{connPerms: &connPerms{Perms: envtest.PermsOver(f), core: model.CoreRunning}}
	w.Answer = func(id app.Permission, _ app.PermissionOp) error {
		f.SetPermission(id, perm.Denied, false)
		return &app.AuthError{Permission: id, State: perm.Denied}
	}
	w.s = New(w.connPerms, Options{Mac: true, Sync: true})
	t.Cleanup(w.s.Close)
	w.tt = newSketchTester(t, w.s.View, DefaultWidth, DefaultHeight)
	w.settle()
	click(t, w.tt, "开启")
	w.settle()
	if got, want := w.s.env.NotifyAsked(), w.s.env.NotifyCategories(); !slices.Equal(got, want) {
		t.Errorf("asked about %q, want %q", got, want)
	}
}

// TestNotifyOfferClosedUnsaved: the line goes with the click, whatever becomes
// of saving that.
func TestNotifyOfferClosedUnsaved(t *testing.T) {
	f := fake.NewInstant()
	f.SetPermission(perm.Notifications, perm.NotAsked, false)
	w := &connWindow{connPerms: &connPerms{Perms: envtest.PermsOver(f), core: model.CoreRunning}}
	w.s = New(unsaved{w.connPerms}, Options{Mac: true, Sync: true})
	t.Cleanup(w.s.Close)
	w.tt = newSketchTester(t, w.s.View, DefaultWidth, DefaultHeight)
	w.settle()
	w.press(t, "不再显示")
	w.settle()
	if w.tt.HasText("断线时通知你") {
		t.Error("still there")
	}
}
