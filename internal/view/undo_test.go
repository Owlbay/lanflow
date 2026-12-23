package view

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// deletion is an Undo that counts what comes of it.
type deletion struct {
	env.Undo
	committed, reverted int
}

func deletionOf(name string, fail error) *deletion {
	d := &deletion{}
	d.Undo = env.Undo{
		Key: "sub:" + name, Title: "已删除「" + name + "」",
		Commit: func() error { d.committed++; return fail },
		Revert: func() { d.reverted++ },
	}
	return d
}

func TestUndo(t *testing.T) {
	undo := i18n.T("撤销|删除")
	type test struct {
		*testing.T
		s  *Shell
		tt *ui.Tester
	}
	// check tells what came of d: over is whether the page shows it again,
	// or it is gone for good.
	check := func(t test, d *deletion, what string, committed, reverted int, over bool) {
		t.Helper()
		if d.committed != committed || d.reverted != reverted || t.s.env.Undoing(d.Key) == over {
			t.Fatalf("%s: committed %d times, reverted %d, still on its way %v; want %d, %d, %v",
				what, d.committed, d.reverted, t.s.env.Undoing(d.Key), committed, reverted, !over)
		}
		if over && t.tt.HasText(d.Title) {
			t.tt.Advance(time.Second)
			if t.tt.HasText(d.Title) {
				t.Fatalf("%s: its notification stays: %q", what, t.tt.Texts())
			}
		}
	}
	remove := func(t test, d *deletion) {
		t.Helper()
		t.s.env.Undoable(d.Undo)
		settleToast(t.tt)
		check(t, d, "deleted", 0, 0, false)
		if !t.tt.HasText(d.Title) {
			t.Fatalf("no notification: %q", t.tt.Texts())
		}
	}
	for name, run := range map[string]func(t test){
		"taken back": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			click(t.T, t.tt, undo)
			check(t, d, "after 撤销", 0, 1, true)
			t.tt.Advance(10 * time.Second)
			check(t, d, "later", 0, 1, true)
			// And deleted again.
			d.reverted = 0
			t.tt.Move(600, 300) // off the notification, whose time it stops
			remove(t, d)
			t.tt.Advance(10 * time.Second)
			check(t, d, "deleted again, in the end", 1, 0, true)
		},
		"its time over": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			t.tt.Advance(5 * time.Second)
			check(t, d, "after 5 s", 0, 0, false)
			t.tt.Advance(time.Second)
			check(t, d, "after 6 s", 1, 0, true)
		},
		"the pointer holds it": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			r, _ := t.tt.Find(d.Title)
			t.tt.Move(r.X+5, r.Y+5)
			t.tt.Advance(20 * time.Second)
			check(t, d, "under the pointer for 20 s", 0, 0, false)
		},
		"closed": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			click(t.T, t.tt, i18n.T("关闭"))
			check(t, d, "closed", 1, 0, true)
		},
		"pushed out": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			for _, s := range []string{"一", "二"} {
				showNote(t.s, t.tt, env.Note{Title: s})
			}
			check(t, d, "with two newer ones", 0, 0, false)
			showNote(t.s, t.tt, env.Note{Title: "三"})
			check(t, d, "with three newer ones", 1, 0, true)
		},
		"one key counts once": func(t test) {
			d, again := deletionOf("A", nil), deletionOf("A", nil)
			remove(t, d)
			t.s.env.Undoable(again.Undo)
			t.tt.Advance(10 * time.Second)
			check(t, d, "deleted twice", 1, 0, true)
			check(t, again, "the second time", 0, 0, true)
		},
		"flushed": func(t test) {
			a, b := deletionOf("A", nil), deletionOf("B", nil)
			remove(t, a)
			remove(t, b)
			t.s.env.FlushUndo()
			t.tt.Frame()
			check(t, a, "A flushed", 1, 0, true)
			check(t, b, "B flushed", 1, 0, true)
			t.tt.Advance(10 * time.Second)
			check(t, a, "A later", 1, 0, true)
		},
		"the window hides": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			t.s.SetBackground(true)
			t.tt.Frame()
			check(t, d, "hidden", 1, 0, true)
		},
		"the app quits": func(t test) {
			d := deletionOf("A", nil)
			remove(t, d)
			t.s.Close()
			t.tt.Frame()
			check(t, d, "closed", 1, 0, true)
		},
		"the commit fails": func(t test) {
			d := deletionOf("A", errors.New("写入设置失败"))
			remove(t, d)
			t.tt.Advance(6 * time.Second)
			check(t, d, "failed", 1, 0, true)
			settleToast(t.tt)
			if !t.tt.HasText("写入设置失败") {
				t.Fatalf("no word of it: %q", t.tt.Texts())
			}
		},
		"⌘Z takes the newest back": func(t test) {
			a, b := deletionOf("A", nil), deletionOf("B", nil)
			remove(t, a)
			remove(t, b)
			t.tt.Key(ui.Cmd, ui.KeyZ)
			check(t, b, "B after ⌘Z", 0, 1, true)
			check(t, a, "A after ⌘Z", 0, 0, false)
			t.tt.Key(ui.Cmd, ui.KeyZ)
			check(t, a, "A after another", 0, 1, true)
			t.tt.Key(ui.Cmd, ui.KeyZ)
			check(t, b, "B after one too many", 0, 1, true)
		},
		"⌘Z stays with a text field": func(t test) {
			d := deletionOf("A", nil)
			t.s.navigate(env.Proxies, "")
			t.tt.Frame()
			click(t.T, t.tt, i18n.T("搜索节点"))
			remove(t, d)
			t.tt.Type("a")
			t.tt.Key(ui.Cmd, ui.KeyZ)
			check(t, d, "after ⌘Z in the search field", 0, 0, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, s, tt := newTest(t)
			run(test{t, s, tt})
		})
	}
}

// Quitting waits for the deletions being committed, and a page's next job
// for those before it.
func TestUndoCommitsFirst(t *testing.T) {
	s := New(fake.NewInstant(), Options{Mac: true})
	var order []string
	s.env.Undoable(env.Undo{Key: "rule:1", Commit: func() error {
		time.Sleep(50 * time.Millisecond)
		order = append(order, "delete")
		return nil
	}})
	s.env.FlushUndo()
	moved := make(chan struct{})
	s.env.Run(func() error { order = append(order, "move"); close(moved); return nil }, "")
	<-moved
	if len(order) != 2 || order[0] != "delete" {
		t.Fatalf("ran %v", order)
	}
	done := false
	s.env.Undoable(env.Undo{Key: "rule:2", Commit: func() error {
		time.Sleep(50 * time.Millisecond)
		done = true
		return nil
	}})
	s.Close()
	if !done {
		t.Fatal("Close did not wait for the deletion")
	}
}

// However long a deletion takes, the jobs after it do not overtake it; only
// quitting stops waiting, after undoWait.
func TestUndoSlowCommit(t *testing.T) {
	limit := undoWait
	undoWait = 20 * time.Millisecond
	t.Cleanup(func() { undoWait = limit })
	for name, start := range map[string]func(s *Shell, job func() error){
		"Run":     func(s *Shell, job func() error) { s.env.Run(job, "") },
		"RunThen": func(s *Shell, job func() error) { s.env.RunThen(job, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			s := New(fake.NewInstant(), Options{Mac: true})
			deleted, moved := make(chan struct{}), make(chan struct{})
			s.env.Undoable(env.Undo{Key: "rule:1", Commit: func() error { <-deleted; return nil }})
			s.env.FlushUndo()
			start(s, func() error { close(moved); return nil })
			select {
			case <-moved:
				t.Fatal("the job overtook the deletion")
			case <-time.After(10 * undoWait):
			}
			close(deleted)
			select {
			case <-moved:
			case <-time.After(5 * time.Second):
				t.Fatal("the job does not run after the deletion")
			}
			s.Close()
		})
	}
	t.Run("quitting", func(t *testing.T) {
		s := New(fake.NewInstant(), Options{Mac: true})
		tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
		tt.Frame()
		stuck := make(chan struct{})
		defer close(stuck)
		s.env.Undoable(env.Undo{Key: "rule:1", Commit: func() error { <-stuck; return nil }})
		quit := false
		s.AskQuit(func() { quit = true })
		tt.Frame()
		tt.Advance(time.Second)
		click(t, tt, i18n.T("退出"))
		for end := time.Now().Add(5 * time.Second); !quit && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			tt.Frame()
		}
		if !quit {
			t.Fatal("退出 waits for a deletion that never ends")
		}
		closed := make(chan struct{})
		go func() { s.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Fatal("Close waits for a deletion that never ends")
		}
	})
}

// CommitUndo returns once the deletions are done, or after undoWait.
func TestCommitUndo(t *testing.T) {
	limit := undoWait
	t.Cleanup(func() { undoWait = limit })
	s := New(fake.NewInstant(), Options{Mac: true})
	deleted := false
	s.env.Undoable(env.Undo{Key: "rule:1", Commit: func() error {
		time.Sleep(50 * time.Millisecond)
		deleted = true
		return nil
	}})
	if s.CommitUndo(); !deleted {
		t.Fatal("did not wait for the deletion")
	}
	undoWait = 20 * time.Millisecond
	stuck, done := make(chan struct{}), make(chan struct{})
	defer close(stuck)
	s.env.Undoable(env.Undo{Key: "rule:2", Commit: func() error { <-stuck; return nil }})
	go func() { s.CommitUndo(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("waits for a deletion that never ends")
	}
}
