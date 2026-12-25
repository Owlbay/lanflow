package view

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

const (
	helperBanner   = "TUN 模式没有开启：Lanflow 或内核更换版本后，要重新安装权限组件。"
	helperQuestion = "Lanflow 或内核更换版本后，要重装组件才能用 TUN 模式。需要管理员密码。"
)

// newStale is a shell whose helper does not fit any more, with TUN set on or
// off, and what happened before its window opened.
func newStale(t *testing.T, tun bool, before func(*fake.Fake)) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	f := fake.NewInstant()
	if err := f.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := f.SetTUN(tun); err != nil {
		t.Fatal(err)
	}
	f.SetHelperStale()
	if before != nil {
		before(f)
	}
	s := New(f, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	tt.Frame()
	return f, s, tt
}

func pushReinstall(f *fake.Fake) {
	f.PushNotice(app.NewNotice(app.EvHelperReinstall, "TUN 模式未开启", helperQuestion))
}

func says(tt *ui.Tester, part string) bool {
	return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, part) })
}

// TestHelperReinstallBanner: TUN that is off for its helper is said by a banner
// on 概览, which stays when the user says no, and nothing comes up by itself:
// neither as it happens nor as the window opens.
func TestHelperReinstallBanner(t *testing.T) {
	for _, first := range []bool{true, false} {
		var before func(*fake.Fake)
		if first {
			before = pushReinstall
		}
		f, s, tt := newStale(t, true, before)
		if !first {
			pushReinstall(f)
			pass(tt, time.Second)
		}
		if tt.HasText(helperQuestion) || tt.HasText("TUN 模式未开启") {
			t.Fatalf("something came up: %q", tt.Texts())
		}
		if !tt.HasText(helperBanner) {
			t.Fatalf("no banner: %q", tt.Texts())
		}
		click(t, tt, "重新安装…")
		pass(tt, time.Second)
		if !tt.HasText(helperQuestion) {
			t.Fatalf("not asked: %q", tt.Texts())
		}
		answer(t, tt, "取消")
		pass(tt, time.Second)
		if f.Status().TUN || !f.Status().HelperReinstall || !tt.HasText(helperBanner) || tt.HasText(helperQuestion) {
			t.Fatalf("after a no: %q", tt.Texts())
		}
		s.navigate(env.Conns, "")
		pushReinstall(f)
		pass(tt, time.Second)
		if tt.HasText(helperQuestion) || tt.HasText("TUN 模式未开启") {
			t.Fatalf("on another page: %q", tt.Texts())
		}
		s.navigate(env.Overview, "")
		pass(tt, time.Second)
		click(t, tt, "重新安装…")
		answer(t, tt, "重新安装")
		pass(tt, time.Second)
		if !f.Status().TUN || tt.HasText(helperBanner) {
			t.Errorf("TUN %v after the reinstall: %q", f.Status().TUN, tt.Texts())
		}
	}
}

// TestHelperReinstallWithTUNOff: with TUN off nothing is missing, and the
// helper is installed anew along with turning it on.
func TestHelperReinstallWithTUNOff(t *testing.T) {
	f, s, tt := newStale(t, false, nil)
	pass(tt, time.Second)
	if tt.HasText(helperBanner) || tt.HasText("重新安装…") {
		t.Fatalf("told: %q", tt.Texts())
	}
	s.navigate(env.Settings, "tun")
	pass(tt, time.Second)
	if tt.HasText(helperBanner) {
		t.Fatalf("told in 设置: %q", tt.Texts())
	}
	env.SetTUN(s.env, true, nil)
	pass(tt, time.Second)
	if !tt.HasText(helperQuestion) {
		t.Fatalf("not asked: %q", tt.Texts())
	}
	answer(t, tt, "重新安装")
	pass(tt, time.Second)
	if !f.Status().TUN {
		t.Errorf("TUN still off: %q", tt.Texts())
	}
}

// TestReinstallAskedOnce: turning TUN on from the tray while the question waits
// asks nothing more.
func TestReinstallAskedOnce(t *testing.T) {
	f, s, tt := newStale(t, true, nil)
	click(t, tt, "重新安装…")
	tt.Frame()
	env.SetTUN(s.env, true, nil)
	tt.Frame()
	answer(t, tt, "重新安装")
	pass(tt, time.Second)
	if !f.Status().TUN || tt.HasText(helperQuestion) {
		t.Errorf("TUN %v, asked again: %q", f.Status().TUN, tt.Texts())
	}
}

// TestTurnOffTUNWithoutReinstall: the switch of TUN shows off while the helper
// does not fit, so 设置 › TUN has another way to give TUN up.
func TestTurnOffTUNWithoutReinstall(t *testing.T) {
	f, s, tt := newStale(t, true, nil)
	s.navigate(env.Settings, "tun")
	pass(tt, time.Second)
	if !tt.HasText(helperBanner) {
		t.Fatalf("no banner: %q", tt.Texts())
	}
	click(t, tt, "关闭 TUN")
	pass(tt, time.Second)
	if f.Settings().TUN || !f.Status().HelperReinstall {
		t.Fatalf("TUN saved as %v", f.Settings().TUN)
	}
	if tt.HasText("关闭 TUN") || tt.HasText(helperBanner) {
		t.Errorf("after it: %q", tt.Texts())
	}
	s.navigate(env.Overview, "")
	pass(tt, time.Second)
	if tt.HasText(helperBanner) {
		t.Errorf("still on 概览: %q", tt.Texts())
	}
}
