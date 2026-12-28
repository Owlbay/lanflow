package view

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper/protocol"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// The tray and the global shortcuts act through a host: the window's
// Shell when one process does everything, the service process's
// Background when the window runs in a process of its own
// (docs/service-split.md S2).
type host interface {
	hostAPI() app.API
	mac() bool
	// runJob runs job off the main thread and reports the outcome: failed is the
	// title of a failure (env.Failure).
	runJob(failed string, job func() error, okMsg string)
	// beginJob is runJob for something that begins now and is not a job of its
	// own: done is to be told that it went well.
	beginJob() (done func(okMsg string))
	note(msg string)   // a short confirmation, e.g. 已复制
	failed(n env.Note) // what the user should see did not happen
	// showWindow brings up the window; arg asks it to open something
	// (one of Open…, a deep link).
	showWindow(arg string)
	// startWindow is showWindow, but says when there is no window to be had.
	startWindow(arg string) error
	toggleWindow()
	setTUN(on bool)
	// live reports whether the app runs (shortcuts are registered with
	// the system); false in tests, where they are only remembered.
	live() bool
	quit()
	// extraItems are menu items the host adds below the status line
	// (Background: agents waiting for an answer).
	extraItems() []*mygo.MenuItem
}

// What the window is asked to open (host.showWindow, Shell.Open).
const (
	OpenFeedback = "feedback" // the 反馈问题 dialog
	OpenTUN      = "tun"      // turn TUN on, installing the helper first (asks)
	OpenLogs     = "logs"     // the 日志 page
	OpenCapture  = "capture"  // the 抓包 page, where decryption is turned on
	OpenConnect  = "connect"  // start the core, asking for what that lacks first
	OpenProxy    = "sysproxy" // turn the system proxy on, asking likewise
	OpenTUNOff   = "tun-off"  // turn TUN off, asking likewise
	OpenQuit     = "quit"     // confirm quitting Lanflow in the window

	OpenCaptureOff = "capture-off" // turn the decryption of 抓包 off, asking likewise
	OpenUse        = "use:"        // and a subscription's ID: use it, asking likewise
)

// toggleSystemProxy flips the system proxy (tray, shortcut).
func toggleSystemProxy(h host) {
	st := h.hostAPI().Status()
	runSystemProxy(h, !(st.Core == model.CoreRunning && st.SystemProxy))
}

// runSystemProxy turns the system proxy on or off for the tray or a shortcut.
func runSystemProxy(h host, on bool) {
	h.runJob(systemProxyFailed(on), turnSystemProxy(h.hostAPI(), on, h.startWindow), systemProxyDone(on))
}

// turnSystemProxy is API.SetSystemProxy as a job. Turning it on may have to start
// the core: when that was called off, neither is on, which is no error of the
// API's, but nothing to tell as done either. open is askInWindow's.
func turnSystemProxy(api app.API, on bool, open func(arg string) error) func() error {
	return func() error {
		if err := askInWindow(api.SetSystemProxy(on), open, OpenProxy); err != nil || !on || api.Status().SystemProxy {
			return err
		}
		return app.ErrAuthCanceled
	}
}

func systemProxyDone(on bool) string {
	if on {
		return i18n.T("系统代理已开启")
	}
	return i18n.T("系统代理已关闭")
}

func systemProxyFailed(on bool) string {
	if on {
		return i18n.T("系统代理没有开启")
	}
	return i18n.T("系统代理没有关闭")
}

// askInWindow returns err, unless that is the keychain: the user is asked about
// it in the window, which open brings up to do the same (arg), and there is
// nothing to tell here (app.ErrAuthCanceled).
func askInWindow(err error, open func(arg string) error, arg string) error {
	if !env.NeedsKeychain(err) {
		return err
	}
	if open(arg) != nil { // no window to ask in: that it was not given is all to tell
		return keychainMissing()
	}
	return app.ErrAuthCanceled
}

// keychainMissing is why something failed that the keychain has to be allowed
// for, where the user cannot be asked.
func keychainMissing() error {
	title, _ := app.PermissionText(perm.Keychain)
	return env.Explained(title)
}

// turnTUN is API.SetTUN as a job, likewise.
func turnTUN(api app.API, on bool, open func(arg string) error) func() error {
	return func() error {
		off := env.TUNCalledOff(api, on)
		if err := askInWindow(api.SetTUN(on), open, tunArg(on)); err != nil || !off() {
			return err
		}
		return app.ErrAuthCanceled
	}
}

// endCapture is API.SetCapture(false) as a job, and useSubscription
// API.UseSubscription, both of which reload a core that runs; likewise.
func endCapture(api app.API, open func(arg string) error) func() error {
	return func() error { return askInWindow(api.SetCapture(false), open, OpenCaptureOff) }
}

func useSubscription(api app.API, id string, open func(arg string) error) func() error {
	return func() error { return askInWindow(api.UseSubscription(id), open, OpenUse+id) }
}

// tunWent is what env.SetTUN tells how the switch that begins now went, for the
// tray and the shortcuts.
func tunWent(h host, on bool, failed func(n env.Note)) func(err error) {
	done := h.beginJob()
	return func(err error) {
		if err != nil {
			failed(env.Failure(tunFailed(on), err))
			return
		}
		done(tunDone(on))
	}
}

// startsCore has job, which starts the core, tell of a start that was called off
// likewise (turnSystemProxy).
func startsCore(api app.API, job func() error) func() error {
	return func() error {
		if err := job(); err != nil || api.Status().Core == model.CoreRunning {
			return err
		}
		return app.ErrAuthCanceled
	}
}

func tunDone(on bool) string {
	if on {
		return i18n.T("TUN 模式已开启")
	}
	return i18n.T("TUN 模式已关闭")
}

func tunFailed(on bool) string {
	if on {
		return i18n.T("TUN 模式未开启")
	}
	return i18n.T("TUN 模式未关闭")
}

// modeFailed is the title when API.SetMode failed, which may have been only to
// save the mode the core took, and testFailed that of a delay test of name's.
func modeFailed() string            { return i18n.T("模式切换没有完成") }
func testFailed(name string) string { return i18n.Tf("「%s」测速没有完成", name) }

// stopFailed is the title when API.StopCore failed, which may have been only to
// turn the system proxy off.
func stopFailed() string { return i18n.Tf("「%s」没有完成", i18n.T("停止内核")) }

// captureOffFailed is the title when API.SetCapture(false) failed: capturing has
// ended, and only the core may not have taken it.
func captureOffFailed() string { return i18n.Tf("「%s」没有完成", i18n.T("关闭解密")) }

// switchFailed is the title when API.UseSubscription failed, which of a first
// subscription may have been only to start the core.
func switchFailed() string { return i18n.Tf("「%s」没有完成", i18n.T("切换订阅")) }

// tunArg is what has the window switch TUN.
func tunArg(on bool) string {
	if on {
		return OpenTUN
	}
	return OpenTUNOff
}

// ---- the shell as host ----

func (s *Shell) hostAPI() app.API             { return s.api }
func (s *Shell) mac() bool                    { return s.opts.Mac }
func (s *Shell) note(msg string)              { s.toast(env.Note{Title: msg}) }
func (s *Shell) failed(n env.Note)            { s.toast(n) }
func (s *Shell) live() bool                   { return s.win != nil }
func (s *Shell) quit()                        { mygo.App.Quit() }
func (s *Shell) showWindow(arg string)        { s.ShowWindow(); s.Open(arg) }
func (s *Shell) startWindow(arg string) error { s.showWindow(arg); return nil }
func (s *Shell) setTUN(on bool) {
	if on && (!s.api.TUNHelperInstalled() || s.api.Status().HelperReinstall) {
		s.ShowWindow() // the helper install asks in the window first
	}
	var done func(err error)
	if s.jobs != nil {
		done = tunWent(s, on, s.jobs.fail) // told where the user is, as runJob's
	}
	// Its switch shows this at once. The window may be behind another
	// program's, and comes to the front to ask about the keychain.
	env.SetTUNOutside(s.env, on, done, func(on bool) { s.showWindow(tunArg(on)) })
}

// runJob is for the tray and the shortcuts; the window's own jobs are Env.Try's.
func (s *Shell) runJob(failed string, job func() error, okMsg string) {
	if s.jobs == nil {
		s.try(failed, job, okMsg)
		return
	}
	s.env.Go(func() { s.jobs.run(failed, job, okMsg) })
}

func (s *Shell) beginJob() func(okMsg string) {
	if s.jobs == nil {
		return s.note
	}
	n := s.jobs.begin()
	return func(okMsg string) { s.env.Go(func() { s.jobs.done(n, s.inFront(), okMsg) }) }
}

// flash is tray.Flash of the tray there is.
func (s *Shell) flash(text string) {
	if s.tray != nil {
		s.tray.Flash(text)
	}
}

func (s *Shell) extraItems() []*mygo.MenuItem {
	if s.book == nil {
		return nil
	}
	return s.book.items(func(id string) {
		s.ShowWindow()
		s.bringAsk(id, true)
	})
}

// asksChanged is told that the requests this process has did. Safe from any
// goroutine.
func (s *Shell) asksChanged() {
	s.listAsks()
	if tr := s.tray; tr != nil {
		s.env.Go(func() { // the main thread may be busy
			tr.refresh(false)
			tr.invalidatePanel()
		})
	}
}

// retryTray does again what failed last of the tray and the shortcuts.
func (s *Shell) retryTray() error {
	if s.jobs != nil {
		return s.jobs.retry()
	}
	if r, ok := s.api.(interface{ RetryTray() error }); ok {
		return r.RetryTray()
	}
	return nil
}

// ToggleWindow is the window shortcut: hide (Remote: close) the window
// when it is in front, else show it.
func (s *Shell) ToggleWindow() { s.toggleWindow() }

func (s *Shell) toggleWindow() {
	if s.win == nil {
		return
	}
	if s.win.IsVisible() && s.win.IsFocused() {
		if s.opts.Remote && s.closeWindow != nil {
			s.closeWindow() // the window's process exits; the service stays
			return
		}
		s.win.Hide()
		return
	}
	s.ShowWindow()
}

// Open acts on what the window was asked to open (one of Open…, a clicked notification, a lanflow:// or clash:// link); "" does
// nothing. Safe from any goroutine.
func (s *Shell) Open(arg string) {
	if s.openClicked(arg) {
		return
	}
	if id, ok := strings.CutPrefix(arg, OpenUse); ok {
		s.post(func() {
			s.navigate(env.Subs, "")
			s.env.WithKey(env.KeyWork{Name: "use", Failed: switchFailed(), Do: func() error { return s.api.UseSubscription(id) }})
		})
		return
	}
	switch arg {
	case "":
	case OpenFeedback:
		s.OpenFeedback("")
	case OpenTUN:
		s.post(func() { env.SetTUNAgain(s.env, true) })
	case OpenTUNOff:
		s.post(func() { env.SetTUNAgain(s.env, false) })
	case OpenLogs:
		s.post(func() { s.navigate(env.Logs, "") })
	case OpenCapture:
		s.post(func() { s.navigate(env.Capture, "") })
	case OpenCaptureOff:
		s.post(func() {
			s.navigate(env.Capture, "")
			s.env.WithKey(env.KeyWork{Name: "capture", Failed: captureOffFailed(), Do: func() error { return s.api.SetCapture(false) }})
		})
	case OpenConnect:
		s.post(func() {
			s.navigate(env.Overview, "")
			s.env.Try(i18n.T("内核没有启动"), func() error { return s.env.StartCore(nil) }, nil)
		})
	case OpenProxy:
		s.post(func() {
			s.navigate(env.Overview, "") // whose card says what becomes of the core
			s.env.Try(i18n.T("系统代理没有开启"), func() error { return s.env.SetSystemProxy(true) }, nil)
		})
	case OpenQuit:
		s.quit()
	default:
		s.OpenLink(arg)
	}
}

// serviceSilent is how long the service may be away before that is a failure.
const serviceSilent = 10 * time.Second

// serviceAway is what the window tells while it has no service (Remote), by
// itself, as there is nobody else to. UI thread.
type serviceAway struct {
	on     bool
	since  time.Time // zero until it shows
	silent bool      // told as a failure
}

// ServiceConnection is told that the window lost the service process (up
// false) or got it back (Remote).
func (s *Shell) ServiceConnection(up bool) {
	if !up {
		s.post(func() {
			s.away.on = true // since a restart, perhaps (restart)
			s.dropAsks()
		})
		return
	}
	// A new service process: what the old one had asked is void; the
	// recovery prompt comes back from the new one's Status if due.
	s.mu.Lock()
	s.notices = slices.DeleteFunc(s.notices, func(n app.Notice) bool { return n.Event != app.EvAppUpdate }) // the window's own
	s.overNotices = nil
	s.mu.Unlock()
	s.post(func() {
		s.recovery, s.recoveryHit = false, false
		s.invalid, s.invalidOpen = nil, false
		s.away = serviceAway{}
		s.notes.serviceBack()
		s.listAsks()
	})
	s.tellFront()
}

// Attached is told that the window is attached to the service anew, to say again
// where it is.
func (s *Shell) Attached() { s.tellFront() }

// serviceAway tells that the window is waiting for the service, and after a
// while that this does not answer.
func (s *Shell) serviceAway(c *ui.Context) {
	a := &s.away
	if !a.on || a.silent {
		return
	}
	if a.since.IsZero() {
		a.since = c.Now()
		n := app.NewNotice(app.EvServiceAway, i18n.T("正在重新连接服务"), "")
		s.showNote(c, s.noticeNote(n), &n)
	}
	if left := a.since.Add(serviceSilent).Sub(c.Now()); left > 0 {
		c.After(left)
		return
	}
	a.silent = true
	n := app.NewNotice(app.EvServiceSilent, i18n.T("Lanflow 服务没有响应"), "")
	s.showNote(c, s.noticeNote(n), &n)
}

// SetRestartService sets how the service is ended, for another to start in its
// place (Remote). old is for one of another version; one that did not answer is
// not to be ended when it does by now. fn runs on a goroutine.
func (s *Shell) SetRestartService(fn func(old bool)) { s.restartService = fn }

// restart does that, and says that it goes on until ServiceConnection. UI
// thread.
func (s *Shell) restart(old bool) {
	s.versions = nil
	s.away = serviceAway{on: true}
	go s.restartService(old)
}

// ServiceVersion is what the window (Remote) knows of the version of the service
// process, beside its own.
type ServiceVersion struct {
	Service, Window string // "" for one that is not known
	// Refused: the service does not take this window: it is of another
	// protocol version, or another copy of Lanflow. One that does not say its
	// version then is an old one.
	Refused bool
	// Open opens a window of the service's version in place of this one, nil
	// when its program is not known.
	Open func()
	// Replaced: that program is not on the disk any more, but this window's is
	// in its place, so that no other window can be opened.
	Replaced bool
}

// notice says that the versions differ, ok false when they do not.
func (v ServiceVersion) notice() (n app.Notice, ok bool) {
	cmp, known := protocol.CompareVersions(v.Service, v.Window)
	switch {
	case !v.Refused && (v.Service == "" || v.Window == "" || v.Service == v.Window || known && cmp == 0):
		return n, false
	case known && cmp < 0, v.Service == "":
		return app.NewNotice(app.EvServiceOld, i18n.T("后台服务还是旧版本"), i18n.T("重启时内核会短暂停止。")), true
	case known && cmp > 0 && !v.Replaced:
		detail := ""
		if v.Open == nil {
			detail = i18n.T("退出 Lanflow 后重新打开。")
		}
		return app.NewNotice(app.EvWindowOld, i18n.T("这个窗口是旧版本"), detail), true
	}
	return app.NewNotice(app.EvServiceOld, i18n.T("后台服务和窗口不匹配"),
		i18n.Tf("服务版本 %s，窗口版本 %s。重启时内核会短暂停止。", v.Service, v.Window)), true
}

// ServiceVersion is told the version of the service at every connection, and as
// one refuses it, again and again: it says so once, and no longer when they are
// the same.
func (s *Shell) ServiceVersion(v ServiceVersion) {
	s.post(func() {
		if v.Refused { // it is there, and says why it does not answer
			s.away = serviceAway{}
			s.notes.serviceBack()
		}
		n, ok := v.notice()
		if !ok {
			s.versions = nil
			s.notes.versionsMatch()
			return
		}
		told := s.versions
		s.versions = &v
		if told == nil || told.Service != v.Service || told.Refused != v.Refused || told.Replaced != v.Replaced {
			s.notes.add(s.noticeNote(n), &n)
		}
	})
}
