package view

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// heldTUN is a Fake whose SetTUN takes until release gets its outcome.
type heldTUN struct {
	*fake.Fake
	calls   atomic.Int32
	release chan error
}

func (a *heldTUN) SetTUN(on bool) error {
	a.calls.Add(1)
	if err := <-a.release; err != nil {
		return err
	}
	return a.Fake.SetTUN(on)
}

// TestTUNTurningEverywhere: while TUN is on its way, 设置 and 概览 both say so,
// and neither a click on either, the shortcut nor the tray starts it again.
func TestTUNTurningEverywhere(t *testing.T) {
	const inSettings, inOverview = "TUN 模式（增强模式）", "TUN 模式开关"
	api := &heldTUN{Fake: fake.NewInstant(), release: make(chan error)}
	if err := api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	s := New(api, Options{Mac: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	pages := []struct {
		page        env.Page
		arg, toggle string
	}{{env.Overview, "", inOverview}, {env.Settings, "tun", inSettings}}
	look := func(i int) ui.AccessInfo {
		t.Helper()
		s.navigate(pages[i].page, pages[i].arg)
		tt.Frame()
		tt.Frame()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T(pages[i].toggle))
		if !ok {
			t.Fatalf("no switch %s: %q", pages[i].toggle, tt.Texts())
		}
		return sw
	}
	tap := func(i int) {
		t.Helper()
		b := look(i).Bounds
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		tt.Frame()
	}
	// turns has start ask for TUN on or off; both pages show it until err is
	// what comes of it.
	turns := func(what string, start func(), on bool, err error) {
		t.Helper()
		was, note := api.calls.Load(), i18n.T("正在关闭…")
		if on {
			note = i18n.T("正在开启…")
		}
		start()
		for i := range pages {
			if sw := look(i); sw.Value != note || sw.Disabled || !tt.HasText(note) {
				t.Errorf("%s, on %s: %+v, want %q", what, pages[i].page, sw, note)
			}
			tap(i)
		}
		s.runShortcut(model.ShortcutTUN)
		s.setTUN(on) // the tray's menu
		deadline := time.Now().Add(5 * time.Second)
		for api.calls.Load() == was && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond) // for a second one to show
		if n := api.calls.Load() - was; n != 1 {
			t.Fatalf("%s: started %d times", what, n)
		}
		api.release <- err
		for time.Now().Before(deadline) {
			if tt.Frame(); !tt.HasText(note) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		for i := range pages {
			if sw := look(i); tt.HasText(note) || sw.Value == note || api.Status().TUN != (on == (err == nil)) {
				t.Errorf("%s, over, on %s: %+v, TUN %v", what, pages[i].page, sw, api.Status().TUN)
			}
		}
	}
	turns("on in 设置", func() { tap(1) }, true, nil)
	turns("off on 概览", func() { tap(0) }, false, nil)
	turns("on by the shortcut, failed", func() { s.runShortcut(model.ShortcutTUN) }, true, errors.New("另一个 TUN 正在运行"))
	turns("on by the tray", func() { s.setTUN(true) }, true, nil)
}
