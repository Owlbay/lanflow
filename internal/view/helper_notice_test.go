package view

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// staleHelper is a Fake whose helper needs a reinstall until it gets one.
type staleHelper struct {
	*fake.Fake
	stale bool
}

func (a *staleHelper) Status() model.Status {
	st := a.Fake.Status()
	if a.stale {
		st.HelperReinstall, st.TUNAvailable, st.TUN = true, false, false
	}
	return st
}

func (a *staleHelper) TUNHelperInstalled() bool { return !a.stale && a.Fake.TUNHelperInstalled() }

func (a *staleHelper) InstallTUNHelper() error {
	a.stale = false
	return a.Fake.InstallTUNHelper()
}

// TestHelperReinstallNotice: with TUN saved on, the reinstall is asked for in
// a dialog; with it off, a toast offers it. Neither comes once it is done.
func TestHelperReinstallNotice(t *testing.T) {
	const why = "Lanflow 或内核已更新"
	for _, tun := range []bool{true, false} {
		f := fake.NewInstant()
		if err := f.InstallTUNHelper(); err != nil {
			t.Fatal(err)
		}
		if err := f.SetTUN(tun); err != nil {
			t.Fatal(err)
		}
		api := &staleHelper{Fake: f, stale: true}
		s := New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		n := app.Notice{Kind: app.NoticeHelperReinstall, Title: "需要重新安装权限组件", Detail: "原因"}
		f.PushNotice(n)
		tt.Frame()
		tt.Frame()
		if !tun {
			if says(tt, why) || !tt.HasText("原因") {
				t.Fatalf("no toast alone: %q", tt.Texts())
			}
			click(t, tt, "重新安装")
			tt.Frame()
		}
		if !says(tt, why) {
			t.Fatalf("TUN %v: no dialog: %q", tun, tt.Texts())
		}
		click(t, tt, "重新安装")
		tt.Frame()
		tt.Frame()
		if api.stale || f.Status().TUN != tun {
			t.Errorf("TUN %v: stale %v, TUN %v after the reinstall", tun, api.stale, f.Status().TUN)
		}
		f.PushNotice(n)
		tt.Frame()
		tt.Frame()
		if says(tt, why) {
			t.Errorf("TUN %v: asked again: %q", tun, tt.Texts())
		}
	}
}

// newStale is a shell whose helper needs a reinstall, with TUN saved on, and
// what happened before its window opened.
func newStale(t *testing.T, before func(*staleHelper)) (*staleHelper, *Shell, *ui.Tester) {
	t.Helper()
	f := fake.NewInstant()
	if err := f.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := f.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	api := &staleHelper{Fake: f, stale: true}
	before(api)
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	return api, s, newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
}

// TestNoticeFromBeforeTheWindow: the service looks at the helper as it starts,
// mostly before a window is there to be told.
func TestNoticeFromBeforeTheWindow(t *testing.T) {
	_, _, tt := newStale(t, func(api *staleHelper) {
		api.PushNotice(app.Notice{Kind: app.NoticeHelperReinstall, Title: "需要重新安装权限组件"})
	})
	tt.Frame()
	if !says(tt, "Lanflow 或内核已更新") {
		t.Errorf("no dialog: %q", tt.Texts())
	}
}

// TestReinstallAskedOnce: turning TUN on from the tray while the dialog waits
// asks nothing more.
func TestReinstallAskedOnce(t *testing.T) {
	api, s, tt := newStale(t, func(*staleHelper) {})
	env.ReinstallHelper(s.env, true, nil)
	tt.Frame()
	env.SetTUN(s.env, true, nil)
	tt.Frame()
	click(t, tt, "重新安装")
	tt.Frame()
	tt.Frame()
	if api.stale || says(tt, "Lanflow 或内核已更新") {
		t.Errorf("stale %v, asked again: %q", api.stale, tt.Texts())
	}
}

func says(tt *ui.Tester, part string) bool {
	return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, part) })
}

// TestTurnOffTUNWithoutReinstall: the switch of TUN shows off while the helper
// needs a reinstall, so 设置 › TUN has another way to give TUN up.
func TestTurnOffTUNWithoutReinstall(t *testing.T) {
	api, s, tt := newStale(t, func(*staleHelper) {})
	s.navigate(env.Settings, "tun")
	tt.Frame()
	click(t, tt, "关闭 TUN")
	tt.Frame()
	if api.Settings().TUN || !api.stale {
		t.Fatalf("TUN saved as %v, stale %v", api.Settings().TUN, api.stale)
	}
	if tt.HasText("关闭 TUN") || !tt.HasText("重新安装…") {
		t.Errorf("after it: %q", tt.Texts())
	}
}
