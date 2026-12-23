package logs_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
	"lanflow/internal/rpc/rpctest"
	"lanflow/internal/seqring"
	"lanflow/internal/view"
	"lanflow/internal/view/env"
	"lanflow/internal/view/logs"
)

// ringAPI is a core log the test writes and the page empties.
type ringAPI struct {
	*fake.Fake
	mu      sync.Mutex
	logs    seqring.Ring[model.LogEntry] // numbered as the service numbers it
	emptied int
	at      time.Time
	// onEmptied, if not nil, runs right after the log was emptied.
	onEmptied func()
}

func (a *ringAPI) Logs() []model.LogEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.logs.OldestFirst()
}

func (a *ringAPI) LogsSince(since uint64, limit int) model.LogPage {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.logs.Since(since, limit)
	return model.LogPage{Entries: p.Items, Cursor: p.Cursor, Reset: p.Reset, More: p.More}
}

func (a *ringAPI) ClearLogs() {
	a.mu.Lock()
	a.logs.Reset()
	a.emptied++
	a.mu.Unlock()
	a.Fake.ClearLogs() // reports the change
	if a.onEmptied != nil {
		a.onEmptied()
	}
}

func (a *ringAPI) add(lines ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, l := range lines {
		a.at = a.at.Add(time.Second)
		a.logs.Push(model.LogEntry{Time: a.at, Level: "info", Payload: l})
	}
}

func newRingAPI() *ringAPI {
	return &ringAPI{Fake: fake.NewInstant(), logs: seqring.New[model.LogEntry](1000),
		at: time.Date(2026, 11, 8, 10, 0, 0, 0, time.Local)}
}

// setBack turns the clock of the lines to come back by d.
func (a *ringAPI) setBack(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.at = a.at.Add(-d)
}

func (a *ringAPI) times() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.emptied
}

// TestUndoClearLogs: 清空 leaves out what there was and shows what comes
// after; 撤销 brings the old lines back in their order; left alone, the log
// is emptied after 6 seconds and the lines since 清空 stay.
func TestUndoClearLogs(t *testing.T) {
	api := newRingAPI()
	api.add("old-1", "old-2", "old-3")
	s := view.New(api, view.Options{})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, 1180, 780)
	s.Env().Navigate(env.Logs, "")
	tt.Frame()
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("click %q: %v\n%q", text, err, tt.Texts())
		}
		tt.Advance(500 * time.Millisecond)
	}
	// shows checks that the lines are these, from the top down.
	shows := func(what string, want ...string) {
		t.Helper()
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		y := float32(0)
		for _, l := range []string{"old-1", "old-2", "old-3", "new-1", "new-2", "new-3"} {
			r, ok := tt.Find(l)
			if ok != slices.Contains(want, l) {
				t.Fatalf("%s: %q shows: %v, want %q", what, l, ok, want)
			}
			if ok {
				if r.Y <= y {
					t.Fatalf("%s: %q is out of order", what, l)
				}
				y = r.Y
			}
		}
	}
	clearAll := func() {
		t.Helper()
		click(i18n.T("更多"))
		click(i18n.T("清空"))
	}

	// emptied is how many times the log was emptied, once what 清空 has under
	// way off the UI thread is done.
	emptied := func() int {
		s.Env().WaitUndo(0)
		return api.times()
	}

	clearAll()
	shows("cleared")
	api.add("new-1")
	shows("a line after 清空", "new-1")
	click(i18n.T("撤销|删除"))
	shows("taken back", "old-1", "old-2", "old-3", "new-1")
	tt.Advance(10 * time.Second)
	if emptied() != 0 {
		t.Fatal("taken back, the log was emptied all the same")
	}

	tt.Move(600, 300) // off the notification, whose time it stops
	clearAll()
	api.add("new-2")
	tt.Advance(4 * time.Second)
	if emptied() != 0 {
		t.Fatal("emptied before the 6 seconds were over")
	}
	tt.Advance(3 * time.Second)
	if n := emptied(); n != 1 {
		t.Fatalf("emptied %d times after 6 seconds", n)
	}
	shows("emptied", "new-2")
	api.add("new-3")
	shows("and on", "new-2", "new-3")

	// A second 清空 while one waits makes that one final.
	clearAll()
	api.add("old-1")
	clearAll()
	if n := emptied(); n < 2 {
		t.Fatalf("the first of two was not carried out: %d", n)
	}
	click(i18n.T("撤销|删除"))
	shows("the second taken back", "old-1")
}

// clearPage is the 日志 page in the shell over a log of old-1 and old-2.
func clearPage(t *testing.T) (api *ringAPI, s *view.Shell, tt *ui.Tester, click func(string)) {
	t.Helper()
	api = newRingAPI()
	api.add("old-1", "old-2")
	s, tt, click = openLogs(t, api)
	return api, s, tt, click
}

// openLogs is the 日志 page in the shell over api.
func openLogs(t *testing.T, api app.API) (s *view.Shell, tt *ui.Tester, click func(string)) {
	t.Helper()
	s = view.New(api, view.Options{})
	t.Cleanup(s.Close)
	tt = ui.NewTester(s.View, 1180, 780)
	s.Env().Navigate(env.Logs, "")
	tt.Frame()
	return s, tt, func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("click %q: %v\n%q", text, err, tt.Texts())
		}
		tt.Advance(500 * time.Millisecond)
	}
}

// commit lets the 6 seconds of 撤销 pass and waits for the log to be emptied,
// which happens on a goroutine the Tester's clock knows nothing of.
func commit(t *testing.T, api *ringAPI, s *view.Shell, tt *ui.Tester) {
	t.Helper()
	n := api.times()
	tt.Move(600, 300) // off the notification, whose time it stops
	tt.Advance(8 * time.Second)
	s.Env().WaitUndo(0)
	tt.Frame()
	if api.times() != n+1 {
		t.Fatalf("emptied %d times, want %d", api.times(), n+1)
	}
}

// The lines the page holds itself go when the log is cleared elsewhere (⌘K,
// another window).
func TestClearElsewhere(t *testing.T) {
	api, s, tt, click := clearPage(t)
	click(i18n.T("更多"))
	click(i18n.T("清空"))
	api.add("new-1")
	commit(t, api, s, tt)
	api.add("new-2")
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("new-1") || !tt.HasText("new-2") {
		t.Fatalf("after 清空: %q", tt.Texts())
	}
	api.ClearLogs()
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("new-1") || tt.HasText("new-2") || !tt.HasText(i18n.T("暂无日志")) {
		t.Fatalf("cleared elsewhere, lines stay: %q", tt.Texts())
	}
}

// Emptying the log adds no unread line to a paused page, and 撤销 on a paused
// page brings the old lines back.
func TestClearPaused(t *testing.T) {
	api, s, tt, click := clearPage(t)
	click(i18n.T("暂停"))
	click(i18n.T("更多"))
	click(i18n.T("清空"))
	click(i18n.T("撤销|删除"))
	if !tt.HasText("old-1") || !tt.HasText("old-2") {
		t.Fatalf("taken back while paused: %q", tt.Texts())
	}
	tt.Move(600, 300)
	click(i18n.T("更多"))
	click(i18n.T("清空"))
	commit(t, api, s, tt)
	tt.Advance(time.Second)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.Contains(s, "条新日志") {
			t.Fatalf("no line came in, yet %q", s)
		}
	}
	api.add("new-1")
	api.ClearAppLogs() // a tick of TopicLogs that brings this log nothing
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(i18n.Tn(1, "+%d 条新日志", 1)) {
		t.Fatalf("one line came in: %q", tt.Texts())
	}
}

// A clock set back does not hide the lines that come after 清空.
func TestClearClockSetBack(t *testing.T) {
	api, s, tt, click := clearPage(t)
	click(i18n.T("更多"))
	click(i18n.T("清空"))
	api.setBack(time.Hour)
	api.add("new-1")
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("new-1") || tt.HasText("old-1") {
		t.Fatalf("while 撤销 waits: %q", tt.Texts())
	}
	commit(t, api, s, tt)
	api.setBack(time.Hour)
	api.add("new-2")
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("new-1") || !tt.HasText("new-2") {
		t.Fatalf("emptied: %q", tt.Texts())
	}
}

// 清空 on a paused page drops the copy it shows also when the log was cleared
// elsewhere meanwhile.
func TestClearPausedElsewhere(t *testing.T) {
	api, _, tt, click := clearPage(t)
	click(i18n.T("暂停"))
	api.ClearLogs()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("old-1") {
		t.Fatalf("a paused page keeps its lines: %q", tt.Texts())
	}
	click(i18n.T("更多"))
	click(i18n.T("清空"))
	if tt.HasText("old-1") || tt.HasText("old-2") || !tt.HasText(i18n.T("暂无日志")) {
		t.Fatalf("清空 did nothing: %q", tt.Texts())
	}
}

// Emptying keeps the lines the window has not heard of yet. It reads the
// service through a client that keeps what it read until the service reports
// a change, which it does up to 100 ms after a line; here a line is never
// reported.
func TestClearKeepsLatest(t *testing.T) {
	api := newRingAPI()
	api.add("old-1", "old-2")
	srv := rpctest.StartAPI(t, nil, func(*fake.Fake) app.API { return api })
	// As the window connects (split.Connect).
	c, err := remote.Dial(context.Background(), remote.Options{DataDir: srv.Dir, Client: rpc.KindUI, Version: "test",
		Cache: true, Incremental: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	s, tt, click := openLogs(t, c)
	click(i18n.T("更多"))
	click(i18n.T("清空"))
	if tt.HasText("old-1") {
		t.Fatalf("not cleared: %q", tt.Texts())
	}
	api.add("new-1")
	tt.Frame()
	if tt.HasText("new-1") {
		t.Fatal("the window heard of the line: the test shows nothing")
	}
	commit(t, api, s, tt)
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("new-1") || tt.HasText("old-1") {
		t.Fatalf("emptied: %q", tt.Texts())
	}
}

// pagedLogs is the 日志 page alone over api, whose commits run as commits is
// called: the service may be slow to empty a log.
func pagedLogs(api app.API) (e *env.Env, p *logs.Page, tt *ui.Tester, commits func()) {
	var held []func()
	e = &env.Env{API: api, Kit: env.Basic(), Mac: true, Redraw: func() {},
		Arg: func(env.Page) string { return "" }, Go: func(fn func()) { held = append(held, fn) }}
	p = logs.New(e)
	return e, p, ui.NewTester(p.View, 1000, 700), func() {
		for len(held) > 0 {
			fn := held[0]
			held = held[1:]
			fn()
		}
	}
}

// A second 清空 while the first is still being carried out loses no line that
// came after it, whichever of the two emptied the log.
func TestClearTwiceKeepsNewLines(t *testing.T) {
	api := newRingAPI()
	e, p, tt, commits := pagedLogs(api)
	shows := func(what string, want ...string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		var got []string
		for _, l := range []string{"old-1", "new-1", "new-2", "new-3", "between", "new-4"} {
			if tt.HasText(l) {
				got = append(got, l)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}
	api.add("old-1")
	shows("at first", "old-1")
	p.Clear()
	api.add("new-1")
	shows("cleared once", "new-1")
	p.Clear() // the first is final, but not carried out yet
	api.add("new-2")
	shows("cleared twice", "new-2")
	commits()
	if api.times() != 1 {
		t.Fatalf("emptied %d times", api.times())
	}
	shows("the first carried out", "new-2")
	api.add("new-3")
	shows("and on", "new-2", "new-3")

	e.UndoLast()
	shows("the second taken back", "new-1", "new-2", "new-3")
	p.Clear()
	e.FlushUndo()
	commits()
	api.add("new-4")
	shows("cleared for good", "new-4")
}

// Three in a row: the second is carried out as the third waits, after a line
// that came as the first emptied the log.
func TestClearThriceKeepsNewLines(t *testing.T) {
	api := newRingAPI()
	_, p, tt, commits := pagedLogs(api)
	api.add("old-1")
	p.Clear()
	api.add("new-1")
	p.Clear()
	api.add("new-2")
	p.Clear()
	api.add("new-3")
	api.onEmptied = func() {
		api.onEmptied = nil
		api.add("between")
	}
	commits()
	tt.Frame()
	tt.Frame()
	if api.times() != 2 {
		t.Fatalf("emptied %d times", api.times())
	}
	if tt.HasText("new-1") || tt.HasText("new-2") || !tt.HasText("new-3") || !tt.HasText("between") {
		t.Fatalf("shows %q", tt.Texts())
	}
}
