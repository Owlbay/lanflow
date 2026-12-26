package env_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// A failure's card says which thing did not happen, then why where the reason
// is known, and keeps the error's own text for 查看详情.
func TestFailureCard(t *testing.T) {
	for _, x := range []struct {
		name        string
		err         error
		detail, raw string
	}{
		{"unknown", errors.New("disk full"), "", "disk full"},
		{"timeout", context.DeadlineExceeded, "连接超时。", context.DeadlineExceeded.Error()},
		{"explained", env.Explained("规则已变化，请重试。"), "规则已变化，请重试。", ""},
		{"written here", fmt.Errorf(i18n.T("保存覆写失败：%v"), "disk full"), "保存覆写失败：disk full", ""},
		{"written here, with more", fmt.Errorf(i18n.T("保存覆写失败：%v"), "disk full\nat 1"), "保存覆写失败：disk full", "保存覆写失败：disk full\nat 1"},
		{"written here, what to do last", fmt.Errorf(i18n.T("关闭系统代理失败：%v。请在系统设置中手动关闭代理。"), "no such service.\n** Error: 4"), "关闭系统代理失败：no such service.。请在系统设置中手动关闭代理。", "关闭系统代理失败：no such service.\n** Error: 4。请在系统设置中手动关闭代理。"},
		{"first line written here", errors.New("规则已变化，请重试。\nat 1"), "规则已变化，请重试。", "规则已变化，请重试。\nat 1"},
	} {
		var said []env.Note
		e := &env.Env{Notify: func(n env.Note) { said = append(said, n) }}
		e.Failed("没有保存", x.err)
		if len(said) != 1 || said[0].Level != env.Attention || said[0].Title != "没有保存" || said[0].Detail != x.detail || said[0].Raw != x.raw {
			t.Errorf("%s: %+v", x.name, said)
		}
	}
}

// What the user called off, and what a notice already told of, is no failure;
// the local network is said as it is elsewhere.
func TestFailedKeepsSpecialCases(t *testing.T) {
	var said []env.Note
	var told []string
	e := &env.Env{
		Notify: func(n env.Note) { said = append(said, n) },
		Toast:  func(m string, _ bool) { told = append(told, m) },
	}
	for _, err := range []error{nil, app.ErrAuthCanceled, app.ErrDelayTestsCancelled, app.AsTold(errors.New("x"))} {
		e.Failed("没有保存", err)
	}
	if len(said)+len(told) != 0 {
		t.Errorf("said %+v, told %q", said, told)
	}
	// What a permission is missing for says which in its own words.
	refused := &app.AuthError{Permission: perm.VPN, State: perm.Denied}
	e.Failed("内核没有重启", refused)
	if len(said) != 0 || !slices.Equal(told, []string{refused.Error()}) {
		t.Errorf("refused: said %+v, told %q", said, told)
	}
}

// Try runs done only for a success, and a capsule of it is said only to a user
// who has left the pages that show what was done.
func TestTryAndSayElsewhere(t *testing.T) {
	var said []string
	var on env.Page
	e := &env.Env{
		Toast:  func(m string, _ bool) { said = append(said, m) },
		Notify: func(n env.Note) { said = append(said, "card "+n.Title) },
		Shows:  func(p env.Page) bool { return p == on },
	}
	for _, x := range []struct {
		on   env.Page
		err  error
		want []string
	}{
		{env.Settings, nil, nil},
		{env.Overview, nil, nil},
		{env.Logs, nil, []string{"好了"}},
		{env.Logs, errors.New("x"), []string{"card 没成"}},
		{env.Settings, errors.New("x"), []string{"card 没成"}},
	} {
		said, on = nil, x.on
		e.Try("没成", func() error { return x.err }, e.SayElsewhere("好了", env.Settings, env.Overview))
		if !slices.Equal(said, x.want) {
			t.Errorf("on %s, err %v: %q", x.on, x.err, said)
		}
	}
	if (&env.Env{}).Unseen(env.Logs) {
		t.Error("without a shell the page is shown")
	}
}

// An exported file is said to be, with a button that shows it where there is a
// file to show.
func TestExported(t *testing.T) {
	var said env.Note
	shown := ""
	e := &env.Env{Mac: true, Notify: func(n env.Note) { said = n }, ShowFile: func(p string) { shown = p }}
	e.Exported("", "/tmp/a.log")
	if shown != "" {
		t.Errorf("%q came up by itself", shown)
	}
	if said.Level != env.Done || said.Title != "已导出" || said.Action != "在访达中显示" || said.OnAction == nil {
		t.Fatalf("%+v", said)
	}
	if said.OnAction(); shown != "/tmp/a.log" {
		t.Errorf("shown %q", shown)
	}
	if e.Exported("", ""); said.Action != "" || said.OnAction != nil {
		t.Errorf("no path, yet a button: %+v", said)
	}
}

// Try has the user asked about the keychain where the job takes that, as Run
// does: a no is said with 重试, not as a failure, and a yes does the job. Not
// from behind another program's window.
func TestTryAsksFirst(t *testing.T) {
	a := envtest.NewLocked()
	var said []env.Note
	var told []string
	front, asked, done := false, 0, 0
	e := &env.Env{API: a, Mac: true, InFront: func() bool { return front },
		Notify:  func(n env.Note) { said = append(said, n) },
		Toast:   func(m string, _ bool) { told = append(told, m) },
		Confirm: func(_, _, _ string, _ bool, ok func()) { asked++; ok() },
	}
	try := func() {
		said, told = nil, nil
		e.Try("抓包没有关闭", func() error { return a.SetCapture(false) }, func() { done++ })
	}
	if try(); asked != 0 || done != 0 || len(told) != 1 || len(said) != 0 {
		t.Fatalf("behind: asked %d times, done %d, told %q, said %+v", asked, done, told, said)
	}
	front = true
	a.Ask = a.Refuse
	if try(); asked != 1 || done != 0 || len(told) != 0 || len(said) != 1 || said[0].Title != "钥匙串没有授权" || said[0].Action != "重试" {
		t.Fatalf("a no: asked %d times, done %d, told %q, said %+v", asked, done, told, said)
	}
	a.Ask = nil
	if try(); asked != 2 || done != 1 || a.Held || len(said)+len(told) != 0 {
		t.Errorf("a yes: asked %d times, done %d, told %q, said %+v", asked, done, told, said)
	}
}

// coreFails starts, once the keychain is given, no core.
type coreFails struct{ *envtest.Locked }

func (a coreFails) StartCore() error {
	if a.Held {
		return &app.AuthError{Permission: perm.Keychain, State: perm.NotAsked}
	}
	return errors.New("exit status 1")
}

func (a coreFails) SetSystemProxy(bool) error { return a.StartCore() }

// What fails after the question about the keychain has the title of what was
// clicked, as one that is not asked.
func TestFailedAfterKeychain(t *testing.T) {
	for title, do := range map[string]func(e *env.Env) error{
		"内核没有启动":   func(e *env.Env) error { return e.StartCore(nil) },
		"系统代理没有开启": func(e *env.Env) error { return e.SetSystemProxy(true) },
		"系统代理没有关闭": func(e *env.Env) error { return e.SetSystemProxy(false) },
	} {
		var said []env.Note
		a := envtest.NewLocked()
		if err := a.StopCore(); err != nil {
			t.Fatal(err)
		}
		e := &env.Env{API: coreFails{a}, Mac: true,
			Notify:  func(n env.Note) { said = append(said, n) },
			Confirm: func(_, _, _ string, _ bool, ok func()) { ok() },
		}
		if err := do(e); err != nil && !errors.Is(err, app.ErrAuthCanceled) {
			t.Errorf("%s: %v", title, err)
		}
		if len(said) != 1 || said[0].Title != title || said[0].Raw != "exit status 1" {
			t.Errorf("%s: %+v", title, said)
		}
	}
}

// noSave saves no settings.
type noSave struct{ *fake.Fake }

func (noSave) UpdateSettings(_, _ model.Settings) error { return errors.New("disk full") }

// The switches that could not be saved are told of, not the permission.
func TestNotifySwitchesFailed(t *testing.T) {
	f := fake.NewInstant()
	f.SetPermission(perm.Notifications, perm.Allowed, false)
	var said []env.Note
	e := &env.Env{API: noSave{f}, Mac: true, Notify: func(n env.Note) { said = append(said, n) }}
	e.AskNotify(e.NotifyCategories()...)
	if len(said) != 1 || said[0].Title != "通知设置没有生效" || said[0].Raw != "disk full" {
		t.Errorf("%+v", said)
	}
}
