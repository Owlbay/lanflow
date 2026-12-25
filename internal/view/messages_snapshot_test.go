package view

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// messagesSnapshots are those of 消息: the panel at the bell, on a phone the
// page.
var messagesSnapshots = []snapshot{
	{name: "messages", page: env.Subs, prep: openMessages(usualMessages)},
	{name: "messages-empty", page: env.Subs, prep: openMessages(func(*testing.T, *fake.Fake) {})},
	{name: "messages-many", page: env.Subs, prep: openMessages(manyMessages)},
	{name: "messages-long", page: env.Subs, prep: openMessages(longMessages)},
	{name: "messages-large", page: env.Logs, prep: largeText2(openMessages(usualMessages))},
	{name: "messages-swiped", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		openMessages(usualMessages)(t, api, s, tt)
		if s.opts.Mobile {
			swipeMessage(t, tt, i18n.T("同步需要你确认"), -90)
		}
	}},
	{name: "messages-menu", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		openMessages(usualMessages)(t, api, s, tt)
		r, _ := tt.Find(i18n.T("同步需要你确认"))
		tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	}},
	// The bell alone, and on a phone 更多.
	{name: "bell-pending", page: env.Subs, prep: closedMessages(usualMessages)},
	{name: "bell-unread", page: env.Subs, prep: closedMessages(func(_ *testing.T, api *fake.Fake) {
		tellBefore(api, app.NewNotice(app.EvConnRecovered, i18n.T("连接中断过，已自动恢复"), ""), time.Minute)
	})},
	{name: "bell-large", page: env.Logs, prep: largeText2(closedMessages(usualMessages))},
}

// largeText2 is prep with text twice as large.
func largeText2(prep func(*testing.T, *fake.Fake, *Shell, *ui.Tester)) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		prep(t, api, s, tt)
	}
}

// tellBefore has api keep n, as told that long ago.
func tellBefore(api *fake.Fake, n app.Notice, ago time.Duration) {
	n.At = time.Now().Add(-ago)
	api.PushNotice(n)
}

// told drops the cards of what api told: 消息 has it all the same.
func told(s *Shell) {
	s.mu.Lock()
	s.notices = nil
	s.mu.Unlock()
}

func openMessages(tell func(*testing.T, *fake.Fake)) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(t, api)
		told(s)
		s.OpenMessages()
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
	}
}

func closedMessages(tell func(*testing.T, *fake.Fake)) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(t, api)
		told(s)
		tt.Frame()
		if s.env.Phone {
			tapTab(t, tt, i18n.T("更多"))
		}
	}
}

const aDay = 24 * time.Hour

// usualMessages are those of the design (specs/notifications/refs/05-消息.webp).
func usualMessages(t *testing.T, api *fake.Fake) {
	t.Helper()
	tellBefore(api, app.NewNotice(app.EvCoreUpdated, i18n.Tf("内核已更新到 %s", "1.19.30"), ""), 3*aDay)
	tellBefore(api, app.NewNotice(app.EvChainRemoved, i18n.T("链路已移除"), i18n.T("解密进程反复退出，已恢复原有分流。")), aDay)
	tellBefore(api, app.NewNotice(app.EvSubFailed, i18n.Tn(2, "%d 个订阅更新失败", 2), i18n.T("仍在使用本机的配置。")).Because(errors.New("i/o timeout")), aDay)
	tellBefore(api, app.NewNotice(app.EvSyncPending, i18n.T("同步需要你确认"), i18n.T("另一台设备的改动没有通过验证，还没加载。")), aDay)
	if err := api.ReadMessages(api.Messages().Through); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tellBefore(api, app.NewNotice(app.EvConnRecovered, i18n.T("连接中断过，已自动恢复"), ""), 20*time.Minute)
	}
	tellBefore(api, app.NewNotice(app.EvConnDown, i18n.T("连接已中断"), i18n.T("内核意外退出，重新启动失败。")), 10*time.Minute)
}

func manyMessages(t *testing.T, api *fake.Fake) {
	usualMessages(t, api)
	tellBefore(api, app.NewNotice(app.EvBackupPaused, i18n.T("自动备份已暂停"), i18n.T("WebDAV 地址变了，需要你确认。")), time.Hour)
	tellBefore(api, app.NewNotice(app.EvSyncDataConfirm, i18n.T("订阅数据需要你确认"), ""), time.Hour)
	tellBefore(api, app.NewNotice(app.EvTUNFailed, i18n.T("TUN 模式未开启"), ""), time.Hour)
	for i := range 12 {
		n := app.NewNotice(app.EvCoreUpdated, i18n.Tf("内核已更新到 %s", "1.19."+string(rune('a'+i))), "")
		tellBefore(api, n, time.Duration(i)*time.Hour)
	}
}

func longMessages(t *testing.T, api *fake.Fake) {
	usualMessages(t, api)
	tellBefore(api, app.NewNotice(app.EvSubInvalid,
		"ExtremelyLongSubscriptionNameWithoutAnySpaces_0123456789_0123456789_0123456789 · Hong Kong 01",
		"dial tcp: lookup sub.example.com: no such host; context deadline exceeded (Client.Timeout exceeded while awaiting headers); dial tcp: lookup sub.example.com: no such host; context deadline exceeded").
		About("x").Because(errors.New("line 1")), 2*time.Minute)
}

// swipeMessage pulls the row of title by dx with a finger, and lets go.
func swipeMessage(t *testing.T, tt *ui.Tester, title string, dx float32) {
	t.Helper()
	r, ok := tt.Find(title)
	if !ok {
		t.Fatalf("no %q: %q", title, tt.Texts())
	}
	pull(tt, r.X+r.W/2, r.Y+r.H/2, dx)
}

// pull is a finger that goes dx aside from x, y, and rests there before it
// lets go.
func pull(tt *ui.Tester, x, y, dx float32) {
	tt.FingerDown(x, y)
	for i := range 6 {
		pass(tt, 30*time.Millisecond)
		tt.FingerMove(x+dx*float32(i+1)/6, y)
		tt.Frame()
	}
	pass(tt, 300*time.Millisecond)
	tt.FingerUp(x+dx, y)
	tt.Frame()
	pass(tt, time.Second)
	tt.Frame()
	tt.Frame()
}
