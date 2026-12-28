package view

import (
	"slices"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// setNotify has the switch of c in 常规 › 系统通知 on or off.
func setNotify(t *testing.T, api *fake.Fake, c app.NoticeCategory, on bool) {
	t.Helper()
	was := api.Settings()
	set := was
	app.SetNotify(&set, c, on)
	if err := api.UpdateSettings(was, set); err != nil {
		t.Fatal(err)
	}
}

// TestSwitchesAreTheSystems: a switch that is off keeps its notices, and no
// others, from the system; the window and 消息 have them all the same.
func TestSwitchesAreTheSystems(t *testing.T) {
	of := map[app.NoticeCategory]app.Notice{
		app.CategoryConn: notice(app.EvConnDown, "连接已中断"),
		app.CategorySubs: notice(app.EvBackupStale, "备份失败了 5 天"),
	}
	for off := range of {
		api, s, tt := newSketch(t)
		live(tt)
		system := spySystem(s.sys)
		s.navigate(env.Logs, "")
		toFront(s, tt, false)
		setNotify(t, api, off, false)
		var want []string
		for c, n := range of {
			api.PushNotice(n)
			if c != off {
				want = append(want, n.Title)
			}
		}
		after(tt, time.Second)
		var got []string
		for _, n := range system.notes {
			got = append(got, n.Title)
		}
		if !slices.Equal(got, want) {
			t.Errorf("without %s the system was told %q, want %q", off, got, want)
		}
		if n := len(s.messages().Pending); n != 2 {
			t.Errorf("without %s: %d in 消息, want 2", off, n)
		}
		toFront(s, tt, true)
		if len(popped(s)) == 0 {
			t.Errorf("without %s the window says nothing", off)
		}
		// On again, it tells what comes from now on alone.
		toFront(s, tt, false)
		setNotify(t, api, off, true)
		s.sys.permissionChanged()
		if n := len(system.notes); n != 1 {
			t.Errorf("%s: told late: %d", off, n)
		}
		s.sys.tell(of[off])
		if n := len(system.notes); n != 2 {
			t.Errorf("%s: not told once on again", off)
		}
	}
}

// TestSwitchTakesOutdated: what the system still shows goes as something else
// takes its place that it is not told of.
func TestSwitchTakesOutdated(t *testing.T) {
	d := newDelivery(func() app.PermissionState { return perm.Allowed })
	system := spySystem(d)
	d.tell(notice(app.EvConnDown, "连接已中断"))
	d.wants = func(app.NoticeCategory) bool { return false }
	d.tell(notice(app.EvConnUnstable, "连接不稳定"))
	if len(system.notes) != 1 || !slices.Equal(system.taken(), []string{"conn"}) {
		t.Errorf("told %d, taken %q", len(system.notes), system.taken())
	}
}

// TestAsksSwitchOpensWindow: without Agent 请求授权 a request opens the window,
// as it does without the permission.
func TestAsksSwitchOpensWindow(t *testing.T) {
	for _, on := range []bool{true, false} {
		api := fake.NewInstant()
		setNotify(t, api, app.CategoryAsks, on)
		opened := make(chan string, 1)
		b := NewBackground(api, BackgroundOptions{ShowWindow: func(arg string) { opened <- arg }})
		b.later = func(time.Duration, func()) {}
		system := spySystem(b.sys)
		b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger"}, func(string) {})
		for _, n := range api.TakeNotices() { // as the service process does
			b.SystemNotice(n)
		}
		if n := len(system.told()); (n == 1) != on {
			t.Errorf("switch %v: the system was told %d", on, n)
		}
		select {
		case <-opened:
			if on {
				t.Error("the window opened by itself")
			}
		case <-time.After(map[bool]time.Duration{true: 100 * time.Millisecond, false: 10 * time.Second}[on]):
			if !on {
				t.Error("nobody shows the request")
			}
		}
	}
}

// TestTrayNoteFollowsSwitch: what was done with the tray is told under 连接中断.
func TestTrayNoteFollowsSwitch(t *testing.T) {
	d := newDelivery(func() app.PermissionState { return perm.Allowed })
	system := spySystem(d)
	on := false
	d.wants = func(c app.NoticeCategory) bool { return on || c != app.CategoryConn }
	d.direct(sysNote{Title: "已开启系统代理"})
	if n := len(system.told()); n != 0 {
		t.Errorf("told %d", n)
	}
	on = true
	d.direct(sysNote{Title: "已开启系统代理"})
	if n := len(system.told()); n != 1 {
		t.Errorf("told %d once on", n)
	}
}
