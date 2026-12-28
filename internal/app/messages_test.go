package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/sysdns"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// keeping is a harness whose service keeps its messages in a file.
func keeping(t *testing.T) (*harness, *testClock) {
	t.Helper()
	h := newHarness(t, nil)
	clock := fakeClock(h)
	h.s.opt = h.s.opt.KeepMessages()
	h.s.openMessages()
	// Without automatic backups the next run withdraws what is about them.
	save(t, h, func(set *model.Settings) {
		set.WebDAV.URL, set.WebDAV.AutoBackup = "https://dav.example.com", model.WebDAVDaily
	})
	return h, clock
}

// restart is the next run in the same data directory, as NewService makes it.
func restart(t *testing.T, h *harness, clock *testClock) *Service {
	t.Helper()
	must(t, h.s.msgs.Flush())
	o := h.s.opt.KeepMessages()
	d := nextDeps(h.s)
	d.now = clock.now
	s, err := newServiceWith(o, d)
	must(t, err)
	t.Cleanup(s.Shutdown)
	s.resumeNotices(o.Notices)
	return s
}

func titles(ms []Message) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.Title)
	}
	return out
}

func wantMessages(t *testing.T, m Messages, pending, recent []string) {
	t.Helper()
	if p, r := titles(m.Pending), titles(m.Recent); !slices.Equal(p, pending) || !slices.Equal(r, recent) {
		t.Fatalf("待处理 %q, 最近 %q; want %q, %q", p, r, pending, recent)
	}
}

func messagesPath(h *harness) string { return filepath.Join(h.dir, messagesFile) }

func TestMessagesPersist(t *testing.T) {
	t.Run("across a restart", func(t *testing.T) {
		h, clock := keeping(t)
		h.s.Raise(NewNotice(EvProxyLost, "代理", "说明"))
		h.s.Raise(NewNotice(EvProxyLost, "代理", "说明"))
		h.s.Raise(NewNotice(EvCoreUpdated, "内核", ""))
		h.s.Raise(NewNotice(EvConnRestarting, "进行中", ""))
		h.s.Raise(NewNotice(EvHARPartial, "HAR", ""))
		seen := h.s.Messages()
		must(t, h.s.ReadMessages(seen.Pending[0].Seq))
		before := h.s.Messages()
		s := restart(t, h, clock)
		m := s.Messages()
		wantMessages(t, m, []string{"代理"}, []string{"内核"})
		p, was := m.Pending[0], before.Pending[0]
		if p.Count != 2 || p.Detail != "说明" || p.Actions != was.Actions || !p.At.Equal(was.At) || !p.Read || p.ID != was.ID {
			t.Errorf("came back as %+v\nwas %+v", p, was)
		}
		if !m.UnreadRecent() || m.Through != before.Through {
			t.Errorf("messages %+v", m)
		}
		if fi, err := os.Stat(messagesPath(h)); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
			t.Errorf("file %v, %v", fi, err)
		}
	})
	t.Run("a week, a hundred, and pending ones for good", func(t *testing.T) {
		h, clock := keeping(t)
		h.s.Raise(NewNotice(EvProxyLost, "代理", ""))
		h.s.Raise(NewNotice(EvSettingsFile, "设置", ""))
		h.s.Raise(NewNotice(EvCoreUpdated, "旧", ""))
		clock.pass(recentFor - time.Second)
		wantMessages(t, h.s.Messages(), []string{"设置", "代理"}, []string{"旧"})
		clock.pass(time.Second)
		wantMessages(t, h.s.Messages(), []string{"设置", "代理"}, []string{})
		for i := range maxRecent + 5 {
			h.s.Raise(NewNotice(EvCoreUpdated, fmt.Sprint(i), ""))
		}
		clock.pass(time.Hour)
		m := restart(t, h, clock).Messages()
		if len(m.Pending) != 2 || len(m.Recent) != maxRecent || m.Recent[0].Title != "104" || m.Recent[maxRecent-1].Title != "5" {
			t.Fatalf("%d and %d: %q", len(m.Pending), len(m.Recent), titles(m.Recent))
		}
	})
	t.Run("a damaged file", func(t *testing.T) {
		for _, data := range []string{"", "{", `{"Messages":[{"Title":"a"`, `[1]`, `{"Messages":[{"Title":7}]}`, "\x00\x00\x00", `{"Messages":[{}]}`,
			`{"Messages":[{"Event":"proxy.lost","Key":"proxy","Title":"a","Record":"pending"},{"Title":7}]}`} {
			h, clock := keeping(t)
			must(t, os.WriteFile(messagesPath(h), []byte(data), 0o600))
			s := restart(t, h, clock) // it starts
			wantMessages(t, s.Messages(), []string{}, []string{})
			s.Raise(NewNotice(EvProxyLost, "代理", ""))
			must(t, s.msgs.Flush())
			if got := OpenMessages(h.dir); got.damaged != nil || len(got.list) != 1 {
				t.Errorf("%q: not kept afterwards: %+v, %v", data, got.list, got.damaged)
			}
		}
	})
	t.Run("nothing to come back to", func(t *testing.T) {
		h, clock := keeping(t)
		h.s.Raise(NewNotice(EvAgentAsks, "允许吗？", "").About("1"))
		gone := NewNotice("gone.row", "以前的版本", "")
		gone.Record = RecordPending
		h.s.Raise(gone)
		wantMessages(t, restart(t, h, clock).Messages(), []string{}, []string{})
	})
}

// Every field of a notice comes back for Options.Notices, one added later too.
func TestMessagesWholeNotice(t *testing.T) {
	n := NewNotice(EvProxyLost, "代理", "说明").About("id").ForCase("this one")
	v := reflect.ValueOf(&n).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		switch name := v.Type().Field(i).Name; {
		case name == "Resolved" || !f.IsZero() || !v.Type().Field(i).IsExported():
		case f.Type() == reflect.TypeFor[time.Time]():
			f.Set(reflect.ValueOf(time.Unix(1_700_000_000, 5).UTC()))
		case f.Kind() == reflect.String:
			f.SetString("x")
		case f.Kind() == reflect.Bool:
			f.SetBool(true)
		case f.Kind() == reflect.Int:
			f.SetInt(3)
		case f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.String:
			f.Set(reflect.ValueOf([]string{"s1", "s2"}))
		default:
			t.Fatalf("give %s a value here", name)
		}
	}
	dir := t.TempDir()
	st := OpenMessages(dir)
	st.Add(n)
	must(t, st.Flush())
	if got := OpenMessages(dir).Standing(); len(got) != 1 || !reflect.DeepEqual(got[0], n) {
		t.Fatalf("came back as %+v\nwas %+v", got, n)
	}
}

// The power may go at any moment of a write: the file that was there is not
// touched before the new one is whole.
func TestMessagesWriteWhole(t *testing.T) {
	h, clock := keeping(t)
	h.s.Raise(NewNotice(EvProxyLost, "代理", ""))
	must(t, h.s.msgs.Flush())
	path := messagesPath(h)
	before, err := os.ReadFile(path)
	must(t, err)
	// Another name of the same file sees what is written into it.
	same := path + ".same"
	if err := os.Link(path, same); err != nil {
		t.Skip(err)
	}
	h.s.Raise(NewNotice(EvBackupPaused, "备份", ""))
	must(t, h.s.msgs.Flush())
	if got, _ := os.ReadFile(same); string(got) != string(before) {
		t.Fatalf("written into the old file: %s", got)
	}
	if now, _ := os.ReadFile(path); string(now) == string(before) {
		t.Fatal("not written")
	}
	// What a write that was cut off leaves behind is not read.
	f, err := fsx.CreateTemp(path, 0o600)
	must(t, err)
	_, _ = f.WriteString(`{"Messages":[{"Ti`)
	f.Close()
	wantMessages(t, restart(t, h, clock).Messages(), []string{"备份", "代理"}, []string{})
}

// A file that cannot be written costs the messages nothing until the next
// start, and is tried again.
func TestMessagesNotWritten(t *testing.T) {
	h, _ := keeping(t)
	must(t, os.MkdirAll(filepath.Join(messagesPath(h), "x"), 0o700)) // a directory in its place
	h.s.Raise(NewNotice(EvProxyLost, "代理", ""))
	if err := h.s.IgnoreMessage(h.s.Messages().Pending[0].ID); err == nil || !strings.Contains(err.Error(), "没能保存消息") {
		t.Fatalf("error %v", err)
	}
	wantMessages(t, h.s.Messages(), []string{}, []string{})
	must(t, os.RemoveAll(messagesPath(h)))
	must(t, h.s.msgs.Flush())
	if st := OpenMessages(h.dir); len(st.list) != 1 || !st.list[0].Ignored {
		t.Fatalf("file has %+v", st.list)
	}
}

func TestMessagesResolved(t *testing.T) {
	h, clock := keeping(t)
	h.s.Raise(NewNotice(EvSubInvalid, "甲", "").About("s1"))
	h.s.Raise(NewNotice(EvSubInvalid, "乙", "").About("s2"))
	h.s.Raise(NewNotice(EvBackupFailed, "备份", ""))
	h.s.Raise(NewNotice(EvConnDown, "中断", ""))
	h.s.SettleAbout(UntilSubValid, "s1")
	h.s.Settle(UntilCoreRuns, UntilBackedUp)
	// 待处理 goes; what happened stays in 最近.
	wantMessages(t, h.s.Messages(), []string{"乙"}, []string{"备份"})

	// Resolved while Lanflow was not running, or by the next run.
	h.s.Raise(NewNotice(EvRecovery, "上次的代理", ""))
	h.s.Raise(NewNotice(EvConnDown, "中断", ""))
	s := restart(t, h, clock)
	wantMessages(t, s.Messages(), []string{"中断"}, []string{"备份"})
	s.Settle(UntilCoreRuns)
	wantMessages(t, s.Messages(), []string{}, []string{"备份"})
	must(t, s.msgs.Flush())
	wantMessages(t, OpenMessages(h.dir).Messages(clock.now()), []string{}, []string{"备份"})
}

// A withdrawal cannot reach the messages before what it withdraws, which would
// then be pending for good: a notice is not there for Settle until the messages
// have it.
func TestMessagesInOrder(t *testing.T) {
	h := newHarness(t, nil)
	st := &h.s.notes
	h.s.msgs.mu.Lock() // holds Raise up on its way into the messages
	done := make(chan struct{})
	go func() { h.s.Raise(NewNotice(EvProxyLost, "代理", "")); close(done) }()
	for held := 0; held < 50; time.Sleep(time.Millisecond) {
		if !st.mu.TryLock() {
			held++
			continue
		}
		raised := len(st.live) > 0
		st.mu.Unlock()
		if raised {
			h.s.msgs.mu.Unlock()
			t.Fatal("Settle could overtake the notice")
		}
		held = 0
	}
	h.s.msgs.mu.Unlock()
	<-done
	h.s.Settle(UntilProxySettled)
	wantMessages(t, h.s.Messages(), []string{}, []string{})
}

func TestMessagesRead(t *testing.T) {
	h, clock := keeping(t)
	h.s.Raise(NewNotice(EvBackupFailed, "备份", ""))
	h.s.Raise(NewNotice(EvConnRecovered, "恢复", ""))
	seen := h.s.Messages().Through
	h.s.Raise(NewNotice(EvCoreUpdated, "内核", ""))
	must(t, h.s.ReadMessages(seen))
	read := func() (out []string) {
		for _, m := range h.s.Messages().Recent {
			if m.Read {
				out = append(out, m.Title)
			}
		}
		return out
	}
	if got := read(); !slices.Equal(got, []string{"恢复", "备份"}) {
		t.Fatalf("read %q", got)
	}
	// The same failure going on is no news; another interruption is.
	clock.pass(time.Minute)
	h.s.Raise(NewNotice(EvBackupFailed, "备份", ""))
	h.s.Raise(NewNotice(EvConnRecovered, "恢复", ""))
	if got := read(); !slices.Equal(got, []string{"备份"}) {
		t.Fatalf("read %q", got)
	}
	h.s.Settle(UntilBackedUp)
	h.s.Raise(NewNotice(EvBackupFailed, "备份", ""))
	if got := read(); len(got) != 0 {
		t.Fatalf("a new failure counts as read: %q", got)
	}
}

func TestMessagesIgnore(t *testing.T) {
	h, clock := keeping(t)
	h.s.Raise(NewNotice(EvProxyLost, "代理", ""))
	h.s.Raise(NewNotice(EvSettingsFile, "设置", ""))
	h.s.Raise(NewNotice(EvCoreUpdated, "内核", ""))
	m := h.s.Messages()
	for _, x := range append(m.Pending, m.Recent...) {
		must(t, h.s.IgnoreMessage(x.ID))
	}
	wantMessages(t, h.s.Messages(), []string{}, []string{"内核"}) // 最近 is cleared, not ignored
	// It goes on, also in the next run, which knows since when.
	h.s.Raise(NewNotice(EvProxyLost, "代理", ""))
	s := restart(t, h, clock)
	clock.pass(time.Hour)
	s.Raise(NewNotice(EvProxyLost, "代理", ""))
	wantMessages(t, s.Messages(), []string{}, []string{"内核"})
	if n, _ := s.standing(EvProxyLost); n.Count != 3 {
		t.Fatalf("stands as %+v", n)
	}
	// It ended and began anew.
	s.Settle(UntilProxySettled)
	s.Raise(NewNotice(EvProxyLost, "代理", ""))
	wantMessages(t, s.Messages(), []string{"代理"}, []string{"内核"})
}

func TestMessagesClear(t *testing.T) {
	h, clock := keeping(t)
	h.s.Raise(NewNotice(EvProxyLost, "代理", ""))
	h.s.Raise(NewNotice(EvBackupFailed, "备份", ""))
	h.s.Raise(NewNotice(EvSubFailed, "订阅", ""))
	h.s.Raise(NewNotice(EvCoexist, "兼容", ""))
	shown := h.s.Messages().Through
	h.s.Raise(NewNotice(EvCoreUpdated, "内核", ""))
	must(t, h.s.ClearMessages(shown))
	wantMessages(t, h.s.Messages(), []string{"代理"}, []string{"内核"})
	if data, _ := os.ReadFile(messagesPath(h)); strings.Contains(string(data), "兼容") {
		t.Fatalf("cleared, but in the file: %s", data)
	}
	h.s.Settle(UntilSubsUpdated) // its end came in between
	must(t, h.s.RestoreMessages())
	wantMessages(t, h.s.Messages(), []string{"代理"}, []string{"内核", "兼容", "订阅", "备份"})
	must(t, h.s.RestoreMessages())
	wantMessages(t, h.s.Messages(), []string{"代理"}, []string{"内核", "兼容", "订阅", "备份"})

	// What happened again since is there once.
	must(t, h.s.ClearMessages(h.s.Messages().Through))
	h.s.Raise(NewNotice(EvCoexist, "兼容", ""))
	must(t, h.s.RestoreMessages())
	wantMessages(t, h.s.Messages(), []string{"代理"}, []string{"兼容", "内核", "订阅", "备份"})

	// Cleared, but the next run still counts from the first failure.
	must(t, h.s.ClearMessages(h.s.Messages().Through))
	clock.pass(staleAfter)
	s := restart(t, h, clock)
	wantMessages(t, s.Messages(), []string{"代理"}, []string{})
	s.tellBackupFailed(errors.New("x"))
	if _, ok := s.standing(EvBackupStale); !ok {
		t.Fatal("the day began again")
	}
}

// 近；满 24 小时转待.
func TestMessagesFailedForADay(t *testing.T) {
	h, clock := keeping(t)
	name := i18n.T("WebDAV 备份失败")
	h.s.tellBackupFailed(errors.New("x"))
	wantMessages(t, h.s.Messages(), []string{}, []string{name})
	clock.pass(staleAfter)
	h.s.tellBackupFailed(errors.New("x"))
	wantMessages(t, h.s.Messages(), []string{name}, []string{})
	h.s.tellBackupFailed(errors.New("x"))
	wantMessages(t, h.s.Messages(), []string{name}, []string{})
	h.s.Settle(UntilBackedUp)
	wantMessages(t, h.s.Messages(), []string{}, []string{})
	h.s.tellBackupFailed(errors.New("x"))
	wantMessages(t, h.s.Messages(), []string{}, []string{name})
}

// What the window tells by itself.
func TestKeepMessage(t *testing.T) {
	h, clock := keeping(t)
	update := NewNotice(EvAppUpdate, "Lanflow 有新版本 0.2.2", "")
	must(t, h.s.KeepMessage(update))
	failed := Notice{Key: "action", Level: NoticeFailed, Title: "没能导出", Raw: "https://u:p4ss@example.com/x"}
	must(t, h.s.KeepMessage(failed))
	must(t, h.s.KeepMessage(failed))
	must(t, h.s.KeepMessage(Notice{}))
	m := h.s.Messages()
	wantMessages(t, m, []string{}, []string{"没能导出", update.Title})
	if f := m.Recent[0]; f.Count != 2 || f.Level != NoticeFailed || strings.Contains(f.Raw, "p4ss") {
		t.Fatalf("kept %+v", f)
	}
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("shown again: %+v", ns)
	}
	must(t, h.s.ReadMessages(m.Through))
	clock.pass(24 * time.Hour)
	s := restart(t, h, clock)
	if _, ok := s.standing(EvAppUpdate); ok {
		t.Error("the service waits for the end of what it did not raise")
	}
	must(t, s.KeepMessage(update)) // still not installed
	if s.Messages().UnreadRecent() {
		t.Error("the same version is news again")
	}
	// Cleared, it stays away, and comes back with the rest.
	must(t, s.ClearMessages(s.Messages().Through))
	must(t, s.RestoreMessages())
	wantMessages(t, s.Messages(), []string{}, []string{update.Title, "没能导出"})
	must(t, s.ClearMessages(s.Messages().Through))
	for range 2 {
		clock.pass(recentFor)
		s = restart(t, h, clock)
		must(t, s.KeepMessage(update))
		wantMessages(t, s.Messages(), []string{}, []string{})
	}
	next := NewNotice(EvAppUpdate, "Lanflow 有新版本 0.2.3", "")
	must(t, s.KeepMessage(next))
	if m := s.Messages(); !m.UnreadRecent() || !slices.Equal(titles(m.Recent), []string{next.Title}) {
		t.Errorf("another version: %+v", m)
	}
}

// One row, ×N of the last seven days, whatever the service counts as one.
func TestMessagesCountUp(t *testing.T) {
	h, clock := keeping(t)
	s := h.s
	count := func(want int) {
		t.Helper()
		m := s.Messages().Recent
		if len(m) != 1 || m[0].Count != want || m[0].Read {
			t.Fatalf("got %+v, want one ×%d", m, want)
		}
	}
	again := func() { s.Raise(NewNotice(EvConnRecovered, "恢复", "")) }
	start := clock.now()
	again()
	again() // within the hour, as the service counts
	count(2)
	clock.pass(3 * time.Hour)
	again()
	count(3)
	must(t, s.ReadMessages(s.Messages().Through))
	clock.pass(2 * 24 * time.Hour)
	s = restart(t, h, clock)
	last := clock.now()
	again()
	count(4)
	if m := s.Messages().Recent[0]; !m.At.Equal(last) || !m.Since.Equal(start) {
		t.Fatalf("at %v since %v, want %v and %v", m.At, m.Since, last, start)
	}
	// Cleared and happened again: Restore has them all.
	must(t, s.ClearMessages(s.Messages().Through))
	again()
	count(1)
	must(t, s.RestoreMessages())
	count(5)
	// Those a week ago do not count, though the last one still does.
	clock.pass(start.Add(recentFor).Sub(clock.now()))
	count(3)
	clock.pass(3 * time.Hour)
	count(2)
	clock.pass(last.Add(recentFor).Sub(clock.now()))
	wantMessages(t, s.Messages(), []string{}, []string{})
	again()
	count(1)
	// What the window tells counts up the same way.
	must(t, s.ClearMessages(s.Messages().Through))
	for range 3 {
		must(t, s.KeepMessage(Notice{Key: "action", Title: "没能导出"}))
		clock.pass(5 * time.Hour)
	}
	count(3)
}

// TestMessagesClearedLate: the window has the service clear once that cannot be
// taken back any more. What happened again meanwhile stays, without the times
// that were cleared.
func TestMessagesClearedLate(t *testing.T) {
	h, clock := keeping(t)
	s := h.s
	again := func() { s.Raise(NewNotice(EvConnRecovered, "恢复", "")) }
	want := func(count int, since time.Time) {
		t.Helper()
		m := s.Messages().Recent
		if len(m) != 1 || m[0].Count != count || !m[0].Since.Equal(since) {
			t.Fatalf("got %+v, want one ×%d since %v", m, count, since)
		}
	}
	start := clock.now()
	for range 4 {
		again()
		clock.pass(time.Minute)
	}
	want(4, start)
	through := s.Messages().Through
	later := clock.now()
	again()
	clock.pass(time.Minute)
	again()
	want(6, start) // it was not told yet
	must(t, s.ClearMessages(through))
	want(2, later)
	must(t, s.RestoreMessages())
	want(6, start)
	// Those from before a restart are known by when they came too.
	s = restart(t, h, clock)
	h.s = s
	want(6, start)
	must(t, s.ClearMessages(through))
	want(2, later)
	s = restart(t, h, clock)
	h.s = s
	want(2, later)
	must(t, s.ClearMessages(through))
	want(2, later)
	// Nor is what came long ago told apart: it counts by the hour.
	for range 200 {
		clock.pass(time.Minute)
		again()
	}
	if n := len(s.msgs.list[len(s.msgs.list)-1].Times); n > 70 {
		t.Errorf("%d times are kept", n)
	}
	want(202, later)
}

// A file of a version that did not write down when each time came: they are
// from before all that come now.
func TestMessagesTimesWithoutSeq(t *testing.T) {
	h, clock := keeping(t)
	for range 3 {
		h.s.Raise(NewNotice(EvConnRecovered, "恢复", ""))
	}
	must(t, h.s.msgs.Flush())
	data, err := os.ReadFile(messagesPath(h))
	must(t, err)
	var file struct{ Messages []map[string]any }
	must(t, json.Unmarshal(data, &file))
	at := file.Messages[0]["Times"].([]any)[0].(map[string]any)["At"]
	file.Messages[0]["Times"] = []any{map[string]any{"At": at, "Count": 3}}
	data, err = json.Marshal(file)
	must(t, err)
	must(t, os.WriteFile(messagesPath(h), data, 0o600))
	s := restart(t, h, clock)
	through := s.Messages().Through
	s.Raise(NewNotice(EvConnRecovered, "恢复", ""))
	if m := s.Messages().Recent; len(m) != 1 || m[0].Count != 4 {
		t.Fatalf("got %+v, want one ×4", m)
	}
	must(t, s.ClearMessages(through))
	if m := s.Messages().Recent; len(m) != 1 || m[0].Count != 1 {
		t.Fatalf("cleared: got %+v, want one ×1", m)
	}
}

// Without a change nobody is told: who marks the messages as read on every
// change would never come to rest.
func TestMessagesChangedOnly(t *testing.T) {
	h, _ := keeping(t)
	var told atomic.Int32
	defer h.s.OnChange(func(tp Topic) {
		if tp == TopicMessages {
			told.Add(1)
		}
	})()
	quiet := func(what string, want bool, fn func()) {
		t.Helper()
		told.Store(0)
		fn()
		time.Sleep(5 * coalesceWindow / 2) // and the next one starts afresh
		if got := told.Load() > 0; got != want {
			t.Errorf("%s: told %v, want %v", what, got, want)
		}
	}
	quiet("a notice", true, func() { h.s.Raise(NewNotice(EvProxyLost, "代理", "")) })
	quiet("a recent one", true, func() { h.s.Raise(NewNotice(EvBackupFailed, "备份", "")) })
	quiet("one that is not kept", false, func() { h.s.Raise(NewNotice(EvConnRestarting, "进行中", "")) })
	quiet("its end", false, func() { h.s.Settle(UntilReconnected) })
	quiet("read", true, func() { must(t, h.s.ReadMessages(h.s.Messages().Through)) })
	quiet("read again", false, func() { must(t, h.s.ReadMessages(h.s.Messages().Through)) })
	id := h.s.Messages().Pending[0].ID
	quiet("ignored", true, func() { must(t, h.s.IgnoreMessage(id)) })
	quiet("ignored again", false, func() { must(t, h.s.IgnoreMessage(id)) })
	quiet("an ignored one again", false, func() { h.s.Raise(NewNotice(EvProxyLost, "代理", "")) })
	quiet("the end of an ignored one", false, func() { h.s.Settle(UntilProxySettled) })
	quiet("cleared", true, func() { must(t, h.s.ClearMessages(h.s.Messages().Through)) })
	quiet("cleared again", false, func() { must(t, h.s.ClearMessages(h.s.Messages().Through)) })
	quiet("nothing to restore", false, func() { must(t, h.s.RestoreMessages()) })
	quiet("nothing to keep", false, func() { must(t, h.s.KeepMessage(Notice{})) })
	quiet("kept", true, func() { must(t, h.s.KeepMessage(Notice{Key: "a", Title: "b"})) })

	defer h.s.OnChange(func(tp Topic) {
		if tp == TopicMessages {
			_ = h.s.ReadMessages(h.s.Messages().Through)
		}
	})()
	told.Store(0)
	h.s.Raise(NewNotice(EvCoexist, "兼容", ""))
	time.Sleep(8 * coalesceWindow)
	if n := told.Load(); n > 3 || h.s.Messages().UnreadRecent() {
		t.Errorf("told %d times of one notice, unread %v", n, h.s.Messages().UnreadRecent())
	}
}

// toldNow are the notices that wait to be shown, without the withdrawals.
func toldNow(s *Service) (out []Notice) {
	for _, n := range s.TakeNotices() {
		if !n.Resolved {
			out = append(out, n)
		}
	}
	return out
}

// What the previous run told and still stands is not told again; that the
// service sees it anew, knowing nothing of having told it, only counts.
func TestToldByThePreviousRun(t *testing.T) {
	copies := func(t *testing.T) (*harness, *testClock) {
		h, clock := keeping(t)
		save(t, h, func(set *model.Settings) { set.Sync.Mode, set.Sync.Dir = model.SyncFolder, t.TempDir() })
		h.s.noteConflicts([]string{"a"})
		if ns := toldNow(h.s); len(ns) != 1 || !ns[0].System {
			t.Fatalf("told %+v", ns)
		}
		clock.pass(time.Hour)
		return h, clock
	}
	t.Run("the same", func(t *testing.T) {
		h, clock := copies(t)
		s := restart(t, h, clock)
		s.TakeNotices()
		s.noteConflicts([]string{"a"})
		if ns := s.TakeNotices(); len(ns) != 0 {
			t.Fatalf("told again: %+v", ns)
		}
		if m := s.Messages().Pending; len(m) != 1 || m[0].Count != 2 || !m[0].At.Equal(clock.now()) {
			t.Fatalf("messages %+v", m)
		}
		s.noteConflicts([]string{"a", "b"})
		if ns := toldNow(s); len(ns) != 1 || !ns[0].System {
			t.Fatalf("another number of copies: %+v", ns)
		}
	})
	t.Run("ignored", func(t *testing.T) {
		h, clock := copies(t)
		must(t, h.s.IgnoreMessage(h.s.Messages().Pending[0].ID))
		s := restart(t, h, clock)
		s.noteConflicts([]string{"a"})
		if ns := toldNow(s); len(ns) != 0 {
			t.Fatalf("told though ignored: %+v", ns)
		}
		wantMessages(t, s.Messages(), []string{}, []string{})
		s.noteConflicts([]string{"a", "b", "c"}) // something else to decide
		if ns, m := toldNow(s), s.Messages().Pending; len(ns) != 1 || len(m) != 1 || m[0].Read {
			t.Fatalf("told %+v, messages %+v", ns, m)
		}
	})
	t.Run("ended and began anew", func(t *testing.T) {
		h, clock := copies(t)
		s := restart(t, h, clock)
		s.noteConflicts(nil)
		s.noteConflicts([]string{"a"})
		if ns := toldNow(s); len(ns) != 1 || ns[0].Count != 1 {
			t.Fatalf("told %+v", ns)
		}
	})
	t.Run("texts that were shortened for the file", func(t *testing.T) {
		h, clock := keeping(t)
		n := NewNotice(EvSubInvalid, "「https://a.example/x」的新内容无法使用", "a.example/y").About("s1")
		h.s.Raise(n)
		clock.pass(time.Hour)
		s := restart(t, h, clock)
		s.Raise(n)
		if ns := toldNow(s); len(ns) != 0 {
			t.Fatalf("told again: %+v", ns)
		}
		// The user tried it: the answer is a dialog, however often.
		n.Form = FormDialog
		for range 2 {
			s.Raise(n)
			if ns := toldNow(s); len(ns) != 1 {
				t.Fatalf("no answer: %+v", ns)
			}
		}
		must(t, s.IgnoreMessage(s.Messages().Pending[0].ID))
		s.Raise(n)
		if ns := toldNow(s); len(ns) != 1 {
			t.Fatalf("no answer after it was ignored: %+v", ns)
		}
	})
	t.Run("a question", func(t *testing.T) {
		h, clock := keeping(t)
		h.s.Raise(NewNotice(EvRecovery, "上次的系统代理没有关闭", ""))
		clock.pass(time.Hour)
		must(t, h.s.msgs.Flush())
		asked := OpenMessages(h.dir).Standing()[0] // the next run withdraws it from the file
		s := restart(t, h, clock)
		s.notes.mu.Lock()
		s.notes.live[noticeID{key: "recovery", event: EvRecovery}] = asked // still asked
		s.notes.mu.Unlock()
		s.Raise(NewNotice(EvRecovery, "上次的系统代理没有关闭", ""))
		if ns := toldNow(s); len(ns) != 1 {
			t.Fatalf("not asked: %+v", ns)
		}
	})
}

// Another one that reads the same is told, after a restart and though the one
// before was ignored; the same one is not.
func TestToldOfAnother(t *testing.T) {
	chain := func(names ...string) (out []profile.ChainNote) {
		for _, n := range names {
			out = append(out, profile.ChainNote{Code: "disabled-because", Args: []any{n, errors.New("hop gone")}})
		}
		return out
	}
	backup := func(s *Service, url string) {
		s.mu.Lock()
		s.state.settings.WebDAV.URL, s.state.settings.WebDAV.LastBackupAt = url, time.Time{}
		s.mu.Unlock()
		s.webdavTick()
	}
	for ev, tell := range map[EventID][2]func(*Service){
		EvSyncCopies: {
			func(s *Service) { s.noteConflicts([]string{"one-private.yaml"}) },
			func(s *Service) { s.noteConflicts([]string{"two-private.yaml"}) },
		},
		EvSyncDataConfirm: {
			func(s *Service) {
				s.tellDataConfirm("", "", "", dataPlanSum{conflicts: 1, conflictKeys: "one-private"})
			},
			func(s *Service) {
				s.tellDataConfirm("", "", "", dataPlanSum{conflicts: 1, conflictKeys: "two-private"})
			},
		},
		EvChainBroken: {
			func(s *Service) { s.noteChainWarnings(chain("A")) },
			func(s *Service) { s.noteChainWarnings(chain("A", "B")) },
		},
		EvBackupPaused: {
			func(s *Service) { backup(s, "https://user:pw@one-private.example.com/dav") },
			func(s *Service) { backup(s, "https://user:pw@two-private.example.net/dav") },
		},
		EvSyncRefused: {
			func(s *Service) { s.syncFailed("x", "one-private", errors.New("line 1"), 1) },
			func(s *Service) { s.syncFailed("x", "two-private", errors.New("line 2"), 2) },
		},
	} {
		for _, ignored := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, ignored %v", ev, ignored), func(t *testing.T) {
				h, clock := keeping(t)
				save(t, h, func(set *model.Settings) { set.Sync.Mode, set.Sync.Dir = model.SyncFolder, t.TempDir() })
				h.s.setWebDAVOrigin("https://mine.example.com")
				told := func(s *Service) bool {
					return slices.ContainsFunc(toldNow(s), func(n Notice) bool { return n.Event == ev })
				}
				pending := func(s *Service) (out []Message) {
					for _, m := range s.Messages().Pending {
						if m.Event == ev {
							out = append(out, m)
						}
					}
					return out
				}
				tell[0](h.s)
				if m := pending(h.s); !told(h.s) || len(m) != 1 {
					t.Fatalf("the first one: messages %+v", m)
				}
				must(t, h.s.ReadMessages(h.s.Messages().Through))
				s := h.s
				if ignored {
					must(t, s.IgnoreMessage(pending(s)[0].ID))
				} else {
					clock.pass(time.Hour)
					s = restart(t, h, clock)
					tell[0](s)
					if m := pending(s); told(s) || len(m) != 1 || !m[0].Read {
						t.Fatalf("the same one again: messages %+v", m)
					}
				}
				tell[1](s)
				if m := pending(s); !told(s) || len(m) != 1 || m[0].Read {
					t.Fatalf("another one: messages %+v", m)
				}
				must(t, s.msgs.Flush())
				data, err := os.ReadFile(messagesPath(h))
				must(t, err)
				var file struct {
					Messages []struct{ Event, Case string }
				}
				must(t, json.Unmarshal(data, &file))
				for _, m := range file.Messages {
					if m.Event == string(ev) && !caseRe.MatchString(m.Case) {
						t.Errorf("kept the case %q", m.Case)
					}
				}
			})
		}
	}
}

// The same through the sync file: a second change to confirm is not the first.
func TestToldOfAnotherChange(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		t.Run(fmt.Sprintf("ignored %v", ignored), func(t *testing.T) {
			h, dir, _ := pendingChange(t)
			step(h)
			if ns := toldNow(h.s); len(ns) != 0 {
				t.Fatalf("the same change told %+v", ns)
			}
			if ignored {
				must(t, h.s.IgnoreMessage(h.s.Messages().Pending[0].ID))
			}
			writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "error" })
			step(h)
			ns, m := toldNow(h.s), h.s.Messages().Pending
			if len(ns) != 1 || ns[0].Event != EvSyncPending || !ns[0].System || len(m) != 1 || m[0].Read {
				t.Fatalf("told %+v, messages %+v", ns, m)
			}
		})
	}
}

// A file of the version before has no cases: the texts say what is the same.
func TestToldWithoutCase(t *testing.T) {
	h, clock := keeping(t)
	save(t, h, func(set *model.Settings) { set.Sync.Mode, set.Sync.Dir = model.SyncFolder, t.TempDir() })
	h.s.noteConflicts([]string{"a"})
	must(t, h.s.msgs.Flush())
	data, err := os.ReadFile(messagesPath(h))
	must(t, err)
	old := regexp.MustCompile(`"Case":"[^"]*",?`).ReplaceAll(data, nil)
	if len(old) == len(data) {
		t.Fatal("no case in the file")
	}
	must(t, os.WriteFile(messagesPath(h), old, 0o600))
	clock.pass(time.Hour)
	s := restart(t, h, clock)
	s.noteConflicts([]string{"a"})
	if ns := toldNow(s); len(ns) != 0 {
		t.Fatalf("told again: %+v", ns)
	}
	s.noteConflicts([]string{"b"}) // from here on there is one
	if ns := toldNow(s); len(ns) != 1 {
		t.Fatalf("another: %+v", ns)
	}
}

// The user who starts the core, or asks for what is part of it, is told what
// failed of it every time, though the previous run told the same or it was
// ignored. What Lanflow does by itself is not told again.
func TestToldWhoAsked(t *testing.T) {
	tunTaken := func(t *testing.T) (*harness, *testClock) {
		h, clock := keeping(t)
		h.helper.installed = true
		h.s.refreshHelper()
		must(t, h.s.SetTUN(true))
		h.tunOf = "utun9"
		must(t, h.s.StartCore())
		return h, clock
	}
	setTUNDNS := func(h *harness) *refusingDNS {
		dns := &refusingDNS{sysDNS: h.s.d.dns}
		h.s.d.dns = dns
		return dns
	}
	badConfig := func(h *harness, s *Service, why string) {
		must(t, h.store.SetContent(s.Status().CurrentSubscription, []byte("proxies: ["+why+"]\n")))
		var starts atomic.Int32
		h.mgr.mu.Lock()
		h.mgr.startFn = func(core.Spec) error {
			if starts.Add(1) == 1 {
				return errors.New(why)
			}
			return nil
		}
		h.mgr.mu.Unlock()
	}
	for _, c := range []struct {
		name  string
		ev    EventID
		first func(t *testing.T) (*harness, *testClock)
		// ready prepares the next run, or the next try of it, to fail alike.
		ready func(h *harness, s *Service)
		user  map[string]func(*Service) error
		self  map[string]func(*Service)
	}{
		{
			name: "TUN", ev: EvTUNFailed, first: tunTaken,
			ready: func(h *harness, s *Service) { must(t, s.StopCore()); s.refreshHelper() },
			user: map[string]func(*Service) error{
				"start":        (*Service).StartCore,
				"restart":      (*Service).RestartCore,
				"system proxy": func(s *Service) error { return s.SetSystemProxy(true) },
				"recovery": func(s *Service) error {
					s.mu.Lock()
					s.state.st.PendingRecovery = true
					s.mu.Unlock()
					return s.ResolveRecovery(false)
				},
			},
			self: map[string]func(*Service){
				"start": (*Service).bootstrap,
				"start with the system proxy": func(s *Service) {
					s.mu.Lock()
					s.state.settings.AutoSystemProxy = true
					s.mu.Unlock()
					s.bootstrap()
				},
				"no answer after a wake": func(s *Service) { _ = s.restartCore(false) },
			},
		},
		{
			name: "rollback", ev: EvRollback,
			first: func(t *testing.T) (*harness, *testClock) {
				h, clock := keeping(t)
				must(t, h.s.StartCore())
				must(t, h.s.StopCore())
				badConfig(h, h.s, "one")
				must(t, h.s.StartCore())
				return h, clock
			},
			ready: func(h *harness, s *Service) { must(t, s.StopCore()); badConfig(h, s, "one") },
			user:  map[string]func(*Service) error{"start": (*Service).StartCore},
			self:  map[string]func(*Service){"start": (*Service).bootstrap},
		},
		{
			name: "the DNS to set", ev: EvDNSNotSet,
			first: func(t *testing.T) (*harness, *testClock) {
				h, clock := keeping(t)
				setTUNDNS(h).set.Store(true)
				h.helper.installed = true
				h.s.refreshHelper()
				must(t, h.s.SetTUN(true))
				must(t, h.s.StartCore())
				return h, clock
			},
			ready: func(h *harness, s *Service) { s.refreshHelper() },
			user:  map[string]func(*Service) error{"start": (*Service).StartCore},
			self:  map[string]func(*Service){"start": (*Service).bootstrap},
		},
		{
			name: "the DNS to restore", ev: EvDNSNotRestored,
			first: func(t *testing.T) (*harness, *testClock) {
				h, clock := keeping(t)
				dns := setTUNDNS(h)
				h.helper.installed = true
				h.s.refreshHelper()
				must(t, h.s.SetTUN(true))
				must(t, h.s.StartCore())
				dns.restore.Store(true)
				must(t, h.s.StopCore())
				return h, clock
			},
			ready: func(*harness, *Service) {},
			user:  map[string]func(*Service) error{"stop": (*Service).StopCore}, // a start tells it anew (TestToldAtEveryStart)
		},
	} {
		told := func(s *Service) bool {
			return slices.ContainsFunc(toldNow(s), func(n Notice) bool { return n.Event == c.ev })
		}
		ignore := func(t *testing.T, s *Service) {
			for _, m := range s.Messages().Pending {
				if m.Event == c.ev {
					must(t, s.IgnoreMessage(m.ID))
				}
			}
		}
		pending := func(s *Service) bool {
			return slices.ContainsFunc(s.Messages().Pending, func(m Message) bool { return m.Event == c.ev })
		}
		next := func(t *testing.T, ignored bool) *Service {
			h, clock := c.first(t)
			if !told(h.s) {
				t.Fatal("not told at all")
			}
			if ignored {
				ignore(t, h.s)
			}
			// The core of the previous run went with it.
			setMgrRunning(h, false)
			clock.pass(time.Hour)
			s := restart(t, h, clock)
			c.ready(h, s)
			s.TakeNotices()
			if ignored {
				ignore(t, s) // what the start tells anew
			}
			t.Cleanup(func() { c.ready(h, s) })
			return s
		}
		for what, do := range c.user {
			t.Run(c.name+", the user: "+what, func(t *testing.T) {
				for _, ignored := range []bool{false, true} {
					s := next(t, ignored)
					must(t, do(s))
					if !told(s) || !pending(s) {
						t.Errorf("ignored %v: no answer, messages %+v", ignored, s.Messages().Pending)
					}
					if s.asked.Load() {
						t.Error("the user goes on asking")
					}
				}
			})
		}
		for what, do := range c.self {
			t.Run(c.name+", Lanflow: "+what, func(t *testing.T) {
				for _, ignored := range []bool{false, true} {
					s := next(t, ignored)
					do(s)
					if told(s) || pending(s) == ignored {
						t.Errorf("ignored %v: told again, messages %+v", ignored, s.Messages().Pending)
					}
				}
			})
		}
	}
	t.Run("rollback for another reason", func(t *testing.T) {
		h, clock := keeping(t)
		must(t, h.s.StartCore())
		must(t, h.s.StopCore())
		badConfig(h, h.s, "one")
		must(t, h.s.StartCore())
		setMgrRunning(h, false)
		clock.pass(time.Hour)
		s := restart(t, h, clock)
		badConfig(h, s, "two")
		s.bootstrap()
		if ns := toldNow(s); !slices.ContainsFunc(ns, func(n Notice) bool { return n.Event == EvRollback && strings.Contains(n.Raw, "two") }) {
			t.Fatalf("told %+v", ns)
		}
	})
}

// silentCtrl does not answer until the core is started again.
type silentCtrl struct {
	ctrlClient
	starts func() int
}

func (c *silentCtrl) Version(ctx context.Context) (string, error) {
	if c.starts() < 2 {
		return "", errors.New("timeout")
	}
	return c.ctrlClient.Version(ctx)
}

// Nor is an update of the core that Lanflow installs by itself the user's.
func TestByUserCoreUpdate(t *testing.T) {
	_, _ = apiServer(t, sampleReleases(), http.StatusOK)
	srv, _ := coreServer(t, []byte("new core"), http.StatusOK)
	useCoreServer(t, srv)
	h := newHarness(t, func(h *harness) {
		h.core.findFn = realFind
		h.core.versionFn = func(bin string) (string, error) {
			if strings.Contains(bin, "v1.19.34") {
				return "v1.19.34", nil
			}
			return "v1.19.32", nil
		}
	})
	installOldCore(t, h)
	save(t, h, func(s *model.Settings) { s.CoreAutoCheck, s.CoreAutoInstall = true, true })
	must(t, h.s.StartCore())
	starts, asked := 0, false
	h.mgr.mu.Lock()
	h.mgr.startFn = func(core.Spec) error { starts++; asked = asked || h.s.asked.Load(); return nil }
	h.mgr.mu.Unlock()
	h.s.runCoreUpdateCheck()
	if starts != 1 || asked {
		t.Fatalf("started %d times, the user's: %v; %+v", starts, asked, h.s.TakeNotices())
	}
}

// The same of a running core the next run took over, with what the previous one
// told of its layers and of a configuration that was loaded.
func TestToldWhoAskedOfLayers(t *testing.T) {
	told := func(s *Service, ev EventID) bool {
		return slices.ContainsFunc(toldNow(s), func(n Notice) bool { return n.Event == ev })
	}
	nextRun := func(h *harness, clock *testClock) {
		clock.pass(time.Hour)
		h.s.started = clock.now()
	}
	t.Run("layers", func(t *testing.T) {
		h, clock := keeping(t)
		h.s.cs.secrets = newFakeSecrets()
		sys := &refusingSys{sysProxy: h.s.d.sys}
		h.s.d.sys = sys
		save(t, h, func(set *model.Settings) { set.TailscaleBuiltin.Enabled = true })
		must(t, h.s.SetSystemProxy(true))
		h.ctrl.mu.Lock()
		h.ctrl.reloadFn = func(string) error { return errors.New("boom") }
		h.ctrl.mu.Unlock()
		sys.no.Store(true)
		for i := range 3 {
			must(t, h.s.SetTailscaleAuthKey(fmt.Sprintf("tskey-auth-%d", i)))
			ns := h.s.TakeNotices()
			for _, ev := range []EventID{EvApplyLayer, EvProxyBypass} {
				if !slices.ContainsFunc(ns, func(n Notice) bool { return n.Event == ev }) {
					t.Errorf("run %d: no answer about %s: %+v", i, ev, ns)
				}
			}
			nextRun(h, clock)
			h.s.opMu.Lock()
			h.s.reapplyLayers(i18n.T("内置 Tailscale 设置没有生效")) // by itself
			h.s.opMu.Unlock()
			if ns := toldNow(h.s); len(ns) != 0 {
				t.Errorf("run %d: told again %+v", i, ns)
			}
		}
	})
	t.Run("a configuration", func(t *testing.T) {
		h, clock := keeping(t)
		sys := &refusingSys{sysProxy: h.s.d.sys}
		h.s.d.sys = sys
		must(t, h.s.SetSystemProxy(true))
		sys.no.Store(true)
		for i := range 2 {
			doc, _ := h.s.localSyncDoc()
			doc.Settings.MixedPort = 7899 + i
			if _, err := h.s.applyDoc(doc, false); err != nil {
				t.Fatal(err)
			}
			if !told(h.s, EvApplyPartial) {
				t.Errorf("load %d: not told", i)
			}
			nextRun(h, clock)
		}
	})
}

// Whatever the user asks for that starts the core, or loads its configuration
// again without returning what failed, is the user's; the rest is not.
func TestByUser(t *testing.T) {
	first := func(h *harness) { // nothing to connect with yet
		for _, sub := range h.store.List() {
			must(t, h.store.Delete(sub.ID))
		}
	}
	helper := func(h *harness) {
		h.helper.installed = true
		h.s.refreshHelper()
	}
	started := func(h *harness) { must(t, h.s.StartCore()) }
	node := model.ManualNode{Name: "n", Type: model.ProxyTypeVLESS, Server: "a.example", Port: 443, UUID: "99999999-8888-7777-6666-555555555555", TLS: true}
	for _, c := range []struct {
		name  string
		user  bool
		ready []func(*harness)
		do    func(h *harness) error
	}{
		{"start", true, nil, func(h *harness) error { return h.s.StartCore() }},
		{"restart", true, nil, func(h *harness) error { return h.s.RestartCore() }},
		{"system proxy", true, nil, func(h *harness) error { return h.s.SetSystemProxy(true) }},
		{"TUN", true, []func(*harness){helper, started}, func(h *harness) error { return h.s.SetTUN(true) }},
		{"without the helper", true, []func(*harness){helper, started, func(h *harness) { must(t, h.s.SetTUN(true)) }},
			func(h *harness) error { return h.s.RunPermissionOp(perm.RemoveHelper) }},
		{"settings", true, []func(*harness){helper, started}, func(h *harness) error {
			set := h.s.Settings()
			set.TUN = true
			return h.s.SaveSettings(set)
		}},
		{"recovery", true, []func(*harness){func(h *harness) {
			h.s.mu.Lock()
			h.s.state.st.PendingRecovery = true
			h.s.mu.Unlock()
		}}, func(h *harness) error { return h.s.ResolveRecovery(false) }},
		{"first subscription", true, []func(*harness){func(h *harness) { must(t, h.store.SetCurrent("")) }},
			func(h *harness) error { return h.s.UseSubscription(h.store.List()[0].ID) }},
		{"first node", true, []func(*harness){first}, func(h *harness) error { _, err := h.s.SaveManualNode(node); return err }},
		{"first node of a file", true, []func(*harness){first}, func(h *harness) error { _, err := h.s.mergeManualNodes([]model.ManualNode{node}); return err }},
		{"another core", true, []func(*harness){started}, func(h *harness) error { return h.s.switchCore("/fake/other", "/fake/other", "", true) }},
		{"auth key", true, []func(*harness){func(h *harness) {
			save(t, h, func(set *model.Settings) { set.TailscaleBuiltin.Enabled = true })
			h.s.cs.secrets = newFakeSecrets()
		}, started}, func(h *harness) error { return h.s.SetTailscaleAuthKey("tskey-auth-x") }},

		{"the start of Lanflow", false, nil, func(h *harness) error { h.s.bootstrap(); return nil }},
		{"an update of the core", false, []func(*harness){started}, func(h *harness) error { return h.s.switchCore("/fake/other", "/fake/other", "", false) }},
		{"a crash", false, []func(*harness){started}, func(h *harness) error { crash(h, false, errExit); return nil }},
		{"no answer after a wake", false, []func(*harness){func(h *harness) {
			h.s.d.ctrl = &silentCtrl{ctrlClient: h.ctrl, starts: func() int {
				h.mgr.mu.Lock()
				defer h.mgr.mu.Unlock()
				return h.mgr.starts
			}}
		}, started}, func(h *harness) error {
			h.s.recheckWith(model.NetInfo{}, nil, false, true, nil)
			return nil
		}},
		{"settings from another device", false, []func(*harness){started}, func(h *harness) error {
			set := h.s.Settings()
			set.DNS.TakeOver = !set.DNS.TakeOver
			return h.s.saveLoadedSettings(set)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, nil)
			for _, fn := range c.ready {
				fn(h)
			}
			var seen []bool
			var mu sync.Mutex
			see := func() {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, h.s.asked.Load())
			}
			h.mgr.mu.Lock()
			h.mgr.startFn = func(core.Spec) error { see(); return nil }
			h.mgr.mu.Unlock()
			h.ctrl.mu.Lock()
			h.ctrl.reloadFn = func(string) error { see(); return nil }
			h.ctrl.mu.Unlock()
			err := c.do(h)
			mu.Lock()
			defer mu.Unlock()
			if len(seen) == 0 || slices.Contains(seen, !c.user) {
				t.Errorf("the user's: %v, want %v (%v)", seen, c.user, err)
			}
			if h.s.asked.Load() {
				t.Error("the user goes on asking")
			}
		})
	}
}

// How often the connection was interrupted within the hour is not what was
// ignored.
func TestIgnoredUnstable(t *testing.T) {
	h, clock := keeping(t)
	must(t, h.s.StartCore())
	for range unstableAfter {
		crash(h, false, errExit)
		clock.pass(time.Minute)
	}
	unstable := func(m Message) bool { return m.Event == EvConnUnstable }
	p := h.s.Messages().Pending
	i := slices.IndexFunc(p, unstable)
	if i < 0 || !strings.Contains(p[i].Detail, fmt.Sprint(unstableAfter)) {
		t.Fatalf("messages %+v", p)
	}
	must(t, h.s.IgnoreMessage(p[i].ID))
	h.s.TakeNotices()
	crash(h, false, errExit)
	if ns, m := toldNow(h.s), h.s.Messages().Pending; slices.ContainsFunc(ns, func(n Notice) bool { return n.Event == EvConnUnstable }) || slices.ContainsFunc(m, unstable) {
		t.Fatalf("told %+v, messages %+v", ns, m)
	}
}

// What a start finds is told at every start, also with the messages of the run
// before: the leftover proxy, and the system DNS that still cannot be restored.
func TestToldAtEveryStart(t *testing.T) {
	h, clock := keeping(t)
	h.s.d.dns = &refusingDNS{sysDNS: h.s.d.dns}
	h.s.d.dns.(*refusingDNS).restore.Store(true)
	h.s.writeMarker(h.s.Settings().MixedPort, nil)
	must(t, h.s.d.sys.Set("127.0.0.1", h.s.Settings().MixedPort, nil))
	marker, _ := json.Marshal(dnsMarker{Servers: sysdns.TUNServers, Saved: sysdns.Saved(`["192.168.1.1"]`)})
	must(t, os.WriteFile(h.s.dnsMarkerPath(), marker, 0o600))
	for i := range 3 {
		clock.pass(time.Hour)
		s := restart(t, h, clock)
		var evs []EventID
		for _, n := range toldNow(s) {
			evs = append(evs, n.Event)
		}
		if !slices.Contains(evs, EvRecovery) || !slices.Contains(evs, EvDNSNotRestored) {
			t.Fatalf("start %d told %v", i+1, evs)
		}
		must(t, s.msgs.Flush())
		for _, m := range s.Messages().Pending {
			must(t, s.IgnoreMessage(m.ID))
		}
	}
}

// pendingChange is the next run of a machine that waits for the user to confirm
// a change of its sync file; own is what it wrote there itself.
func pendingChange(t *testing.T) (h *harness, dir string, own []byte) {
	t.Helper()
	h, ks, dir := syncHarness(t)
	h.s.opt = h.s.opt.KeepMessages()
	h.s.openMessages()
	must(t, h.s.StartCore())
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	own = syncFileBytes(t, dir)
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
	step(h)
	stands(t, h, EvSyncPending)
	clock := fakeClock(h)
	clock.pass(time.Millisecond) // the clock of Windows may not have moved since
	s := restart(t, h, clock)
	s.d.now = time.Now
	s.cs.paused.Store(true)
	s.cs.secrets, s.cs.debounce, s.cs.home = ks, time.Nanosecond, h.s.cs.home
	next := &harness{s: s}
	if m := s.Messages().Pending; len(m) != 1 || m[0].Event != EvSyncPending {
		t.Fatalf("messages %+v", m)
	}
	return next, dir, own
}

// What ended while Lanflow was not running goes, although this run never saw
// it otherwise.
func TestResolvedWhileAway(t *testing.T) {
	exit := sampleTS
	exit.ExitNode = true
	conflict := func(t *testing.T) (*harness, *testClock, *Service) {
		h, clock := keeping(t)
		save(t, h, func(set *model.Settings) { set.TailscaleCompat = true })
		h.s.mu.Lock()
		h.s.state.settings.TUN = true
		set := copySettings(h.s.state.settings)
		h.s.mu.Unlock()
		must(t, saveSettings(h.s.opt.DataDir, set))
		h.ts.set(exit)
		h.s.recheckTailscale()
		clock.pass(time.Hour)
		s := restart(t, h, clock)
		if m := s.Messages().Pending; len(m) != 1 || m[0].Event != EvExitNode {
			t.Fatalf("messages %+v", m)
		}
		return h, clock, s
	}
	t.Run("the exit node", func(t *testing.T) {
		h, _, s := conflict(t)
		h.ts.set(sampleTS)
		s.recheckTailscale()
		if m := s.Messages().Pending; len(m) != 0 {
			t.Fatalf("messages %+v", m)
		}
	})
	t.Run("Tailscale", func(t *testing.T) {
		h, _, s := conflict(t)
		h.ts.set(tailscale.Info{})
		for range tailscaleGrace {
			s.recheckTailscale()
		}
		if m := s.Messages().Pending; len(m) != 0 {
			t.Fatalf("messages %+v", m)
		}
		s.TakeNotices()
		h.ts.set(exit)
		s.recheckTailscale()
		if ns := toldNow(s); !slices.ContainsFunc(ns, func(n Notice) bool { return n.Event == EvExitNode }) {
			t.Fatalf("a new conflict told %+v", ns)
		}
	})
	t.Run("Tailscale comes up after Lanflow", func(t *testing.T) {
		h, _, s := conflict(t)
		s.TakeNotices()
		h.ts.set(tailscale.Info{})
		s.recheckTailscale()
		h.ts.set(exit)
		s.recheckTailscale()
		for _, n := range s.TakeNotices() {
			if n.Event == EvExitNode {
				t.Fatalf("told %+v", n)
			}
		}
		if m := s.Messages().Pending; len(m) != 1 || m[0].Count != 2 {
			t.Fatalf("messages %+v", m)
		}
	})
	t.Run("a change to confirm that is gone", func(t *testing.T) {
		h, dir, own := pendingChange(t)
		writeSyncBytes(t, dir, own)
		step(h)
		if m := h.s.Messages().Pending; len(m) != 0 {
			t.Fatalf("messages %+v", m)
		}
	})
	t.Run("a change to confirm that another replaced", func(t *testing.T) {
		h, dir, _ := pendingChange(t)
		writeSyncBytes(t, dir, []byte("not: [a sync file"))
		step(h)
		if m := h.s.Messages().Pending; len(m) != 1 || m[0].Event != EvSyncRefused {
			t.Fatalf("messages %+v", m)
		}
	})
	t.Run("a change that still waits", func(t *testing.T) {
		h, _, _ := pendingChange(t)
		step(h)
		if m := h.s.Messages().Pending; len(m) != 1 || m[0].Event != EvSyncPending {
			t.Fatalf("messages %+v", m)
		}
	})
}

// Nothing of the core's log, no credential and no link gets into the file,
// whatever the row and the field.
func TestMessagesHoldNoSecrets(t *testing.T) {
	for _, lang := range i18n.Languages {
		t.Run(lang, func(t *testing.T) {
			h, _ := keeping(t)
			defer i18n.SetLang(i18n.Lang())
			i18n.SetLang(lang)
			secret := strings.Join([]string{
				`Get "https://user:p4ssw0rd@sub.example.com/link/t0kenpath?token=t0kenquery": connection refused`,
				`ss://bm9kZXNlY3JldA==@203.0.113.9:8388#node`, `trojan://nodesecret@node.example.com:443`,
				`password: "p4ssw0rd"`, `Authorization: Bearer t0kenbearer`,
				`time="2026-12-25T10:00:00Z" level=warning msg="[TCP] dial l0gline"`,
				i18n.Tf("系统 VPN 已断开（%s），最近日志：\n%s", "exit status 2", "l0gline one\nl0gline two"),
			}, "\n")
			for _, r := range eventRows {
				h.s.Raise(NewNotice(r.id, "标题 "+secret, secret).About("id-1").Because(errors.New(secret)))
			}
			must(t, h.s.KeepMessage(Notice{Key: secret, Subject: secret, Case: secret, Title: "标题 " + secret, Detail: secret, Raw: secret}))
			must(t, h.s.msgs.Flush())
			data, err := os.ReadFile(messagesPath(h))
			must(t, err)
			for _, bad := range []string{"p4ssw0rd", "t0ken", "bm9kZXNl", "nodesecret", "l0gline", "://", "level="} {
				if strings.Contains(string(data), bad) {
					t.Errorf("%q is in the file", bad)
				}
			}
			m := h.s.Messages()
			if len(m.Pending) == 0 || len(m.Recent) == 0 || !strings.Contains(m.Pending[0].Raw, "sub.example.com") || !strings.Contains(m.Pending[0].Raw, "exit status 2") {
				t.Errorf("nothing left to tell what failed: %+v", m)
			}
		})
	}
}

// What the core on Android says of a configuration it refuses
// (tunnel_android.go, validateMessage), as the user is told.
func TestMessagesRefusedOnAndroid(t *testing.T) {
	h, _ := keeping(t)
	err := errors.New("time=\"2026-12-25T10:00:00Z\" level=error msg=\"proxy 3: unsupport proxy type: foo\"\n" +
		"configuration file /data/user/0/app/files/Lanflow/core/check-1.yaml test failed")
	err = fmt.Errorf("「备用机场」更新后的配置未通过校验：配置未通过内核校验：%w。仍在使用上次的配置。", err)
	_ = h.s.tellInvalid(model.Subscription{ID: "s1", Name: "备用机场"}, "仍在使用上次的内容。", err, forLanflow)
	want := "「备用机场」更新后的配置未通过校验：配置未通过内核校验：proxy 3: unsupport proxy type: foo。仍在使用上次的配置。"
	if got := h.s.Messages().Pending[0].Raw; got != want {
		t.Fatalf("kept %q\nwant %q", got, want)
	}
}

func TestMessageText(t *testing.T) {
	const failed = "\nconfiguration file /a b/check-1.yaml test failed"
	for in, want := range map[string]string{
		"连接超时。": "连接超时。",
		"time=x level=warning msg=noise\ntime=x level=error msg=\"proxy 0: missing type\"": "proxy 0: missing type",
		"dial tcp 1.2.3.4:443: i/o timeout\ntime=x level=info msg=noise":                   "dial tcp 1.2.3.4:443: i/o timeout",
		// The core refused a configuration.
		`前缀：time="x y" level=error msg="a \"b\" c"` + failed + "。后缀。":                                                                         `前缀：a "b" c。后缀。`,
		`前缀：time="x y" level=error msg="a b" file=/x` + "\n本机不会覆盖。":                                                                           "前缀：a b\n本机不会覆盖。",
		`time=x level=error msg="a b"` + failed + "\n第二行":                                                                                     "a b\n第二行",
		`前缀：time=x level=warning msg="an error here"` + "\n" + `time=x level=info msg=n0ise` + "\n" + `time=x level=fatal msg="a b"` + failed: "前缀：a b",
		`前缀：time=x level=error msg="first"` + "\n" + `time=x level=error msg="last one"` + failed:                                             "前缀：last one",
		`前缀：time=x level=error msg="cut off he`:                                                                                               "前缀：cut off he",
		`前缀：time=x level=error msg="open https://u:p4ss@h.example/t0ken?k=v: password: p4ss"` + failed:                                        "前缀：open ***@h.example/*** password: ***",
		"configuration file /x/check-1.yaml test failed":                                                                                      "configuration file /x/check-1.yaml test failed",
		// What the core did is not: only its log, beside what is told of it.
		"内核已退出\ntime=x level=error msg=\"[TCP] dial visited.example\"":                "内核已退出",
		"内核已退出，最近日志：\ntime=x level=error msg=\"[TCP] dial visited.example\"" + failed: "内核已退出",
	} {
		got := messageText(in)
		if got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
		if again := messageText(got); again != got {
			t.Errorf("%q becomes %q the second time", got, again)
		}
	}
	long := messageText(strings.Repeat("错", maxMessageText))
	if len(long) > maxMessageText+len("…") || !strings.HasSuffix(long, "错…") || messageText(long) != long {
		t.Errorf("%d bytes", len(long))
	}
}
