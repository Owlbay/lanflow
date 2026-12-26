package view

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestFeedbackDialog: compose, preview everything, send only with an
// endpoint.
func TestFeedbackDialog(t *testing.T) {
	api, s, tt := newSketch(t)
	s.OpenFeedback("TUN 下网页打不开")
	tt.Frame()
	if !tt.HasText("反馈问题") || !tt.HasText("预览将要发送的内容") {
		t.Fatalf("compose: %q", tt.Texts())
	}
	click(t, tt, "预览将要发送的内容")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "返回"); !ok || !tt.HasText("保存到文件…") || !tt.HasText("附件：诊断包 diagnostics.tar.gz，4 个文件") {
		t.Fatalf("preview: %q", tt.Texts())
	}
	if !hasPrefix(tt, "system.txt · ") {
		t.Fatalf("attachments not listed: %q", tt.Texts())
	}
	// no endpoint: no 发送, only the file
	if _, ok := tt.AccessByRole(ui.RoleButton, "发送"); ok {
		t.Fatal("发送 without an endpoint")
	}
	set := api.Settings()
	set.Feedback.Endpoint = "https://reports.example.com"
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	answer(t, tt, "发送") // the layer has come in
	tt.Frame()
	tt.Frame()
	if s.fb.open || !tt.HasText("反馈已发送") {
		t.Fatalf("after sending: %q", tt.Texts())
	}
	// News, not the outcome of a click that shows: a card with the report's ID.
	if n := s.notes.cards; len(n) != 1 || n[0].Level != env.News || !strings.HasPrefix(n[0].Detail, "报告 ID：") {
		t.Fatalf("cards %+v", n)
	}
	if api.FeedbackInfo().LastSentAt.IsZero() {
		t.Fatal("not sent")
	}
}

// TestCrashPrompt: a card tells of a crash of the previous run, whose button
// opens the feedback dialog. Closing the card is an answer too, its time is not.
func TestCrashPrompt(t *testing.T) {
	for _, how := range []string{"report", "close", "time"} {
		api, s, tt := newSketch(t)
		live(tt)
		api.SimulateCrash()
		api.PushNotice(app.NewNotice(app.EvCrashReport, "上次意外退出了", ""))
		after(tt, time.Second)
		if !tt.HasText("上次意外退出了") || s.fb.open {
			t.Fatalf("no card alone: %q", tt.Texts())
		}
		switch how {
		case "report":
			click(t, tt, "反馈…")
			after(tt, time.Second)
			if !tt.HasText("预览将要发送的内容") || !strings.Contains(s.fb.desc, "意外退出") {
				t.Fatalf("no feedback dialog: %q %q", s.fb.desc, tt.Texts())
			}
		case "close":
			click(t, tt, "关闭")
			after(tt, time.Second)
		case "time":
			after(tt, time.Minute)
		}
		if tt.HasText("上次意外退出了") {
			t.Fatalf("%s: the card stays: %q", how, tt.Texts())
		}
		if asks := api.FeedbackInfo().LastCrash != nil; asks != (how == "time") {
			t.Errorf("%s: is asked about again: %v", how, asks)
		}
	}
}

func hasPrefix(tt interface{ Texts() []string }, p string) bool {
	for _, s := range tt.Texts() {
		if len(s) >= len(p) && s[:len(p)] == p {
			return true
		}
	}
	return false
}

// TestFeedbackKeepsWhatWasTyped: a click beside the dialog asks before it
// drops an account or a contact, and closes an untouched one at once.
func TestFeedbackKeepsWhatWasTyped(t *testing.T) {
	_, s, tt := newSketch(t)
	beside := func() {
		for range 10 { // the dialog has come in
			pass(tt, 100*time.Millisecond)
		}
		tt.ClickAt(5, 400)
		tt.Frame()
		tt.Frame()
	}
	s.OpenFeedback("上次 Lanflow 意外退出。")
	tt.Frame()
	beside()
	if s.fb.open || tt.HasText("放弃修改？") {
		t.Fatalf("an untouched dialog: open %v, %q", s.fb.open, tt.Texts())
	}
	for _, preview := range []bool{false, true} {
		s.OpenFeedback("")
		tt.Frame()
		s.fb.desc = "网页打不开"
		tt.Frame()
		if preview {
			click(t, tt, "预览将要发送的内容")
			tt.Frame()
		}
		beside()
		if !s.fb.open || !tt.HasText("放弃修改？") || s.fb.desc != "网页打不开" {
			t.Fatalf("preview %v: open %v, desc %q, %q", preview, s.fb.open, s.fb.desc, strings.Join(tt.Texts(), "|"))
		}
		answer(t, tt, "放弃")
		tt.Frame()
		if s.fb.open {
			t.Fatalf("preview %v: still open after 放弃", preview)
		}
	}
}

// TestFeedbackPhoneCompose: on a phone the compose step has its title over its
// buttons, side by side at the bottom, also once the preview was left; neither
// step can be enlarged.
func TestFeedbackPhoneCompose(t *testing.T) {
	defer i18n.SetLang(i18n.ZH)
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		_, s, tt := newPhoneSketch(t)
		tt.SetSize(360, 780) // the narrowest in use
		settle := func() {
			for range 10 { // the sheet has come up
				pass(tt, 100*time.Millisecond)
			}
			tt.Frame()
		}
		s.OpenFeedback("")
		tt.Frame()
		s.fb.desc = "网页打不开"
		settle()
		composed := func(when string) (top float32) {
			t.Helper()
			title, ok := tt.AccessByRole(ui.RoleHeading, i18n.T("反馈问题|短"))
			no, ok1 := tt.AccessByRole(ui.RoleButton, i18n.T("取消"))
			yes, ok2 := tt.AccessByRole(ui.RoleButton, i18n.T("预览"))
			if !ok || !ok1 || !ok2 {
				t.Fatalf("%s %s: title %v, cancel %v, preview %v: %q", lang, when, ok, ok1, ok2, tt.Texts())
			}
			a, b, c := no.Bounds, title.Bounds, yes.Bounds
			if b.Y+b.H > a.Y || a.Y != c.Y || a.X+a.W+8 > c.X+0.1 {
				t.Errorf("%s %s: the title at %v is not over %v and %v", lang, when, b, a, c)
			}
			return a.Y
		}
		top := composed("first")
		click(t, tt, i18n.T("预览"))
		settle()
		if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T("放大窗口")); ok {
			t.Errorf("%s: a phone's sheet can be enlarged", lang)
		}
		click(t, tt, i18n.T("返回"))
		settle()
		if back := composed("back"); back != top || s.fb.desc != "网页打不开" {
			t.Errorf("%s: back at the compose step it begins at %v, was %v; desc %q", lang, back, top, s.fb.desc)
		}
	}
}

// TestFeedbackAsks: sending needs the token in the keychain, so the user is asked.
// A no is said in the dialog, whose button sends the same report later; another
// failure comes in its place. With the dialog closed either is notified.
func TestFeedbackAsks(t *testing.T) {
	a := envtest.NewLocked()
	a.Held = false
	set := a.Settings()
	set.Feedback.Endpoint = "https://reports.example.com"
	if err := a.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	was, broken := a.FeedbackInfo().LastSentAt, &brokenFeedback{Locked: a}
	s := New(broken, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	send := func(ask func() error) {
		t.Helper()
		a.Held, a.Ask = true, ask
		answer(t, tt, "发送")
		waitText(t, tt, keychainQuestion)
		if s.fb.err != "" {
			t.Errorf("sent again, and still %q", s.fb.err)
		}
		questionYes(t, tt)
		settleToast(tt)
		settleToast(tt)
	}
	s.OpenFeedback("网页打不开")
	tt.Frame()
	click(t, tt, "预览将要发送的内容")
	tt.Frame()
	send(a.Refuse)
	if !s.fb.open || s.fb.busy != "" || !tt.HasText("钥匙串没有授权") || len(popped(s)) != 0 || !a.FeedbackInfo().LastSentAt.Equal(was) {
		t.Fatalf("a no: open %v, busy %q, told %q, %q", s.fb.open, s.fb.busy, popped(s), tt.Texts())
	}
	broken.err = errors.New("401")
	send(nil)
	if !s.fb.open || s.fb.err != "401" || tt.HasText("钥匙串没有授权") {
		t.Fatalf("a failure: open %v, %q", s.fb.open, s.fb.err)
	}
	broken.err = nil
	send(nil)
	if s.fb.open || !tt.HasText("反馈已发送") || a.FeedbackInfo().LastSentAt.Equal(was) {
		t.Fatalf("a yes: open %v, %q", s.fb.open, tt.Texts())
	}

	id := s.fb.report.ID
	for want, x := range map[string]struct {
		held bool
		err  error
	}{"钥匙串没有授权": {held: true}, "反馈没有发送": {err: errors.New("401")}} {
		s.notes.cards = nil
		a.Held, a.Ask, broken.err = x.held, a.Refuse, x.err
		s.sendFeedback(id)
		if x.held {
			waitText(t, tt, keychainQuestion)
			questionYes(t, tt)
		}
		settleToast(tt)
		settleToast(tt)
		if !slices.Equal(popped(s), []string{want}) {
			t.Errorf("closed: told %q, want %q", popped(s), want)
		}
	}
}

// brokenFeedback fails to send with err.
type brokenFeedback struct {
	*envtest.Locked
	err error
}

func (a *brokenFeedback) SendFeedback(id string) (model.FeedbackSent, error) {
	sent, err := a.Locked.SendFeedback(id)
	if err == nil {
		err = a.err
	}
	return sent, err
}
