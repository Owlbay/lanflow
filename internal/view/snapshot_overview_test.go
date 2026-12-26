package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// snapKeychain has the core wait for the keychain, with a click on the button.
func snapKeychain(st perm.State, asked bool) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		api.NeedKeychain(app.PermissionStatus{State: st})
		tt.Frame()
		if asked {
			click(t, tt, i18n.T("继续|授权"))
			waitText(t, tt, i18n.T("需要访问钥匙串"))
		}
	}
}

// overviewSnapshots are those of 概览.
var overviewSnapshots = []snapshot{
	{name: "overview", page: env.Overview},
	{name: "overview-keychain", page: env.Overview, desktop: true, prep: snapKeychain(perm.Denied, false)},
	{name: "dialog-overview-keychain-asked", page: env.Overview, desktop: true, prep: snapKeychain(perm.Denied, true)},
	{name: "overview-keychain-blocked", page: env.Overview, desktop: true, prep: snapKeychain(perm.Blocked, false)},
	// After a check of the exit: its kind and quality.
	{name: "overview-checked", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.ProbeIP("东京 03", true); err != nil {
			t.Fatal(err)
		}
	}},
	// Two rule groups through one node: one arc, one list entry.
	{name: "overview-merged", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SelectProxy("流媒体", "东京 03"); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "overview-notify-offer", page: env.Overview, prep: offerNotifications},
	{name: "empty-overview-stopped", page: env.Overview, prep: stopCore},
	{name: "overview-connecting", page: env.Overview, prep: connectSlowly},
	{name: "overview-idle", page: env.Overview, desktop: true, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SetSystemProxy(false); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "overview-port-taken", page: env.Overview, prep: withStatus(func(st *model.Status) {
		const why = "代理端口 %d 已被其他程序占用（可能是另一款代理软件）。请在「设置 › 代理」中换一个端口，或先退出占用它的程序"
		st.Core, st.CoreError, st.CoreErrorKind = model.CoreError, i18n.Tf(why, st.MixedPort), model.CoreErrorPort
	})},
	{name: "overview-reinstall", page: env.Overview, desktop: true, prep: helperStale},
	{name: "overview-tun-waiting", page: env.Overview, desktop: true, prep: helperPrompt(false)},
	{name: "overview-tun-failed", page: env.Overview, desktop: true, prep: helperPrompt(true)},
	{name: "overview-error", page: env.Overview, prep: withStatus(func(st *model.Status) {
		st.Core, st.CoreError = model.CoreError, "Parse config error: proxy 3: missing server"
	})},
	{name: "overview-core-missing", page: env.Overview, desktop: true, prep: withStatus(func(st *model.Status) { st.Core = model.CoreMissing })},
	{name: "overview-hour", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Frame()
		if bars, ok := tt.Access(i18n.T("今天的流量")); ok {
			tt.Move(bars.Bounds.X+bars.Bounds.W/48, bars.Bounds.Y+bars.Bounds.H/2)
		}
	}},
	{name: "empty-overview-first-run", page: env.Overview, prep: snapFirstRun},
	{name: "first-run-downloading", page: env.Overview, prep: firstRunDownloading},
	{name: "first-run-elsewhere", page: env.Overview, prep: firstRunElsewhere},
	{name: "first-run-failed", page: env.Overview, prep: firstRunFailed},
	{name: "dialog-first-run-no-link", page: env.Overview, prep: firstRunNoLink},
	{name: "guide-connect", page: env.Overview, prep: snapGuide(1)},
	{name: "guide-node", page: env.Overview, prep: snapGuide(2)},
	{name: "mode-direct-overview", page: env.Overview, prep: setMode(model.ModeDirect)},
	{name: "mode-global-overview", page: env.Overview, prep: setMode(model.ModeGlobal)},
}

// snapGuide opens the guide, steps in, with its animation at its end.
func snapGuide(steps int) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.navigate(env.Overview, env.OpenGuide)
		tt.Frame()
		for range steps {
			click(t, tt, i18n.T("下一步"))
			tt.Frame()
		}
		pass(tt, 16*time.Second)
	}
}

// connectSlowly leaves the core starting.
func connectSlowly(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	stopCore(t, api, nil, nil)
	api.Delay = time.Hour
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = api.StartCore()
	}()
	for api.Status().Core != model.CoreStarting {
		time.Sleep(time.Millisecond)
	}
	t.Cleanup(func() {
		_ = api.CancelStart()
		<-done
		api.Delay = 0
	})
	tt.Frame()
}

// coreStateAPI is the fake API in a state of the core it does not get into.
type coreStateAPI struct {
	app.API
	edit func(st *model.Status)
}

func (a coreStateAPI) Status() model.Status {
	st := a.API.Status()
	a.edit(&st)
	return st
}

// withStatus has the window show the status as edit changes it, of a core
// that does not run.
func withStatus(edit func(st *model.Status)) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, _ *ui.Tester) {
		stopCore(t, api, nil, nil)
		s.api = coreStateAPI{api, edit}
		s.env.API = s.api
	}
}

// firstRunDownloading has the first-run screen download the link on the
// clipboard.
func firstRunDownloading(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	s.env.RunThen = func(job func() error, done func(err error)) { // and a job never ends
		if job == nil {
			done(nil)
		}
	}
	pressClipboardImport(t, api, tt, "https://example.com/sub")
	withStatus(func(st *model.Status) { st.ImportPhase = model.ImportDownloading })(t, api, s, tt)
}

// firstRunElsewhere has the first-run screen wait for a download started on
// another page.
func firstRunElsewhere(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	withStatus(func(st *model.Status) { st.ImportPhase = model.ImportDownloading })(t, api, s, tt)
	api.ClearSubscriptions()
}

// firstRunFailed presses 从剪贴板导入 with a link there that cannot be
// downloaded.
func firstRunFailed(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	pressClipboardImport(t, api, tt, "https://example.com/fail")
}

// firstRunNoLink presses 从剪贴板导入 without a link there.
func firstRunNoLink(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	pressClipboardImport(t, api, tt, "hello")
	settleToast(tt)
}

func pressClipboardImport(t *testing.T, api *fake.Fake, tt *ui.Tester, clip string) {
	t.Helper()
	api.ClearSubscriptions()
	tt.SetClipboard(clip)
	tt.Frame()
	click(t, tt, i18n.T("从剪贴板导入"))
	tt.Frame()
}
