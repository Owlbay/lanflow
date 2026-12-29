package view

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/subs"
)

func notice(ev app.EventID, title string) app.Notice { return app.NewNotice(ev, title, "") }

// ended withdraws n.
func ended(n app.Notice) app.Notice {
	n.Resolved = true
	return n
}

// bellSays is what the bell tells a screen reader: how many wait, or that
// there is something new.
func bellSays(t *testing.T, tt *ui.Tester) string {
	t.Helper()
	tt.Frame()
	a, ok := tt.AccessByRole(ui.RoleButton, i18n.T("消息|页"))
	if !ok {
		t.Fatalf("no bell: %q", tt.Texts())
	}
	// The tooltip, the name again, comes first, as on every button of an icon.
	return strings.TrimPrefix(strings.TrimPrefix(a.Description, a.Name), "\n")
}

func clickBell(t *testing.T, tt *ui.Tester) {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleButton, i18n.T("消息|页"))
	if !ok {
		t.Fatalf("no bell: %q", tt.Texts())
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	settle(tt)
}

// settle lets what moves, a panel on its way out too, come to its end.
func settle(tt *ui.Tester) {
	tt.Frame()
	pass(tt, time.Second)
	tt.Frame()
}

// TestBellCounts: the number at the bell is that of what waits for the user;
// what only happened is a dot, and nothing beside a number.
func TestBellCounts(t *testing.T) {
	api, s, tt := newSketch(t)
	if got := bellSays(t, tt); got != "" {
		t.Fatalf("without messages the bell says %q", got)
	}
	tell := func(n app.Notice, want string) {
		t.Helper()
		api.PushNotice(n)
		told(s)
		if got := bellSays(t, tt); got != want {
			t.Fatalf("after %s the bell says %q, want %q", n.Event, got, want)
		}
	}
	tell(notice(app.EvConnRecovered, "恢复过"), "未读")
	tell(notice(app.EvProxyLost, "代理丢了"), "1 条待处理")
	tell(notice(app.EvCoreUpdated, "内核新了"), "1 条待处理")
	tell(notice(app.EvSyncPending, "同步等着"), "2 条待处理")
	tell(ended(notice(app.EvProxyLost, "")), "1 条待处理")
	tell(ended(notice(app.EvSyncPending, "")), "未读")
	if !tt.HasText("搜索") || tt.HasText("99+") {
		t.Fatalf("%q", tt.Texts())
	}
	for range 101 {
		api.PushNotice(notice(app.EvSubInvalid, "没通过").About(string(rune('一' + len(api.Messages().Pending)))))
	}
	told(s)
	if got := bellSays(t, tt); got != "101 条待处理" || !tt.HasText("99+") {
		t.Fatalf("with 101 the bell says %q: %q", got, tt.Texts())
	}
}

// TestMessagesReadOnOpen: opening the panel makes everything read. The dots of
// what was new stay until it closes, and what comes while it is open is read
// too.
func TestMessagesReadOnOpen(t *testing.T) {
	api, s, tt := newSketch(t)
	unread := func() (n int) {
		m := api.Messages()
		for _, x := range append(m.Pending, m.Recent...) {
			if !x.Read {
				n++
			}
		}
		return n
	}
	dots := func() (n int) {
		tt.Frame()
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleImage && a.Name == "未读" {
				n++
			}
		}
		return n
	}
	api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
	api.PushNotice(notice(app.EvProxyLost, "代理丢了"))
	told(s)
	tt.Frame()
	if unread() != 2 {
		t.Fatalf("%d unread before the panel opened", unread())
	}
	clickBell(t, tt)
	if !tt.HasText("恢复过") || !tt.HasText("代理丢了") || unread() != 0 || dots() != 2 {
		t.Fatalf("open: %d unread, %d dots: %q", unread(), dots(), tt.Texts())
	}
	api.PushNotice(notice(app.EvCoreUpdated, "内核新了"))
	tt.Frame()
	tt.Frame()
	if unread() != 0 || dots() != 3 {
		t.Fatalf("one more while open: %d unread, %d dots", unread(), dots())
	}
	clickBell(t, tt)
	if s.msgs.open || tt.HasText("恢复过") {
		t.Fatalf("the bell does not close it: %q", tt.Texts())
	}
	clickBell(t, tt)
	if dots() != 0 {
		t.Fatalf("%d dots as it opens again", dots())
	}
}

// TestMessageGoesOnceResolved: what waits for the user goes by itself, with
// the panel open.
func TestMessageGoesOnceResolved(t *testing.T) {
	api, s, tt := newSketch(t)
	n := notice(app.EvProxyLost, "代理丢了")
	api.PushNotice(n)
	told(s)
	clickBell(t, tt)
	if !tt.HasText("待处理") || !tt.HasText("代理丢了") || !tt.HasText("重新打开") {
		t.Fatalf("%q", tt.Texts())
	}
	api.PushNotice(ended(n))
	settle(tt)
	if tt.HasText("代理丢了") || tt.HasText("待处理") || !tt.HasText("没有消息") {
		t.Fatalf("resolved, and still %q", tt.Texts())
	}
}

// TestMessagesPanelCloses: Escape, a press elsewhere and ⌘K's row.
func TestMessagesPanelCloses(t *testing.T) {
	_, s, tt := newSketch(t)
	clickBell(t, tt)
	if !tt.HasText("没有消息") {
		t.Fatalf("no panel: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.msgs.open {
		t.Fatal("Escape leaves it open")
	}
	clickBell(t, tt)
	tt.ClickAt(900, 700)
	tt.Frame()
	if s.msgs.open {
		t.Fatal("a press beside it leaves it open")
	}
	s.OpenSearch()
	tt.Frame()
	tt.Type("消息")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if s.pal.open || !s.msgs.open || !tt.HasText("没有消息") {
		t.Fatalf("the search: %v, 消息: %v, %q", s.pal.open, s.msgs.open, tt.Texts())
	}
}

// TestNoCardWhileMessagesShow: with the panel open, what is kept there shows
// there alone.
func TestNoCardWhileMessagesShow(t *testing.T) {
	api, _, tt := newSketch(t)
	count := func(text string) (n int) {
		for _, x := range tt.Texts() {
			if x == text {
				n++
			}
		}
		return n
	}
	clickBell(t, tt)
	api.PushNotice(notice(app.EvProxyLost, "代理丢了"))
	settle(tt)
	if n := count("代理丢了"); n != 1 {
		t.Fatalf("it shows %d times: %q", n, tt.Texts())
	}
	api.PushNotice(notice(app.EvHARPartial, "HAR 少了")) // not kept
	settleToast(tt)
	if !tt.HasText("HAR 少了") {
		t.Fatalf("what is not kept shows nowhere: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	api.PushNotice(notice(app.EvSyncPending, "同步等着"))
	settleToast(tt)
	if !tt.HasText("同步等着") {
		t.Fatalf("closed, and no card: %q", tt.Texts())
	}
}

// opened is a window that opens after what happened before.
func opened(t *testing.T, before func(*fake.Fake)) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	api := fake.NewInstant()
	before(api)
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "", false })
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	settleToast(tt)
	return api, s, tt
}

// titles are the notices of a test that show, by title.
func titles(tt *ui.Tester, of ...string) (out []string) {
	for _, x := range of {
		if tt.HasText(x) {
			out = append(out, x)
		}
	}
	return out
}

// TestWindowOpensWithOneCard: what piled up shows as one card at most, the
// most urgent that still holds.
func TestWindowOpensWithOneCard(t *testing.T) {
	at := func(n app.Notice, ago time.Duration) app.Notice {
		n.At = time.Now().Add(-ago)
		return n
	}
	lost, stale := notice(app.EvProxyLost, "代理丢了"), notice(app.EvBackupStale, "备份停了")
	switched, down := notice(app.EvFixedSwitched, "换了节点"), notice(app.EvConnDown, "断了")
	applied := notice(app.EvApplyPartial, "少了一项")
	all := []string{"代理丢了", "备份停了", "换了节点", "断了", "少了一项", "恢复过", "没更新", "没通过", "HAR 少了"}
	for _, tc := range []struct {
		name string
		told []app.Notice
		want string
	}{
		{"nothing", nil, ""},
		{"the latest of two", []app.Notice{at(lost, time.Hour), at(stale, time.Minute)}, "备份停了"},
		{"the order they came in does not count", []app.Notice{at(stale, time.Minute), at(lost, time.Hour)}, "备份停了"},
		{"a failure before news", []app.Notice{at(lost, time.Hour), at(notice(app.EvHARPartial, "HAR 少了"), time.Second)}, "代理丢了"},
		{"news that is over is kept alone", []app.Notice{switched}, ""},
		{"news that nothing keeps", []app.Notice{notice(app.EvHARPartial, "HAR 少了")}, "HAR 少了"},
		{"over by now", []app.Notice{lost, ended(lost)}, ""},
		{"the page says it", []app.Notice{down}, ""},
		{"the page says it, not the other", []app.Notice{at(lost, time.Hour), down}, "代理丢了"},
		{"recent, but it holds", []app.Notice{applied}, "少了一项"},
		{"pills and records", []app.Notice{notice(app.EvConnRecovered, "恢复过"), notice(app.EvSubFailed, "没更新")}, ""},
		{"no dialog", []app.Notice{func() app.Notice {
			n := notice(app.EvSubInvalid, "没通过")
			n.Form = app.FormDialog
			return n
		}()}, "没通过"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s, tt := opened(t, func(api *fake.Fake) {
				for _, n := range tc.told {
					api.PushNotice(n)
				}
			})
			if got := strings.Join(titles(tt, all...), " "); got != tc.want {
				t.Fatalf("shows %q, want %q", got, tc.want)
			}
			if s.invalidOpen {
				t.Fatal("opens with a dialog")
			}
		})
	}
}

// TestPendingCardWithoutBacklog: the service no longer has the notice to give,
// as after a day, but it still holds.
func TestPendingCardWithoutBacklog(t *testing.T) {
	_, _, tt := opened(t, func(api *fake.Fake) {
		api.PushNotice(notice(app.EvProxyLost, "代理丢了"))
		api.TakeNotices()
	})
	if !tt.HasText("代理丢了") {
		t.Fatalf("no card: %q", tt.Texts())
	}
}

// TestShownAgainWithOneCard: what came while the window was hidden is one card
// too, and nothing from before comes again.
func TestShownAgainWithOneCard(t *testing.T) {
	api, s, tt := opened(t, func(*fake.Fake) {})
	api.PushNotice(notice(app.EvBackupStale, "备份停了"))
	settleToast(tt)
	if !tt.HasText("备份停了") {
		t.Fatalf("no card while the window is open: %q", tt.Texts())
	}
	pass(tt, time.Minute)
	s.setBackground(true)
	s.setBackground(false)
	settleToast(tt)
	if got := titles(tt, "备份停了"); len(got) != 0 {
		t.Fatalf("shown again, %q again", got)
	}
	s.setBackground(true)
	for _, n := range []app.Notice{notice(app.EvSyncPending, "同步等着"), notice(app.EvFixedSwitched, "换了节点"), notice(app.EvTUNFailed, "TUN 没开")} {
		api.PushNotice(n)
	}
	s.setBackground(false)
	settleToast(tt)
	if got := titles(tt, "同步等着", "换了节点", "TUN 没开"); len(got) != 1 || got[0] != "TUN 没开" {
		t.Fatalf("shown again with %q", got)
	}
	// From then on each has its own.
	api.PushNotice(notice(app.EvProxyLost, "代理丢了"))
	settleToast(tt)
	if !tt.HasText("代理丢了") {
		t.Fatalf("no card any more: %q", tt.Texts())
	}
}

// TestIgnoreMessage: 忽略 in the menu of a row that waits, by the pointer and
// the keyboard; what only happened has none.
func TestIgnoreMessage(t *testing.T) {
	api, s, tt := newSketch(t)
	api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
	api.PushNotice(notice(app.EvProxyLost, "代理丢了"))
	bare := notice(app.EvSyncPending, "同步等着")
	bare.Actions = [2]app.NoticeAction{} // the row itself takes the focus
	api.PushNotice(bare)
	told(s)
	clickBell(t, tt)
	menu := func(title string) {
		t.Helper()
		if err := tt.RightClick(title); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	menu("恢复过")
	if tt.HasText("忽略") {
		t.Fatal("what only happened can be ignored")
	}
	menu("代理丢了")
	click(t, tt, "忽略")
	settle(tt)
	if tt.HasText("代理丢了") || !tt.HasText("同步等着") || !s.msgs.open || len(api.Messages().Pending) != 1 {
		t.Fatalf("ignored: open %v, %q", s.msgs.open, tt.Texts())
	}
	for range 12 {
		tt.Key(0, ui.KeyTab)
		tt.Key(ui.Shift, ui.KeyF10)
		settle(tt)
		if tt.HasText("忽略") {
			break
		}
	}
	click(t, tt, "忽略")
	settle(tt)
	if len(api.Messages().Pending) != 0 {
		t.Fatalf("not by the keyboard: %q", tt.Texts())
	}
}

// TestClearMessages: 清除 empties 最近 alone, and can be taken back until its
// notification goes.
func TestClearMessages(t *testing.T) {
	api, s, tt := newSketch(t)
	api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
	api.PushNotice(notice(app.EvProxyLost, "代理丢了"))
	told(s)
	clickBell(t, tt)
	click(t, tt, "清除")
	settleToast(tt)
	if tt.HasText("恢复过") || !tt.HasText("代理丢了") || !tt.HasText("已清除") {
		t.Fatalf("cleared: %q", tt.Texts())
	}
	if a, ok := tt.AccessByRole(ui.RoleButton, "清除"); !ok || !a.Disabled {
		t.Fatalf("with nothing left, 清除 is %+v", a)
	}
	click(t, tt, "撤销")
	settle(tt)
	clickBell(t, tt)
	if m := api.Messages(); len(m.Recent) != 1 || len(m.Pending) != 1 || !tt.HasText("恢复过") {
		t.Fatalf("taken back: %+v, %q", m, tt.Texts())
	}
	click(t, tt, "清除")
	pass(tt, 10*time.Second)
	settle(tt)
	if m := api.Messages(); len(m.Recent) != 0 || len(m.Pending) != 1 || tt.HasText("恢复过") {
		t.Fatalf("in the end: %+v, %q", m, tt.Texts())
	}
}

// clearedTwice is the panel with 恢复过 cleared, and then 内核新了.
func clearedTwice(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	api, s, tt := newSketch(t)
	api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
	told(s)
	clickBell(t, tt)
	r, _ := tt.Find("清除")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2) // twice, by accident
	s.clearMessages()                // or before the button is built anew
	if n := len(s.clears); n != 1 {
		t.Fatalf("two clicks clear %d times", n)
	}
	api.PushNotice(notice(app.EvCoreUpdated, "内核新了"))
	settle(tt)
	if got := titles(tt, "恢复过", "内核新了"); len(got) != 1 || got[0] != "内核新了" {
		t.Fatalf("what comes after 清除: %q", got)
	}
	click(t, tt, "清除")
	settle(tt)
	if got := titles(tt, "恢复过", "内核新了"); len(got) != 0 || len(api.Messages().Recent) != 2 {
		t.Fatalf("cleared again: %q", got)
	}
	return api, s, tt
}

// TestClearMessagesAgain: ⌘Z takes back one 清除 after the other, the latest
// first, and among the other deletions; nothing is lost on the way.
func TestClearMessagesAgain(t *testing.T) {
	undo := func(tt *ui.Tester) {
		tt.Key(ui.Cmd, ui.KeyZ)
		settle(tt)
	}
	t.Run("the latest first", func(t *testing.T) {
		api, _, tt := clearedTwice(t)
		undo(tt)
		if got := titles(tt, "恢复过", "内核新了"); len(got) != 1 || got[0] != "内核新了" {
			t.Fatalf("⌘Z: %q", got)
		}
		undo(tt)
		if got := titles(tt, "恢复过", "内核新了"); len(got) != 2 {
			t.Fatalf("⌘Z twice: %q", got)
		}
		pass(tt, 10*time.Second)
		settle(tt)
		if n := len(api.Messages().Recent); n != 2 {
			t.Fatalf("%d are left later", n)
		}
	})
	t.Run("the first with all after it", func(t *testing.T) {
		api, _, tt := clearedTwice(t)
		click(t, tt, "撤销") // that of the first notification
		pass(tt, 10*time.Second)
		settle(tt)
		if n := len(api.Messages().Recent); n != 2 {
			t.Fatalf("%d are left later", n)
		}
	})
	t.Run("a window that goes", func(t *testing.T) {
		api, s, tt := clearedTwice(t)
		s.env.FlushUndo()
		settle(tt)
		if n := len(api.Messages().Recent); n != 0 || len(s.clears) != 0 {
			t.Fatalf("%d are left", n)
		}
	})
	t.Run("among deletions", func(t *testing.T) {
		api, s, tt := newSketch(t)
		rule := false
		s.env.Undoable(env.Undo{Key: "rule", Title: "规则", Revert: func() { rule = true }, Commit: func() error { return nil }})
		api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
		told(s)
		clickBell(t, tt)
		click(t, tt, "清除")
		settle(tt)
		undo(tt)
		if !tt.HasText("恢复过") || rule {
			t.Fatalf("⌘Z takes back the rule: %v, %q", rule, tt.Texts())
		}
		undo(tt)
		if !rule {
			t.Fatal("⌘Z again does not take back the rule")
		}
	})
}

// failingReads is a service whose ReadMessages fails as often as fail says.
type failingReads struct {
	*fake.Fake
	fail, calls int
}

func (a *failingReads) ReadMessages(through uint64) error {
	if a.calls++; a.fail > 0 {
		a.fail--
		return errors.New("disconnected")
	}
	return a.Fake.ReadMessages(through)
}

// TestMessagesReadAgain: what could not be marked as read is with the next
// news of the service, as when it is connected again, and not before; with 消息
// closed by then too, but without what came since.
func TestMessagesReadAgain(t *testing.T) {
	for _, open := range []bool{true, false} {
		api := &failingReads{Fake: fake.NewInstant(), fail: 2}
		s := New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
		api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
		told(s)
		clickBell(t, tt)
		if !open {
			clickBell(t, tt)
		}
		calls := func(when string, want int, unread bool) {
			t.Helper()
			for range 5 {
				s.Redraw()
				settle(tt)
			}
			if api.calls != want || api.Messages().UnreadRecent() != unread {
				t.Fatalf("%s, open %v: read %d times, unread %v; want %d, %v", when, open, api.calls, api.Messages().UnreadRecent(), want, unread)
			}
		}
		calls("failed", 1, true)
		s.onChange(app.TopicMessages)
		calls("failed again", 2, true)
		if open {
			s.onChange(app.TopicMessages)
			calls("connected again", 3, false)
			continue
		}
		api.PushNotice(notice(app.EvCoreUpdated, "内核新了"))
		calls("something new", 3, true)
		if m := api.Messages().Recent; m[0].Title != "内核新了" || m[0].Read || !m[1].Read {
			t.Fatalf("read are %+v", m)
		}
		if got := bellSays(t, tt); got != "未读" {
			t.Fatalf("the bell says %q", got)
		}
		s.onChange(app.TopicMessages)
		calls("nothing left to mark", 3, true)
	}
}

// TestClearMessagesCount: what happened four times, is cleared and happens
// again is there once, while that can be taken back and once it is done; taken
// back, it is there five times.
func TestClearMessagesCount(t *testing.T) {
	for _, back := range []bool{true, false} {
		api, s, tt := newSketch(t)
		again := func() { api.PushNotice(notice(app.EvConnRecovered, "恢复过")) }
		for range 4 {
			again()
		}
		told(s)
		clickBell(t, tt)
		says := func(when, want string) {
			t.Helper()
			settle(tt)
			if !s.msgs.open {
				clickBell(t, tt)
			}
			var got []string
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleGroup && strings.HasPrefix(a.Name, "恢复过") {
					got = append(got, strings.TrimSuffix(a.Name, "，未读"))
				}
			}
			if strings.Join(got, "|") != want {
				t.Fatalf("%s: %q, want %q", when, got, want)
			}
		}
		says("before", "恢复过 ×4")
		click(t, tt, "清除")
		says("cleared", "")
		again()
		says("again", "恢复过")
		click(t, tt, "清除")
		again()
		says("cleared twice, and again", "恢复过")
		again()
		says("and again", "恢复过 ×2")
		if back {
			tt.Key(ui.Cmd, ui.KeyZ)
			says("the second taken back", "恢复过 ×3")
			tt.Key(ui.Cmd, ui.KeyZ)
			says("both taken back", "恢复过 ×7")
		}
		pass(tt, 10*time.Second)
		settle(tt)
		want := map[bool]int{true: 7, false: 2}[back]
		if m := api.Messages().Recent; len(m) != 1 || m[0].Count != want {
			t.Fatalf("in the end, taken back %v: %+v", back, m)
		}
		says("in the end", "恢复过 ×"+strconv.Itoa(want))
	}
}

// TestClearMessagesTwiceNotes: after two 清除 every 撤销 there is, one after the
// other, brings all back, and closing every notification clears all, however
// many there are and in whatever order.
func TestClearMessagesTwiceNotes(t *testing.T) {
	press := func(tt *ui.Tester, name string, last bool) bool {
		var at []ui.Rect
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == name && a.Bounds.H > 0 {
				at = append(at, a.Bounds)
			}
		}
		if len(at) == 0 {
			return false
		}
		r := at[0]
		if last {
			r = at[len(at)-1]
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		settle(tt)
		return true
	}
	for _, last := range []bool{false, true} {
		for button, want := range map[string]int{"撤销": 2, "关闭": 0} {
			api, s, tt := clearedTwice(t)
			n := 0
			for press(tt, button, last) {
				if n++; n > 5 {
					t.Fatalf("%s does not go", button)
				}
			}
			if n == 0 && button == "撤销" { // a notification may have no 关闭, and goes by itself
				t.Fatalf("no 撤销: %q", tt.Texts())
			}
			pass(tt, 10*time.Second)
			settle(tt)
			if s.env.CanUndo() {
				t.Errorf("%s, the last first %v: something is left to take back", button, last)
			}
			if got := len(api.Messages().Recent); got != want {
				t.Errorf("%s, the last first %v: %d are left, want %d", button, last, got, want)
			}
		}
	}
}

// TestMessagesByKeyboard: every stop in the panel has a name, and the focus
// stays in the panel as messages are ignored, resolved and cleared.
func TestMessagesByKeyboard(t *testing.T) {
	api, s, tt := newSketch(t)
	one, two, three := notice(app.EvProxyLost, "甲"), notice(app.EvSyncPending, "乙"), notice(app.EvBackupStale, "丙")
	three.Detail = "三天没有备份。"
	for _, n := range []app.Notice{one, two, three, notice(app.EvConnRecovered, "恢复过")} {
		api.PushNotice(n)
	}
	told(s)
	clickBell(t, tt)
	on := func(what, want string) {
		t.Helper()
		if a, _ := focused(tt); a.Name != want {
			t.Fatalf("%s: the focus is on %q, want %q", what, a.Name, want)
		}
	}
	tab := func(to string) {
		t.Helper()
		for range 12 {
			tt.Key(0, ui.KeyTab)
			a, ok := focused(tt)
			if !ok || a.Name == "" {
				t.Fatalf("a stop without a name: %+v", a)
			}
			if a.Name == to {
				return
			}
		}
		t.Fatalf("Tab does not reach %q", to)
	}
	ignore := func() {
		t.Helper()
		tt.Key(ui.Shift, ui.KeyF10)
		settle(tt)
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		settle(tt)
	}
	// The latest first: 丙, 乙, 甲.
	tab("需要处理，乙，未读")
	ignore()
	on("乙 ignored", "需要处理，甲，未读")
	ignore()
	on("甲, the last, ignored", "失败，丙，三天没有备份。，未读")
	api.PushNotice(ended(three))
	settle(tt)
	on("the only one resolved", "消息")
	tab("清除")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if len(s.clears) != 1 {
		t.Fatal("清除 by the keyboard does nothing")
	}
	on("cleared", "消息")
	api.PushNotice(notice(app.EvTUNFailed, "丁"))
	settle(tt)
	tab("失败，丁，未读")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a, _ := focused(tt); s.msgs.open || a.Name != "消息" || a.Role != ui.RoleButton {
		t.Fatalf("Escape: open %v, the focus on %+v", s.msgs.open, a)
	}
}

// TestMessagesLeaveFocusAlone: a message that goes does not take the focus from
// where the user has it.
func TestMessagesLeaveFocusAlone(t *testing.T) {
	api, s, tt := newSketch(t)
	one := notice(app.EvProxyLost, "甲")
	api.PushNotice(one)
	api.PushNotice(notice(app.EvSyncPending, "乙"))
	told(s)
	clickBell(t, tt)
	for range 12 {
		tt.Key(0, ui.KeyTab)
		if a, _ := focused(tt); a.Name == "需要处理，甲，未读" {
			break
		}
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab) // out of the panel
	was, _ := focused(tt)
	api.PushNotice(ended(one))
	settle(tt)
	if a, _ := focused(tt); a.Name != was.Name || strings.HasPrefix(was.Name, "需要处理") {
		t.Fatalf("the focus goes from %q to %q", was.Name, a.Name)
	}
}

// TestMessageSays: the level of one of 最近 too, but not that it is just there.
func TestMessageSays(t *testing.T) {
	_, s, _ := newSketch(t)
	partial := notice(app.EvApplyPartial, "少了一项")
	partial.Detail = "系统代理没有更新。"
	for _, tc := range []struct {
		m    app.Message
		want string
	}{
		{app.Message{Notice: partial, Read: true}, "需要处理，少了一项，系统代理没有更新。"},
		{app.Message{Notice: notice(app.EvConnDown, "断了")}, "失败，断了，未读"},
		{app.Message{Notice: func() app.Notice { n := notice(app.EvConnRecovered, "恢复过"); n.Count = 3; return n }(), Read: true}, "恢复过 ×3"},
	} {
		if got := s.messageSays(tc.m); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// TestMessageButtons: every button of the notices that wait does something.
func TestMessageButtons(t *testing.T) {
	_, s, _ := newSketch(t)
	for _, ev := range []app.EventID{
		app.EvVPNDown, app.EvVPNTaken, app.EvConnUnstable, app.EvConnDown, app.EvConnStuck, app.EvHelperSilent, app.EvHelperReinstall,
		app.EvTUNFailed, app.EvProxyLost, app.EvDNSNotRestored, app.EvDNSNotSet, app.EvRollback, app.EvRecovery, app.EvExitNode, app.EvTailscaleLogin,
		app.EvSubStale, app.EvSubInvalid, app.EvWiFiFailed, app.EvChainBroken, app.EvBackupStale, app.EvBackupPaused, app.EvSyncPending, app.EvSyncCopies,
		app.EvSyncRefused, app.EvSyncDataConfirm, app.EvAgentAsks, app.EvCertExpired, app.EvAuthNeeded, app.EvSettingsFile,
	} {
		n := notice(ev, "x")
		if n.Record != app.RecordPending {
			t.Errorf("%s does not wait", ev)
		}
		for _, a := range n.Actions {
			if a == app.NoAction || a == app.ActDetails {
				continue
			}
			if s.noticeAction(n, a) == nil {
				t.Errorf("%s: %s does nothing", ev, a)
			}
		}
	}
}

// TestMessageButtonRuns: a button that mends it leaves the panel open, one
// that leads elsewhere closes it.
func TestMessageButtonRuns(t *testing.T) {
	api, s, tt := newSketch(t)
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	api.PushNotice(notice(app.EvConnDown, "断了"))
	told(s)
	clickBell(t, tt)
	click(t, tt, "重新启动")
	settle(tt)
	if st := api.Status(); st.Core != "running" || !s.msgs.open {
		t.Fatalf("重新启动: the core is %s, the panel open: %v", st.Core, s.msgs.open)
	}
	click(t, tt, "查看日志")
	settle(tt)
	if s.Page() != env.Logs || s.msgs.open {
		t.Fatalf("查看日志: %s, the panel open: %v", s.Page(), s.msgs.open)
	}
	refused := notice(app.EvSyncRefused, "没加载")
	refused.Raw = "line 3: bad"
	api.PushNotice(refused)
	told(s)
	clickBell(t, tt)
	click(t, tt, "查看原因")
	settle(tt)
	if !tt.HasText("line 3: bad") || s.msgs.open {
		t.Fatalf("查看原因: %q", tt.Texts())
	}
}

// TestPhoneMessages: 更多's first row says how many wait, and pushes the page,
// from which each way back leads to 更多.
func TestPhoneMessages(t *testing.T) { mobileLooks(t, testPhoneMessages) }

func testPhoneMessages(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	more := func() phoneTabItem { return s.phoneButtons()[4] }
	api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
	told(s)
	tt.Frame()
	if b := more(); b.Dot != dotUnread || b.Note != "未读" {
		t.Fatalf("something new: %+v", b)
	}
	tapTab(t, tt, "更多")
	if _, says := moreRows(s, tt); says["消息"] != "未读" {
		t.Fatalf("更多 says %q", says["消息"])
	}
	api.PushNotice(notice(app.EvVPNDown, "断了"))
	api.PushNotice(notice(app.EvSyncPending, "同步等着"))
	told(s)
	tt.Frame()
	if b := more(); b.Dot != dotPending || b.Note != "2 条待处理" {
		t.Fatalf("two wait: %+v", b)
	}
	if _, says := moreRows(s, tt); says["消息"] != "2 条待处理" || !tt.HasText("2 条待处理") {
		t.Fatalf("更多 says %q", says["消息"])
	}
	back := func(how string, do func()) {
		t.Helper()
		phoneClick(t, tt, "消息")
		if !s.msgs.page || s.phoneTitle() != "消息" || !tt.HasText("断了") || !tt.HasText("恢复过") || api.Messages().UnreadRecent() {
			t.Fatalf("消息 shows %q", tt.Texts())
		}
		do()
		settlePhone(tt)
		if s.msgs.page || !s.phoneHub || s.phoneTitle() != "更多" {
			t.Fatalf("%s shows %q", how, s.phoneTitle())
		}
	}
	back("the button", func() { click(t, tt, "返回") })
	back("the system's back", func() { tt.Key(0, ui.KeyBack) })
	back("the tab", func() { tapTab(t, tt, "更多") })
	if !env.Material() {
		back("a pull from the edge", func() { pull(tt, 5, 400, 200) })
		phoneClick(t, tt, "消息")
		pull(tt, 5, 400, 60)
		if !s.msgs.page {
			t.Fatal("a short pull goes back")
		}
		if r, _ := tt.Find("断了"); r.X < 16 || r.X > 100 {
			t.Fatalf("a short pull leaves the page at %v", r)
		}
		tapTab(t, tt, "更多")
	}
	// Another page takes its place.
	phoneClick(t, tt, "消息")
	click(t, tt, "查看改动")
	settlePhone(tt)
	if s.msgs.page || s.Page() != env.Settings || s.phoneHub {
		t.Fatalf("查看改动 shows %q", s.phoneTitle())
	}
}

// TestSwipeToIgnore: a row that waits, swiped to the left, leaves 忽略 in
// sight, one row at a time; up and down the list scrolls.
func TestSwipeToIgnore(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"phone", newPhoneSketch},
		{"tablet", func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, s, tt := tc.open(t)
			api.PushNotice(notice(app.EvConnRecovered, "恢复过"))
			api.PushNotice(notice(app.EvVPNDown, "断了"))
			api.PushNotice(notice(app.EvSyncPending, "同步等着"))
			told(s)
			s.OpenMessages()
			settle(tt)
			// Where the row with this button is: its title leaves the panel.
			at := func(button string) float32 {
				r, _ := tt.Find(button)
				return r.X
			}
			down, sync := at("重新连接"), at("查看改动")
			swipeMessage(t, tt, "恢复过", -120)
			if tt.HasText("忽略") {
				t.Fatal("what only happened can be ignored")
			}
			swipeMessage(t, tt, "断了", -20)
			if tt.HasText("忽略") || at("重新连接") != down {
				t.Fatalf("a short swipe leaves the row at %v", at("重新连接"))
			}
			swipeMessage(t, tt, "断了", -80)
			if !tt.HasText("忽略") || at("重新连接") != down-ignoreWidth || len(api.Messages().Pending) != 2 {
				t.Fatalf("a swipe leaves the row at %v", at("重新连接"))
			}
			swipeMessage(t, tt, "同步等着", -80)
			settle(tt)
			if at("重新连接") != down || at("查看改动") != sync-ignoreWidth {
				t.Fatalf("another swiped leaves them at %v and %v", at("重新连接"), at("查看改动"))
			}
			r, _ := tt.Find("忽略")
			tapAt(tt, r)
			settle(tt)
			if p := api.Messages().Pending; len(p) != 1 || p[0].Title != "断了" || tt.HasText("忽略") {
				t.Fatalf("忽略 leaves %+v: %q", p, tt.Texts())
			}
		})
	}
}

// TestMessagesFollowTheLayout: the page of a phone and the panel of a tablet
// are the same thing, over the page that was there.
func TestMessagesFollowTheLayout(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	api, s, tt := newTabletSketch(t, 1180, 820)
	api.PushNotice(notice(app.EvVPNDown, "断了"))
	told(s)
	for _, p := range []env.Page{env.Overview, env.Proxies, env.Logs} {
		s.navigate(p, "")
		clickBell(t, tt)
		resize(tt, 390, 820)
		if !s.msgs.page || s.msgs.open || !tt.HasText("断了") || s.phoneTitle() != "消息" {
			t.Fatalf("narrow: %+v, %q", s.msgs, tt.Texts())
		}
		resize(tt, 820, 1180)
		if s.msgs.page || !s.msgs.open || !tt.HasText("断了") || s.Page() != p {
			t.Fatalf("wide again: %s was %s, open %v", s.Page(), p, s.msgs.open)
		}
		clickBell(t, tt)
		resize(tt, 390, 820)
		if s.phoneHub || s.Page() != p {
			t.Fatalf("closed, and narrow: %s was %s, 更多 %v", s.Page(), p, s.phoneHub)
		}
		resize(tt, 820, 1180)
	}
	// Where the user went meanwhile stays.
	clickBell(t, tt)
	resize(tt, 390, 820)
	tapTab(t, tt, "订阅")
	resize(tt, 820, 1180)
	if s.Page() != env.Subs || s.msgs.open {
		t.Fatalf("after 订阅: %s, open %v", s.Page(), s.msgs.open)
	}
}

// TestPhoneMessagesEdge: from the left edge of the screen a finger goes back,
// upright and on its side, and scrolls the list up and down.
func TestPhoneMessagesEdge(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	open := func(side bool) (*Shell, *ui.Tester) {
		api, s, tt := newPhoneSketch(t)
		if side {
			tt.SetSize(844, 390)
			tt.SetInsets(0, 47, 21, 47)
		}
		manyMessages(t, api)
		told(s)
		s.OpenMessages()
		settle(tt)
		return s, tt
	}
	for _, x := range []float32{3, 20, 50} {
		s, tt := open(true)
		pull(tt, x, 200, 60)
		if !s.msgs.page {
			t.Fatalf("on its side, a short pull from %v goes back", x)
		}
		pull(tt, x, 200, 400)
		if s.msgs.page || !s.phoneHub {
			t.Errorf("on its side, a pull from %v does not go back", x)
		}
	}
	for _, x := range []float32{8, 195} {
		s, tt := open(false)
		was, _ := tt.Find("待处理")
		tt.FingerDown(x, 600)
		for i := range 10 {
			pass(tt, 16*time.Millisecond)
			tt.FingerMove(x, 600-20*float32(i+1))
			tt.Frame()
		}
		tt.FingerUp(x, 400)
		settle(tt)
		if now, ok := tt.Find("待处理"); ok && now.H > 0 && now.Y > was.Y-100 || !s.msgs.page {
			t.Errorf("a finger up from x %v: 待处理 from %v to %v", x, was, now)
		}
		// Down the list the edge is one still.
		s.phoneScroll(phoneMsgsPage).ScrollTo(0, 900, ui.Animation{})
		settle(tt)
		if y := s.phoneScroll(phoneMsgsPage).Y; y < 500 {
			t.Fatalf("scrolled by %v", y)
		}
		pull(tt, 5, 600, 300)
		if s.msgs.page {
			t.Error("a pull down the list does not go back")
		}
	}
	// With nothing in it, the page is an edge all the way down too.
	_, s, tt := newPhoneSketch(t)
	s.OpenMessages()
	settle(tt)
	tt.Wheel(195, 400, 0, 300)
	settle(tt)
	if y := s.phoneScroll(phoneMsgsPage).Y; y != 0 {
		t.Errorf("an empty page scrolls by %v", y)
	}
	pull(tt, 5, 600, 300)
	if s.msgs.page {
		t.Error("an empty page does not go back")
	}
}

// TestSwipeLeavesButtons: 忽略 is under the row. What a short swipe showed of
// it is not in the way of the row's own button.
func TestSwipeLeavesButtons(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for _, wait := range []time.Duration{0, 100, 300, 500, 800} {
		api, s, tt := newPhoneSketch(t)
		usualMessages(t, api)
		told(s)
		s.OpenMessages()
		settle(tt)
		r, _ := tt.Find("另一台设备的改动没有通过验证，还没加载。")
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.FingerDown(x, y)
		for i := range 6 {
			pass(tt, 16*time.Millisecond)
			tt.FingerMove(x-5*float32(i+1), y)
			tt.Frame()
		}
		pass(tt, 150*time.Millisecond)
		tt.FingerUp(x-30, y)
		for range int(wait / (10 * time.Millisecond)) {
			pass(tt, 10*time.Millisecond)
			tt.Frame()
		}
		b, _ := tt.Find("查看改动")
		tapAt(tt, b)
		settlePhone(tt)
		if n := len(api.Messages().Pending); n != 2 || s.Page() != env.Settings || s.msgs.page {
			t.Errorf("%v after a short swipe, 查看改动: %d pending, %s, 消息 %v", wait, n, s.Page(), s.msgs.page)
		}
	}
}

// TestMessagesTouch: a finger reaches everything of 消息.
func TestMessagesTouch(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newPhoneSketch(t)
		tt.SetSize(360, 780)
		usualMessages(t, api)
		told(s)
		s.OpenMessages()
		settle(tt)
		checkTouchTargets(t, tt, "消息")
	})
}

// TestMessagesFit: neither long words nor large text run out of the panel or
// the page, in any language.
func TestMessagesFit(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	opens := []func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester){
		newSketch, newPhoneSketch,
		func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 744, 1133) },
	}
	for li, lang := range i18n.Languages {
		i18n.SetLang(lang)
		scales := []float32{1, 2}
		if li == 0 {
			scales = []float32{1, 1.5, 2}
		}
		for _, scale := range scales {
			for _, open := range opens {
				api, s, tt := open(t)
				speak(t, api, lang)
				if s.env.Phone {
					tt.SetSize(360, 780)
				}
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				longMessages(t, api)
				told(s)
				s.OpenMessages()
				settle(tt)
				if logs, _ := tt.Find(i18n.T("查看日志")); scale >= 1.5 || lang == i18n.ZH {
					start, _ := tt.Find(i18n.T("重新启动"))
					if stacked := start.Y < logs.Y; stacked != (scale >= 1.5) {
						t.Errorf("%s ×%v, %v: 重新启动 at %v, 查看日志 at %v", lang, scale, s.form, start, logs)
					}
				}
				var in ui.Rect
				if s.env.Phone {
					in = ui.Rect{X: 16, W: 328, H: 780}
				} else {
					p, ok := tt.AccessByRole(ui.RoleDialog, i18n.T("消息|页"))
					if !ok {
						t.Fatalf("no panel: %q", tt.Texts())
					}
					in = p.Bounds
				}
				ours := []string{i18n.T("待处理"), i18n.T("最近"), i18n.T("清除"), i18n.T("查看原因"), i18n.T("查看日志"), i18n.T("重新启动"), i18n.T("同步需要你确认")}
				for _, x := range tt.Texts() {
					if !slices.Contains(ours, x) && !strings.HasPrefix(x, "Extremely") && !strings.HasPrefix(x, "dial tcp") {
						continue
					}
					r, _ := tt.Find(x)
					if r.X < in.X-0.5 || r.X+r.W > in.X+in.W+0.5 {
						t.Errorf("%s ×%v, %v: %q is at %v, out of %v", lang, scale, s.form, x, r, in)
					}
				}
			}
		}
	}
}

// TestMessageWhen words the time of a message.
func TestMessageWhen(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.Local)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-time.Hour), "08:30"},
		{now.Add(-10 * time.Hour), "昨天 23:30"},
		{now.AddDate(0, 0, -2), "2025-12-30"},
	} {
		if got := messageWhen(tc.at, now); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.at, got, tc.want)
		}
	}
	if got := messageWhen(now.AddDate(0, 2, 1), now.AddDate(0, 2, 5)); got != "3月2日" {
		t.Errorf("this year: %q", got)
	}
}

// TestMessagesTakeCards: 消息, as it opens, takes the place of the cards that
// say what it has as well, which does not close them for the user. What it does
// not have stays: a failure that is kept nowhere, what goes on, and a deletion.
func TestMessagesTakeCards(t *testing.T) {
	open := func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester, openIt, closeIt func()) {
		t.Helper()
		live(tt)
		s.setActive(true)
		s.navigate(env.Subs, "")
		after(tt, time.Second)
		// One that was ignored is not in 消息, though its card may still show.
		for _, n := range []app.Notice{notice(app.EvProxyLost, "代理丢了"), notice(app.EvSyncPending, "同步等着"), notice(app.EvCoreUpdated, "内核新了"), notice(app.EvDNSNotSet, "忽略过")} {
			api.PushNotice(n)
			after(tt, 100*time.Millisecond)
		}
		for _, m := range api.Messages().Pending {
			if m.Title == "忽略过" {
				if err := api.IgnoreMessage(m.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		s.toast(failure("没有记录"))
		s.toast(env.Note{Level: env.Doing, Title: "还在做"})
		d := deletionOf("A", nil)
		s.env.Undoable(d.Undo)
		after(tt, time.Second)
		var closed int
		for _, m := range s.notes.cards {
			if m.notice != nil {
				m.OnClose = func() { closed++ }
			}
		}
		if len(s.notes.cards) != 4 { // the core's is only kept
			t.Fatalf("%d cards wait, want 4", len(s.notes.cards))
		}
		pending := len(api.Messages().Pending)
		openIt()
		after(tt, time.Second)
		if !s.messagesShown() {
			t.Fatal("消息 does not open")
		}
		var cards []string
		for _, m := range s.notes.cards {
			cards = append(cards, m.Title)
		}
		if !slices.Equal(cards, []string{"忽略过", "没有记录"}) || closed != 0 {
			t.Errorf("with 消息 open there are %q, %d told as closed", cards, closed)
		}
		if !tt.HasText("没有记录") || !tt.HasText("还在做") || !tt.HasText("已删除「A」") || d.committed != 0 {
			t.Errorf("something else went: %q", tt.Texts())
		}
		if !tt.HasText("代理丢了") || !tt.HasText("内核新了") {
			t.Errorf("not in 消息: %q", tt.Texts())
		}
		// They were unread as it opened, and still wait for the user.
		m := api.Messages()
		if len(m.Pending) != pending || len(s.msgs.fresh) != 3 {
			t.Errorf("%d wait, %d dots; want %d and 3", len(m.Pending), len(s.msgs.fresh), pending)
		}
		closeIt()
		after(tt, 500*time.Millisecond)
		if s.messagesShown() || len(s.notes.cards) != 2 {
			t.Errorf("closed, shown %v: %d cards, want 2", s.messagesShown(), len(s.notes.cards))
		}
		// What comes now has a card again.
		api.PushNotice(notice(app.EvVPNDown, "断了"))
		after(tt, 500*time.Millisecond)
		if len(s.notes.cards) != 3 {
			t.Errorf("after it closed another one has no card: %q", tt.Texts())
		}
	}
	api, s, tt := newSketch(t)
	open(t, api, s, tt, func() { clickBell(t, tt) }, func() { tt.Key(0, ui.KeyEscape) })
	mobileLooks(t, func(t *testing.T) {
		more := func(tt *ui.Tester) func() {
			return func() { tapNote(tt, button(t, tt, i18n.Tf("另有 %d 条", 3)), 20*time.Millisecond) }
		}
		api, s, tt := newTabletSketch(t, 1180, 820)
		open(t, api, s, tt, more(tt), func() { s.closeMessages(); tt.Frame() })
		api, s, tt = newPhoneSketch(t)
		open(t, api, s, tt, more(tt), func() { s.phoneBack(); tt.Frame() })
		api, s, tt = newPhoneSketch(t)
		open(t, api, s, tt, func() { tapTab(t, tt, "更多"); after(tt, time.Second); click(t, tt, i18n.T("消息|页")) }, func() { s.phoneBack(); tt.Frame() })
	})
}

// TestFailureKeptWhenAway: what the user did in the window and what fails once
// they have left it is in 最近, for its card may go unread; what fails in front of
// them, and what goes well, is not.
func TestFailureKeptWhenAway(t *testing.T) {
	api, s, tt := newSketch(t)
	boom := errors.New("disk full")
	for _, tc := range []struct {
		name  string
		front bool
		err   error
		want  int
	}{{"in front", true, boom, 0}, {"away, done", false, nil, 0}, {"away", false, boom, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(api.Messages().Recent)
			s.setActive(tc.front)
			s.env.Try("设置没有保存", func() error { return tc.err }, func() { s.note("已保存") })
			tt.Frame()
			got := api.Messages()
			if len(got.Recent)-before != tc.want || len(got.Pending) != 0 {
				t.Fatalf("recent %+v, pending %+v", got.Recent, got.Pending)
			}
			if tc.want == 1 && (got.Recent[0].Title != "设置没有保存" || got.Recent[0].Raw != "disk full" || got.Recent[0].Level != app.NoticeFailed) {
				t.Errorf("kept %+v", got.Recent[0])
			}
			if tc.want == 0 {
				return
			}
			if len(s.notes.cards) != 1 {
				t.Fatalf("%d cards, want one for when they are back", len(s.notes.cards))
			}
			// Back, it is not said twice: 消息 has it instead of the card.
			s.setActive(true)
			clickBell(t, tt)
			after(tt, time.Second)
			if len(s.notes.cards) != 0 || !tt.HasText("设置没有保存") {
				t.Errorf("with 消息 open: %d cards, %q", len(s.notes.cards), tt.Texts())
			}
		})
	}
}

// TestFailureKeptAsItCloses: a deletion that the closing window carries out, and
// that fails, is in 消息 by the time Close returns: then the window's process
// ends. The window is still said to be in front.
func TestFailureKeptAsItCloses(t *testing.T) {
	api := fake.NewInstant()
	s := New(api, Options{Mac: true, Remote: true})
	s.setActive(true)
	s.env.Undoable(deletionOf("A", errors.New("disk full")).Undo)
	s.Close()
	if got := api.Messages().Recent; len(got) != 1 || got[0].Level != app.NoticeFailed {
		t.Errorf("kept %+v", got)
	}
}

// TestRefusalNotKept: the user who answers the system's prompt with no has the
// window in front again only after the answer. That is not kept, for they know.
func TestRefusalNotKept(t *testing.T) {
	for _, back := range []bool{true, false} {
		api := fake.NewInstant()
		s := New(api, Options{Mac: true})
		t.Cleanup(s.Close)
		s.setActive(false)
		s.toast(env.Note{Level: env.Attention, Title: "钥匙串没有授权"})
		s.setActive(back)
		s.waitKept(5 * time.Second)
		if got := len(api.Messages().Recent); (got == 0) != back {
			t.Errorf("back %v: %d kept", back, got)
		}
	}
}
