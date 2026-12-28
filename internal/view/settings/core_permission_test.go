package settings

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

const waitingCore = "v1.19.34"

// corePage is the page of the core, with one the automatic update has left.
func corePage(t *testing.T, form env.Form, tun bool) (*envtest.Perms, *rec, *Page, *ui.Tester) {
	t.Helper()
	api, r, p, tt := permPage(t, form)
	p.e.Shows = func(env.Page) bool { return false } // the user has left by the end
	if tun {
		if err := api.InstallTUNHelper(); err != nil {
			t.Fatal(err)
		}
		if err := api.SetTUN(true); err != nil {
			t.Fatal(err)
		}
		api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
	}
	api.SetWaitingCore(waitingCore)
	r.arg = "kernel"
	tt.Frame()
	if !tt.HasText("内核版本") {
		t.Fatalf("form %d: %q", form, tt.Texts())
	}
	api.Calls()
	return api, r, p, tt
}

// The core the automatic update has downloaded is a row with a button. Turned
// down, everything is as before, and nothing is told.
func TestWaitingCoreRow(t *testing.T) {
	const row, why = "新内核 v1.19.34 已下载", "TUN 正在运行，切换需要管理员密码"
	for _, form := range forms[:1] { // the others come with their core
		api, r, p, tt := corePage(t, form, true)
		if !tt.HasText(row) || !tt.HasText(why) {
			t.Fatalf("form %d: %q", form, tt.Texts())
		}
		before := api.Settings()

		r.confirmAccept = false
		clickRole(t, tt, ui.RoleButton, "切换…")
		tt.Frame()
		if got := api.Calls(); len(got) != 0 || !slices.Equal(r.confirms, []string{"切换内核？"}) || p.cores.busy != "" {
			t.Fatalf("form %d: our question turned down: %q after %q, busy %q", form, got, r.confirms, p.cores.busy)
		}

		r.confirmAccept, r.confirms = true, nil
		api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
		clickRole(t, tt, ui.RoleButton, "切换…")
		tt.Frame()
		if got := api.Calls(); !slices.Equal(got, []string{"switch " + waitingCore}) || len(r.confirms) != 1 {
			t.Fatalf("form %d: %q after %q", form, got, r.confirms)
		}
		if api.Settings().CoreVersion != before.CoreVersion || len(r.toasts) != 0 || p.cores.busy != "" || !tt.HasText(row) || !tt.HasText(why) {
			t.Fatalf("form %d: canceled: core %q, told %q, busy %q, %q", form, api.Settings().CoreVersion, r.toasts, p.cores.busy, tt.Texts())
		}

		api.Answer = nil
		clickRole(t, tt, ui.RoleButton, "切换…")
		tt.Frame()
		tt.Frame()
		if api.Settings().CoreVersion != waitingCore || tt.HasText(row) || !slices.Equal(r.toasts, []string{"已切换到内核 v1.19.34"}) {
			t.Fatalf("form %d: core %q, told %q, %q", form, api.Settings().CoreVersion, r.toasts, tt.Texts())
		}
	}
}

// With TUN off by now it takes no password, and nothing asks.
func TestWaitingCoreRowWithoutTUN(t *testing.T) {
	api, r, _, tt := corePage(t, env.FormDesktop, false)
	if tt.HasText("TUN 正在运行，切换需要管理员密码") {
		t.Fatalf("a password for nothing: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleButton, "切换…")
	tt.Frame()
	if len(r.confirms) != 0 || len(api.Calls()) != 0 || api.Settings().CoreVersion != waitingCore {
		t.Fatalf("asked %q, core %q", r.confirms, api.Settings().CoreVersion)
	}
}

// While the prompt is up, the row of the core clicked says so, and its button
// calls it off; the others wait.
func TestSwitchingCoreWaits(t *testing.T) {
	for _, bundled := range []bool{false, true} { // clicked: the bundled one's 使用, or 切换…
		api, r, p, tt := corePage(t, env.FormDesktop, true)
		button, version := "切换…", waitingCore
		if bundled {
			api.Answer = nil
			clickRole(t, tt, ui.RoleButton, "切换…")
			tt.Frame()
			api.Calls()
			r.toasts, r.confirms = nil, nil
			button, version = "使用", ""
		}
		async := envtest.NewAsync(p.e)
		answer := make(chan error)
		api.Answer = func(app.Permission, app.PermissionOp) error { return <-answer }
		clickRole(t, tt, ui.RoleButton, button)
		for end := time.Now().Add(10 * time.Second); !p.e.CoreAsked(); time.Sleep(time.Millisecond) {
			if async.Drain(); time.Now().After(end) {
				t.Fatalf("bundled %v: not asked: %q", bundled, r.confirms)
			}
		}
		api.SetWaiting(perm.Helper, true)
		tt.Frame()
		if !tt.HasText("等待系统授权…") {
			t.Fatalf("bundled %v: %q", bundled, tt.Texts())
		}
		api.Calls()
		clickRole(t, tt, ui.RoleButton, button)
		if got := api.Calls(); !slices.Equal(got, []string{"cancel helper"}) {
			t.Fatalf("bundled %v: a click while it waits: %q", bundled, got)
		}
		api.SetWaiting(perm.Helper, false)
		core := api.Settings().CoreVersion
		answer <- app.ErrAuthCanceled
		async.Settle(func() { async.Drain(); tt.Frame() })
		if p.cores.busy != "" || len(r.toasts) != 0 || api.Settings().CoreVersion != core || core == version || tt.HasText("等待系统授权…") {
			t.Fatalf("bundled %v: busy %q, told %q, %q", bundled, p.cores.busy, r.toasts, tt.Texts())
		}
	}
}

// 更新到 … downloads with TUN on, and asks about the switch only.
func TestUpdateCoreWithTUN(t *testing.T) {
	api, r, p, _ := corePage(t, env.FormDesktop, true)
	api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
	p.updateCore(waitingCore)
	if got := api.Calls(); !slices.Equal(got, []string{"switch " + waitingCore}) || !slices.Equal(r.confirms, []string{"切换内核？"}) || len(r.toasts) != 0 {
		t.Fatalf("%q after %q, told %q", got, r.confirms, r.toasts)
	}
	api.Answer = nil
	p.updateCore(waitingCore)
	if api.Settings().CoreVersion != waitingCore || !slices.Equal(r.toasts, []string{"内核已更新到 v1.19.34"}) {
		t.Fatalf("core %q, told %q", api.Settings().CoreVersion, r.toasts)
	}
}

// blockingCorePage is corePage with TUN on, whose jobs run beside the page, and
// whose user takes their time to answer the system.
func blockingCorePage(t *testing.T) (api *envtest.Perms, r *rec, p *Page, tt *ui.Tester, async *envtest.Async, answer chan error) {
	t.Helper()
	api, r, p, tt = corePage(t, env.FormDesktop, true)
	async = envtest.NewAsync(p.e)
	answer = make(chan error)
	api.Answer = func(app.Permission, app.PermissionOp) error { return <-answer }
	return api, r, p, tt, async, answer
}

func untilAsked(t *testing.T, p *Page, async *envtest.Async) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !p.e.CoreAsked(); time.Sleep(time.Millisecond) {
		if async.Drain(); time.Now().After(end) {
			t.Fatal("not asked")
		}
	}
}

// 更新到 … waits for the user in the row of the core it has downloaded, where
// another click calls it off. Meanwhile nothing on the page switches the core.
func TestUpdateCoreWaitsInItsRow(t *testing.T) {
	const latest = "v1.19.40"
	api, r, p, tt, async, answer := blockingCorePage(t)
	set := api.Settings()
	set.CorePath, set.CoreVersion = "/opt/mihomo", "" // for 恢复内置
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	p.latest = latest
	tt.Frame()
	buttons := []string{"更新到 " + latest, "安装其他版本…", "切换…", "恢复内置", "更改…", "使用", "删除"}
	for _, name := range buttons {
		if b, ok := tt.AccessByRole(ui.RoleButton, name); !ok || b.Disabled {
			t.Fatalf("%s: there %v, disabled %v: %q", name, ok, b.Disabled, tt.Texts())
		}
	}
	api.Calls()
	clickRole(t, tt, ui.RoleButton, "更新到 "+latest)
	untilAsked(t, p, async)
	api.SetWaiting(perm.Helper, true)
	tt.Frame()
	tt.Frame()
	if got := api.Calls(); !slices.Equal(got, []string{"switch " + latest}) || p.cores.busy != coreKey(latest) || !tt.HasText("等待系统授权…") {
		t.Fatalf("%q, busy %q, %q", got, p.cores.busy, tt.Texts())
	}
	enabled := 0 // 使用 of the core that is waited for
	for _, b := range tt.AccessAll() {
		if b.Role == ui.RoleButton && slices.Contains(buttons, b.Name) && !b.Disabled {
			if enabled++; b.Name != "使用" {
				t.Errorf("%s can be clicked while the user is asked", b.Name)
			}
		}
	}
	if enabled != 1 {
		t.Fatalf("%d buttons can be clicked", enabled)
	}
	for _, b := range tt.AccessAll() {
		if b.Role == ui.RoleButton && b.Name == "使用" && !b.Disabled {
			tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		}
	}
	if got := api.Calls(); !slices.Equal(got, []string{"cancel helper"}) {
		t.Fatalf("a click while it waits: %q", got)
	}
	api.SetWaiting(perm.Helper, false)
	answer <- app.ErrAuthCanceled
	async.Settle(func() { async.Drain(); tt.Frame() })
	if p.cores.busy != "" || p.e.CoreAsked() || len(r.toasts) != 0 || tt.HasText("等待系统授权…") {
		t.Fatalf("busy %q, told %q, %q", p.cores.busy, r.toasts, tt.Texts())
	}
	if b, _ := tt.AccessByRole(ui.RoleButton, "安装其他版本…"); b.Disabled {
		t.Fatal("still held")
	}
}

// What is clicked elsewhere while the user is asked neither takes the answer
// over nor says that anything failed.
func TestOtherSwitchLeavesTheAnswer(t *testing.T) {
	api, r, p, tt, async, answer := blockingCorePage(t)
	clickRole(t, tt, ui.RoleButton, "切换…")
	untilAsked(t, p, async)
	other := false
	if p.e.SwitchCore("notice", func() (string, error) { other = true; return "v1.19.40", api.UseCore("v1.19.40") }, nil, func(error) { other = true }) {
		t.Error("it is done")
	}
	answer <- nil
	async.Settle(func() { async.Drain(); tt.Frame() })
	if other || api.Settings().CoreVersion != waitingCore || !slices.Equal(r.toasts, []string{"已切换到内核 " + waitingCore}) {
		t.Fatalf("done %v, core %q, told %q", other, api.Settings().CoreVersion, r.toasts)
	}
}

// 自动安装更新 says what it does with TUN on, as set, and with it off.
func TestAutoInstallTextWithTUN(t *testing.T) {
	const on, off = "TUN 开着时只下载，由你切换", "装好后自动切换，保留旧版本"
	for tun, want := range map[bool][2]string{true: {on, off}, false: {off, on}} {
		api, _, _, tt := corePage(t, env.FormDesktop, tun)
		if !tt.HasText(want[0]) || tt.HasText(want[1]) {
			t.Errorf("TUN %v: %q", tun, tt.Texts())
		}
		// A core file of the user's own is never replaced (runCoreUpdateCheck).
		set := api.Settings()
		set.CorePath, set.CoreVersion = "/opt/mihomo", ""
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("只下载，由你切换") || tt.HasText(on) || tt.HasText(off) {
			t.Errorf("own core, TUN %v: %q", tun, tt.Texts())
		}
	}
}

// The row of the core that waits speaks of TUN only while it runs, as the
// question does, and of a password only if it takes one.
func TestWaitingCoreRowText(t *testing.T) {
	const running, password = "TUN 正在运行，切换需要管理员密码", "切换需要管理员密码"
	api, r, _, tt := corePage(t, env.FormDesktop, true)
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(running) || !tt.HasText(password) {
		t.Fatalf("the core is stopped: %q", tt.Texts())
	}
	api.AcceptCore(waitingCore)
	tt.Frame()
	tt.Frame()
	if tt.HasText(running) || tt.HasText(password) || !tt.HasText("新内核 v1.19.34 已下载") {
		t.Fatalf("the helper accepts it: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleButton, "切换…")
	tt.Frame()
	if len(r.confirms) != 0 || api.Settings().CoreVersion != waitingCore {
		t.Fatalf("asked %q, core %q", r.confirms, api.Settings().CoreVersion)
	}
}

// Also while the user is asked from a notice, the page shows it and begins no
// other switch.
func TestCoresHeldWhileAskedElsewhere(t *testing.T) {
	api, _, p, tt, async, answer := blockingCorePage(t)
	p.e.SwitchCore("notice", func() (string, error) { return waitingCore, api.UseCore(waitingCore) }, nil, func(error) {})
	untilAsked(t, p, async)
	api.SetWaiting(perm.Helper, true)
	tt.Frame()
	tt.Frame()
	if b, _ := tt.AccessByRole(ui.RoleButton, "安装其他版本…"); !b.Disabled || p.cores.busy != "" || !tt.HasText("等待系统授权…") {
		t.Fatalf("disabled %v, busy %q, %q", b.Disabled, p.cores.busy, tt.Texts())
	}
	api.SetWaiting(perm.Helper, false)
	answer <- app.ErrAuthCanceled
	async.Settle(func() { async.Drain(); tt.Frame() })
	if b, _ := tt.AccessByRole(ui.RoleButton, "安装其他版本…"); b.Disabled {
		t.Fatal("still held")
	}
}

// While 重试 of a notice looks for an update, the page begins no switch.
func TestCoresHeldByNotice(t *testing.T) {
	_, _, p, tt, async, _ := blockingCorePage(t)
	hold := make(chan struct{})
	p.e.SwitchCore("notice", func() (string, error) { <-hold; return "", nil }, nil, func(error) {})
	disabled := func() bool {
		tt.Frame()
		b, ok := tt.AccessByRole(ui.RoleButton, "使用")
		return ok && b.Disabled
	}
	if !disabled() {
		t.Error("使用 does nothing")
	}
	close(hold)
	async.Settle(func() { async.Drain(); tt.Frame() })
	if disabled() {
		t.Error("held for good")
	}
}
