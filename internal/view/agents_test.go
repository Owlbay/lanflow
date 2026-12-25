package view

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestAgentConsentDialog: a request shows the dialog and a notification;
// the button pressed is the answer; queued requests follow one by one.
func TestAgentConsentDialog(t *testing.T) {
	_, s, tt := newSketch(t)
	var notified []string
	s.notify = func(title, body string, onClick func()) { notified = append(notified, body) }
	var answers []string
	s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: `SetMode("global")`},
		func(a string) { answers = append(answers, a) })
	s.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "sensitive", Summary: "Connections()"},
		func(a string) { answers = append(answers, a) })
	tt.Frame()
	if len(notified) != 2 || !tt.HasText("允许「claude」修改 Lanflow 的配置吗？") || !tt.HasText(`SetMode("global")`) {
		t.Fatalf("dialog: notified %q, texts %q", notified, tt.Texts())
	}
	click(t, tt, "始终允许")
	tt.Frame()
	if !tt.HasText("允许「lanflow ctl」读取敏感内容吗？") || tt.HasText("始终允许") {
		t.Fatalf("second dialog: %q", tt.Texts())
	}
	click(t, tt, "拒绝")
	tt.Frame()
	if len(answers) != 2 || answers[0] != "always" || answers[1] != "deny" {
		t.Fatalf("answers = %q", answers)
	}
	// A withdrawn request is dropped without an answer.
	withdraw := s.AskAgentConsent(AgentConsent{Client: "mcp:x", Agent: "x", Kind: "write"}, func(a string) { answers = append(answers, a) })
	tt.Frame()
	withdraw()
	tt.Frame()
	if tt.HasText("允许「x」修改 Lanflow 的配置吗？") || len(answers) != 2 {
		t.Fatalf("withdrawn request: answers %q, texts %q", answers, tt.Texts())
	}
}

// TestLongDialogsKeepButtons: a long batch of changes scrolls in the agent's
// consent, whose three buttons stay inside the window at the minimum size. Its
// narrow panel has no 放大.
func TestLongDialogsKeepButtons(t *testing.T) {
	_, s, tt := newSketch(t)
	s.notify = func(string, string, func()) {}
	tt.SetSize(MinWidth, MinHeight)
	summary := longText(`SetMode("global")`, 60)
	s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: summary},
		func(string) {})
	tt.Frame()
	inWindow := func() {
		t.Helper()
		for _, label := range []string{"拒绝", "仅本次", "始终允许"} {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("no %q: %q", label, tt.Texts())
			}
			if r.Y < 0 || r.Y+r.H > MinHeight || r.X < 0 || r.X+r.W > MinWidth {
				t.Fatalf("%q at %+v, outside the %dx%d window", label, r, MinWidth, MinHeight)
			}
		}
	}
	changes := func() ui.Rect {
		t.Helper()
		_, in := panelOf(tt)
		for _, e := range in {
			if e.text == summary {
				return e.box
			}
		}
		t.Fatalf("no changes: %q", tt.Texts())
		return ui.Rect{}
	}
	inWindow()
	if _, ok := tt.Access("放大窗口"); ok {
		t.Error("a narrow dialog has a 放大")
	}
	before := changes()
	buttons, _ := tt.Find("始终允许")
	if before.Y+before.H <= buttons.Y {
		t.Fatalf("the changes end above the buttons: nothing to scroll: %+v, %+v", before, buttons)
	}
	tt.Scroll(MinWidth/2, MinHeight/2, 0, 5000)
	tt.Frame()
	if after := changes(); after.Y >= before.Y || after.Y+after.H > buttons.Y {
		t.Errorf("the end of the changes does not scroll into view: %+v, then %+v, buttons %+v", before, after, buttons)
	}
	inWindow()
}
