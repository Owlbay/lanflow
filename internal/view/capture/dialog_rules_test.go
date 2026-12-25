package capture

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func tap(t *testing.T, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	a, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %q: %q", name, tt.Texts())
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	rest(tt)
}

// rest lets what moves come to its place.
func rest(tt *ui.Tester) {
	for range 8 {
		tt.Advance(100 * time.Millisecond)
	}
	tt.Frame()
}

// The built-in skip list is one to search, several of which are turned off at
// a time, and off and on again is no change.
func TestBuiltinSkipList(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		api := fake.NewInstant()
		arg := ""
		e, _ := testEnv(api, &arg)
		p := New(e)
		set := model.CaptureSettings{Acknowledged: true}
		view := func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { p.builtinList(c) })
		}
		p.loadEditor(set)
		w, h := 1000, 700
		if form == env.FormPhone {
			w, h = 390, 844
		}
		tt := ui.NewTester(envtest.Themed(form, view), w, h)
		rest(tt)
		first, last := model.CaptureBuiltinBypass[0], model.CaptureBuiltinBypass[len(model.CaptureBuiltinBypass)-1]
		open := func() {
			a, ok := tt.AccessByRole(ui.RolePopUpButton, "内置跳过列表（"+itoa(len(model.CaptureBuiltinBypass))+" 条，停用 "+itoa(len(p.off))+" 条）")
			if !ok {
				t.Fatalf("form %v: no button: %q", form, tt.Texts())
			}
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			rest(tt)
		}
		open()
		tap(t, tt, ui.RoleTextField, "搜索")
		tt.Type(last)
		rest(tt)
		if _, ok := tt.AccessByRole(ui.RoleCheckBox, first); ok && first != last {
			t.Errorf("form %v: the search leaves %q", form, first)
		}
		tap(t, tt, ui.RoleCheckBox, last)
		if !slices.Equal(p.off, []string{last}) {
			t.Fatalf("form %v: off %q, want %q", form, p.off, last)
		}
		tap(t, tt, ui.RoleCheckBox, last)
		if len(p.off) != 0 {
			t.Errorf("form %v: off %q after turning it on again", form, p.off)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// openEditor is the replay editor of record 3, loaded.
func openEditor(t *testing.T, api interface{}, p *Page, tt *ui.Tester) {
	t.Helper()
	p.openReplay(3, false)
	waitFor(t, tt, func() bool { p.rp.mu.Lock(); defer p.rp.mu.Unlock(); return !p.rp.loading })
	rest(tt)
}

// more chooses item of the dialog's ⋯, and reports whether it is there.
func more(t *testing.T, tt *ui.Tester, item string) bool {
	t.Helper()
	// The page has a ⋯ of its own, under the dialog: the last is the dialog's.
	var at ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleMenuButton && a.Name == "更多" {
			at = a.Bounds
		}
	}
	tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
	rest(tt)
	err := tt.ChooseMenuItem(item)
	tt.CloseMenu()
	rest(tt)
	return err == nil
}

// 复制为 cURL and 清空 are in the ⋯, the latter for a body that cannot be
// edited alone, and nothing but 取消 and 发送 is at the bottom.
func TestReplayMore(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, toasts := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 900)
	openEditor(t, api, p, tt)
	for _, gone := range []string{"复制为 cURL", "关闭"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, gone); ok && gone != "关闭" {
			t.Errorf("a button says %q", gone)
		}
	}
	if more(t, tt, "清空") {
		t.Error("清空 with a body that is text")
	}
	if !more(t, tt, "复制为 cURL") || !strings.HasPrefix(tt.Clipboard(), "curl") || len(*toasts) != 1 {
		t.Errorf("copied %q, toasts %q", tt.Clipboard(), *toasts)
	}
	p.rp.mu.Lock()
	p.rp.binary, p.rp.tab = []byte{0, 1, 2}, 1
	p.rp.mu.Unlock()
	rest(tt)
	if !more(t, tt, "清空") || p.rp.binary != nil {
		t.Errorf("the body was not dropped: %v", p.rp.binary)
	}
}

// Closing the editor asks only once something of it was changed.
func TestReplayAsksWhenEdited(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 900)
	openEditor(t, api, p, tt)
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	if p.rp.open {
		t.Fatalf("unchanged, it stays: %q", tt.Texts())
	}
	openEditor(t, api, p, tt)
	tap(t, tt, ui.RoleSwitch, "跟随重定向")
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	if !p.rp.open || !tt.HasText("放弃修改？") {
		t.Errorf("changed, it closes: open %v, %q", p.rp.open, tt.Texts())
	}
}

// slow answers a replay when told to.
type slow struct {
	*fake.Fake
	answer chan error
}

func (s slow) ReplayRequest(req model.ReplayRequest) (model.ReplayResult, error) {
	if err := <-s.answer; err != nil {
		return model.ReplayResult{}, err
	}
	return s.Fake.ReplayRequest(req)
}

// While it is sent nothing closes the editor; a failure is said over the
// buttons, with all that was entered kept, and Enter in the address sends
// again. The answer comes into view on a phone too.
func TestReplayBusyAndFail(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		api := slow{fake.NewInstant(), make(chan error, 1)}
		arg := ""
		e, _ := testEnv(api.Fake, &arg)
		e.API = api
		p := New(e)
		w, h := 1300, 620
		if form == env.FormPhone {
			w, h = 390, 480
		}
		e.Phone = form == env.FormPhone
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { p.replayModal(c) }), w, h)
		openEditor(t, api, p, tt)
		url := p.rp.url
		tap(t, tt, ui.RoleButton, "发送")
		waitFor(t, tt, func() bool { return tt.HasText("发送中…") })
		tt.Key(0, ui.KeyEscape)
		rest(tt)
		if !p.rp.open {
			t.Fatalf("form %v: closed while sending", form)
		}
		api.answer <- errors.New("连不上服务器")
		waitFor(t, tt, func() bool { return tt.HasText("连不上服务器") })
		if p.rp.url != url {
			t.Errorf("form %v: the address is %q", form, p.rp.url)
		}
		rest(tt)
		tap(t, tt, ui.RoleTextField, "网址")
		tt.Key(0, ui.KeyEnter)
		waitFor(t, tt, func() bool { return tt.HasText("发送中…") })
		api.answer <- nil
		waitFor(t, tt, func() bool { return tt.HasText("200 OK") })
		rest(tt)
		send, _ := tt.AccessByRole(ui.RoleButton, "发送")
		if r, ok := tt.Find("200 OK"); !ok || r.Y < 0 || r.Y+r.H > send.Bounds.Y {
			t.Errorf("form %v: the answer is at %v, the buttons at %v", form, r, send.Bounds)
		}
	}
}
