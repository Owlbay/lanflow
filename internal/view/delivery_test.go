package view

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/platform/notify"
	"lanflow/internal/platform/perm"
	"lanflow/internal/rpc"
	"lanflow/internal/view/env"
)

// sysSpy is what a delivery had the system do.
type sysSpy struct {
	mu    sync.Mutex
	notes []sysNote
	gone  []string // the keys taken away
}

// spySystem stands for the system behind d, which is told at once.
func spySystem(d *delivery) *sysSpy {
	x := &sysSpy{}
	d.work = func(fn func()) { fn() }
	d.start(x.show, x.remove)
	return x
}

func (x *sysSpy) show(n sysNote) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.notes = append(x.notes, n)
	return nil
}

func (x *sysSpy) remove(key string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.gone = append(x.gone, key)
}

// told are the notifications shown so far: title, and the text after it.
func (x *sysSpy) told() (out []string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, n := range x.notes {
		text := n.Title
		if n.Body != "" {
			text += "|" + n.Body
		}
		out = append(out, text)
	}
	return out
}

// taken are the keys taken away so far.
func (x *sysSpy) taken() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.Clone(x.gone)
}

// stillClock gives d a clock that moves only when told to.
func stillClock(d *delivery) (pass func(time.Duration)) {
	at := time.Now()
	d.now = func() time.Time { return at }
	d.after = func(time.Duration, func()) {}
	return func(by time.Duration) { at = at.Add(by) }
}

// toFront has the window of s come to the front, or leave it.
func toFront(s *Shell, tt *ui.Tester, front bool) {
	tt.SetWindowActive(front)
	s.setActive(front)
	after(tt, time.Second)
}

// popped are the cards and pills of s.
func popped(s *Shell) (out []string) {
	for _, m := range slices.Concat(s.notes.cards, s.notes.pills) {
		out = append(out, m.Title)
	}
	return out
}

// TestForegroundOrSystem: what happens is told in one place: in the window, the
// way the table says, while that is in front, and by the system otherwise, when
// the table lets it.
func TestForegroundOrSystem(t *testing.T) {
	events := []struct {
		ev             app.EventID
		window, system bool
	}{
		{app.EvConnDown, true, true},         // failed
		{app.EvConnUnstable, true, true},     // needs the user
		{app.EvBackupFailed, true, false},    // failed, tried again
		{app.EvFixedSwitched, true, false},   // news
		{app.EvConnRestarting, true, false},  // goes on
		{app.EvConnRecovered, true, false},   // only kept, with a pill
		{app.EvSyncLoaded, false, false},     // only kept
		{app.EvHelperReinstall, false, true}, // a number at the bell
	}
	for _, where := range []string{"front", "behind", "hidden", "no window"} {
		for _, e := range events {
			name := where + "/" + string(e.ev)
			n := notice(e.ev, "发生了")
			if where == "no window" { // the service process
				b := NewBackground(fake.NewInstant(), BackgroundOptions{})
				system := spySystem(b.sys)
				b.SystemNotice(n)
				if told := len(system.told()) == 1; told != e.system {
					t.Errorf("%s: by the system %v, want %v", name, told, e.system)
				}
				continue
			}
			api, s, tt := newSketch(t)
			live(tt)
			system, clock := spySystem(s.sys), stillClock(s.sys)
			s.navigate(env.Subs, "")
			toFront(s, tt, true)
			clock(time.Minute)
			switch where {
			case "behind":
				toFront(s, tt, false)
			case "hidden":
				s.setBackground(true)
			}
			api.PushNotice(n)
			after(tt, time.Second)
			if got, want := len(popped(s)) == 1, e.window && where == "front"; got != want {
				t.Errorf("%s: in the window %q, want %v", name, popped(s), want)
			}
			if got, want := len(system.told()) == 1, e.system && where != "front"; got != want {
				t.Errorf("%s: by the system %q, want %v", name, system.told(), want)
			}
			if where != "front" { // and once it is there again, not by the system
				before := len(system.told())
				clock(time.Minute)
				s.setBackground(false)
				toFront(s, tt, true)
				if len(popped(s)) > 1 || len(system.told()) != before {
					t.Errorf("%s: back in front: %q, %q", name, popped(s), system.told())
				}
				continue
			}
			clock(time.Minute)
			toFront(s, tt, false)
			if told := system.told(); len(told) != 0 {
				t.Errorf("%s: told again as the window left the front: %q", name, told)
			}
		}
	}
}

// What came while the window was behind others is one card as it comes back, not
// one after the other; what still goes on shows beside it.
func TestBackInFrontOneCard(t *testing.T) {
	api, s, tt := newSketch(t)
	live(tt)
	spySystem(s.sys)
	s.navigate(env.Logs, "")
	toFront(s, tt, true)
	toFront(s, tt, false)
	api.PushNotice(notice(app.EvBackupStale, "备份失败了 5 天"))
	api.PushNotice(notice(app.EvConnDown, "连接已中断"))
	api.PushNotice(notice(app.EvFixedSwitched, "固定的节点换了"))
	api.PushNotice(notice(app.EvPortWait, "正在等端口空出来"))
	gone := notice(app.EvTUNFailed, "TUN 没有打开")
	api.PushNotice(gone)
	api.PushNotice(ended(gone))
	after(tt, time.Second)
	if got := popped(s); len(got) != 0 {
		t.Fatalf("shown behind the others: %q", got)
	}
	toFront(s, tt, true)
	if got := popped(s); !slices.Equal(got, []string{"连接已中断", "正在等端口空出来"}) {
		t.Fatalf("back in front: %q", got)
	}
}

// Near the moment the window comes or goes the two may not agree yet: whatever
// the order, one of them tells it, and only one stays.
func TestFocusLag(t *testing.T) {
	n := notice(app.EvConnDown, "连接已中断")
	newOne := func() (*delivery, *sysSpy, func(time.Duration)) {
		d := newDelivery(func() app.PermissionState { return perm.Allowed })
		return d, spySystem(d), stillClock(d)
	}

	d, system, clock := newOne() // the window left just before, and says so late
	d.setFront(true)
	d.tell(n)
	clock(focusLag / 2)
	d.setFront(false)
	if len(system.told()) != 1 {
		t.Error("nobody told it as the window left")
	}

	d, system, clock = newOne() // it had it for a while
	d.setFront(true)
	d.tell(n)
	clock(2 * focusLag)
	d.setFront(false)
	if len(system.told()) != 0 {
		t.Error("told twice as the window left")
	}

	d, system, clock = newOne() // it came just before, and says so late
	d.tell(n)
	clock(focusLag / 2)
	d.setFront(true)
	if !slices.Equal(system.taken(), []string{"conn"}) {
		t.Error("the system's stays beside the window's")
	}

	d, system, clock = newOne() // an older one stands until it is over
	d.tell(n)
	clock(time.Hour)
	d.setFront(true)
	if len(system.taken()) != 0 {
		t.Error("taken away though it holds")
	}

	d, system, clock = newOne() // a window on its way shows it
	d.expectWindow()
	d.tell(n)
	if len(system.told()) != 0 {
		t.Error("did not wait for the window")
	}
	clock(windowComes + time.Second)
	d.with(func() {}) // the timer
	if len(system.told()) != 1 {
		t.Error("lost, as no window came")
	}
}

// A notification has its event's key: another of the event takes its place, the
// same one is not told twice, and nothing is told of what is over.
func TestNotificationReplaced(t *testing.T) {
	d := newDelivery(func() app.PermissionState { return perm.Allowed })
	system := spySystem(d)
	n := notice(app.EvSyncDataConfirm, "2 项等你确认")
	d.tell(n)
	d.tell(n)
	n.Title = "3 项等你确认"
	d.tell(n)
	d.tell(notice(app.EvConnUnstable, "连接不稳定"))
	d.tell(notice(app.EvConnDown, "连接已中断"))
	want := []struct {
		key, title string
		silent     bool
	}{
		{"sync.data", "2 项等你确认", false},
		{"sync.data", "3 项等你确认", true}, // the same thing, a little on
		{"conn", "连接不稳定", false},
		{"conn", "连接已中断", false}, // another thing, in its place
	}
	if len(system.notes) != len(want) {
		t.Fatalf("told %q", system.told())
	}
	for i, w := range want {
		if g := system.notes[i]; g.Key != w.key || g.Title != w.title || g.Silent != w.silent {
			t.Errorf("%d: %+v, want %+v", i, g, w)
		}
	}
}

// TestResolveWithdraws: once something is over, what told of it goes everywhere:
// the card, the system's notification, also one of an earlier run, and what
// waits in 消息.
func TestResolveWithdraws(t *testing.T) {
	down := notice(app.EvConnDown, "连接已中断")

	api, s, tt := newSketch(t) // in the window
	live(tt)
	system, clock := spySystem(s.sys), stillClock(s.sys)
	s.navigate(env.Subs, "")
	toFront(s, tt, true)
	toFront(s, tt, false)
	api.PushNotice(down)
	clock(time.Minute)
	toFront(s, tt, true)
	if len(popped(s)) != 1 || len(system.told()) != 1 || len(s.messages().Pending) != 1 || len(system.taken()) != 0 {
		t.Fatalf("raised: %q %q %+v", popped(s), system.told(), s.messages().Pending)
	}
	api.PushNotice(ended(down))
	after(tt, time.Second)
	if len(popped(s)) != 0 || !slices.Equal(system.taken(), []string{"conn"}) || len(s.messages().Pending) != 0 {
		t.Errorf("over: %q, taken %q, %+v", popped(s), system.taken(), s.messages().Pending)
	}

	d := newDelivery(func() app.PermissionState { return perm.Allowed }) // of an earlier run
	system = spySystem(d)
	d.tell(ended(down))
	if !slices.Equal(system.taken(), []string{"conn"}) {
		t.Errorf("an earlier run's stays: %q", system.taken())
	}
	d.tell(down) // and one that has its place by now stays
	d.tell(ended(notice(app.EvConnUnstable, "")))
	if len(system.taken()) != 1 {
		t.Errorf("took away another's: %q", system.taken())
	}
	d.tell(ended(notice(app.EvPortWait, ""))) // which the system is never told of
	if len(system.taken()) != 1 {
		t.Errorf("took away what never was: %q", system.taken())
	}
}

// TestNotifyWithoutPermission: without the permission the system is not told a
// thing, as that would have it ask the user; the window opens with one card.
func TestNotifyWithoutPermission(t *testing.T) {
	for _, st := range []app.PermissionState{perm.NotAsked, perm.Denied, perm.Dismissed, perm.Restricted, perm.Unknown} {
		api := fake.NewInstant()
		api.SetPermission(perm.Notifications, st, false)
		b := NewBackground(api, BackgroundOptions{}) // the service process
		system := spySystem(b.sys)
		b.SystemNotice(notice(app.EvConnDown, "连接已中断"))
		b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger"}, func(string) {})
		b.failed(env.Note{Title: "失败了"})

		_, s, _ := newSketch(t) // the only process
		s.Close()
		s = New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		live(tt)
		own := spySystem(s.sys)
		s.navigate(env.Logs, "")
		toFront(s, tt, false)
		api.PushNotice(notice(app.EvConnDown, "连接已中断"))
		api.PushNotice(notice(app.EvBackupStale, "备份失败了 5 天"))
		after(tt, time.Second)
		if told := append(system.told(), own.told()...); len(told) != 0 {
			t.Errorf("%s: the system was told %q", st, told)
		}
		if n := len(s.messages().Pending); n != 3 { // with the agent's request
			t.Errorf("%s: %d in 消息, want 3", st, n)
		}
		if st == perm.Unknown { // it was only not known yet
			api.SetPermission(perm.Notifications, perm.Allowed, false)
			b.onChange(app.TopicPerms)
			if len(system.told()) != 1 || len(own.told()) != 3 {
				t.Errorf("allowed after all: %q, %q", system.told(), own.told())
			}
			continue
		}
		toFront(s, tt, true)
		if got := popped(s); len(got) != 2 { // failed: what the user did in the tray, and the backup
			t.Errorf("%s: the window opens with %q", st, got)
		}
		// Given later, what is long past is not told.
		toFront(s, tt, false)
		api.SetPermission(perm.Notifications, perm.Allowed, false)
		if told := own.told(); len(told) != 0 {
			t.Errorf("%s: told late: %q", st, told)
		}
	}
}

// TestClickOldNotification: a click on a notification leads where it belongs in
// a process that never heard of it, by its key alone. The keys are written out:
// the ones that stand in the system were given by an older version.
func TestClickOldNotification(t *testing.T) {
	for id, want := range map[string]struct {
		page env.Page
		tab  string
	}{
		"conn":        {env.Overview, ""},
		"helper":      {env.Overview, ""},
		"proxy":       {env.Overview, ""},
		"dns":         {env.Overview, ""},
		"tun":         {env.Settings, "tun"},
		"ts-exit":     {env.Settings, "tun"},
		"ts-login":    {env.Settings, "tun"},
		"sub":         {env.Subs, ""},
		"wifi":        {env.Subs, ""},
		"backup":      {env.Settings, "sync"},
		"sync.config": {env.Settings, "sync"},
		"sync.data":   {env.Settings, "sync"},
	} {
		arg, ok := ClickedNotification(id)
		if !ok {
			t.Errorf("%s: not known", id)
			continue
		}
		_, s, tt := newSketch(t)
		s.navigate(env.Logs, "")
		tt.Frame()
		s.Open(arg)
		tt.Frame()
		tt.Frame()
		if s.Page() != want.page {
			t.Errorf("%s: opened %s, want %s", id, s.Page(), want.page)
		} else if want.tab != "" && s.noticePlace() != map[string]app.NoticePlace{"tun": app.PlaceTUN, "sync": app.PlaceSync}[want.tab] {
			t.Errorf("%s: opened another part of the settings: %q", id, s.noticePlace())
		}
	}

	arg, _ := ClickedNotification("recovery")
	api, s, tt := newSketch(t)
	api.SetPendingRecovery(true)
	s.Open(arg)
	tt.Frame()
	if !s.recovery {
		t.Error("recovery: not asked")
	}

	for _, id := range []string{"", "mygo-1", "conn2", "https://example.com"} {
		if arg, ok := ClickedNotification(id); ok {
			t.Errorf("%q opens %q", id, arg)
		}
	}
}

// TestNoticeLink: on Windows a click on a notification comes as a link, which a
// web page can make up. It opens a page of the window, as the click does, and
// leaves everything else as it was.
func TestNoticeLink(t *testing.T) {
	open := func(t *testing.T, windows bool, link string) (*fake.Fake, *Shell, *ui.Tester) {
		t.Helper()
		api, s, tt := newSketch(t)
		s.opts.Windows = windows
		s.navigate(env.Logs, "")
		tt.Frame()
		s.Open(link)
		tt.Frame()
		tt.Frame()
		return api, s, tt
	}
	for key, want := range map[string]env.Page{"conn": env.Overview, "sub": env.Subs, "backup": env.Settings, "tun": env.Settings} {
		if _, s, _ := open(t, true, notify.Link(key)); s.Page() != want {
			t.Errorf("%s: opened %s, want %s", key, s.Page(), want)
		}
	}

	// Nothing but those: no action, folder, command or import.
	was := fake.NewInstant().Status()
	for _, link := range []string{
		notify.Link("quit"), notify.Link(OpenLogs), notify.Link("notice:conn"),
		notify.Link("settings-file"), notify.Link("crash-report"), notify.Link("app-update"),
		notify.Link("lanflow://import?url=https://example.com/sub"), notify.Link("https://example.com"), notify.Link("../../x.exe"),
		"lanflow://notice?key=tun&action=allow", "lanflow://notice/allow?key=conn", "lanflow://notice?key=conn&url=https://example.com/sub",
	} {
		api, s, tt := open(t, true, link)
		if s.Page() != env.Logs {
			t.Errorf("%s: opened %s", link, s.Page())
		}
		if s.recovery || tt.HasText("允许") || tt.HasText("导入") {
			t.Errorf("%s: asks something", link)
		}
		if got := api.Status(); got.TUN != was.TUN || got.Core != was.Core || got.SystemProxy != was.SystemProxy {
			t.Errorf("%s: changed something", link)
		}
	}
	// "tun" is also what the tray has the window turn TUN on by (OpenTUN).
	if api, _, _ := open(t, true, notify.Link("tun")); api.Status().TUN != was.TUN {
		t.Error("tun: turned TUN on or off")
	}
	if slices.Contains(linkPlaces, app.PlaceDataFolder) || slices.Contains(linkPlaces, app.PlaceFeedback) {
		t.Error("a link leads out of the pages")
	}

	// "recovery" asks only while there is something to ask.
	if _, s, _ := open(t, true, notify.Link("recovery")); s.recovery {
		t.Error("recovery: asked for nothing")
	}

	// Elsewhere a click is told by the system itself: the link is none.
	if _, s, _ := open(t, false, notify.Link("conn")); s.Page() != env.Logs {
		t.Errorf("not on Windows: opened %s", s.Page())
	}
	// An import link stays one.
	if _, s, _ := open(t, true, "lanflow://import?url=https://example.com/sub"); s.Page() != env.Subs {
		t.Errorf("import: opened %s", s.Page())
	}
}

// TestNoDialogsAtLaunch: whatever the service has to tell as the window opens,
// it is no dialog, but for the system proxy left on.
func TestNoDialogsAtLaunch(t *testing.T) {
	before := func(api *fake.Fake) {
		api.SimulateCrash()
		for _, n := range []app.Notice{
			notice(app.EvCrashReport, "上次意外退出了"),
			notice(app.EvHelperReinstall, "需要重新安装权限组件"),
			notice(app.EvCertExpired, "证书已过期"),
			notice(app.EvAuthNeeded, "有授权失效了"),
			invalidNotice("line 42: proxies"),
			notice(app.EvConnDown, "连接已中断"),
			notice(app.EvSyncPending, "同步的配置等你确认"),
		} {
			api.PushNotice(n)
		}
	}
	for _, left := range []bool{false, true} {
		api := fake.NewInstant()
		before(api)
		if left {
			api.PushNotice(notice(app.EvRecovery, "上次的系统代理没有关"))
			api.SetPendingRecovery(true)
		}
		s := New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		s.updateStamp = filepath.Join(t.TempDir(), "update-check")
		withUpdate(s, &fakeAppUpdate{version: "0.2.0"}, nil)
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		live(tt)
		s.CheckUpdatesAtLaunch()
		for range 5 {
			after(tt, time.Second)
			if panel, _ := panelOf(tt); (panel != nil) != left {
				t.Fatalf("system proxy left on %v: a dialog %v: %q", left, panel != nil, tt.Texts())
			}
		}
		if !left && len(s.notes.cards) == 0 {
			t.Error("not told at all")
		}
	}
}

// TestPageSaysIt: a card goes as the user comes to the page that says the same,
// and none shows there; what goes on shows again elsewhere.
func TestPageSaysIt(t *testing.T) {
	api, s, tt := newSketch(t)
	live(tt)
	s.navigate(env.Logs, "")
	after(tt, time.Second)
	api.PushNotice(notice(app.EvBackupStale, "备份失败了 5 天"))
	api.PushNotice(notice(app.EvPortWait, "正在等端口空出来"))
	after(tt, time.Second)
	if !tt.HasText("备份失败了 5 天") || !tt.HasText("正在等端口空出来") {
		t.Fatalf("not shown: %q", tt.Texts())
	}
	s.navigate(env.Settings, "sync")
	after(tt, time.Second)
	if len(s.notes.cards) != 0 {
		t.Errorf("设置 › 同步 says it already: %q", popped(s))
	}
	api.PushNotice(notice(app.EvBackupFailed, "备份失败"))
	after(tt, time.Second)
	if len(s.notes.cards) != 0 {
		t.Errorf("shown over 设置 › 同步: %q", popped(s))
	}
	s.navigate(env.Overview, "")
	after(tt, time.Second)
	if list, _ := s.notes.showing(false); len(list) != 0 {
		t.Error("what goes on shows over 概览")
	}
	s.navigate(env.Logs, "")
	after(tt, time.Second)
	if !tt.HasText("正在等端口空出来") || len(s.notes.cards) != 0 {
		t.Errorf("back on another page: %q", popped(s))
	}
}

// TestServiceAway: without the service a pill says that the window is
// connecting, after 10 seconds a card that this does not answer, and nothing
// once it is back.
func TestServiceAway(t *testing.T) {
	_, s, tt := newSketch(t)
	live(tt)
	restarted := make(chan bool, 4)
	s.SetRestartService(func(old bool) { restarted <- old })
	const going, silent = "正在重新连接服务", "Lanflow 服务没有响应"

	s.ServiceConnection(false)
	after(tt, time.Second)
	if !tt.HasText(going) || tt.HasText(silent) {
		t.Fatalf("at once: %q", popped(s))
	}
	s.ServiceConnection(true) // soon
	after(tt, time.Second)
	if got := popped(s); len(got) != 0 {
		t.Fatalf("back: %q", got)
	}

	s.ServiceConnection(false)
	after(tt, 9*time.Second)
	if tt.HasText(silent) {
		t.Fatal("too soon")
	}
	after(tt, 2*time.Second)
	after(tt, time.Second)
	if got := popped(s); !slices.Equal(got, []string{silent}) {
		t.Fatalf("after 10 seconds: %q", got)
	}
	after(tt, 10*time.Minute) // it is in no list, so it stays
	if !tt.HasText(silent) {
		t.Fatal("gone while the service still is")
	}
	click(t, tt, "重新启动")
	after(tt, time.Second)
	if old, got := <-restarted, popped(s); old || !slices.Equal(got, []string{going}) {
		t.Fatalf("restarted an old one %v, %q", old, got)
	}
	after(tt, 11*time.Second)
	after(tt, time.Second)
	if !tt.HasText(silent) {
		t.Fatalf("it still does not answer: %q", popped(s))
	}
	s.ServiceConnection(true)
	after(tt, time.Second)
	if got := popped(s); len(got) != 0 {
		t.Fatalf("back: %q", got)
	}
}

// TestServiceVersion: a card says which of the service and the window is the old
// one, once, and goes as soon as they are the same.
func TestServiceVersion(t *testing.T) {
	const service, window, neither = "后台服务还是旧版本", "这个窗口是旧版本", "后台服务和窗口不匹配"
	for _, tc := range []struct {
		name            string
		service, window string
		refused, opens  bool
		card, text      string
		button          string
	}{
		{"same", "0.1.40", "0.1.40", false, true, "", "", ""},
		{"not known", "", "0.1.40", false, true, "", "", ""},
		{"older", "0.1.39", "0.1.40", false, true, service, "重启时内核会短暂停止。", "重启"},
		{"older, refuses", "0.1.39", "0.1.40", true, true, service, "重启时内核会短暂停止。", "重启"},
		{"too old to say", "", "0.1.40", true, true, service, "重启时内核会短暂停止。", "重启"},
		{"newer", "0.1.41", "0.1.40", false, true, window, "", "打开新版本"},
		{"newer, refuses", "0.1.41", "0.1.40", true, true, window, "", "打开新版本"},
		{"newer, program not known", "0.1.41", "0.1.40", true, false, window, "退出 Lanflow 后重新打开。", ""},
		{"same, refuses", "0.1.40", "0.1.40", true, true, neither, "服务版本 0.1.40，窗口版本 0.1.40。重启时内核会短暂停止。", "重启"},
		{"newer, and gone from the disk", "0.1.41", "0.1.40", false, true, neither, "服务版本 0.1.41，窗口版本 0.1.40。重启时内核会短暂停止。", "重启"},
		{"cannot be told", "dev", "0.1.40", false, true, neither, "服务版本 dev，窗口版本 0.1.40。重启时内核会短暂停止。", "重启"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s, tt := newSketch(t)
			live(tt)
			did := make(chan string, 1)
			s.SetRestartService(func(old bool) {
				if old {
					did <- "重启"
				}
			})
			v := ServiceVersion{Service: tc.service, Window: tc.window, Refused: tc.refused, Replaced: tc.name == "newer, and gone from the disk"}
			if tc.opens {
				v.Open = func() { did <- "打开新版本" }
			}
			if tc.refused {
				s.ServiceConnection(false)
				after(tt, 12*time.Second)
				after(tt, time.Second)
			}
			for range 3 { // each attempt to connect is refused
				s.ServiceVersion(v)
				after(tt, time.Second)
			}
			after(tt, 10*time.Minute)
			var want []string
			if tc.card != "" {
				want = []string{tc.card}
			}
			if got := popped(s); !slices.Equal(got, want) {
				t.Fatalf("cards %q, want %q", got, want)
			}
			if tc.card == "" {
				return
			}
			if c := s.notes.cards[0]; c.Detail != tc.text || c.Action != tc.button || c.count != 1 {
				t.Errorf("card %q, button %q, %d times", c.Detail, c.Action, c.count)
			}
			if panel, _ := panelOf(tt); panel != nil {
				t.Error("a dialog")
			}

			// Another service process, of the window's version.
			same := v
			same.Service, same.Refused, same.Replaced = tc.window, false, false
			s.ServiceConnection(false)
			s.ServiceConnection(true)
			s.ServiceVersion(same)
			after(tt, time.Second)
			if got := popped(s); len(got) != 0 {
				t.Errorf("they are the same now: %q", got)
			}
			if tc.button == "" {
				return
			}
			s.ServiceVersion(v)
			after(tt, time.Second)
			click(t, tt, tc.button)
			if got := <-did; got != tc.button {
				t.Errorf("%s did %s", tc.button, got)
			}
			after(tt, time.Second)
			if !tc.refused {
				s.ServiceConnection(true)
			}
			s.ServiceVersion(v) // it did not help
			after(tt, time.Second)
			if got := popped(s); !slices.Equal(got, want) {
				t.Errorf("still so, afterwards: %q", got)
			}
		})
	}
}

// TestRestartService: from the click on 重启 or 重新启动 on the window says how it
// goes, whatever happens to the services: that it connects again, after 10
// seconds that nothing answers, with the button, and nothing once it is back.
func TestRestartService(t *testing.T) {
	const going, silent = "正在重新连接服务", "Lanflow 服务没有响应"
	old := ServiceVersion{Service: "0.1.39", Window: "0.1.40"}
	refuses := old
	refuses.Refused = true
	for _, tc := range []struct {
		name  string
		card  *ServiceVersion // nil for 重新启动
		drops bool            // the connection ends as the old service does
	}{
		{"old, quits", &old, true},
		{"old, stuck", &old, false},
		{"old, refuses", &refuses, false},
		{"does not answer", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s, tt := newSketch(t)
			live(tt)
			ran := make(chan bool, 4)
			s.SetRestartService(func(old bool) { ran <- old })
			says := func(when string, want ...string) {
				t.Helper()
				after(tt, time.Second)
				if got := popped(s); !slices.Equal(got, want) {
					t.Fatalf("%s: %q, want %q", when, got, want)
				}
			}
			button := "重启"
			if tc.card == nil || tc.card.Refused {
				s.ServiceConnection(false)
				after(tt, 11*time.Second)
				after(tt, time.Second)
			}
			if tc.card != nil {
				s.ServiceVersion(*tc.card)
				says("before", "后台服务还是旧版本")
			} else {
				says("before", silent)
				button = "重新启动"
			}
			click(t, tt, button)
			if old := <-ran; old != (tc.card != nil) {
				t.Errorf("%s: an old one %v", button, old)
			}
			says("at once", going)
			after(tt, 5*time.Second)
			if tc.drops {
				s.ServiceConnection(false)
			}
			says("after 7 seconds", going)
			after(tt, 4*time.Second)
			says("after 10 seconds", silent)
			after(tt, time.Minute)
			click(t, tt, "重新启动")
			if <-ran {
				t.Error("the second time an old one is meant, that is gone")
			}
			says("again", going)
			s.ServiceConnection(true)
			s.ServiceVersion(ServiceVersion{Service: "0.1.40", Window: "0.1.40"})
			says("back")
		})
	}
}

// timers is a clock that moves only when told to, with what waits for it.
type timers struct {
	now  time.Time
	jobs []timer
}

type timer struct {
	at time.Time
	fn func()
}

func (c *timers) after(d time.Duration, fn func()) {
	c.jobs = append(c.jobs, timer{c.now.Add(d), fn})
}

func (c *timers) pass(d time.Duration) {
	end := c.now.Add(d)
	for {
		next := -1
		for i, j := range c.jobs {
			if !j.at.After(end) && (next < 0 || j.at.Before(c.jobs[next].at)) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		j := c.jobs[next]
		c.jobs = slices.Delete(c.jobs, next, next+1)
		c.now = j.at
		j.fn()
	}
	c.now = end
}

func (c *timers) drive(d *delivery) {
	d.now, d.after = func() time.Time { return c.now }, c.after
}

// windowOf is a service whose window runs in another process: it hears of that
// at b.
type windowOf struct {
	*fake.Fake
	b *Background
}

func (a windowOf) SetFront(front bool) { a.b.SetFront(front) }

// TestOpeningWindow: whatever starts Lanflow and wherever its window comes up, a
// notice is told once: by the window that is in front, by the system otherwise,
// and never by the system first to be taken away again.
func TestOpeningWindow(t *testing.T) {
	// When the notice comes.
	const (
		early   = "before the start"
		coming  = "before the window"
		unsure  = "as the window shows"
		settled = "later"
	)
	const (
		front  = "in front"
		slow   = "in front after a second"
		behind = "behind others"
		hidden = "hidden"
		none   = "no window"
	)
	for _, launch := range []struct {
		name    string
		windows []string
		start   func(b *Background, x *sysSpy) // of the service process, nil for none
		mobile  bool
	}{
		{name: "split, window with the service", windows: []string{front, slow, behind, none},
			start: func(b *Background, x *sysSpy) { b.ExpectWindow(); b.sys.start(x.show, x.remove) }},
		{name: "split, login and silent", windows: []string{none},
			start: func(b *Background, x *sysSpy) { b.sys.start(x.show, x.remove) }},
		{name: "split, window of a running service", windows: []string{front, slow, behind}, // as it attaches
			start: func(b *Background, x *sysSpy) { b.sys.start(x.show, x.remove); b.WindowAttached() }},
		{name: "one process", windows: []string{front, slow, behind, hidden}},
		{name: "phone", windows: []string{front, hidden}, mobile: true},
	} {
		for _, where := range launch.windows {
			for _, when := range []string{early, coming, unsure, settled} {
				t.Run(launch.name+"/"+where+"/"+when, func(t *testing.T) {
					api := fake.NewInstant()
					api.SetPermission(perm.Notifications, perm.Allowed, false)
					clock, x := &timers{now: time.Now()}, &sysSpy{}
					var raise func(at string)
					var s *Shell
					if launch.start != nil {
						b := NewBackground(api, BackgroundOptions{})
						b.sys.work = func(fn func()) { fn() }
						clock.drive(b.sys)
						n := notice(app.EvRecovery, "上次的系统代理没有关闭")
						raise = func(at string) {
							if at == when {
								b.SystemNotice(n)
							}
						}
						raise(early)
						launch.start(b, x)
						s = New(windowOf{api, b}, Options{Mac: true, Sync: true, Remote: true})
						raise(coming)
						clock.pass(time.Second)
						if where == none {
							b.NoWindow()
						}
					} else {
						s = New(api, Options{Mac: true, Sync: true, Mobile: launch.mobile})
						s.sys.work = func(fn func()) { fn() }
						clock.drive(s.sys)
						raise = func(at string) {
							if at == when {
								api.PushNotice(notice(app.EvRecovery, "上次的系统代理没有关闭"))
							}
						}
						raise(early)
						raise(coming)
						clock.pass(time.Second)
						s.SetBackground(where == hidden)
					}
					t.Cleanup(s.Close)
					s.later = clock.after
					opened := clock.now
					if where != none {
						s.opens(func() bool {
							return where == front || where == slow && clock.now.Sub(opened) >= time.Second
						})
						if launch.start == nil {
							s.sys.start(x.show, x.remove)
						}
					}
					raise(unsure)
					clock.pass(focusComes + focusLook)
					raise(settled)
					clock.pass(time.Minute)

					want := 1
					if running := launch.name == "split, window of a running service"; (where == front || where == slow) && !(running && when == early) {
						want = 0 // but for what came while there was no window yet
					}
					if told, taken := x.told(), x.taken(); len(told) != want || len(taken) != 0 {
						t.Errorf("the system told %q, taken away %q, want %d", told, taken, want)
					}
				})
			}
		}
	}
}

// TestHeadlessPhone: Android starts the app for a tile or a widget with nothing on
// the screen, and says nothing about it. The system tells then, until the app is
// opened, which is no resume (main_phone.go).
func TestHeadlessPhone(t *testing.T) {
	type phone struct {
		*Shell
		api    *fake.Fake
		clock  *timers
		system *sysSpy
	}
	open := func(t *testing.T, opts Options, shown bool) phone {
		api := fake.NewInstant()
		api.SetPermission(perm.Notifications, perm.Allowed, false)
		p := phone{New(api, opts), api, &timers{now: time.Now()}, &sysSpy{}}
		t.Cleanup(p.Close)
		p.sys.work = func(fn func()) { fn() }
		p.clock.drive(p.sys)
		p.later = p.clock.after
		if shown {
			p.Shown() // the Activity was there before the window
		}
		p.opens(func() bool { return false })
		p.sys.start(p.system.show, p.system.remove)
		return p
	}
	raise := func(p phone, ev app.EventID, title string) {
		p.api.PushNotice(notice(ev, title))
		p.clock.pass(time.Second)
	}
	is := func(t *testing.T, p phone, front bool, told ...string) {
		t.Helper()
		if got := p.system.told(); p.inFront() != front || !slices.Equal(got, told) || len(p.system.taken()) != 0 {
			t.Errorf("in front %v, the system told %q, taken away %q; want %v, %q", p.inFront(), got, p.system.taken(), front, told)
		}
	}
	android := Options{Mobile: true, Sync: true, Headless: true}

	t.Run("nothing on the screen", func(t *testing.T) {
		p := open(t, android, false)
		p.clock.pass(windowComes)
		raise(p, app.EvVPNTaken, "VPN 已断开")
		is(t, p, false, "VPN 已断开")
	})
	t.Run("told as it starts", func(t *testing.T) {
		p := open(t, android, false)
		raise(p, app.EvVPNTaken, "VPN 已断开")
		is(t, p, false) // the app may be about to show
		p.clock.pass(windowComes)
		is(t, p, false, "VPN 已断开")
	})
	t.Run("opened later", func(t *testing.T) {
		p := open(t, android, false)
		p.clock.pass(time.Minute)
		raise(p, app.EvVPNTaken, "one")
		frames := 0
		p.invalidate = func() { frames++ }
		p.Shown()
		if frames == 0 {
			t.Error("no frame as it opens")
		}
		p.clock.pass(time.Minute)
		raise(p, app.EvRecovery, "two")
		is(t, p, true, "one")
		p.SetBackground(true) // suspend
		raise(p, app.EvTUNFailed, "three")
		is(t, p, false, "one", "three")
		p.SetBackground(false) // resume
		p.Shown()
		raise(p, app.EvSubStale, "four")
		is(t, p, true, "one", "three")
	})
	t.Run("opened by the user", func(t *testing.T) {
		for _, first := range []bool{true, false} {
			p := open(t, android, first)
			raise(p, app.EvRecovery, "one")
			if !first {
				p.Shown() // in time for what waited
			}
			p.clock.pass(time.Minute)
			is(t, p, true)
		}
	})
	t.Run("iOS", func(t *testing.T) {
		p := open(t, Options{Mobile: true, Sync: true}, false)
		raise(p, app.EvRecovery, "one")
		p.clock.pass(time.Minute)
		is(t, p, true)
	})
	t.Run("headless notifies service background until shown", func(t *testing.T) {
		api := &bgSpyAPI{Fake: fake.NewInstant()}
		s := New(api, Options{Mobile: true, Sync: true, Headless: true})
		t.Cleanup(s.Close)
		api.mu.Lock()
		got1 := slices.Clone(api.calls)
		api.mu.Unlock()
		if !slices.Equal(got1, []bool{true}) {
			t.Fatalf("headless New calls = %v, want [true]", got1)
		}
		s.Shown()
		api.mu.Lock()
		got2 := slices.Clone(api.calls)
		api.mu.Unlock()
		if !slices.Equal(got2, []bool{true, false}) {
			t.Fatalf("after Shown calls = %v, want [true false]", got2)
		}
	})
}

// TestWindowBeforeStart: a service that takes the place of another has the window
// attached, and hears where it is, before it is ready itself.
func TestWindowBeforeStart(t *testing.T) {
	for _, front := range []bool{true, false} {
		b := NewBackground(fake.NewInstant(), BackgroundOptions{})
		clock, x := &timers{now: time.Now()}, &sysSpy{}
		clock.drive(b.sys)
		b.sys.work = func(fn func()) { fn() }
		b.WindowAttached()
		b.SetFront(front)
		b.ExpectWindow() // too late: it says nothing new
		b.sys.start(x.show, x.remove)
		b.NoWindow()
		b.SystemNotice(notice(app.EvConnDown, "连接已中断"))
		if told := len(x.told()) == 1; told == front {
			t.Errorf("front %v: at once by the system %v", front, told)
		}
		clock.pass(time.Minute)
		b.SystemNotice(notice(app.EvTUNFailed, "TUN 模式未开启"))
		if told := x.told(); front && len(told) != 0 || !front && len(told) != 2 {
			t.Errorf("front %v: the system told %q", front, told)
		}
	}
}

// TestWindowReplaced: one window is gone without a word, and another attaches:
// that the first was in front says nothing about it.
func TestWindowReplaced(t *testing.T) {
	b := NewBackground(fake.NewInstant(), BackgroundOptions{})
	clock, x := &timers{now: time.Now()}, &sysSpy{}
	clock.drive(b.sys)
	b.sys.work = func(fn func()) { fn() }
	b.sys.start(x.show, x.remove)
	b.WindowAttached()
	b.SetFront(true)
	clock.pass(time.Minute)
	b.WindowAttached()
	b.SystemNotice(notice(app.EvConnDown, "连接已中断"))
	clock.pass(time.Second)
	if told := x.told(); len(told) != 0 {
		t.Errorf("told %q before it is known where the window is", told)
	}
	b.SetFront(false)
	if told := x.told(); len(told) != 1 {
		t.Errorf("it is behind others, the system told %q", told)
	}
}

// backHost is the service's side of the window for b.
type backHost struct {
	*Background
	fronts chan bool
}

type bgSpyAPI struct {
	*fake.Fake
	mu    sync.Mutex
	calls []bool
}

func (a *bgSpyAPI) SetBackground(hidden bool) {
	a.mu.Lock()
	a.calls = append(a.calls, hidden)
	a.mu.Unlock()
}

func (backHost) Split() bool                      { return true }
func (backHost) ShowWindow(string)                {}
func (backHost) Quit()                            {}
func (backHost) SetShortcut(string, string) error { return nil }
func (backHost) SetBackground(bool)               {}
func (h backHost) SetFront(front bool)            { h.Background.SetFront(front); h.fronts <- front }

// TestFrontOverConnection: over the real connection, the service still knows that
// the window is in front after it was restarted, whichever of the two is ready
// first, and after 打开新版本 did not open one.
func TestFrontOverConnection(t *testing.T) {
	for _, mode := range []string{"restarted, window first", "restarted, service first", "no new window"} {
		t.Run(mode, func(t *testing.T) {
			base := ""
			if runtime.GOOS != "windows" {
				base = "/tmp" // unix socket paths are short
			}
			dir, err := os.MkdirTemp(base, "lfv")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			if runtime.GOOS == "windows" {
				t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-view-test-`+filepath.Base(dir))
			} else {
				t.Setenv("LANFLOW_SOCKET", filepath.Join(dir, "s"))
			}
			type service struct {
				srv  *rpc.Server
				b    *Background
				x    *sysSpy
				host backHost
			}
			serve := func() service {
				t.Helper()
				api := fake.NewInstant()
				api.SetPermission(perm.Notifications, perm.Allowed, false)
				b := NewBackground(api, BackgroundOptions{})
				b.sys.work = func(fn func()) { fn() }
				b.ExpectWindow() // as main does, before it serves
				host := backHost{b, make(chan bool, 64)}
				srv, err := rpc.Start(dir, rpc.Options{API: api, Version: "test", AuditDir: filepath.Join(dir, "logs"), Host: host})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { srv.Close() })
				return service{srv, b, &sysSpy{}, host}
			}
			inFront := func(v service) {
				t.Helper()
				for {
					select {
					case front := <-v.host.fronts:
						if front {
							return
						}
					case <-time.After(10 * time.Second):
						t.Fatal("not told that the window is in front")
					}
				}
			}
			v := serve()
			v.b.sys.start(v.x.show, v.x.remove)
			var sh atomic.Pointer[Shell]
			cl, err := remote.Dial(rpc.WithInteractive(context.Background()), remote.Options{DataDir: dir, Client: rpc.KindUI, Version: "test",
				Reconnect: &remote.Reconnect{
					Ready: func(c *remote.Client, conn *rpc.Conn) error { _, err := c.AttachUI(conn, ""); return err },
					OnState: func(up bool, _ error) {
						if s := sh.Load(); s != nil {
							s.ServiceConnection(up)
						}
					},
				}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cl.Close() })
			if _, err := cl.AttachUI(nil, ""); err != nil {
				t.Fatal(err)
			}
			s := New(cl, Options{Mac: true, Sync: true, Remote: true})
			t.Cleanup(s.Close)
			sh.Store(s)
			s.opens(func() bool { return true })
			inFront(v)
			switch mode {
			case "no new window":
				_ = cl.DetachUI()
				if _, err := cl.AttachUI(nil, ""); err != nil {
					t.Fatal(err)
				}
				s.Attached()
				inFront(v)
			default:
				v.srv.Close()
				v = serve()
				if mode == "restarted, service first" {
					v.b.sys.start(v.x.show, v.x.remove)
				}
				inFront(v)
				if mode == "restarted, window first" {
					v.b.sys.start(v.x.show, v.x.remove)
				}
			}
			for _, late := range []time.Duration{0, windowComes, time.Minute} {
				v.b.sys.mu.Lock()
				v.b.sys.now = func() time.Time { return time.Now().Add(late) }
				v.b.sys.mu.Unlock()
				v.b.SystemNotice(notice(app.EvConnDown, "连接已中断"))
				v.b.SystemNotice(notice(app.EvTUNFailed, "TUN 模式未开启"))
			}
			if told := v.x.told(); !s.inFront() || len(told) != 0 {
				t.Errorf("the window is in front %v, and the system told %q", s.inFront(), told)
			}
		})
	}
}

// TestWindowNeverSays: a window that was expected and hangs does not keep the
// system from telling.
func TestWindowNeverSays(t *testing.T) {
	b := NewBackground(fake.NewInstant(), BackgroundOptions{})
	clock := &timers{now: time.Now()}
	clock.drive(b.sys)
	x := &sysSpy{}
	b.sys.work = func(fn func()) { fn() }
	b.ExpectWindow()
	b.sys.start(x.show, x.remove)
	b.SystemNotice(notice(app.EvConnDown, "连接已中断"))
	clock.pass(windowComes - time.Second)
	if told := x.told(); len(told) != 0 {
		t.Fatalf("too soon: %q", told)
	}
	clock.pass(time.Second)
	if told := x.told(); len(told) != 1 {
		t.Errorf("told %q", told)
	}
}

// TestShowsAgain: a window that shows after it was hidden is not taken for in
// front before that is known, nor for behind once it has the focus.
func TestShowsAgain(t *testing.T) {
	for _, focus := range []bool{true, false} {
		s := New(fake.NewInstant(), Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		clock := &timers{now: time.Now()}
		clock.drive(s.sys)
		s.later = clock.after
		s.opens(func() bool { return true })
		clock.pass(focusLook)
		if !s.inFront() {
			t.Fatal("not in front as it opened")
		}
		s.setBackground(true)
		s.focused = func() bool { return focus }
		s.setBackground(false)
		if s.inFront() {
			t.Error("in front, though nobody said so")
		}
		clock.pass(focusComes)
		if s.inFront() != focus {
			t.Errorf("in front %v, focus %v", s.inFront(), focus)
		}
	}
}

// TestIgnoredTakenAway: 忽略 in 消息 takes the system's notification away too,
// and only that one's.
func TestIgnoredTakenAway(t *testing.T) {
	api, s, tt := newSketch(t)
	live(tt)
	x := spySystem(s.sys)
	toFront(s, tt, false)
	down := notice(app.EvConnDown, "连接已中断")
	api.PushNotice(down)
	api.PushNotice(notice(app.EvTUNFailed, "TUN 模式未开启"))
	after(tt, time.Second)
	for _, m := range s.messages().Pending {
		if m.Event == app.EvConnDown {
			if err := api.IgnoreMessage(m.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	after(tt, time.Second)
	if told, taken := x.told(), x.taken(); len(told) != 2 || !slices.Equal(taken, []string{down.Key}) {
		t.Errorf("told %q, taken away %q", told, taken)
	}
}

// TestKeptNowhereShows: coming back to the window leaves one card, but for what
// is in no list to be found in later.
func TestKeptNowhereShows(t *testing.T) {
	const har = "HAR 已导出，少了 12 条"
	for _, other := range []app.EventID{"", app.EvBackupFailed} {
		api, s, tt := newSketch(t)
		live(tt)
		spySystem(s.sys)
		s.navigate(env.Logs, "")
		toFront(s, tt, true)
		toFront(s, tt, false)
		want := []string{har}
		if other != "" {
			api.PushNotice(notice(other, "别的事"))
			want = append(want, "别的事")
		}
		api.PushNotice(notice(app.EvHARPartial, har))
		toFront(s, tt, true)
		got := popped(s)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("with %q: popped %q, want %q", other, got, want)
		}
	}
	_, s, _ := newSketch(t)
	if n, ok := s.missedNotice([]app.Notice{notice(app.EvServiceSilent, "也不在列表里")}, false); ok {
		t.Errorf("%q is the one card too", n.Title)
	}
}

// TestClickClosesMessages: the page a notification leads to is not under the
// panel of 消息.
func TestClickClosesMessages(t *testing.T) {
	for _, page := range []bool{false, true} {
		_, s, tt := newSketch(t)
		live(tt)
		s.OpenMessages()
		s.msgs.open, s.msgs.page = !page, page
		after(tt, time.Second)
		arg, _ := ClickedNotification("sub")
		s.Open(arg)
		after(tt, time.Second)
		if s.msgs.open || s.msgs.page || s.Page() != env.Subs {
			t.Errorf("messages still open: %v, %v; page %q", s.msgs.open, s.msgs.page, s.Page())
		}
	}
}

// frontAPI is a service in another process that is told of the window.
type frontAPI struct {
	*fake.Fake
	mu   sync.Mutex
	said []bool
}

func (a *frontAPI) SetFront(front bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.said = append(a.said, front)
}

// The window process tells the service whether it is in front, a new one after a
// reconnect too, and shows no system notifications itself.
func TestFrontToldToService(t *testing.T) {
	api := &frontAPI{Fake: fake.NewInstant()}
	s := New(api, Options{Mac: true, Sync: true, Remote: true})
	t.Cleanup(s.Close)
	system := spySystem(s.sys)
	s.setActive(true)
	s.setBackground(true) // minimized, with the focus still said to be there
	s.setBackground(false)
	s.setActive(false)
	s.ServiceConnection(false)
	s.ServiceConnection(true)
	if want := []bool{true, false, true, false, false}; !slices.Equal(api.said, want) {
		t.Errorf("told %v, want %v", api.said, want)
	}
	api.PushNotice(notice(app.EvConnDown, "连接已中断"))
	if told := system.told(); len(told) != 0 {
		t.Errorf("both processes notify: %q", told)
	}
}

// What the VPN of iOS shows in the place of a notification stays as that one
// is withdrawn, whoever showed that; the one after is taken away as ever.
func TestDeliveryReplaced(t *testing.T) {
	said := app.NewNotice(app.EvVPNTaken, "VPN 已断开", "被其他 VPN 应用接管。")
	replaced := app.NewNotice(app.EvVPNTaken, "", "")
	replaced.Resolved, replaced.System = true, false
	over := app.NewNotice(app.EvVPNTaken, "", "")
	over.Resolved = true
	told := said
	told.System = false
	for name, first := range map[string]app.Notice{"by the VPN": told, "by Lanflow": said} {
		t.Run(name, func(t *testing.T) {
			d := newDelivery(func() app.PermissionState { return perm.Allowed })
			x := spySystem(d)
			d.tell(first)
			d.tell(replaced)
			d.tell(told)
			if g := x.taken(); len(g) != 0 {
				t.Errorf("took %q", g)
			}
			d.tell(over)
			if g := x.taken(); len(g) != 1 {
				t.Errorf("over: took %q", g)
			}
		})
	}
}

// TestDeliveryRace: the window's focus, notices, their ends and the permission
// come on goroutines of their own. Afterwards the system shows nothing that is
// over, and what still holds once.
func TestDeliveryRace(t *testing.T) {
	d := newDelivery(func() app.PermissionState { return perm.Allowed })
	var mu sync.Mutex
	stands := map[string]string{}
	d.start(func(n sysNote) error {
		mu.Lock()
		defer mu.Unlock()
		stands[n.Key] = n.Title
		return nil
	}, func(key string) {
		mu.Lock()
		defer mu.Unlock()
		delete(stands, key)
	})
	var wg sync.WaitGroup
	each := func(fn func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 200 {
				fn(i)
			}
		}()
	}
	each(func(i int) { d.setFront(i%2 == 0) })
	each(func(int) { d.permissionChanged() })
	each(func(int) { d.expectWindow() })
	each(func(int) { d.direct(sysNote{Title: "x"}) })
	for _, ev := range []app.EventID{app.EvConnDown, app.EvSubStale, app.EvBackupStale, app.EvTUNFailed} {
		each(func(i int) {
			n := notice(ev, strconv.Itoa(i))
			d.tell(n)
			d.tell(ended(n))
		})
	}
	wg.Wait()
	d.setFront(false)
	time.Sleep(2 * focusLag) // the last of them is not from just now
	d.tell(notice(app.EvConnDown, "last"))
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return stands["conn"] == "last"
	})
	mu.Lock()
	defer mu.Unlock()
	delete(stands, "") // those without a key
	if len(stands) != 1 {
		t.Errorf("stand though over: %v", stands)
	}
}

// Both processes ask to be told of clicks: either may get one, and one that
// gets the click of a notification that is not its own leaves it.
func TestClicksInBothProcesses(t *testing.T) {
	_, window, tt := newSketch(t)
	var opened []string
	service := func(arg string) { opened = append(opened, arg); window.Open(arg) } // showWindow, through the window's command
	arg, _ := ClickedNotification("sub")
	var wg sync.WaitGroup
	for _, fn := range []func(string){service, window.Open} {
		wg.Add(1)
		go func() { defer wg.Done(); fn(arg) }()
	}
	wg.Wait()
	tt.Frame()
	if window.Page() != env.Subs || !slices.Equal(opened, []string{"notice:sub"}) {
		t.Fatalf("page %s, opened %q", window.Page(), opened)
	}
}

// Each entry point has the clicks come before the app runs, or the one that
// started it is lost.
func TestMainsTakeClicks(t *testing.T) {
	for file, starts := range map[string]int{"main.go": 1, "main_split.go": 2, "main_phone.go": 1} {
		data, err := os.ReadFile("../../cmd/lanflow/" + file)
		if err != nil {
			t.Fatal(err)
		}
		rest, seen := string(data), 0
		for {
			i := strings.Index(rest, "view.OnNotificationClick(")
			if i < 0 {
				break
			}
			seen++
			rest = rest[i+1:]
			if fn, _, _ := strings.Cut(rest, "\n}\n"); !strings.Contains(fn, "mygo.App.Run(") {
				t.Errorf("%s: registered after the app runs", file)
			}
		}
		if seen != starts {
			t.Errorf("%s: %d registrations, want %d", file, seen, starts)
		}
	}
}

// TestMainsSayWhereFirst: what decides who tells a notice is said before anything
// can be told.
func TestMainsSayWhereFirst(t *testing.T) {
	for file, order := range map[string][]string{
		"main.go":       {"shell.SetBackground(true)", "shell.Attach(win)"},
		"main_split.go": {"bg.ExpectWindow()", "split.StartWindow(exe, arg)", "bg.NoWindow()", "if args.OpensWindow(", "bg.ExpectWindow()", "serveLocalAPI(", "bg.Start()", "box.Pull()\n\t\tregisterURLScheme"},
	} {
		data, err := os.ReadFile("../../cmd/lanflow/" + file)
		if err != nil {
			t.Fatal(err)
		}
		rest := string(data)
		for _, s := range order {
			_, after, ok := strings.Cut(rest, s)
			if !ok {
				t.Fatalf("%s: %q does not follow", file, s)
			}
			rest = after
		}
	}
}
