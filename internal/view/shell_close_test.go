package view

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

const closeAsks = "关闭窗口后继续运行？"

// closing is a window that the user closes, the way both main programs do it:
// what Closing says is done, and "" leaves it open.
type closing struct {
	s    *Shell
	tt   *ui.Tester
	did  []string // what became of it, but for the question
	asks int
}

func newClosing(t *testing.T, api app.API, mac bool) *closing {
	t.Helper()
	s := New(api, Options{Mac: mac, Windows: !mac, Sync: true})
	t.Cleanup(s.Close)
	return &closing{s: s, tt: newSketchTester(t, s.View, DefaultWidth, DefaultHeight)}
}

func (w *closing) close() {
	switch did := w.s.Closing(w.close); did {
	case "":
		w.asks++
	default:
		w.did = append(w.did, did)
	}
	settle(w.tt)
}

func (w *closing) want(t *testing.T, when string, asks int, did ...string) {
	t.Helper()
	if w.asks != asks || len(w.did) != len(did) || len(did) > 0 && w.did[len(did)-1] != did[len(did)-1] {
		t.Fatalf("%s: asked %d times and %q, want %d and %q", when, w.asks, w.did, asks, did)
	}
}

// TestCloseAsksOnce: the first time the window is closed the user says what
// that does. It is asked once, and the answer is the setting 关闭窗口时.
func TestCloseAsksOnce(t *testing.T) {
	for _, c := range []struct {
		button, answer, body string
		mac                  bool
	}{
		{"继续运行", model.CloseHides, "Lanflow 会留在菜单栏，代理不中断。", true},
		{"退出 Lanflow", model.CloseQuits, "Lanflow 会留在通知区域，代理不中断。", false},
	} {
		api := fake.NewInstant()
		w := newClosing(t, api, c.mac)
		system := spySystem(w.s.sys)
		w.close()
		w.close() // once more, the question being up
		if !w.tt.HasText(closeAsks) || !w.tt.HasText(c.body) {
			t.Fatalf("not asked: %q", w.tt.Texts())
		}
		w.want(t, "asked", 2)
		answer(t, w.tt, c.button)
		settle(w.tt)
		w.want(t, c.button, 2, c.answer)
		if w.tt.HasText(closeAsks) {
			t.Fatal("asked twice")
		}
		if set := api.Settings(); set.CloseWindow != c.answer || set.CloseToTray != (c.answer == model.CloseHides) {
			t.Fatalf("关闭窗口时 is %q, %v", set.CloseWindow, set.CloseToTray)
		}
		w.close()
		w.want(t, "again", 2, c.answer, c.answer)
		// The setting is all there is of it: the next run has nothing else.
		if w.s.hiddenFlag != "" {
			if _, err := os.Stat(w.s.hiddenFlag); err == nil {
				t.Error("a mark beside the setting")
			}
		}
		next := newClosing(t, api, c.mac)
		next.close()
		next.want(t, "the next run", 0, c.answer)
		if told := system.told(); len(told) != 0 {
			t.Errorf("the system was told %q", told)
		}
	}
}

// TestCloseEnter: Enter is 继续运行, the button that stands out, whatever had the
// focus before.
func TestCloseEnter(t *testing.T) {
	for name, before := range map[string]func(w *closing){
		"nothing":  func(*closing) {},
		"a click":  func(w *closing) { click(t, w.tt, "代理") },
		"tab":      func(w *closing) { w.tt.Key(0, ui.KeyTab) },
		"search":   func(w *closing) { w.s.OpenSearch() },
		"feedback": func(w *closing) { w.s.OpenFeedback("") },
	} {
		w := newClosing(t, fake.NewInstant(), true)
		settle(w.tt)
		before(w)
		settle(w.tt)
		w.close()
		pass(w.tt, time.Second)
		if f, ok := focused(w.tt); !ok || f.Name != "继续运行" {
			t.Errorf("%s: the focus is on %+v", name, f)
		}
		w.tt.Key(0, ui.KeyEnter)
		settle(w.tt)
		w.want(t, name, 1, model.CloseHides)
	}
}

// TestCloseCanceled: closing the question is no answer: the window stays, and
// it is asked the next time.
func TestCloseCanceled(t *testing.T) {
	api := fake.NewInstant()
	w := newClosing(t, api, true)
	for i, cancel := range []func(){
		func() { w.tt.Key(0, ui.KeyEscape) },
		func() { w.tt.ClickAt(4, DefaultHeight-4) }, // outside of it
	} {
		w.close()
		pass(w.tt, time.Second)
		w.tt.Frame()
		if !w.tt.HasText(closeAsks) {
			t.Fatalf("%d: not asked: %q", i, w.tt.Texts())
		}
		cancel()
		settle(w.tt)
		if w.tt.HasText(closeAsks) {
			t.Fatalf("%d: still asked", i)
		}
		w.want(t, "canceled", i+1)
		if set := api.Settings(); set.CloseWindow != "" || !set.CloseToTray {
			t.Fatalf("%d: 关闭窗口时 is %q, %v", i, set.CloseWindow, set.CloseToTray)
		}
	}
}

// TestCloseAsksNobodyWhoKnows: who has chosen already, or was told by an older
// version that the app runs on, is not asked.
func TestCloseAsksNobodyWhoKnows(t *testing.T) {
	quits := fake.NewInstant()
	was := quits.Settings()
	set := was
	set.CloseToTray = false // as an older version stored it
	if err := quits.UpdateSettings(was, set); err != nil {
		t.Fatal(err)
	}
	w := newClosing(t, quits, true)
	w.close()
	w.want(t, "退出 Lanflow", 0, model.CloseQuits)

	w = newClosing(t, fake.NewInstant(), true)
	w.s.hiddenFlag = filepath.Join(t.TempDir(), "tray-notice-shown")
	if err := os.WriteFile(w.s.hiddenFlag, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.close()
	w.want(t, "told before", 0, model.CloseHides)
}

// forgetful stores no settings.
type forgetful struct{ *fake.Fake }

func (forgetful) UpdateSettings(_, _ model.Settings) error { return errors.New("disk full") }

// TestCloseAnswerUnsaved: the window does as told though that cannot be stored,
// once.
func TestCloseAnswerUnsaved(t *testing.T) {
	w := newClosing(t, forgetful{fake.NewInstant()}, true)
	w.close()
	answer(t, w.tt, "退出 Lanflow")
	settle(w.tt)
	w.want(t, "answered", 1, model.CloseQuits)
	w.close()
	w.want(t, "the next time", 2, model.CloseQuits)
}

// TestCloseOverOtherDialogs: the question can be answered whatever else is open,
// or comes up while it is there, and what was typed there is not lost.
func TestCloseOverOtherDialogs(t *testing.T) {
	const typed = "开启 TUN 后打不开网页"
	for name, open := range map[string]func(s *Shell){
		"question": func(s *Shell) { s.ask("放弃修改？", "一", "放弃", true, func() { t.Error("answered") }) },
		"feedback": func(s *Shell) { s.OpenFeedback(typed) },
		"detail":   func(s *Shell) { s.showDetail("", "更新失败\ni/o timeout") },
		"invalid":  func(s *Shell) { s.invalid, s.invalidOpen = &app.Notice{Title: "配置未通过校验", Raw: "x"}, true },
		"update": func(s *Shell) {
			withUpdate(s, &fakeAppUpdate{version: "0.2.0", notes: "修复"}, func() {}).CheckAppUpdate(true, nil)
			s.updOpen = true
		},
		"search": func(s *Shell) { s.pal.open = true },
		"quit":   func(s *Shell) { s.AskQuit(func() { t.Error("quit") }) },
	} {
		for _, first := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				w := newClosing(t, fake.NewInstant(), true)
				if name == "quit" && !first {
					return // takes its place (TestQuitWhileCloseAsked)
				}
				if first {
					open(w.s)
					settle(w.tt)
					w.close()
				} else {
					w.close()
					open(w.s)
					settle(w.tt)
				}
				w.tt.Key(0, ui.KeyTab)
				w.tt.Frame()
				if f, ok := focused(w.tt); !ok || f.Name != "继续运行" && f.Name != "退出 Lanflow" {
					t.Errorf("the focus is on %+v", f)
				}
				w.tt.Key(0, ui.KeyEscape) // for the question alone
				settle(w.tt)
				if w.tt.HasText(closeAsks) || len(w.did) != 0 {
					t.Fatalf("Escape: asked %v, did %q", w.tt.HasText(closeAsks), w.did)
				}
				if name == "feedback" && (!w.s.fb.open || w.s.fb.desc != typed) {
					t.Errorf("the feedback is open %v with %q", w.s.fb.open, w.s.fb.desc)
				}
				w.close()
				answer(t, w.tt, "继续运行")
				settle(w.tt)
				w.want(t, "answered", 2, model.CloseHides)
				if w.tt.HasText(quitAsks) {
					t.Error("quitting is asked about still")
				}
				if name == "feedback" && (!w.s.fb.open || w.s.fb.desc != typed) {
					t.Errorf("answered: the feedback is open %v with %q", w.s.fb.open, w.s.fb.desc)
				}
			})
		}
	}
}

// TestCloseUnderAgentAsk: an agent's request stays on top of it.
func TestCloseUnderAgentAsk(t *testing.T) {
	api := fake.NewInstant()
	w := newClosing(t, api, true)
	w.close()
	spySystem(w.s.sys)
	var said string
	asksInWindow(w.s, AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: `SetMode("global")`}, func(a string) { said = a })
	settle(w.tt)
	if err := w.tt.Click("继续运行"); err == nil {
		t.Fatal("the question is over the agent's request")
	}
	click(t, w.tt, "拒绝")
	settle(w.tt)
	if said != "deny" {
		t.Fatalf("the agent was told %q", said)
	}
	answer(t, w.tt, "继续运行")
	settle(w.tt)
	w.want(t, "answered", 1, model.CloseHides)
}

const quitAsks = "退出后将关闭系统代理"

// TestQuitWhileCloseAsked: who quits while the question is up sees what that
// needs instead, over what is open, and the question is gone for good.
func TestQuitWhileCloseAsked(t *testing.T) {
	w := newClosing(t, fake.NewInstant(), true)
	w.s.ask("放弃修改？", "一", "放弃", true, func() { t.Error("answered") })
	w.s.OpenFeedback("")
	settle(w.tt)
	w.close()
	quit := 0
	w.s.AskQuit(func() { quit++ })
	settle(w.tt)
	if w.tt.HasText(closeAsks) || !w.tt.HasText(quitAsks) {
		t.Fatalf("quitting: %q", w.tt.Texts())
	}
	click(t, w.tt, "取消")
	settle(w.tt)
	if w.tt.HasText(closeAsks) || w.tt.HasText(quitAsks) || !w.tt.HasText("放弃修改？") || quit != 0 {
		t.Fatalf("called off: quit %d, %q", quit, w.tt.Texts())
	}
	w.want(t, "called off", 1)
	w.s.AskQuit(func() { quit++ })
	w.s.confirms = nil // the other question
	settle(w.tt)
	answer(t, w.tt, "退出")
	settle(w.tt)
	if quit != 1 {
		t.Fatalf("quit %d times", quit)
	}
}

// TestCloseQuitsOverOtherDialogs: 退出 Lanflow in the question goes on to what
// quitting asks, which is not left behind what else is open.
func TestCloseQuitsOverOtherDialogs(t *testing.T) {
	w := newClosing(t, fake.NewInstant(), true)
	w.s.ask("放弃修改？", "一", "放弃", true, func() { t.Error("answered") })
	w.s.OpenFeedback("")
	settle(w.tt)
	w.close()
	answer(t, w.tt, "退出 Lanflow")
	settle(w.tt)
	w.want(t, "answered", 1, model.CloseQuits)
	quit := false
	w.s.AskQuit(func() { quit = true }) // as the main program does then
	settle(w.tt)
	answer(t, w.tt, "退出")
	settle(w.tt)
	if !quit {
		t.Fatal("not quit")
	}
}

// slow stores the settings once it is let.
type slow struct {
	*fake.Fake
	free chan struct{}
}

func (a *slow) UpdateSettings(base, next model.Settings) error {
	<-a.free
	return a.Fake.UpdateSettings(base, next)
}

// TestCloseWhileStored: the answer counts from the click on, though storing it
// takes a while: closing the window again does not ask again, and quitting then
// does not have it close as well.
func TestCloseWhileStored(t *testing.T) {
	for _, quits := range []bool{false, true} {
		api := &slow{fake.NewInstant(), make(chan struct{})}
		s := New(api, Options{Mac: true}) // the jobs run on goroutines
		t.Cleanup(s.Close)
		w := &closing{s: s, tt: newSketchTester(t, s.View, DefaultWidth, DefaultHeight)}
		w.close()
		answer(t, w.tt, "继续运行")
		settle(w.tt)
		w.close()
		if w.tt.HasText(closeAsks) || len(w.did) != 0 {
			t.Fatalf("closed again: asked %v, did %q", w.tt.HasText(closeAsks), w.did)
		}
		if quits {
			w.s.AskQuit(func() {})
			settle(w.tt)
		}
		close(api.free)
		storing := func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.closeStoring != ""
		}
		for i := 0; i < 500 && storing(); i++ {
			time.Sleep(2 * time.Millisecond)
			w.tt.Frame()
		}
		settle(w.tt)
		if set := api.Settings(); set.CloseWindow != model.CloseHides {
			t.Fatalf("stored %q", set.CloseWindow)
		}
		if w.tt.HasText(closeAsks) {
			t.Error("a question is left")
		}
		if quits {
			w.want(t, "quitting", 2)
			if !w.tt.HasText(quitAsks) {
				t.Error("quitting asks nothing")
			}
			continue
		}
		w.want(t, "stored", 2, model.CloseHides)
	}
}
