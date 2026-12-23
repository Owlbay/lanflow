package subs

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
)

// TestPhonePullRefresh: a pull to refresh (Refreshing set by the finger)
// runs 全部更新, and the indicator goes away once it is done, not before.
func TestPhonePullRefresh(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	e.Phone = true
	var pending []func()
	run := e.Run
	e.Run = func(job func() error, ok string) {
		pending = append(pending, func() { run(job, ok) })
	}
	p := New(e)
	tt := ui.NewTester(p.View, 390, 844)
	tt.Frame()
	if !tt.HasText("我的机场") {
		t.Fatalf("no cards: %q", tt.Texts())
	}
	// What a pull does (the finger sets Refreshing, PullToRefresh fires).
	p.refresh.Refreshing = true
	p.updateAll()
	tt.Frame()
	if !p.refresh.Refreshing || len(pending) != 1 {
		t.Fatalf("while updating: refreshing %v, %d jobs", p.refresh.Refreshing, len(pending))
	}
	pending[0]()
	tt.Frame()
	if p.refresh.Refreshing {
		t.Fatal("全部更新 done: still refreshing")
	}
	// (The fake's 备用机场 times out: the outcome is that error.)
	if len(*toasts) != 1 {
		t.Fatalf("toasts %v", *toasts)
	}
}

// TestPhoneDialogsClearOfKeyboard: with the keyboard up, the dialogs with
// text fields stay between the status bar and it, their buttons in view,
// however tall their content is.
func TestPhoneDialogsClearOfKeyboard(t *testing.T) {
	const w, h, top, keyboard = 402, 874, 62, 330
	long := strings.Repeat("下载订阅失败：连接超时。", 40)
	for name, open := range map[string]func(p *Page){
		"import": func(p *Page) { p.imp = importDialog{open: true, url: "https://example.com/sub"} },
		"import error": func(p *Page) {
			p.imp = importDialog{open: true, url: "https://example.com/sub", advanced: true, phase: phaseError, err: long}
		},
		"edit": func(p *Page) { p.edit = editDialog{open: true, isURL: true, name: "机场", err: long} },
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := testEnv(fake.NewInstant())
			e.Phone = true
			p := New(e)
			open(p)
			tt := ui.NewTester(p.View, w, h)
			tt.SetInsets(top, 0, 34, 0)
			tt.SetInsets(top, 0, keyboard, 0)
			tt.Frame()
			b, ok := tt.Find("取消")
			if !ok {
				t.Fatalf("no 取消: %q", tt.Texts())
			}
			if b.Y < top || b.Y+b.H > h-keyboard {
				t.Fatalf("取消 at %v–%v, room %v–%v", b.Y, b.Y+b.H, top, h-keyboard)
			}
		})
	}
}

// TestPhoneDialogTapWithKeyboardUp: a finger down on a button takes the
// keyboard away; the button stays under the finger and the tap counts.
func TestPhoneDialogTapWithKeyboardUp(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	e.Phone = true
	p := New(e)
	p.imp = importDialog{open: true, url: "https://example.com/sub"}
	tt := ui.NewTester(p.View, 402, 874)
	tt.SetInsets(62, 0, 330, 0)
	b, ok := tt.Find("取消")
	if !ok {
		t.Fatalf("no 取消: %q", tt.Texts())
	}
	x, y := b.X+b.W/2, b.Y+b.H/2
	tt.FingerDown(x, y)
	tt.SetInsets(62, 0, 34, 0)
	tt.Frame()
	tt.FingerUp(x, y)
	tt.Frame()
	if p.imp.open {
		after, _ := tt.Find("取消")
		t.Fatalf("the tap was lost: 取消 moved from %v to %v", b.Y, after.Y)
	}
}
