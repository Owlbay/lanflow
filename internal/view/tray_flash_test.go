package view

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// flashHost is a tray's host on macOS, or not, with requests of agents.
type flashHost struct {
	testTrayHost
	onMac bool
	asks  []*mygo.MenuItem
}

func (h *flashHost) mac() bool                    { return h.onMac }
func (h *flashHost) extraItems() []*mygo.MenuItem { return h.asks }

// TestFlash: what the user did is told beside the icon for two seconds, after
// which what was there is back, also what came to be there meanwhile.
func TestFlash(t *testing.T) {
	api := fake.NewInstant()
	var texts []string
	var ends []func()
	tr := &tray{h: &flashHost{testTrayHost: testTrayHost{api}, onMac: true}, setText: func(s string) { texts = append(texts, s) },
		say:   func(sysNote) { t.Error("told by the system") },
		later: func(d time.Duration, fn func()) { ends = append(ends, fn); check2s(t, d) }}
	want := func(when string, w ...string) {
		t.Helper()
		if !slices.Equal(texts, w) {
			t.Fatalf("%s: beside the icon %q, want %q", when, texts, w)
		}
		texts = nil
	}
	tr.rest = "香港 01"
	tr.putTitle()
	want("before", "香港 01")
	tr.Flash("已开启系统代理")
	want("told", "已开启系统代理")
	tr.rest = "香港 02" // as setTitle has it
	tr.putTitle()
	want("meanwhile")
	tr.Flash("已关闭系统代理")
	want("the next", "已关闭系统代理")
	ends[0]()
	want("the first one's end")
	ends[1]()
	want("the end", "香港 02")
	tr.Flash(strings.Repeat("长", 99))
	if n := len([]rune(texts[0])); n > flashLong {
		t.Errorf("%d characters beside the icon", n)
	}
	ends[2]()
	texts = nil

	tr.panelUI = &trayPanel{}
	tr.Flash("已复制")
	want("with the panel open")
}

func check2s(t *testing.T, d time.Duration) {
	if d != 2*time.Second {
		t.Errorf("for %v", d)
	}
}

// TestFlashElsewhere: Windows and Linux have a notification without a sound,
// each in the place of the one before.
func TestFlashElsewhere(t *testing.T) {
	var said []sysNote
	tr := &tray{h: &flashHost{testTrayHost: testTrayHost{fake.NewInstant()}}, setText: func(string) { t.Error("beside the icon") },
		say: func(n sysNote) { said = append(said, n) }}
	tr.Flash("已开启系统代理")
	tr.Flash("已关闭系统代理")
	if len(said) != 2 || said[0].Key == "" || said[0].Key != said[1].Key || !said[0].Silent || said[1].Title != "已关闭系统代理" {
		t.Fatalf("%+v", said)
	}
	tr.panelUI = &trayPanel{}
	tr.Flash("已复制")
	if len(said) != 2 {
		t.Fatal("told with the panel open")
	}
}

// TestIconAsk: the icon has a mark for agents' requests, and none for
// subscriptions and synchronisation; what it showed before stays.
func TestIconAsk(t *testing.T) {
	api := fake.NewInstant()
	h := &flashHost{testTrayHost: testTrayHost{api}}
	tr := &tray{h: h}
	tr.refresh(true)
	before := tr.look
	if before.Ask {
		t.Fatal("a mark with nothing asked")
	}
	for _, n := range []app.Notice{notice(app.EvSubFailed, "订阅更新失败"), notice(app.EvSyncDataFailed, "同步已停止"), notice(app.EvBackupFailed, "备份失败")} {
		api.PushNotice(n)
	}
	for _, tp := range []app.Topic{app.TopicSubs, app.TopicNotice, app.TopicSettings} {
		tr.changed(tp)
	}
	tr.refresh(true)
	if tr.look.Key() != before.Key() {
		t.Fatalf("subscriptions and synchronisation: %+v, was %+v", tr.look, before)
	}
	h.asks = []*mygo.MenuItem{{Label: "待授权：claude…"}}
	tr.refresh(false)
	want := before
	want.Ask = true
	if tr.look.Key() != want.Key() || want.Key() == before.Key() {
		t.Fatalf("asked: %+v, want %+v", tr.look, want)
	}
	h.asks = nil
	tr.refresh(false)
	if tr.look.Key() != before.Key() {
		t.Fatalf("answered: %+v", tr.look)
	}
}

// TestTrayJobTold: how what the user did in the panel or with a shortcut went is
// told in the window while that is in front, else beside the icon, or by the
// system where it failed; 重试 does it again.
func TestTrayJobTold(t *testing.T) {
	for _, front := range []bool{true, false} {
		api := fake.NewInstant()
		var mu sync.Mutex
		var flashed []string
		j := &trayJobs{tells: api, front: func() bool { return front }, flash: func(s string) { flashed = append(flashed, s) }}
		j.run("没有完成", func() error { return nil }, "")
		j.run("没有完成", func() error { return nil }, "已开启系统代理")
		if told := len(api.TakeNotices()); front != (told == 1) || front != (len(flashed) == 0) {
			t.Errorf("front %v: %d notices, beside the icon %q", front, told, flashed)
		}
		if err := j.retry(); err == nil {
			t.Error("nothing failed, and it is done again")
		}
		j.run("没有完成", func() error { return app.ErrAuthCanceled }, "好了")
		if n := len(api.TakeNotices()); n != 0 {
			t.Errorf("what the user called off: %d notices", n)
		}
		runs := 0
		again := make(chan struct{}, 9)
		j.run("端口被占用", func() error {
			mu.Lock()
			defer mu.Unlock()
			if runs++; runs > 1 {
				again <- struct{}{}
				return nil
			}
			return errors.New("exit status 1")
		}, "")
		p := api.Messages().Recent
		if len(p) != 1 || p[0].Event != app.EvTrayFailed || p[0].Title != "端口被占用" || !slices.Contains(p[0].Actions[:], app.ActRetry) || !p[0].System {
			t.Fatalf("failed: %+v", p)
		}
		if err := j.retry(); err != nil {
			t.Fatal(err)
		}
		<-again
		if err := j.retry(); err == nil {
			t.Error("done again twice")
		}
		j.fail(env.Note{Title: "不行"})
		for _, m := range api.Messages().Recent {
			if m.Title == "不行" && m.Actions != ([2]app.NoticeAction{}) {
				t.Errorf("a button that does nothing: %+v", m.Actions)
			}
		}
	}
}

// The card's 重试 gets to the process that has the job.
func TestTrayRetryButton(t *testing.T) {
	api, s, tt := newSketch(t)
	live(tt)
	toFront(s, tt, true)
	var runs atomic.Int32
	s.runJob("没有完成", func() error {
		if runs.Add(1) == 1 {
			return errors.New("exit status 1")
		}
		return nil
	}, "")
	after(tt, time.Second)
	fn := s.noticeAction(api.Messages().Recent[0].Notice, app.ActRetry)
	if fn == nil {
		t.Fatal("重试 does nothing")
	}
	fn()
	waitUntil(t, func() bool { return runs.Load() == 2 })
}
