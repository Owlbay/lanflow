package view

import (
	"errors"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// newUser is a first run's service: nothing agreed to, no subscription.
func newUser(t *testing.T) *fake.Fake {
	t.Helper()
	api := fake.NewInstant()
	api.ClearSubscriptions()
	if err := api.UpdateUIState(func(u *model.UIState) { u.DisclaimerAccepted = 0 }); err != nil {
		t.Fatal(err)
	}
	return api
}

// TestDisclaimerFirst: on every form the first run shows the disclaimer alone;
// only the checkbox and then 同意并继续 lead to the welcome screen, and the next
// run does not ask again.
func TestDisclaimerFirst(t *testing.T) {
	for _, form := range []struct {
		name string
		opts Options
		w, h int
	}{
		{"desktop", Options{Mac: true, Sync: true}, DefaultWidth, DefaultHeight},
		{"least window", Options{Windows: true, Sync: true}, MinWidth, MinHeightWindows},
		{"tablet", Options{Mobile: true, Sync: true}, 1180, 820},
		{"phone", Options{Mobile: true, Sync: true}, 360, 780},
	} {
		t.Run(form.name, func(t *testing.T) {
			api := newUser(t)
			s := New(api, form.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, form.w, form.h)
			s.OpenImportLink("lanflow://import?url=https%3A%2F%2Fexample.com%2Fsub") // waits its turn
			settlePhone(tt)
			if !tt.HasText("免责声明") || tt.HasText("导入订阅") || tt.HasText("从链接导入") {
				t.Fatalf("first run: %q", tt.Texts())
			}
			if got := tt.HasText("不同意并退出"); got == form.opts.Mobile {
				t.Errorf("quit button shown: %v", got)
			}
			_ = tt.Click("同意并继续") // disabled
			settlePhone(tt)
			if !s.gate.due || api.UIState().DisclaimerAccepted != 0 {
				t.Fatal("agreed without the checkbox")
			}
			click(t, tt, "我已阅读并理解以上内容")
			click(t, tt, "同意并继续")
			settlePhone(tt)
			if tt.HasText("免责声明") || api.UIState().DisclaimerAccepted != model.DisclaimerVersion {
				t.Fatalf("after agreeing: %q", tt.Texts())
			}
			if s.Page() != env.Subs || !tt.HasText("从链接导入") {
				t.Errorf("the link that came meanwhile: on %s, %q", s.Page(), tt.Texts())
			}
			again := New(api, form.opts)
			t.Cleanup(again.Close)
			if again.gate.due {
				t.Error("the next run asks again")
			}
		})
	}
}

// TestDisclaimerQuit: 不同意并退出 leaves without agreeing, and the question
// that quitting may ask shows over the disclaimer.
func TestDisclaimerQuit(t *testing.T) {
	api := newUser(t)
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	quit := false
	s.gate.quit = func() { s.AskQuit(func() { quit = true }) }
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	click(t, tt, "不同意并退出")
	settlePhone(tt)
	click(t, tt, "退出")
	settlePhone(tt)
	if !quit || !s.gate.due || api.UIState().DisclaimerAccepted != 0 {
		t.Errorf("quit %v, due %v, accepted %d", quit, s.gate.due, api.UIState().DisclaimerAccepted)
	}
}

// TestDisclaimerMore: a low window says that there is more to read, until the
// end of it shows.
func TestDisclaimerMore(t *testing.T) {
	s := New(newUser(t), Options{Windows: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, MinWidth, MinHeightWindows)
	settlePhone(tt)
	if !tt.HasText("向下滚动查看其余内容") {
		t.Fatalf("not told of the rest: %q", tt.Texts())
	}
	tt.Scroll(MinWidth/2, 300, 0, 2000)
	settlePhone(tt)
	if tt.HasText("向下滚动查看其余内容") {
		t.Error("still told of more at the end")
	}
}

// failUIState is a service that cannot save the UI state.
type failUIState struct{ app.API }

func (failUIState) UpdateUIState(func(*model.UIState)) error {
	return errors.New("保存设置失败：磁盘已满")
}

// TestDisclaimerNotSaved: the disclaimer stays, with the reason, when the
// answer could not be saved.
func TestDisclaimerNotSaved(t *testing.T) {
	s := New(failUIState{newUser(t)}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	click(t, tt, "我已阅读并理解以上内容")
	click(t, tt, "同意并继续")
	settlePhone(tt)
	if !s.gate.due || !tt.HasText("保存设置失败：磁盘已满") || !tt.HasText("同意并继续") {
		t.Errorf("after the failure: %q", tt.Texts())
	}
}
