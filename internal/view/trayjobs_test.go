package view

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// trayAway is the service process without a window: what is told, beside the icon
// or by the system, on macOS or elsewhere.
type trayAway struct {
	*fake.Fake
	b      *Background
	system *sysSpy

	mu     sync.Mutex
	beside []string
}

func newTrayAway(t *testing.T, mac bool) *trayAway {
	t.Helper()
	x := &trayAway{Fake: fake.NewInstant()}
	x.SetPermission(perm.Notifications, perm.Allowed, false)
	x.b = NewBackground(x.Fake, BackgroundOptions{Mac: mac, ShowWindow: func(arg string) { t.Errorf("opened the window for %q", arg) }})
	x.system = spySystem(x.b.sys)
	x.b.tray = &tray{h: x.b, say: x.b.sys.direct, later: func(time.Duration, func()) {}, setText: func(s string) {
		x.mu.Lock()
		defer x.mu.Unlock()
		x.beside = append(x.beside, s)
	}}
	return x
}

// pump hands the service's notices on, as main_split does.
func (x *trayAway) pump() {
	for _, n := range x.TakeNotices() {
		x.b.SystemNotice(n)
	}
}

func (x *trayAway) flashed() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.Clone(x.beside)
}

// clickTrayItem clicks the checkbox id of tr's menu, as it is opened now.
func clickTrayItem(t *testing.T, tr *tray, id string) {
	t.Helper()
	tr.refreshMenu(false)
	tr.mu.Lock()
	items := tr.menu.Items()
	tr.mu.Unlock()
	for _, it := range items {
		if it.ID == id {
			it.SetChecked(!it.IsChecked()) // MyGo does, before Click
			it.Click(it, nil)
			return
		}
	}
	t.Fatalf("no %s in the menu", id)
}

func failing(msg string) func() error { return func() error { return errors.New(msg) } }
func working() error                  { return nil }

// TestTrayFailsAgain: what the user just did and failed is told each time, with
// a sound, however often it failed the same way, and stands in the place of what
// went well before.
func TestTrayFailsAgain(t *testing.T) {
	for _, between := range []bool{true, false} {
		for _, mac := range []bool{true, false} {
			x := newTrayAway(t, mac)
			for i := 1; i <= 3; i++ {
				x.b.jobs.run("端口被占用", failing("exit status 1"), "系统代理已开启")
				x.pump()
				told := slices.DeleteFunc(x.system.told(), func(s string) bool { return !strings.Contains(s, "端口被占用") })
				if len(told) != i {
					t.Errorf("mac %v, works between %v: the %d. failure: told %q", mac, between, i, told)
				}
				if last := x.system.notes[len(x.system.notes)-1]; last.Title != "端口被占用" || last.Silent {
					t.Errorf("mac %v, works between %v: the last one failed, and the system shows %+v", mac, between, last)
				}
				if between {
					x.b.jobs.run("没有完成", working, "系统代理已开启")
					x.pump()
				}
				x.b.sys.now = func() time.Time { return time.Now().Add(time.Duration(i) * 24 * time.Hour) }
			}
		}
	}
}

// TestTrayFailureTakenBack: something that goes well after a failure takes that
// back, from the system and from the window, where 重试 would undo what the user
// did since. One that began before it does not.
func TestTrayFailureTakenBack(t *testing.T) {
	for _, mac := range []bool{true, false} {
		x := newTrayAway(t, mac)
		tries := 0
		global := func() error {
			if tries++; tries == 1 {
				return errors.New("exit status 1")
			}
			return x.SetMode(model.ModeGlobal)
		}
		x.b.jobs.run("切换模式失败", global, "已切换到全局模式")
		x.pump()
		if !slices.Equal(x.system.told(), []string{"切换模式失败"}) {
			t.Fatalf("told %q", x.system.told())
		}
		x.b.jobs.run("没有完成", func() error { return x.SetMode(model.ModeRule) }, "已切换到规则模式")
		window := x.TakeNotices()
		for _, n := range window {
			x.b.SystemNotice(n)
		}
		if len(window) != 1 || !window[0].Resolved || window[0].Event != app.EvTrayFailed || window[0].Title != "切换模式失败" {
			t.Fatalf("mac %v: the window hears of %+v", mac, window)
		}
		if mac && !slices.Equal(x.system.taken(), []string{"tray"}) {
			t.Errorf("the system took away %q", x.system.taken())
		}
		if !mac { // its place has what went well, which is not to go with it
			if last := x.system.told(); last[len(last)-1] != "已切换到规则模式" || len(x.system.taken()) != 0 {
				t.Errorf("the system shows %q, took away %q", last, x.system.taken())
			}
		}
		if err := x.b.RetryTray(); err == nil || err.Error() != "没有可以重试的操作" {
			t.Errorf("重试: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
		if tries != 1 || x.Status().Mode != model.ModeRule {
			t.Errorf("done again %d times: mode %v", tries-1, x.Status().Mode)
		}

		// A slow one that began first says nothing of what failed meanwhile.
		x.b.jobs.run("没有完成", func() error { x.b.jobs.run("端口被占用", failing("exit status 1"), ""); return nil }, "测速完成")
		if err := x.b.RetryTray(); err != nil {
			t.Errorf("重试 of what failed last: %v", err)
		}
	}
}

// TestTrayFailureTakenBackInWindow: the card of the failure goes too, and one
// that was waiting for the window does not come up.
func TestTrayFailureTakenBackInWindow(t *testing.T) {
	_, s, tt := newSketch(t)
	spySystem(s.sys)
	live(tt)
	toFront(s, tt, true)
	s.runJob("端口被占用", failing("exit status 1"), "好了")
	after(tt, time.Second)
	if !slices.Contains(popped(s), "端口被占用") {
		t.Fatalf("cards %q", popped(s))
	}
	s.runJob("没有完成", working, "好了")
	after(tt, time.Second)
	if slices.Contains(popped(s), "端口被占用") {
		t.Errorf("still there: %q", popped(s))
	}
	toFront(s, tt, false)
	s.runJob("端口被占用", failing("exit status 1"), "好了")
	s.runJob("没有完成", working, "好了")
	toFront(s, tt, true)
	if slices.Contains(popped(s), "端口被占用") {
		t.Errorf("comes up with the window: %q", popped(s))
	}
}

// TestTrayStartCalledOff: a start that the user called off is not said to have
// gone well, whatever began it.
func TestTrayStartCalledOff(t *testing.T) {
	for name, begin := range map[string]func(x *trayAway){
		"system proxy by its shortcut": func(x *trayAway) { x.b.keys.run(model.ShortcutSystemProxy) },
		"system proxy in the menu":     func(x *trayAway) { clickTrayItem(t, x.b.tray, "sysproxy") },
		"core in the menu":             func(x *trayAway) { clickTrayItem(t, x.b.tray, "core") },
		"core in the panel":            func(x *trayAway) { newTrayPanel(x.b.tray, x.b).startCore() },
	} {
		for _, off := range []bool{true, false} {
			x := newTrayAway(t, true)
			if err := x.StopCore(); err != nil {
				t.Fatal(err)
			}
			if off {
				x.Delay = 5 * time.Second
			}
			ended := make(chan struct{}, 9)
			x.b.jobs.front = func() bool { ended <- struct{}{}; return false } // asked once a job is done
			begin(x)
			if off {
				waitUntil(t, func() bool { return x.Status().Core == model.CoreStarting })
				if err := x.CancelStart(); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-ended:
			case <-time.After(10 * time.Second):
				t.Fatalf("%s, called off %v: nobody is to be told", name, off)
			}
			if !off {
				waitUntil(t, func() bool { return len(x.flashed()) == 1 })
				continue
			}
			time.Sleep(20 * time.Millisecond)
			x.pump()
			if got := x.flashed(); len(got) != 0 || len(x.system.told()) != 0 || len(x.Messages().Recent) != 0 {
				t.Errorf("%s, called off: beside the icon %q, the system told %q", name, got, x.system.told())
			}
		}
	}
}

// TestTrayInvalidSub: a subscription that does not work, chosen in the menu
// without a window, is told by the system, as its own notice is for the window.
// In front the notice is all there is, as where the system tells it.
func TestTrayInvalidSub(t *testing.T) {
	for _, front := range []bool{false, true} {
		x := newTrayAway(t, true)
		x.b.SetFront(front)
		x.b.jobs.run("没有完成", func() error { return x.UseSubscription("s2") }, "已切换到 备用机场")
		x.pump()
		if got, want := len(x.system.told()), map[bool]int{false: 1, true: 0}[front]; got != want || len(x.flashed()) != 0 {
			t.Errorf("in front %v: the system told %q, beside the icon %q", front, x.system.told(), x.flashed())
		}
	}
}

// TestTrayTUNTold: TUN switched by its shortcut or in the menu is told as the
// rest is; a call that came second is not.
func TestTrayTUNTold(t *testing.T) {
	for _, mac := range []bool{true, false} {
		x := newTrayAway(t, mac)
		if err := x.InstallTUNHelper(); err != nil {
			t.Fatal(err)
		}
		said := func() []string {
			if mac {
				return x.flashed()
			}
			return x.system.told()
		}
		x.b.keys.run(model.ShortcutTUN)
		waitUntil(t, func() bool { return len(said()) == 1 })
		x.b.setTUN(false)
		waitUntil(t, func() bool { return len(said()) == 2 })
		if want := []string{i18n.T("TUN 模式已开启"), i18n.T("TUN 模式已关闭")}; !slices.Equal(said(), want) {
			t.Errorf("mac %v: told %q, want %q", mac, said(), want)
		}
		x.b.jobs.run("没有完成", func() error { return app.ErrTUNChanging }, "TUN 模式已开启")
		x.pump()
		if len(said()) != 2 || len(x.Messages().Recent) != 0 {
			t.Errorf("mac %v: a refused call: %q", mac, said())
		}
	}
}

// TestTrayTUNToldAlone: in the only process a shortcut of TUN is told beside the
// icon while the window is not in front, and in the window otherwise.
func TestTrayTUNToldAlone(t *testing.T) {
	api, s, tt := newSketch(t)
	if err := api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	var beside []string
	s.jobs.flash = func(text string) { beside = append(beside, text) }
	live(tt)
	toFront(s, tt, false)
	s.setTUN(true)
	after(tt, time.Second)
	if !slices.Equal(beside, []string{"TUN 模式已开启"}) || len(popped(s)) != 0 {
		t.Errorf("behind others: beside the icon %q, in the window %q", beside, popped(s))
	}
	toFront(s, tt, true)
	s.setTUN(false)
	after(tt, 100*time.Millisecond)
	if len(beside) != 1 || !slices.Contains(popped(s), "TUN 模式已关闭") {
		t.Errorf("in front: beside the icon %q, in the window %q", beside, popped(s))
	}
}

// TestTrayPanelToldOnceClosed: what was begun in the panel and ends once that is
// closed is told beside the icon.
func TestTrayPanelToldOnceClosed(t *testing.T) {
	x := newTrayAway(t, true)
	if err := x.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	p := newTrayPanel(x.b.tray, x.b)
	want := 0
	for _, c := range []struct {
		do  func()
		msg string
	}{
		{func() { p.selectNode("节点选择", "香港 01") }, "已切换到 香港 01"},
		{func() { p.unfixGroup("自动选择") }, "已取消固定，恢复自动选择"},
		{func() { p.coreCall(false, x.StopCore) }, "内核已停止"},
		{p.startCore, "内核已启动"},
	} {
		c.do()
		want++
		waitUntil(t, func() bool { return len(x.flashed())+len(x.system.told()) >= want })
		if got := x.flashed(); len(got) != want || got[want-1] != c.msg {
			t.Fatalf("beside the icon %q, want %q; the system told %q", got, c.msg, x.system.told())
		}
	}
	p.work.tunDone(true)(nil)
	waitUntil(t, func() bool { return len(x.flashed()) == want+1 })
	if got := x.flashed(); got[want] != "TUN 模式已开启" {
		t.Errorf("beside the icon %q", got)
	}
}

// TestTrayTUNKeepsLaterFailure: what failed while TUN was being switched stands
// once that is done, and can be done again.
func TestTrayTUNKeepsLaterFailure(t *testing.T) {
	x := newTrayAway(t, true)
	if err := x.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	done := newTrayPanel(x.b.tray, x.b).work.tunDone(true)
	x.b.jobs.run("端口被占用", failing("exit status 1"), "")
	x.pump()
	done(nil)
	waitUntil(t, func() bool { return len(x.flashed()) == 1 })
	x.pump()
	if len(x.system.taken()) != 0 {
		t.Errorf("taken back: %q", x.system.taken())
	}
	if err := x.b.RetryTray(); err != nil {
		t.Errorf("重试: %v", err)
	}
}

// TestTrayTUNCalledOff: TUN turned on, whose start of the core the user then
// calls off, is not said to be on.
func TestTrayTUNCalledOff(t *testing.T) {
	x := newTrayAway(t, true)
	if err := x.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	stopped := func(on bool) error { return x.StopCore() }
	for name, turn := range map[string]func(){
		"shortcut": func() { x.b.jobs.run("没有完成", turnTUN(stopsCore{x.Fake, stopped}, true, nil), tunDone(true)) },
		"panel": func() {
			x.b.api = stopsCore{x.Fake, stopped}
			newTrayPanel(x.b.tray, x.b).work.turnTUN(true)
		},
	} {
		if err := x.StartCore(); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool { return x.Status().Core == model.CoreRunning })
		turn()
		time.Sleep(20 * time.Millisecond)
		if got := x.flashed(); len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// stopsCore is a service whose SetTUN is tun.
type stopsCore struct {
	*fake.Fake
	tun func(on bool) error
}

func (x stopsCore) SetTUN(on bool) error { return x.tun(on) }

// TestTrayDelayCalledOff: a delay test that the user stopped is not said to be
// done, nor to have failed.
func TestTrayDelayCalledOff(t *testing.T) {
	x := newTrayAway(t, true)
	x.Delay = 5 * time.Second
	ended := make(chan struct{})
	go func() {
		x.b.jobs.run("没有完成", func() error { return x.TestGroupDelay("节点选择") }, "「节点选择」测速完成")
		close(ended)
	}()
	waitUntil(t, func() bool { return x.Proxies().TestTotal > 0 })
	if err := x.CancelDelayTests(); err != nil {
		t.Fatal(err)
	}
	<-ended
	x.pump()
	if len(x.flashed()) != 0 || len(x.system.told()) != 0 || len(x.Messages().Recent) != 0 {
		t.Errorf("beside the icon %q, the system told %q", x.flashed(), x.system.told())
	}
}

// TestTrayDoneKeepsLaterFailure: where what went well is told by a notification
// too, it does not take the place of what failed since it began.
func TestTrayDoneKeepsLaterFailure(t *testing.T) {
	x := newTrayAway(t, false)
	x.b.jobs.run("没有完成", func() error {
		x.b.jobs.run("端口被占用", failing("exit status 1"), "")
		x.pump()
		return nil
	}, "测速完成")
	x.pump()
	if got := x.system.told(); !slices.Equal(got, []string{"端口被占用"}) {
		t.Errorf("the system told %q", got)
	}
	x.b.jobs.run("没有完成", working, "好了") // after it, and so in its place
	if got := x.system.told(); got[len(got)-1] != "好了" {
		t.Errorf("the system told %q", got)
	}
}
