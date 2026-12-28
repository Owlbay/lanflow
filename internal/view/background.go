package view

import (
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Background is the part of Lanflow that runs without a window, in the
// service process (docs/service-split.md S2): the tray, the global
// shortcuts, the system notifications and the agents' consent requests.
// The window, when open, is another process; Background reaches it
// through BackgroundOptions.
type Background struct {
	api app.API
	o   BackgroundOptions

	tray *tray
	keys *keys
	off  func()

	mu      sync.Mutex
	started bool

	// asks are the agents' requests, and jobs tells how what is done with the
	// tray and the shortcuts goes.
	asks askBook
	jobs trayJobs

	// sys shows the system notifications, from Start on.
	sys *delivery
	// appearance applies the appearance setting; ApplyAppearance from Start
	// on, unless replaced in tests: it waits for the main thread.
	appearance func(string)
	// ask shows a dialog with buttons and returns the one chosen (-1:
	// none); mygo's message box by default, replaced in tests.
	ask func(title, body string, buttons []string, cancel int) int
	// later is time.AfterFunc, replaced in tests.
	later func(time.Duration, func())
}

// BackgroundOptions connect Background to the service process.
type BackgroundOptions struct {
	Mac bool
	// ShowWindow brings up the window process (starting it when needed);
	// arg is what it should open (one of Open…, a link).
	ShowWindow func(arg string)
	// StartWindow is ShowWindow, but says when no window can be started; nil
	// for a ShowWindow that does not tell.
	StartWindow func(arg string) error
	// ToggleWindow is the window shortcut: close the window when it is in
	// front, else show it.
	ToggleWindow func()
	// Quit is the tray's 退出 Lanflow.
	Quit func()
	// Settings is called on start and after every settings change (the
	// login item follows them).
	Settings func(model.Settings)
}

// NewBackground prepares the windowless part over api; Start shows it.
func NewBackground(api app.API, o BackgroundOptions) *Background {
	b := &Background{api: api, o: o, sys: newDelivery(api.NotificationPermission), ask: messageBox,
		later: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }}
	b.sys.wants, b.sys.pending = notifySwitches(api), pendingKeys(api)
	b.asks.tells, b.asks.changed = noticerOf(api), func() { go b.refreshTray() } // the main thread may be busy
	b.sys.told = func(ask string) { b.asks.saw(ask) }
	b.sys.untold = func(ask string) { b.openAsk(ask, true) }
	b.jobs = trayJobs{tells: b.asks.tells, front: b.sys.inFront, flash: b.flash, beside: b.mac()}
	b.keys = newKeys(b)
	return b
}

// Start creates the tray, registers the shortcuts and follows the
// settings; call it on the main thread once the app is ready. The system is told
// from now on, of what came before too.
func (b *Background) Start() {
	b.mu.Lock()
	b.started = true
	b.mu.Unlock()
	if b.appearance == nil {
		b.appearance = ApplyAppearance
	}
	set := b.api.Settings()
	b.applySettings(set)
	if tr, err := startTray(b); err != nil {
		log.Printf("lanflow: tray: %v", err)
	} else {
		tr.say = b.sys.direct
		b.mu.Lock()
		b.tray = tr
		b.mu.Unlock()
	}
	for action, err := range b.keys.sync(set, true) {
		log.Printf("lanflow: shortcut %s: %v", action, err)
	}
	b.off = b.api.OnChange(b.onChange)
	b.sys.start(systemShow, systemRemove)
}

// Close removes the tray and stops following the service.
func (b *Background) Close() {
	if b.off != nil {
		b.off()
	}
	b.mu.Lock()
	tr := b.tray
	b.tray = nil
	b.mu.Unlock()
	if tr != nil {
		tr.destroy()
	}
}

func (b *Background) onChange(t app.Topic) {
	switch t {
	case app.TopicPerms:
		b.sys.permissionChanged()
	case app.TopicMessages:
		b.sys.messagesChanged()
	}
	if t == app.TopicSettings {
		set := b.api.Settings()
		b.applySettings(set)
		for action, err := range b.keys.sync(set, true) {
			log.Printf("lanflow: shortcut %s: %v", action, err)
		}
	}
	b.mu.Lock()
	tr := b.tray
	b.mu.Unlock()
	if tr != nil {
		tr.changed(t)
	}
}

func (b *Background) applySettings(set model.Settings) {
	if lang := i18n.Normalize(set.Language); lang != i18n.Lang() {
		i18n.SetLang(lang)
	}
	if b.appearance != nil {
		b.appearance(set.Appearance)
	}
	ApplyTheme(b.api.UIState().Theme)
	if b.live() {
		ApplyLanguage(set.Language) // mygo's own strings: the dialogs' buttons
	}
	if b.o.Settings != nil {
		b.o.Settings(set)
	}
}

// SetShortcut registers a global shortcut for the window's settings page
// (rpc.Host).
func (b *Background) SetShortcut(action, acc string) error { return b.keys.set(action, acc) }

// TrayDark reports whether the bar the tray's icon is on is dark, for the
// window's preview of it (rpc.TrayHost); known is false without a tray.
func (b *Background) TrayDark() (dark, known bool) {
	b.mu.Lock()
	tr := b.tray
	b.mu.Unlock()
	return tr.barDark()
}

// SystemNotice takes a notice of the service (split.Notices.OnNew), which the
// system tells unless the window is in front, or takes back once it is over.
func (b *Background) SystemNotice(n app.Notice) { b.sys.tell(n) }

// SetFront is told whether the window is in front (rpc.FrontHost).
func (b *Background) SetFront(front bool) { b.sys.setFront(front) }

// ExpectWindow is told that a window is being opened, which then shows what the
// service has to tell.
func (b *Background) ExpectWindow() { b.sys.expectWindow() }

// WindowAttached and WindowGone are told of the window process (rpc.FrontHost).
func (b *Background) WindowAttached() { b.sys.windowAttached() }
func (b *Background) WindowGone()     { b.sys.windowGone() }

// NoWindow is told that the window expected could not be opened.
func (b *Background) NoWindow() { b.sys.noWindow() }

// ---- agents' consent (docs/service-split.md §4) ----

// AskAgentConsent asks the user: with a notice, in the tray's panel and menu,
// and with the window's dialog, to which all of that leads
// (specs/notifications §8). answer is called once with "once", "always" or
// "deny"; the returned function withdraws the request without one, as its time
// is up or the caller stopped waiting.
func (b *Background) AskAgentConsent(req AgentConsent, answer func(string)) (withdraw func(timedOut bool)) {
	return b.asks.ask(req, answer)
}

// AgentAsks, AnswerAgent, GotAgent, MissedAgent and SawAgent are what the window asks
// (rpc.AgentHost).
func (b *Background) AgentAsks() []app.AgentAsk          { return b.asks.AgentAsks() }
func (b *Background) AnswerAgent(id, answer string) bool { return b.asks.AnswerAgent(id, answer) }
func (b *Background) GotAgent(id string) bool            { return b.asks.GotAgent(id) }
func (b *Background) MissedAgent(id string)              { go b.decide(id) }
func (b *Background) SawAgent(id string) (app.AgentTime, bool) {
	return b.asks.SawAgent(id)
}

// RetryTray does again what failed last of the tray and the shortcuts
// (rpc.RetryHost).
func (b *Background) RetryTray() error { return b.jobs.retry() }

// OpenClicked opens what a click on a notification is about
// (OnNotificationClick).
func (b *Background) OpenClicked(arg string) {
	if key, ok := strings.CutPrefix(arg, openNotice); ok {
		if id, ok := app.AgentAskOf(key); ok {
			b.openAsk(id, false)
			return
		}
	}
	b.showWindow(arg)
}

// openAsk has the window show the dialog of the request id: by itself, or for
// the user, who then gets the window in any case. Where none comes the system's
// own dialog asks.
func (b *Background) openAsk(id string, auto bool) {
	arg := openNotice + askNotice(id, AgentConsent{}).Key
	if auto {
		arg = openAsk + id
	}
	if !b.asks.expectWindow(id) {
		if !auto {
			b.showWindow("")
		}
		return
	}
	go func() {
		if err := b.startWindow(arg); err != nil {
			b.decide(id)
			return
		}
		b.later(windowComes, func() {
			if b.asks.noWindow(id) {
				b.decide(id)
			}
		})
	}()
}

func (b *Background) startWindow(arg string) error {
	switch {
	case b.o.StartWindow != nil:
		return b.o.StartWindow(arg)
	case b.o.ShowWindow != nil:
		b.o.ShowWindow(arg)
		return nil
	}
	return errors.New("no window to show")
}

// decide asks about the request id with a dialog of the system; it blocks, so it
// runs off the main thread.
func (b *Background) decide(id string) { b.asks.decide(id, b.ask) }

func (b *Background) refreshTray() {
	b.mu.Lock()
	tr := b.tray
	b.mu.Unlock()
	if tr != nil {
		tr.refresh(false)
		tr.invalidatePanel()
	}
}

// messageBox asks with a native dialog (no window of Lanflow's own).
func messageBox(title, body string, buttons []string, cancel int) int {
	mygo.App.Focus()
	title, body = env.Shown(title), env.Shown(body)
	res, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageQuestion, Title: "Lanflow", Message: title, Detail: body,
		Buttons: buttons, DefaultButton: cancel, CancelButton: cancel})
	if err != nil {
		log.Printf("lanflow: dialog: %v", err)
		return -1
	}
	return res.Button
}

// ConfirmQuit asks before quitting while the system proxy is on, with a
// native dialog (the window's AskQuit, without a window); true = quit.
// It blocks: call it off the main thread.
func (b *Background) ConfirmQuit() bool {
	if !b.api.Status().SystemProxy {
		return true
	}
	if b.ask == nil {
		return true
	}
	return b.ask(i18n.T("退出后将关闭系统代理"), i18n.T("内核也会停止。"),
		[]string{i18n.T("退出"), i18n.T("取消")}, 1) == 0
}

// ---- Background as host (host.go) ----

func (b *Background) hostAPI() app.API { return b.api }
func (b *Background) mac() bool        { return b.o.Mac }
func (b *Background) live() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.started
}
func (b *Background) extraItems() []*mygo.MenuItem {
	return b.asks.items(func(id string) { b.openAsk(id, false) })
}
func (b *Background) note(string)       {} // the menu's checkmarks show it
func (b *Background) failed(n env.Note) { b.jobs.fail(n) }
func (b *Background) runJob(failed string, job func() error, okMsg string) {
	go b.jobs.run(failed, job, okMsg)
}
func (b *Background) beginJob() func(okMsg string) {
	n := b.jobs.begin()
	return func(okMsg string) { go b.jobs.done(n, b.jobs.front(), okMsg) }
}

// flash is tray.Flash of the tray there is.
func (b *Background) flash(text string) {
	b.mu.Lock()
	tr := b.tray
	b.mu.Unlock()
	if tr != nil {
		tr.Flash(text)
	}
}

func (b *Background) showWindow(arg string) {
	if b.o.ShowWindow != nil {
		b.o.ShowWindow(arg)
	}
}

func (b *Background) toggleWindow() {
	if b.o.ToggleWindow != nil {
		b.o.ToggleWindow()
	}
}

func (b *Background) quit() {
	if b.o.Quit != nil {
		b.o.Quit()
	}
}

// setTUN turns TUN on or off; the helper's installation is confirmed in
// the window first. While TUN is being switched it does nothing.
func (b *Background) setTUN(on bool) {
	if b.api.Status().TUNChanging != "" || env.HelperAsked(b.api) {
		return
	}
	// Without a helper, or with one to be installed anew, the window says so
	// first (env.SetTUN).
	if on && (!b.api.TUNHelperInstalled() || b.api.Status().HelperReinstall) {
		b.showWindow(OpenTUN)
		return
	}
	b.runJob(tunFailed(on), turnTUN(b.api, on, b.startWindow), tunDone(on))
}
