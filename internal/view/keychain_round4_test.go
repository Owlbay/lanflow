package view

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// lateStatus is the window's client: that TUN is being switched, as the service
// tried for the tray, stays in its cache until it hears that this has ended.
type lateStatus struct {
	tunNeedsKeychain
	mu  *sync.Mutex
	way *string
}

func (a lateStatus) Status() model.Status {
	st := a.Fake.Status()
	a.mu.Lock()
	defer a.mu.Unlock()
	if *a.way != "" {
		st.TUNChanging = *a.way
	}
	return st
}

// TestTUNAskedWithLateStatus: a window that comes up to ask about the keychain
// for the tray's switch of TUN asks, though all it knows is that the service is
// at it.
func TestTUNAskedWithLateStatus(t *testing.T) {
	way := "off"
	api := lateStatus{tunNeedsKeychain{fake.NewInstant()}, &sync.Mutex{}, &way}
	api.running(t)
	s := New(api, Options{Mac: true, Sync: true, Remote: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	tt.Frame()
	s.Open(OpenTUNOff)
	tt.Frame()
	api.mu.Lock()
	way = ""
	api.mu.Unlock()
	s.onChange(app.TopicStatus)
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return !api.Fake.Status().TUN })
}

// TestKeychainRefusedIsOver: what the user refused the keychain for is not done
// once they give it for something else.
func TestKeychainRefusedIsOver(t *testing.T) {
	for _, state := range []perm.State{perm.Denied, perm.Blocked} {
		t.Run(string(state), func(t *testing.T) { testKeychainRefusedIsOver(t, state) })
	}
}

func testKeychainRefusedIsOver(t *testing.T, state perm.State) {
	f, shut := fake.NewInstant(), true
	f.NeedKeychain(app.PermissionStatus{State: state})
	s := New(shutKeychain{tunNeedsKeychain{f}, &shut}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	live(tt)
	toFront(s, tt, true)
	s.Open(OpenProxy)
	if state == perm.Denied {
		waitText(t, tt, keychainQuestion)
		questionYes(t, tt)
		waitText(t, tt, "启动需要读取节点密码")
	}
	pass(tt, time.Second)
	tt.Frame()
	shut = false
	f.SetPermission(perm.Keychain, perm.Denied, false)
	s.Open(OpenConnect)
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return f.Status().Core == model.CoreRunning })
	for range 10 {
		tt.Frame()
	}
	if f.Status().SystemProxy {
		t.Error("the system proxy is on, for which the user had said no")
	}
}

// TestKeychainRefusedElsewhere: on a page without the connection card it is told
// there that the keychain was not opened, and what to do about it.
func TestKeychainRefusedElsewhere(t *testing.T) {
	for _, state := range []perm.State{perm.Denied, perm.Blocked} {
		f, shut := fake.NewInstant(), true
		f.NeedKeychain(app.PermissionStatus{State: state})
		s := New(shutKeychain{tunNeedsKeychain{f}, &shut}, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		s.navigate(env.Conns, "")
		pass(tt, time.Second)
		tt.Frame()
		click(t, tt, "启动内核")
		if state == perm.Denied {
			waitText(t, tt, keychainQuestion)
			questionYes(t, tt)
		}
		waitText(t, tt, "钥匙串没有授权")
		if !tt.HasText("重试") || tt.HasText("macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。") != (state == perm.Blocked) {
			t.Errorf("%s: %q", state, tt.Texts())
		}
	}
}

// TestKeychainStartCalledOffForAll: calling off the start that one yes to the
// keychain set off is for all that waited for it.
func TestKeychainStartCalledOffForAll(t *testing.T) {
	f := fake.NewInstant()
	f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	proxied := make(chan bool, 9)
	s := New(calledOff{tunNeedsKeychain{f}, proxied}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.Open(OpenConnect)
	waitText(t, tt, keychainQuestion)
	s.Open(OpenProxy)
	tt.Frame()
	tt.Frame()
	if len(s.confirms) != 1 {
		t.Fatalf("%d questions", len(s.confirms))
	}
	for len(proxied) > 0 {
		<-proxied // it found the keychain shut
	}
	questionYes(t, tt)
	for range 20 {
		tt.Frame()
	}
	if len(proxied) != 0 || f.Status().SystemProxy || f.Status().Core == model.CoreRunning {
		t.Errorf("done all the same: %+v", f.Status())
	}
	// None of them is left waiting.
	s.Open(OpenProxy)
	waitUntil(t, func() bool { tt.Frame(); return f.Status().SystemProxy })
}

// calledOff is a service whose StartCore the user calls off, which is no error.
type calledOff struct {
	tunNeedsKeychain
	proxied chan bool
}

func (a calledOff) StartCore() error {
	if err := a.Fake.StartCore(); err != nil {
		return err
	}
	return a.StopCore()
}

func (a calledOff) SetSystemProxy(on bool) error {
	a.proxied <- on
	return a.Fake.SetSystemProxy(on)
}

// tunCalledOff is calledOff for the core that TUN takes.
type tunCalledOff struct{ tunNeedsKeychain }

func (f tunCalledOff) SetTUN(on bool) error {
	if err := f.tunNeedsKeychain.SetTUN(on); err != nil {
		return err
	}
	return f.StopCore()
}

// TestTUNCalledOffNotSaid: TUN is not said to be on when the user called off the
// start of the core for it, also where the window asked about the keychain.
func TestTUNCalledOffNotSaid(t *testing.T) {
	f := fake.NewInstant()
	if err := errors.Join(f.InstallTUNHelper(), f.StartCore()); err != nil {
		t.Fatal(err)
	}
	f.SetPermission(perm.Keychain, perm.Denied, false)
	s := New(tunCalledOff{tunNeedsKeychain{f}}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	tt.Frame()
	s.setTUN(true)
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return f.Status().Core != model.CoreRunning })
	for range 5 {
		tt.Frame()
	}
	if tt.HasText("TUN 模式已开启") {
		t.Errorf("says it is on: %q", tt.Texts())
	}
}

// TestKeychainNoWindow: where no window comes up to ask about the keychain, what
// was clicked in the tray is told to have failed.
func TestKeychainNoWindow(t *testing.T) {
	title := map[string]string{"shortcut": "系统代理没有开启", "panel's proxy": "系统代理没有开启"} // else the core
	for name, do := range map[string]func(b *Background, p *trayPanel){
		"shortcut": func(b *Background, _ *trayPanel) { b.keys.run(model.ShortcutSystemProxy) },
		"menu":     func(b *Background, _ *trayPanel) { clickTrayItem(t, b.tray, "core") },
		"panel":    func(_ *Background, p *trayPanel) { p.startCore() },
		"panel's card": func(_ *Background, p *trayPanel) {
			tt := ui.NewTester(p.View, trayPanelWidth, trayPanelMaxH)
			tt.Frame()
			click(t, tt, "继续")
		},
		"panel's proxy": func(_ *Background, p *trayPanel) {
			p.runWithClear(systemProxyFailed(true), turnSystemProxy(p.h.hostAPI(), true, p.askWindow), "", nil)
		},
	} {
		for _, comes := range []bool{false, true} {
			x := newTrayAway(t, true)
			x.NeedKeychain(app.PermissionStatus{State: perm.Denied})
			opened := make(chan string, 9)
			x.b.o.StartWindow = func(arg string) error {
				opened <- arg
				if comes {
					return nil
				}
				return errors.New("no such file")
			}
			x.b.o.ShowWindow = func(arg string) { _ = x.b.o.StartWindow(arg) } // as main_split.go
			do(x.b, newTrayPanel(x.b.tray, x.b))
			select {
			case <-opened:
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: no window", name)
			}
			if comes {
				time.Sleep(20 * time.Millisecond)
			} else {
				waitUntil(t, func() bool { return len(x.Messages().Recent) > 0 })
			}
			x.pump()
			want := []string{cmp.Or(title[name], "内核没有启动") + "|钥匙串没有授权"}
			if comes {
				want = nil
			}
			if got := x.system.told(); !slices.Equal(got, want) {
				t.Errorf("%s, a window %v: told %q", name, comes, got)
			}
		}
	}
}
