package view

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/subs"
)

const keychainQuestion = "需要访问钥匙串"

// questionYes clicks the button of the question that is up, over a card with
// one of the same name.
func questionYes(t *testing.T, tt *ui.Tester) {
	t.Helper()
	pass(tt, time.Second) // it is in place
	tt.Frame()
	var yes ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "继续" {
			yes = a.Bounds
		}
	}
	tt.ClickAt(yes.X+yes.W/2, yes.Y+yes.H/2)
}

// tunNeedsKeychain is a core that runs, and that TUN restarts.
type tunNeedsKeychain struct{ *fake.Fake }

func (f tunNeedsKeychain) lacks() error {
	for _, st := range f.Permissions() {
		if st.ID == perm.Keychain && !st.State.Given() {
			return &app.AuthError{Permission: perm.Keychain, State: st.State}
		}
	}
	return nil
}

func (f tunNeedsKeychain) SetTUN(on bool) error {
	if err := f.lacks(); err != nil {
		return err
	}
	return f.Fake.SetTUN(on)
}

func (f tunNeedsKeychain) UseSubscription(id string) error {
	if err := f.lacks(); err != nil {
		return err
	}
	return f.Fake.UseSubscription(id)
}

func (f tunNeedsKeychain) SetCapture(on bool) error {
	if err := f.lacks(); err != nil {
		return err
	}
	return f.Fake.SetCapture(on)
}

// running has the core run with TUN, and the keychain shut since.
func (f tunNeedsKeychain) running(t *testing.T) {
	t.Helper()
	if err := errors.Join(f.InstallTUNHelper(), f.StartCore(), f.Fake.SetTUN(true)); err != nil || !f.Status().TUN {
		t.Fatal(err, f.Status())
	}
	f.SetPermission(perm.Keychain, perm.Denied, false)
}

// TestTrayAsksInWindow: what the menu and the shortcuts start and the keychain
// holds back, the window is opened for; nothing failed.
func TestTrayAsksInWindow(t *testing.T) {
	click := func(id string, on bool) func(b *Background, api app.API) {
		return func(b *Background, api app.API) {
			for _, it := range (&tray{h: b}).build(api.Status(), api.Proxies(), nil, model.ProxyGroup{}, false, "", nil).Items() {
				if it.ID == id {
					it.Checked = on
					it.Click(it, nil)
				}
			}
		}
	}
	press := func(action string) func(b *Background, api app.API) {
		return func(b *Background, _ app.API) { (&keys{h: b}).run(action) }
	}
	for _, tc := range []struct {
		name  string
		tun   bool // is on, and the core runs
		do    func(b *Background, api app.API)
		opens string
	}{
		{"menu, core", false, click("core", true), OpenConnect},
		{"menu, system proxy", false, click("sysproxy", true), OpenProxy},
		{"shortcut, system proxy", false, press(model.ShortcutSystemProxy), OpenProxy},
		{"menu, TUN on", false, click("tun", true), OpenTUN},
		{"menu, TUN off", true, click("tun", false), OpenTUNOff},
		{"shortcut, TUN off", true, press(model.ShortcutTUN), OpenTUNOff},
		{"menu, decryption off", true, func(b *Background, _ app.API) { it := (&tray{h: b}).captureItem(); it.Click(it, nil) }, OpenCaptureOff},
		{"menu, subscription", true, func(b *Background, api app.API) { (&tray{h: b}).subItems(api.Subscriptions())[2].Click(nil, nil) }, OpenUse + "s3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.NewInstant()
			api := tunNeedsKeychain{f}
			if tc.tun {
				api.running(t)
			} else {
				f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
			}
			opened := make(chan string, 4)
			b := NewBackground(api, BackgroundOptions{Mac: true, ShowWindow: func(arg string) { opened <- arg }})
			system := spySystem(b.sys)
			tc.do(b, api)
			select {
			case arg := <-opened:
				if arg != tc.opens {
					t.Errorf("opened for %q, want %q", arg, tc.opens)
				}
			case <-time.After(5 * time.Second):
				t.Error("no window")
			}
			time.Sleep(20 * time.Millisecond) // the job's end
			if told := system.told(); len(told) != 0 || len(opened) != 0 {
				t.Errorf("told %+v, %d more windows", told, len(opened))
			}
		})
	}
}

// TestOpenAsks: the window asks, and does what was clicked.
func TestOpenAsks(t *testing.T) {
	for arg, done := range map[string]func(st model.Status) bool{
		OpenProxy:      func(st model.Status) bool { return st.Core == model.CoreRunning && st.SystemProxy },
		OpenTUNOff:     func(st model.Status) bool { return st.Core == model.CoreRunning && !st.TUN },
		OpenUse + "s3": func(st model.Status) bool { return st.CurrentSubscription == "s3" },
	} {
		t.Run(arg, func(t *testing.T) {
			f := fake.NewInstant()
			api := tunNeedsKeychain{f}
			if arg != OpenProxy {
				api.running(t)
			} else {
				f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
			}
			s := New(api, Options{Mac: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
			s.Open(arg)
			waitText(t, tt, keychainQuestion)
			if done(f.Status()) {
				t.Fatalf("done already: %+v", f.Status())
			}
			questionYes(t, tt)
			waitUntil(t, func() bool { tt.Frame(); return done(f.Status()) })
			if tt.HasText(keychainQuestion) {
				t.Error("asked again")
			}
		})
	}
}

// TestSearchAsks: so do the commands of ⌘K.
func TestSearchAsks(t *testing.T) {
	for _, title := range []string{"启动内核", "开关系统代理"} {
		t.Run(title, func(t *testing.T) {
			api, s, tt := newTest(t)
			api.NeedKeychain(app.PermissionStatus{State: perm.Denied})
			i := slices.IndexFunc(s.palItems(ui.Services{}), func(it palItem) bool { return it.title == title })
			if i < 0 {
				t.Fatal("no such command")
			}
			s.palItems(ui.Services{})[i].run()
			waitText(t, tt, keychainQuestion)
			questionYes(t, tt)
			waitUntil(t, func() bool { tt.Frame(); return api.Status().Core == model.CoreRunning })
			if api.Status().SystemProxy != (title != "启动内核") {
				t.Errorf("%+v", api.Status())
			}
		})
	}
}

// recoveryNeedsKeychain keeps the question open while the core cannot start.
type recoveryNeedsKeychain struct {
	*fake.Fake
	no *bool // the user's answer to the system
}

func (f recoveryNeedsKeychain) RequestPermissions(ids []app.Permission) error {
	if *f.no {
		return &app.AuthError{Permission: ids[0], State: perm.Denied}
	}
	return f.Fake.RequestPermissions(ids)
}

func (f recoveryNeedsKeychain) ResolveRecovery(restore bool) error {
	if !restore {
		if err := f.StartCore(); err != nil {
			return err
		}
	}
	return f.Fake.ResolveRecovery(restore)
}

// TestRecoveryAsks: keeping the system proxy on takes the core, which takes the
// keychain. The dialog makes way for that question, and is back without a yes:
// the proxy points at nothing still.
func TestRecoveryAsks(t *testing.T) {
	f := fake.NewInstant()
	f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	no := true
	s := New(recoveryNeedsKeychain{f, &no}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	f.SetPendingRecovery(true)
	tt.Frame()
	const keep = "保持开启并启动内核"
	ask := func() {
		t.Helper()
		answer(t, tt, keep)
		waitText(t, tt, keychainQuestion)
		pass(tt, time.Second)
		if tt.HasText(keep) || !f.Status().PendingRecovery {
			t.Fatalf("%q", tt.Texts())
		}
	}
	ask()
	tt.Key(0, ui.KeyEscape)
	waitText(t, tt, keep)
	pass(tt, time.Second)
	if tt.HasText(keychainQuestion) {
		t.Fatalf("%q", tt.Texts())
	}

	ask()
	questionYes(t, tt) // and the system is told no
	waitText(t, tt, keep)
	if f.Status().Core != model.CoreStopped || !f.Status().PendingRecovery {
		t.Fatalf("%+v", f.Status())
	}
	pass(tt, time.Second)

	no = false
	ask()
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return f.Status().Core == model.CoreRunning && !f.Status().PendingRecovery })
	pass(tt, time.Second)
	if tt.HasText(keep) || s.recoveryBusy {
		t.Errorf("%q", tt.Texts())
	}
}

// TestFirstImportAsks: the first subscription is in, and its core waits: that is
// no failed start, and the user is asked.
func TestFirstImportAsks(t *testing.T) {
	api, s, tt := newTest(t)
	api.ClearSubscriptions()
	api.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	path := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(path, []byte("proxies: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := subs.ImportFile(s.env, path, true)
	if err != nil || r.Started || r.StartErr != nil {
		t.Fatalf("%+v, %v", r, err)
	}
	subs.ToastFile(s.env, path, r, err, false)
	waitText(t, tt, keychainQuestion)
	if !tt.HasText("已导入 a.yaml") {
		t.Errorf("%q", tt.Texts())
	}
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return api.Status().Core == model.CoreRunning })
}
