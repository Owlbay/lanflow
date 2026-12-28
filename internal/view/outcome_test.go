package view

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// failingActions answers some actions with an error.
type failingActions struct{ *fake.Fake }

func (failingActions) FlushDNSCache() error       { return errors.New("core: no answer") }
func (failingActions) CloseAllConnections() error { return errors.New("core: no answer") }
func (failingActions) ResolveRecovery(bool) error { return errors.New("networksetup: exit 4") }

// A command of the search that fails says which one, not the error's text.
func TestCommandFailureTitles(t *testing.T) {
	for _, x := range []struct{ command, confirm, title string }{
		{"清空 DNS 缓存", "", "「清空 DNS 缓存」没有完成"},
		{"关闭全部连接", "关闭全部", "连接没有断开"},
	} {
		s := New(failingActions{fake.NewInstant()}, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
		items := s.palItems(ui.Services{})
		i := slices.IndexFunc(items, func(it palItem) bool { return it.title == x.command })
		if i < 0 {
			t.Fatalf("no command %s", x.command)
		}
		items[i].run()
		tt.Frame()
		if x.confirm != "" {
			answer(t, tt, x.confirm)
		}
		tt.Frame()
		tt.Frame()
		if !tt.HasText(x.title) || tt.HasText("core: no answer") || !tt.HasText("查看详情") {
			t.Errorf("%s: %q", x.command, tt.Texts())
		}
	}
}

// The system proxy that was not restored has a title of its own.
func TestRecoveryFailureTitle(t *testing.T) {
	f := fake.NewInstant()
	f.SetPendingRecovery(true)
	s := New(failingActions{f}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	tt.Frame()
	answer(t, tt, "恢复为关闭")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("系统代理没有恢复") || tt.HasText("networksetup: exit 4") {
		t.Errorf("%q", tt.Texts())
	}
}

// A dropped file that is no configuration is a card: the file was not
// imported, and why.
func TestDroppedFileNotImported(t *testing.T) {
	_, s, _ := newTest(t)
	s.importFiles([]string{"/tmp/notes.txt"})
	want := env.Note{Level: env.Attention, Title: "文件没有导入", Detail: "只能导入 .yaml / .yml 配置文件"}
	if len(s.toasts) != 1 || s.toasts[0].Level != want.Level || s.toasts[0].Title != want.Title || s.toasts[0].Detail != want.Detail {
		t.Errorf("%+v", s.toasts)
	}
}

// TUN switched from the search is told of in every section of 设置 but its own:
// the others do not have the switch.
func TestTUNToldOutsideItsSection(t *testing.T) {
	for _, x := range []struct {
		page    env.Page
		section string
		told    bool
	}{
		{env.Overview, "", false}, {env.Settings, "tun", false},
		{env.Logs, "", true}, {env.Settings, "general", true}, {env.Settings, "sync", true},
	} {
		f := fake.NewInstant()
		if err := f.InstallTUNHelper(); err != nil {
			t.Fatal(err)
		}
		s := New(f, Options{Mac: true, Sync: true, Remote: true})
		t.Cleanup(s.Close)
		tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
		live(tt)
		tt.Frame()
		s.navigate(x.page, x.section)
		after(tt, time.Second)
		was := f.Status().TUN
		env.SetTUN(s.env, !was, nil)
		after(tt, time.Second)
		if on := f.Status().TUN; on == was {
			t.Fatalf("%s %s: TUN still %v", x.page, x.section, on)
		}
		if said, _ := s.notes.showing(false); (len(said) == 1) != x.told {
			t.Errorf("%s %s: %d notes, told is %v", x.page, x.section, len(said), x.told)
		}
	}
}

// failingRetries answers what the notices' buttons do with an error.
type failingRetries struct{ *fake.Fake }

func (failingRetries) BackupNow() error              { return context.DeadlineExceeded }
func (failingRetries) UpdateAllSubscriptions() error { return context.DeadlineExceeded }
func (failingRetries) SetSystemProxy(bool) error     { return context.DeadlineExceeded }

// A notice's button that fails says what did not happen, not its own name, and
// the failures of two notices are two cards.
func TestNoticeActionFailureTitles(t *testing.T) {
	s := New(failingRetries{fake.NewInstant()}, Options{Mac: true, Sync: true, Remote: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	live(tt)
	s.navigate(env.Logs, "")
	after(tt, time.Second)
	var want []string
	for _, x := range []struct {
		event  app.EventID
		action app.NoticeAction
		title  string
	}{
		{app.EvBackupFailed, app.ActRetry, "WebDAV 备份失败"},
		{app.EvSubStale, app.ActRetry, "有订阅没有更新"},
		{app.EvProxyBypass, app.ActProxyOff, "系统代理没有关闭"},
	} {
		s.noticeAction(app.NewNotice(x.event, "WebDAV 备份失败", ""), x.action)()
		after(tt, time.Second)
		want = append(want, x.title)
	}
	said, more := s.notes.showing(false)
	var got []string
	for _, m := range said {
		if m.count > 1 || m.Detail != "连接超时。" {
			t.Errorf("%+v ×%d", m.Note, m.count)
		}
		got = append(got, m.Title)
	}
	slices.Sort(got)
	slices.Sort(want)
	if more == 0 && !slices.Equal(got, want) {
		t.Errorf("said %q, want %q", got, want)
	} else if len(got)+more != len(want) {
		t.Errorf("said %q and %d more, want %q", got, more, want)
	}
}

// noNewMode refuses to change the mode, in Lanflow's own words, and to take a
// message out of 消息.
type noNewMode struct{ *fake.Fake }

func (noNewMode) SetMode(model.Mode) error   { return context.DeadlineExceeded }
func (noNewMode) IgnoreMessage(uint64) error { return errors.New("exit status 1") }

// What the tray or a shortcut did not do is told with its own title, the reason
// under it and the error's text for 查看详情: by the system, and in the window
// that runs the shortcut's command from its search.
func TestShortcutFailureTold(t *testing.T) {
	x := newTrayAway(t, true)
	(&keys{h: hostOf{x.b, noNewMode{x.Fake}}}).run(model.ShortcutModeGlobal)
	waitUntil(t, func() bool { return len(x.Messages().Recent) > 0 })
	x.pump()
	n := x.Messages().Recent[0]
	if n.Title != "模式切换没有完成" || n.Raw != context.DeadlineExceeded.Error() || !slices.Equal(x.system.told(), []string{"模式切换没有完成|连接超时。"}) {
		t.Errorf("%+v, told %q", n, x.system.told())
	}

	s := New(noNewMode{fake.NewInstant()}, Options{Mac: true, Sync: true, Remote: true})
	t.Cleanup(s.Close)
	(&keys{h: s}).run(model.ShortcutModeGlobal)
	if len(s.toasts) != 1 || s.toasts[0].Title != "模式切换没有完成" || s.toasts[0].Detail != "连接超时。" {
		t.Errorf("in the window: %+v", s.toasts)
	}
}

// hostOf is h over another service.
type hostOf struct {
	*Background
	api app.API
}

func (h hostOf) hostAPI() app.API { return h.api }

// What env says went wrong in the tray's panel is the host's to tell, once; what
// is no failure is not told.
func TestTrayWorkTellsFailures(t *testing.T) {
	h := &panelTestHost{api: fake.NewInstant(), macOS: true}
	w := newTrayWork(panelHostAdapter{h})
	closed := 0
	w.e.Failed("没能打开系统设置", errors.New("exit status 1"))
	w.e.Note(env.Note{Level: env.Done, Title: "好了", OnClose: func() { closed++ }})
	if !slices.Equal(h.failed, []string{"没能打开系统设置"}) || closed != 1 || len(h.notes) != 0 {
		t.Errorf("failed %q, notes %q, closed %d", h.failed, h.notes, closed)
	}
}

// A message that cannot be ignored is named as such.
func TestIgnoreFailed(t *testing.T) {
	s := New(noNewMode{fake.NewInstant()}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	s.ignoreMessage(1)
	if len(s.toasts) != 1 || s.toasts[0].Title != "没能忽略这条消息" || s.toasts[0].Raw != "exit status 1" {
		t.Errorf("%+v", s.toasts)
	}
}
