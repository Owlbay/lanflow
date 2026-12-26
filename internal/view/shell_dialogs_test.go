package view

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestRecoveryPromptCannotBeDismissed: Escape closed the "系统代理未恢复"
// dialog for good, with the system proxy still pointing at a dead port
// and nothing else in the window to answer the question with. It stays
// up until one of its two buttons is chosen.
func TestRecoveryPromptCannotBeDismissed(t *testing.T) {
	api, s, tt := newSketch(t)
	api.SetPendingRecovery(true)
	tt.Frame()
	if !tt.HasText("恢复为关闭") {
		t.Fatalf("recovery prompt not shown: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("恢复为关闭") || !s.recovery {
		t.Fatalf("Escape closed the recovery prompt: %q", tt.Texts())
	}
	tt.ClickAt(5, 5) // outside the dialog
	tt.Frame()
	tt.Frame()
	if !tt.HasText("恢复为关闭") || !s.recovery {
		t.Fatalf("a click outside closed the recovery prompt: %q", tt.Texts())
	}
	answer(t, tt, "恢复为关闭")
	tt.Frame()
	tt.Frame()
	if api.Status().PendingRecovery || tt.HasText("恢复为关闭") || s.recovery {
		t.Fatal("the answer did not resolve the recovery")
	}
}

// failRecovery is the fake with a ResolveRecovery that fails.
type failRecovery struct{ *fake.Fake }

func (failRecovery) ResolveRecovery(bool) error { return errors.New("无法修改系统代理") }

// TestRecoveryPromptReturnsWhenResolvingFails: the question is still
// open after a failed answer, so the dialog comes back.
func TestRecoveryPromptReturnsWhenResolvingFails(t *testing.T) {
	f := fake.NewInstant()
	s := New(failRecovery{f}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	f.SetPendingRecovery(true)
	tt.Frame()
	answer(t, tt, "恢复为关闭")
	tt.Frame()
	tt.Frame()
	if !s.recovery || !tt.HasText("保持开启并启动内核") {
		t.Fatalf("the prompt did not return after the failure: %q", tt.Texts())
	}
	// a card says so, the error's own text behind 查看详情
	if !tt.HasText("系统代理没有恢复") || !tt.HasText("查看详情") {
		t.Fatalf("the failure was not reported: %q", tt.Texts())
	}
}

// TestConfirmationsQueue: a confirmation asked while another is open
// waits for it; before, it replaced the open one, whose onOK never ran.
func TestConfirmationsQueue(t *testing.T) {
	_, s, tt := newSketch(t)
	var got []string
	s.ask("放弃修改？", "一", "放弃", true, func() { got = append(got, "discard") })
	tt.Frame()
	s.AskQuit(func() { got = append(got, "quit") })
	s.AskQuit(func() { got = append(got, "quit again") }) // 退出 chosen twice: one question
	tt.Frame()
	if !tt.HasText("放弃修改？") || tt.HasText(i18n.T("退出后将关闭系统代理")) {
		t.Fatalf("the first confirmation should still show: %q", tt.Texts())
	}
	answer(t, tt, "放弃")
	tt.Frame()
	if len(got) != 1 || got[0] != "discard" {
		t.Fatalf("answers %q, want the first confirmation's", got)
	}
	if !tt.HasText(i18n.T("退出后将关闭系统代理")) {
		t.Fatalf("the queued confirmation did not come up: %q", tt.Texts())
	}
	click(t, tt, "取消")
	tt.Frame()
	tt.Frame()
	if len(got) != 1 || s.confirm != nil || len(s.confirms) != 0 {
		t.Fatalf("after cancelling: answers %q, %d waiting", got, len(s.confirms))
	}
	if tt.HasText(i18n.T("退出后将关闭系统代理")) {
		t.Fatalf("the duplicate question was asked again: %q", tt.Texts())
	}
}

// TestAskFromAnotherGoroutine: the quit question of the split comes on
// the RPC event goroutine while the UI thread builds frames (run with
// -race); it shows, and its answer runs on the UI thread.
func TestAskFromAnotherGoroutine(t *testing.T) {
	_, s, tt := newSketch(t)
	var wg sync.WaitGroup
	quit := false
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.AskQuit(func() { quit = true })
	}()
	for i := 0; i < 20; i++ {
		tt.Frame()
	}
	wg.Wait()
	tt.Frame()
	if !tt.HasText(i18n.T("退出后将关闭系统代理")) {
		t.Fatalf("quit confirmation not shown: %q", tt.Texts())
	}
	answer(t, tt, "退出")
	tt.Frame()
	if !quit {
		t.Fatal("quit did not run")
	}
}

// TestRunThenOffTheUIThread: without Sync the job runs on its own
// goroutine and done on the UI thread, in the next build.
func TestRunThenOffTheUIThread(t *testing.T) {
	api := fake.NewInstant()
	s := New(api, Options{Mac: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	jobDone := make(chan struct{})
	state := "" // as a page's field: written by done only, read by the view
	var result string
	s.env.RunThen(func() error {
		result = "computed"
		close(jobDone)
		return errors.New("失败")
	}, func(err error) {
		state = result + ": " + err.Error()
	})
	<-jobDone
	for i := 0; i < 100 && state == ""; i++ {
		tt.Frame() // drains what the job posted
	}
	if state != "computed: 失败" {
		t.Fatalf("state %q", state)
	}
	if tt.HasText("失败") {
		t.Fatal("RunThen toasts nothing by itself")
	}
	// A nil job only queues done for the UI thread.
	ran := false
	s.env.OnUI(func() { ran = true })
	if ran {
		t.Fatal("OnUI ran at once instead of on the UI thread's next build")
	}
	tt.Frame()
	if !ran {
		t.Fatal("OnUI did not run")
	}
	var _ app.API = api
}

// TestAskQuitBeforeFirstFrame: when the tray opens the window to ask
// before quitting (OpenQuit), queueing AskQuit before the first frame
// shows the quit confirmation immediately without missing frame 1.
func TestAskQuitBeforeFirstFrame(t *testing.T) {
	if OpenQuit != "quit" {
		t.Fatalf("OpenQuit = %q, want %q", OpenQuit, "quit")
	}
	_, s, tt := newSketch(t)
	quit := false
	s.AskQuit(func() { quit = true })
	tt.Frame()
	if !tt.HasText(i18n.T("退出后将关闭系统代理")) {
		t.Fatalf("quit confirmation missing on first frame: %q", tt.Texts())
	}
	answer(t, tt, "退出")
	tt.Frame()
	if !quit {
		t.Fatal("quit did not run")
	}
}

// TestAskQuitCommitsFirst: 取消 keeps a deletion waiting, and 退出 quits only
// once it is done, as the service that does it may go before the window.
func TestAskQuitCommitsFirst(t *testing.T) {
	s := New(fake.NewInstant(), Options{Mac: true}) // the jobs run on goroutines
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	tt.Frame()
	deleting, done := make(chan struct{}), make(chan struct{})
	s.env.Undoable(env.Undo{Key: "sub:1", Title: "已删除「备用机场」", Commit: func() error {
		close(deleting)
		<-done
		return nil
	}})
	quit := false
	ask := func(press string) {
		s.AskQuit(func() { quit = true })
		tt.Frame()
		pass(tt, time.Second)
		click(t, tt, press)
		tt.Frame()
	}
	ask("取消")
	if quit || !s.env.CanUndo() {
		t.Fatalf("取消: quit %v, the deletion waits %v", quit, s.env.CanUndo())
	}
	ask("退出")
	<-deleting
	tt.Frame()
	if quit {
		t.Fatal("quits while it still deletes")
	}
	close(done)
	for end := time.Now().Add(2 * time.Second); !quit && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		tt.Frame()
	}
	if !quit {
		t.Fatal("does not quit")
	}
}

// TestConfirmationAfterAnother: the next question starts anew, with the focus on
// 取消, so that neither Enter nor the second click of a double one answers it.
func TestConfirmationAfterAnother(t *testing.T) {
	for _, queued := range []bool{true, false} { // else the first one's answer asks it
		for _, first := range []bool{true, false} {
			for _, second := range []bool{true, false} {
				for _, how := range []string{"click", "keys", "double click"} {
					t.Run(fmt.Sprintf("queued %v/danger %v, %v/%s", queued, first, second, how), func(t *testing.T) {
						_, s, tt := newSketch(t)
						page := ""
						for _, a := range tt.AccessAll() {
							if a.Role == ui.RoleMenuButton {
								page = a.Name
								break
							}
						}
						has := func(name string) bool {
							for _, a := range tt.AccessAll() {
								if a.Focused {
									return a.Name == name
								}
							}
							return false
						}
						for range 30 {
							if has(page) {
								break
							}
							tt.Key(0, ui.KeyTab)
							tt.Frame()
						}
						if page == "" || !has(page) {
							t.Fatalf("nothing of the page has the focus, not %q", page)
						}
						var got []string
						two := func() { s.ask("二？", "第二个", "移除", second, func() { got = append(got, "two") }) }
						s.ask("一？", "第一个", "继续", first, func() {
							got = append(got, "one")
							if !queued {
								two()
							}
						})
						settle := func() {
							for range 12 {
								pass(tt, 50*time.Millisecond)
							}
							tt.Frame()
						}
						tt.Frame()
						settle()
						if queued {
							two()
							tt.Frame()
						}
						b, ok := tt.AccessByRole(ui.RoleButton, "继续")
						if !ok {
							t.Fatalf("no question: %q", tt.Texts())
						}
						x, y := b.Bounds.X+9, b.Bounds.Y+9
						if how == "keys" {
							tt.Key(0, ui.KeyTab)
							tt.Key(0, ui.KeyEnter)
						} else {
							tt.ClickAt(x, y)
						}
						if how == "double click" {
							pass(tt, 150*time.Millisecond)
							tt.ClickAt(x, y)
						}
						settle()
						if len(got) != 1 || !tt.HasText("第二个") {
							t.Fatalf("answered %q: %q", got, tt.Texts())
						}
						if no, _ := tt.AccessByRole(ui.RoleButton, "取消"); !no.Focused {
							t.Error("取消 does not have the focus")
						}
						tt.Key(0, ui.KeyEnter)
						settle()
						if len(got) != 1 || tt.HasText("第二个") {
							t.Errorf("Enter answered %q: %q", got, tt.Texts())
						}
						if !has(page) {
							t.Errorf("the focus is not back at %q", page)
						}
						// And 移除 does what it says once it was there to be read.
						two()
						tt.Frame()
						settle()
						click(t, tt, "移除")
						tt.Frame()
						if len(got) != 2 {
							t.Errorf("移除 answered %q", got)
						}
						settle()
						if !has(page) {
							t.Errorf("after 移除 the focus is not back at %q", page)
						}
					})
				}
			}
		}
	}
}
