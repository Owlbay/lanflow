package view

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/disclaimer"
)

// TestDisclaimerWords: not a character of the disclaimer changes with its
// layout, in any language, and all of it is drawn. A change of its words that
// is meant goes with model.DisclaimerVersion and these sums.
func TestDisclaimerWords(t *testing.T) {
	defer i18n.SetLang(i18n.ZH)
	if model.DisclaimerVersion != 1 {
		t.Errorf("DisclaimerVersion is %d", model.DisclaimerVersion)
	}
	for _, c := range []struct{ lang, sum string }{
		{i18n.ZH, "3c71b74282a63106b5e1d5c6a7fd193e5ef7831e7862c6e90aa55c2d32d58473"},
		{i18n.EN, "c83e2a1f17386b505982aa3c9c7a2bc116e123bd4105d478b7ffe3a2f803171b"},
		{i18n.JA, "0b5aac7a7bcf93f212a330347faf42018ad5b65f30db97dfcb52127954d29927"},
		{i18n.KO, "b17ac4141e9c72b9b02634be357f701bf6b35e1d4821478fe05398200d61d7f7"},
	} {
		i18n.SetLang(c.lang)
		words := []string{i18n.T("免责声明"), i18n.T("使用 Lanflow 前请先阅读。如果不同意，请不要使用。")}
		for _, s := range disclaimer.Sections() {
			words = append(words, s.Title, s.Text)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(words, "\x00")))); got != c.sum {
			t.Errorf("%s: the disclaimer's words changed: %s", c.lang, got)
		}
		s := New(newUser(t), Options{Mac: true, Sync: true})
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		if err := s.api.UpdateUIState(func(*model.UIState) {}); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		for _, w := range words {
			if !tt.HasText(w) {
				t.Errorf("%s: not drawn: %q", c.lang, w)
			}
		}
		s.Close()
	}
}

// dialogForms are a window of each form.
var dialogForms = []struct {
	name string
	opts Options
	w, h int
}{
	{"desktop", Options{Mac: true, Sync: true}, DefaultWidth, DefaultHeight},
	{"tablet", Options{Mobile: true, Sync: true}, 1180, 820},
	{"phone", Options{Mobile: true, Sync: true}, 360, 780},
	{"phone on its side", Options{Mobile: true, Sync: true}, 844, 390},
}

// TestDisclaimerBottom: on every form the checkbox and the buttons stay at the
// bottom as the text scrolls, side by side where the window is wide, and why
// the answer was not saved shows over the buttons.
func TestDisclaimerBottom(t *testing.T) {
	for _, form := range dialogForms {
		t.Run(form.name, func(t *testing.T) {
			s := New(failUIState{newUser(t)}, form.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, form.w, form.h)
			settlePhone(tt)
			at := func(role ui.Role, name string) ui.Rect {
				t.Helper()
				n, ok := tt.AccessByRole(role, name)
				if !ok {
					t.Fatalf("no %q: %q", name, tt.Texts())
				}
				return n.Bounds
			}
			check := func() ui.Rect { return at(ui.RoleCheckBox, "我已阅读并理解以上内容") }
			yes := func() ui.Rect { return at(ui.RoleButton, "同意并继续") }
			box, btn := check(), yes()
			for _, r := range []ui.Rect{box, btn} {
				if r.X < 0 || r.X+r.W > float32(form.w) || r.Y < 0 || r.Y+r.H > float32(form.h) {
					t.Fatalf("out of the window: box %v, button %v", box, btn)
				}
			}
			least := float32(44)
			if form.name == "desktop" {
				least = 32
			}
			if box.H < least || btn.H < least {
				t.Errorf("too low to press: box %v, button %v", box, btn)
			}
			if upright := form.name == "phone"; upright != (box.Y+box.H <= btn.Y) {
				t.Errorf("box %v, button %v", box, btn)
			}
			if form.name == "phone" && btn.W < float32(form.w)-48 {
				t.Errorf("the button is %v wide", btn.W)
			}
			tt.Scroll(float32(form.w)/2, float32(form.h)/3, 0, 3000)
			settlePhone(tt)
			if check().Y != box.Y || yes().Y != btn.Y {
				t.Errorf("the bottom moved with the text: %v %v, were %v %v", check(), yes(), box, btn)
			}
			// The whole row is the checkbox's, not its box alone.
			b := check()
			tt.ClickAt(b.X+b.W-4, b.Y+b.H/2)
			tt.Frame()
			if !s.gate.read {
				t.Fatal("a press at the end of the row did not check it")
			}
			click(t, tt, "同意并继续")
			settlePhone(tt)
			why, ok := tt.Find("保存设置失败：磁盘已满")
			if btn = yes(); !ok || why.Y+why.H > btn.Y || why.Y < 0 {
				t.Errorf("the reason at %v is not over the button at %v", why, btn)
			}
		})
	}
}

// TestDisclaimerFits: in every language, also with large text, the checkbox and
// the buttons stay inside the card or the screen, and the button over the text
// is in the middle of it, no wider than its words ask.
func TestDisclaimerFits(t *testing.T) {
	defer i18n.SetLang(i18n.ZH)
	for _, lang := range []string{i18n.ZH, i18n.EN, i18n.JA, i18n.KO} {
		i18n.SetLang(lang)
		for _, form := range dialogForms {
			for _, scale := range []float32{1, 1.6} {
				api := newUser(t)
				speak(t, api, lang)
				s := New(api, form.opts)
				tt := newSketchTester(t, s.View, form.w, form.h)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				settlePhone(tt)
				// The card, 640 wide in a larger window.
				// What is cut off is reported cut: a button is to end short of
				// the edge by what the card keeps free.
				left, right := float32(16), float32(form.w-16)
				if form.name == "desktop" || form.name == "tablet" {
					left, right = float32(form.w-disclaimerWidth)/2+16, float32(form.w+disclaimerWidth)/2-16
				}
				names := []string{i18n.T("同意并继续")}
				if !form.opts.Mobile {
					names = append(names, i18n.T("不同意并退出"))
				}
				for _, name := range names {
					n, ok := tt.AccessByRole(ui.RoleButton, name)
					// Nor narrower than a word of it: its letters one under another.
					if !ok || n.Bounds.X < left || n.Bounds.X+n.Bounds.W > right || n.Bounds.Y+n.Bounds.H > float32(form.h) ||
						!form.opts.Mobile && n.Bounds.H > 34*scale {
						t.Errorf("%s %s x%v: %q at %v", lang, form.name, scale, name, n.Bounds)
					}
				}
				if n, ok := tt.AccessByRole(ui.RoleButton, i18n.T("向下滚动查看其余内容")); ok {
					mid := n.Bounds.X + n.Bounds.W/2
					// On one line at the usual size.
					if d := mid - float32(form.w)/2; d < -1 || d > 1 || n.Bounds.W > min(420*scale, right-left) || scale == 1 && n.Bounds.H > 46 {
						t.Errorf("%s %s x%v: the button over the text is at %v", lang, form.name, scale, n.Bounds)
					}
				}
				s.Close()
			}
		}
	}
}

// TestDisclaimerPage: the button over the text scrolls a page, and goes at its
// end; a computer's default window has it all at once.
func TestDisclaimerPage(t *testing.T) {
	const more = "向下滚动查看其余内容"
	s := New(newUser(t), Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, 360, 780)
	settlePhone(tt)
	n, ok := tt.AccessByRole(ui.RoleButton, more)
	if !ok {
		t.Fatalf("not told of the rest: %q", tt.Texts())
	}
	box, ok := tt.AccessByRole(ui.RoleCheckBox, "我已阅读并理解以上内容")
	if !ok || n.Bounds.Y+n.Bounds.H > box.Bounds.Y {
		t.Errorf("the button %v is not over the bottom %v", n.Bounds, box.Bounds)
	}

	click(t, tt, more)
	for range 10 {
		pass(tt, 100*time.Millisecond)
	}
	if first := s.gate.text.Y; first < 300 || first > 700 {
		t.Errorf("a press scrolled %v", first)
	}
	for range 8 {
		if _, ok := tt.AccessByRole(ui.RoleButton, more); !ok {
			break
		}
		click(t, tt, more)
		for range 10 {
			pass(tt, 100*time.Millisecond)
		}
	}
	if tt.HasText(more) || s.gate.text.Y < s.gate.text.MaxY-1 {
		t.Errorf("at %v of %v, still %q", s.gate.text.Y, s.gate.text.MaxY, more)
	}

	d := New(newUser(t), Options{Mac: true, Sync: true})
	t.Cleanup(d.Close)
	dt := newSketchTester(t, d.View, DefaultWidth, DefaultHeight)
	settlePhone(dt)
	if dt.HasText(more) {
		t.Errorf("the default window does not have it all: %v left", d.gate.text.MaxY)
	}
}

// buttonNames are the names of the buttons a frame has, but for those of names
// that are not there.
func buttonNames(tt *ui.Tester, names ...string) []string {
	var got []string
	for _, n := range names {
		if _, ok := tt.AccessByRole(ui.RoleButton, n); ok {
			got = append(got, n)
		}
	}
	return got
}

// noCloseWords fails for a button that is called 关闭, 好 or 完成, but the × of
// a dialog, which these three do not have either.
func noCloseWords(t *testing.T, when string, tt *ui.Tester) {
	t.Helper()
	if got := buttonNames(tt, "关闭", "好", "完成"); len(got) > 0 {
		t.Errorf("%s: buttons %q", when, got)
	}
}

// bottomButtons are the names of the buttons in the last row of the dialog
// called title, from left to right.
func bottomButtons(t *testing.T, tt *ui.Tester, names ...string) []string {
	t.Helper()
	type at struct {
		name string
		r    ui.Rect
	}
	var all []at
	var low float32
	for _, name := range names {
		if n, ok := tt.AccessByRole(ui.RoleButton, name); ok {
			all = append(all, at{name, n.Bounds})
			low = max(low, n.Bounds.Y)
		}
	}
	all = slices.DeleteFunc(all, func(a at) bool { return a.r.Y < low-1 })
	slices.SortFunc(all, func(a, b at) int { return int(a.r.X - b.r.X) })
	var got []string
	for _, a := range all {
		got = append(got, a.name)
	}
	return got
}

// buttonsBelow counts the buttons that begin under y, whatever their names.
func buttonsBelow(tt *ui.Tester, y float32) (n int) {
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Bounds.Y >= y-1 {
			n++
		}
	}
	return n
}

// TestFirstRunDialogButtons: the disclaimer, the update notes and 反馈问题 have
// two buttons at most at their bottom, one for the preview of a report that can
// only be saved, and none that only closes.
func TestFirstRunDialogButtons(t *testing.T) {
	for _, form := range dialogForms[:3] {
		t.Run(form.name, func(t *testing.T) {
			api := newUser(t)
			s := New(api, form.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, form.w, form.h)
			settle := func() {
				for range 8 {
					pass(tt, 100*time.Millisecond)
				}
				tt.Frame()
			}
			row := func(when string, want ...string) {
				t.Helper()
				noCloseWords(t, when, tt)
				got := bottomButtons(t, tt, "不同意并退出", "同意并继续", "取消", "稍后", "下载并重启", "下载并安装",
					"在浏览器中查看全部更新", "预览", "预览将要发送的内容", "保存到文件…", "发送")
				if !slices.Equal(got, want) {
					t.Errorf("%s: %q, want %q: %q", when, got, want, tt.Texts())
					return
				}
				n, _ := tt.AccessByRole(ui.RoleButton, want[0])
				if below := buttonsBelow(tt, n.Bounds.Y); below != len(want) {
					t.Errorf("%s: %d buttons at the bottom", when, below)
				}
			}
			settle()
			if form.opts.Mobile {
				row("disclaimer", "同意并继续")
			} else {
				row("disclaimer", "不同意并退出", "同意并继续")
			}
			s.gate.due = false

			download := "下载并重启"
			if form.opts.Mobile {
				download = "下载并安装"
			}
			withUpdate(s, &fakeAppUpdate{version: "0.2.0", notes: "- 修复"}, nil).CheckAppUpdate(true, nil)
			s.showUpdateNotes()
			settle()
			row("update", "稍后", download)
			click(t, tt, "稍后")
			settle()

			s.OpenFeedback("网页打不开")
			settle()
			preview := "预览将要发送的内容"
			if form.name == "phone" {
				preview = "预览"
			}
			row("feedback", "取消", preview)
			click(t, tt, preview)
			settle()
			row("preview without an endpoint", "保存到文件…")
			set := api.Settings()
			set.Feedback.Endpoint = "https://reports.example.com"
			if err := api.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			settle()
			row("preview", "保存到文件…", "发送")
			// The arrow goes back to the form, which holds what was typed.
			click(t, tt, "返回")
			settle()
			row("back", "取消", preview)
			if s.fb.desc != "网页打不开" || s.fb.report != nil {
				t.Errorf("back: %q, report %v", s.fb.desc, s.fb.report != nil)
			}
		})
	}
}

// TestUpdateNotesInDialog: the version the app runs is under the title, the way
// to the release page ends the content, and while it downloads the dialog says
// how far it is and can be closed.
func TestUpdateNotesInDialog(t *testing.T) {
	_, s, tt := newSketch(t)
	up := &fakeAppUpdate{version: "0.2.0", notes: "- 修复", hold: make(chan struct{})}
	page := withUpdate(s, up, func() {})
	page.CheckAppUpdate(true, nil)
	s.showUpdateNotes()
	tt.Frame()
	title, ok := tt.AccessByRole(ui.RoleHeading, "新版本 0.2.0")
	sub, ok1 := tt.Find(i18n.Tf("当前为 %s", currentAppVersion()))
	note, ok2 := tt.Find("修复")
	link, ok3 := tt.AccessByRole(ui.RoleButton, "在浏览器中查看全部更新")
	later, ok4 := tt.AccessByRole(ui.RoleButton, "稍后")
	if !ok || !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("missing: %q", tt.Texts())
	}
	if !(title.Bounds.Y < sub.Y && sub.Y < note.Y && note.Y < link.Bounds.Y && link.Bounds.Y+link.Bounds.H <= later.Bounds.Y) {
		t.Errorf("title %v, running %v, notes %v, link %v, 稍后 %v", title.Bounds, sub, note, link.Bounds, later.Bounds)
	}
	s.opts.Sync = false
	answer(t, tt, "下载并重启")
	for deadline := time.Now().Add(5 * time.Second); page.UpdateInfo().Done != 50; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("update state %+v", page.UpdateInfo())
		}
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, "下载更新"); !ok {
		t.Errorf("no progress: %q", tt.Texts())
	}
	click(t, tt, "稍后")
	tt.Frame()
	if s.updOpen {
		t.Error("the dialog cannot be closed while it downloads")
	}
	close(up.hold)
}

// TestFeedbackNoteAligned: what is said under the switches, the error records
// too, begins where their labels do.
func TestFeedbackNoteAligned(t *testing.T) {
	note := "节点地址、密码、订阅链接和令牌会被去除，公网 IP 会被遮盖；不包含连接明细和访问过的域名。\n" +
		"最近的错误记录（至多 50 条）会一并附上"
	for _, form := range dialogForms[:3] {
		api := newUser(t)
		s := New(api, form.opts)
		tt := newSketchTester(t, s.View, form.w, form.h)
		s.gate.due = false
		s.OpenFeedback("网页打不开")
		settlePhone(tt)
		label, ok := tt.Find("附带诊断信息")
		said, ok1 := tt.Find(note)
		if api.FeedbackInfo().Errors == 0 || !ok || !ok1 || said.X != label.X {
			t.Errorf("%s: label %v %v, note %v %v: %q", form.name, ok, label, ok1, said, tt.Texts())
		}
		s.Close()
	}
}

// slowBuild is a service whose report takes until hold is closed, and then
// fails with err; asked is what the last one was to be of.
type slowBuild struct {
	app.API
	hold  chan struct{}
	err   error
	asked model.FeedbackOptions
}

func (b *slowBuild) BuildFeedback(o model.FeedbackOptions) (model.FeedbackReport, error) {
	b.asked = o
	<-b.hold
	if b.err != nil {
		return model.FeedbackReport{}, b.err
	}
	return b.API.BuildFeedback(o)
}

// TestFeedbackBusyHoldsStill: while the report is made nothing of the form can
// be changed, so that it is of what the form shows; what was typed stays, and
// the field still has the focus once it failed.
func TestFeedbackBusyHoldsStill(t *testing.T) {
	for _, form := range dialogForms[:3] {
		t.Run(form.name, func(t *testing.T) {
			api := &slowBuild{API: newUser(t), hold: make(chan struct{}), err: errors.New("生成失败")}
			s := New(api, form.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, form.w, form.h)
			s.gate.due = false
			s.OpenFeedback("")
			settlePhone(tt)
			field, ok := tt.AccessByRole(ui.RoleTextField, "问题描述")
			if !ok {
				t.Fatalf("no field: %v", tt.AccessAll())
			}
			tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
			tt.Frame()
			tt.Type("abc")
			tt.Frame()
			s.opts.Sync = false
			preview := "预览将要发送的内容"
			if form.name == "phone" {
				preview = "预览"
			}
			click(t, tt, preview)
			tt.Frame()
			if s.fb.busy != "build" {
				t.Fatalf("busy %q", s.fb.busy)
			}
			tt.Type("def")
			tt.Key(0, ui.KeyBackspace)
			_ = tt.Click("附带诊断信息")
			_ = tt.Click("附带最近的 Lanflow 运行日志（已脱敏）")
			tt.Frame()
			if s.fb.desc != "abc" || !s.fb.withDiag || s.fb.withLog {
				t.Errorf("changed while busy: %q, diag %v, log %v", s.fb.desc, s.fb.withDiag, s.fb.withLog)
			}
			close(api.hold)
			for deadline := time.Now().Add(5 * time.Second); s.fb.busy != ""; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("still busy")
				}
				tt.Frame()
			}
			tt.Frame()
			tt.Type("g")
			tt.Frame()
			if api.asked.Description != "abc" || s.fb.desc != "abcg" || !tt.HasText("生成失败") {
				t.Errorf("asked %q, then %q: %q", api.asked.Description, s.fb.desc, tt.Texts())
			}
		})
	}
}

// slowSend is a service whose sending takes until hold is closed, and fails.
type slowSend struct {
	app.API
	hold chan struct{}
}

func (b *slowSend) SendFeedback(string) (model.FeedbackSent, error) {
	<-b.hold
	return model.FeedbackSent{}, errors.New("发送失败")
}

// TestFeedbackSendingStays: while the report is sent the dialog stays on what
// is being sent; there is no way back to the form, and none out.
func TestFeedbackSendingStays(t *testing.T) {
	for _, form := range dialogForms[:3] {
		t.Run(form.name, func(t *testing.T) {
			api := &slowSend{API: newUser(t), hold: make(chan struct{})}
			set := api.Settings()
			set.Feedback.Endpoint = "https://reports.example.com"
			if err := api.UpdateSettings(api.Settings(), set); err != nil {
				t.Fatal(err)
			}
			s := New(api, form.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, form.w, form.h)
			s.gate.due = false
			s.OpenFeedback("网页打不开")
			settlePhone(tt)
			s.buildFeedback()
			settlePhone(tt)
			if s.fb.report == nil {
				t.Fatalf("no report: %q", tt.Texts())
			}
			s.opts.Sync = false
			answer(t, tt, "发送")
			tt.Frame()
			if b, ok := tt.AccessByRole(ui.RoleButton, "保存到文件…"); !ok || !b.Disabled {
				t.Errorf("保存到文件… can be pressed while sending: %v %+v", ok, b)
			}
			_ = tt.Click("返回")
			tt.Key(0, ui.KeyEscape)
			tt.ClickAt(5, 60) // outside the dialog
			settlePhone(tt)
			if s.fb.busy != "send" || !s.fb.open || s.fb.report == nil || s.fb.desc != "网页打不开" {
				t.Errorf("left while sending: busy %q, open %v, report %v", s.fb.busy, s.fb.open, s.fb.report != nil)
			}
			close(api.hold)
			for deadline := time.Now().Add(5 * time.Second); s.fb.busy != ""; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("still busy")
				}
				tt.Frame()
			}
		})
	}
}
