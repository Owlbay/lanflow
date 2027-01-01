// Package view is the window shell of Lanflow: the sidebar with its
// status bar, page routing, toasts, confirmations, service notices, the
// shared component kit (env.Kit) and the tray menu. Pages live in the
// sub-packages and talk to the shell through env.Env.
package view

import (
	"errors"
	"log"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/applogo"
	"lanflow/internal/view/capture"
	"lanflow/internal/view/conns"
	"lanflow/internal/view/env"
	"lanflow/internal/view/logs"
	"lanflow/internal/view/netpage"
	"lanflow/internal/view/overview"
	"lanflow/internal/view/probe"
	"lanflow/internal/view/procicon"
	"lanflow/internal/view/proxies"
	"lanflow/internal/view/rules"
	"lanflow/internal/view/settings"
	"lanflow/internal/view/stats"
	"lanflow/internal/view/subs"
)

// Window sizes in DIPs (docs/design.md §3.3 / §4): the default fits every
// page's primary content without page-level scrolling; the minimum keeps
// the sidebar's status bar and the pages' two-column layouts readable.
const (
	DefaultWidth  = 1180
	DefaultHeight = 780
	MinWidth      = 1000
	MinHeight     = 680
	// MinHeightWindows is the least height on Windows: at 150% scaling a
	// 1080p display leaves about 670, and without the traffic lights the
	// sidebar fits in less.
	MinHeightWindows = 600
	SidebarWidth     = env.SidebarWidth
	// macMinExtra is what AppKit adds to the least height of a window whose
	// content reaches under a title bar with a toolbar (TitleBarHiddenInset),
	// as measured on macOS 27.
	macMinExtra = 34
)

// FitWorkArea returns the default window size clamped to the work area
// (a display without the menu bar, Dock and taskbars) for a first launch,
// leaving a margin around the window; it respects MinWidth/MinHeight
// unless the work area itself is smaller.
func FitWorkArea(wa mygo.Rectangle) (width, height int) {
	width, height = DefaultWidth, DefaultHeight
	if wa.Width <= 0 || wa.Height <= 0 {
		return width, height
	}
	const margin = 40
	width = min(wa.Width, max(min(width, wa.Width-margin), MinWidth))
	height = min(wa.Height, max(min(height, wa.Height-margin), MinHeight))
	return width, height
}

// WindowMinHeight returns the least height to give the window on goos. On
// macOS it is no more than the work area's: a change of the appearance has
// AppKit make a lower window as high as its least height, over the screen's
// edge.
func WindowMinHeight(goos string, wa mygo.Rectangle) int {
	switch goos {
	case "windows":
		return MinHeightWindows
	case "darwin":
		if wa.Height > 0 {
			return min(MinHeight, wa.Height) - macMinExtra
		}
		return MinHeight - macMinExtra
	}
	return MinHeight
}

// Options configure the shell.
type Options struct {
	// Mac selects macOS labels and modifiers.
	Mac bool
	// Windows enables Windows-specific settings (default run as admin).
	Windows bool
	// Linux is true on Linux desktops.
	Linux bool
	// Sync runs Env.Run jobs on the calling thread, for tests.
	Sync bool
	// Remote: the window runs in its own process and the service process
	// holds the tray, the global shortcuts, the login item and the system
	// notifications (docs/service-split.md S2). SetShortcut registers a
	// global shortcut there.
	Remote      bool
	SetShortcut func(action, acc string) error
	// Mobile: the app runs on iOS or Android, with the system VPN in place
	// of the system proxy and TUN (main_phone.go). The window's size then
	// picks the layout at every frame (env.FormFor): on a phone a top bar
	// and a bar of tabs (shell_phone.go) around pages of one column
	// (env.Env.Phone, docs/phone-ui.md), on a tablet the desktop's pages.
	Mobile bool
	// Headless: the system may start the app with nothing on the screen
	// (Android, for a tile or a widget). The window is made all the same, and
	// is not in front before Shown.
	Headless bool
}

// pageView is what every page package exports.
type pageView interface{ View(c *ui.Context) }

// topicPage is a page that names the service topics its view reads
// (Topics). A change of another topic does not rebuild it while it is
// shown; a page without Topics is rebuilt on every change.
type topicPage interface{ Topics() []app.Topic }

// shellTopics are the topics the shell's own parts draw: the sidebar's
// status bar and badge (Status), the queued notices (Notice), the bell's
// number (Messages) and the language and appearance (Settings). They rebuild
// whatever page shows.
var (
	shellTopics      = []app.Topic{app.TopicStatus, app.TopicNotice, app.TopicSettings, app.TopicCapture, app.TopicMessages}
	phoneShellTopics = []app.Topic{app.TopicStatus, app.TopicNotice, app.TopicSettings, app.TopicMessages}
)

// baseTopics follows the layout shown; safe from any goroutine.
func (s *Shell) baseTopics() []app.Topic {
	if s.phoneForm.Load() {
		return phoneShellTopics
	}
	return shellTopics
}

// Shell is the state of the main window.
type Shell struct {
	api  app.API
	env  *env.Env
	opts Options

	win        *mygo.Window
	invalidate func() // asks the window for a frame (Window.Invalidate; tests count calls)
	tray       *tray
	off        func()
	offKeys    func() // the settings subscription of RegisterShortcuts

	page    env.Page
	args    map[env.Page]string
	pagesMu sync.RWMutex
	pages   map[env.Page]pageView

	// topics are the topics each page reads (nil: all), populated lazily
	// as pages are created; the shell's own (baseTopics) come on top.
	// shown is the page shown, for onChange.
	topics map[env.Page]map[app.Topic]bool
	shown  atomic.Value // env.Page

	// form and nav are the layout of the last frame (setForm). UI thread;
	// phoneForm says form is a phone's, for other goroutines.
	form      env.Form
	nav       env.Nav
	phoneForm atomic.Bool

	mu          sync.Mutex
	pending     []func()
	toasts      []queuedNote
	keeping     int           // failures on their way into 消息 (keepFailure)
	leaving     chan struct{} // closed as the window goes for good (commit)
	notices     []app.Notice
	overNotices []app.Notice // withdrawals of what may show (guarded by mu)
	notes       notes        // what shows of toasts and notices (shell_notes.go); UI thread
	noticeMu    sync.Mutex   // one takeNotices at a time

	asked []*confirmReq // confirmations asked from any goroutine, under mu (ask)

	confirms     []*confirmReq // confirmations waiting, oldest first; the first is shown
	confirm      *confirmReq   // the one shown, nil = none
	confirmOpen  bool
	invalid      *app.Notice
	invalidOpen  bool
	recovery     bool
	recoveryHit  bool
	recoveryBusy bool      // an answer of the recovery prompt is being applied
	agents       agentView // the agents' requests (agents.go)
	book         *askBook  // which this process has, nil with Remote
	// askNative is messageBox once there is a window (Attach), nil before and in
	// tests, for a request the window does not get to show (bringAsk).
	askNative   func(title, body string, buttons []string, cancel int) int
	jobs        *trayJobs      // of its tray and shortcuts, likewise
	fb          feedbackDialog // 反馈问题 and the crash prompt (feedback.go)
	pal         palette        // the global search, ⌘K (palette.go)
	gate        consentGate    // the disclaimer of the first run (shell_disclaimer.go)
	gated       atomic.Bool    // it is in the way of what the window has to tell (inFront)
	hiddenFlag  string         // file of earlier versions: the user was told that the app runs on (ConfigDir); "" = none
	updateStamp string         // file that records the last launch-time update check; "" = check every launch

	// Closing the window (shell_close.go); mu.
	closeAsk     *closeReq // the question what that does, while it is up
	closeStoring string    // the answer to it, while that is being stored,
	closeThen    func()    // and what closes the window after; nil: the user quits instead
	closeAnswer  string    // that answer, for the next Closing
	closeQuits   bool      // the window was closed last to quit, so AskQuit is about that

	keys           *keys           // global shortcuts registered by this process (keys.go)
	restartService func(old bool)  // SetRestartService
	versions       *ServiceVersion // told of last, nil for none; UI thread
	closeWindow    func()          // Remote: close the window, ending its process (SetCloseWindow)
	relaunchFn     func()          // forwarded to settings.Page when lazily created

	// Frames for data changes are rate-limited (redrawData): the streams
	// tick several times a second, a frame rebuilds the whole page.
	active  atomic.Bool // the window has focus (OnFocus / OnBlur)
	hidden  atomic.Bool // the window is hidden or minimized
	rdMu    sync.Mutex
	rdTimer *time.Timer
	rdLast  time.Time

	detail     *detailReq // 「查看详情」 dialog of an error toast
	detailOpen bool
	// The update notes dialog (shell_update_dialog.go): whether it is
	// open, and what opens a link (nil: the system's browser; tests
	// replace it).
	updOpen bool
	openURL func(url string)
	// The long-text dialogs enlarged to the window (env.ExpandButton);
	// kept across dialogs, as a user who wanted the room once will again.
	detailBig, invalidBig bool

	// appearance gives the app an appearance ("system", "light", "dark"):
	// ApplyAppearance from Attach on, replaced in tests.
	appearance func(string)

	// sys shows the system notifications, from Attach on: the notices when the
	// service is in this process (Options.Remote), which tells it whether the
	// window is in front otherwise (tellFront).
	sys *delivery
	// front is what tellFront told last; frontMu has it told in order.
	front   atomic.Bool
	frontMu sync.Mutex
	// unsure: the window came up, and where is not known yet (opens). Until then
	// neither it nor the system tells a notice.
	unsure  atomic.Bool
	unseen  atomic.Bool                 // the window has yet to be on the screen (Options.Headless)
	focused func() bool                 // whether the window has the focus, from opens on
	later   func(time.Duration, func()) // time.AfterFunc, replaced in tests

	// Cached sidebar reads refreshed on their topics, so a frame does not
	// read them again (sidebarState). The flags are set from onChange (any
	// goroutine) and consumed on the UI thread.
	sbSetDirty atomic.Bool
	sbCapDirty atomic.Bool
	sbCapOn    bool // 抓包 is turned on in 设置 › 常规
	sbCap      model.CaptureStatus
	sbPad      float32 // navPad or navPadTight, as the names need

	// On a phone (shell_phone.go): phoneHub shows 设置's list in place of
	// the page, scrolls holds the pages' scroll states for the large titles.
	phoneHub bool
	scrolls  map[env.Page]*ui.ScrollState
	phoneBar ui.Handle // the bar of tabs

	// openMessages opens 消息: OpenMessages.
	openMessages func()

	// 消息 (messages.go). msgsDirty is as sbSetDirty. began: the window was in
	// front already; back: it is in sight again since the last frame.
	msgs      messageView
	msgsDirty atomic.Bool
	// readFailed is up to where they could not be marked as read, 0 for none.
	// clears are the 清除 that can be taken back, the oldest first; UI thread.
	readFailed atomic.Uint64
	clears     []*clearing
	began      bool
	back       atomic.Bool
	wasFront   bool // the window was in front in the last frame
	away       serviceAway
}

// New builds the shell and all pages over api.
func New(api app.API, opts Options) *Shell {
	s := &Shell{api: api, opts: opts, page: env.Overview, args: map[env.Page]string{}, sys: newDelivery(api.NotificationPermission), leaving: make(chan struct{})}
	s.later = func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }
	s.sys.wants, s.sys.pending = notifySwitches(api), pendingKeys(api)
	s.unseen.Store(opts.Headless)
	if opts.Headless {
		if b, ok := api.(interface{ SetBackground(bool) }); ok {
			b.SetBackground(true)
		}
	}
	if opts.Remote {
		s.agents.host, _ = api.(askHost)
	} else {
		s.book = &askBook{tells: noticerOf(api), changed: s.asksChanged}
		s.agents.host = ownAsks{s.book}
		s.jobs = &trayJobs{tells: s.book.tells, front: s.inFront, flash: s.flash, beside: opts.Mac}
		s.sys.told = func(ask string) { s.book.saw(ask) }
		s.sys.untold = func(ask string) {
			s.ShowWindow()
			s.bringAsk(ask, true)
		}
	}
	s.keys = newKeys(s)
	s.gate = consentGate{due: api.UIState().DisclaimerAccepted < model.DisclaimerVersion, quit: s.quit}
	s.gated.Store(s.gate.due && !opts.Mobile)
	s.env = &env.Env{
		API:       api,
		ProcIcons: procicon.New(api),
		Navigate:  s.navigate,
		Shows:     s.shows,
		Arg:       s.takeArg,
		Notify:    s.toast,
		Toast: func(msg string, isError bool) {
			if isError {
				s.errorToast(msg, "")
				return
			}
			s.toast(env.Note{Title: msg})
		},
		ToastDetail: func(msg, detail string, isError bool) {
			if isError {
				s.errorToast(msg, detail)
				return
			}
			s.toast(env.Note{Title: msg, Detail: detail})
		},
		Run:     s.run,
		RunThen: s.runThen,
		Go:      s.goDo,
		Confirm: s.ask,
		ConfirmOnce: func(key, title, body, okLabel string, onOK func()) {
			if s.win != nil && !s.win.IsVisible() { // clicked in the tray, or a shortcut
				s.ShowWindow()
			}
			s.askReq(&confirmReq{title: title, body: body, ok: okLabel, onOK: onOK, once: key})
		},
		AskDiscard: s.askDiscard,
		AskNamed:   s.askNamed,
		InFront:    s.inFront,
		Redraw:     s.Redraw,

		RedrawData: s.redrawData,
		Mac:        opts.Mac,
		Windows:    opts.Windows,
		Linux:      opts.Linux,

		SetGlobalShortcut: s.SetGlobalShortcut,
		OpenFeedback:      func() { s.OpenFeedback("") },
		SetLogo:           func(id string) { applogo.Set(id); s.showLogo() },
		Look: &env.LookChange{Post: s.onUI, Stored: func() { s.onUI(func() { s.followLook(true) }) }, Bars: s.holdBars, AtOnce: !opts.Mobile, Apply: func(appearance string) {
			if s.appearance != nil {
				s.appearance(appearance)
			}
		}},
	}
	// The first frame knows the window's size; until then a mobile window is
	// a phone's, the more frequent.
	s.setForm(env.FormFor(opts.Mobile, 0, 0))
	if opts.Mobile {
		env.SetHaptics(!api.UIState().HapticsOff) // 设置 › 常规 › 触感反馈
	}
	if env.PhoneUI && opts.Mobile {
		s.env.PhoneScroll = s.phoneScroll
	}
	if !opts.Sync {
		// Tests (Sync) save at once; the app saves half a second after
		// the last change, through one writer, and decodes process icons
		// off the UI thread so IPC + PNG decode never stall 60 fps frames.
		s.env.UIState = env.NewUIStateSaver(api, uiStateDelay)
		s.env.ProcIcons.SetAsync(func(fn func()) { go fn() }, s.redrawData)
	}
	if dir := api.ConfigDir(); filepath.IsAbs(dir) {
		s.hiddenFlag = filepath.Join(dir, "tray-notice-shown")
		s.updateStamp = filepath.Join(dir, "update-check")
	}
	s.pages = make(map[env.Page]pageView, 12)
	s.topics = make(map[env.Page]map[app.Topic]bool, 12)
	// Instantiate only the initial landing page eagerly; all other 11 pages
	// are constructed lazily on first navigation to reduce startup latency
	// and memory footprint.
	_ = s.getPage(env.Overview)
	s.sbSetDirty.Store(true)
	s.sbCapDirty.Store(true)
	s.msgsDirty.Store(true)
	s.topics[phoneMsgsPage] = map[app.Topic]bool{} // the shell's own alone
	s.shown.Store(s.page)
	s.openMessages = s.OpenMessages
	s.off = api.OnChange(s.onChange)
	s.onChange(app.TopicNotice) // those from before the window
	if opts.Remote {
		s.listAsks()
	}
	return s
}

func validPage(p env.Page) bool {
	switch p {
	case env.Overview, env.Proxies, env.Subs, env.Conns, env.Logs, env.Rules,
		env.Net, env.Stats, env.Probe, env.Capture, env.Aggregate, env.Settings:
		return true
	}
	return false
}

// pageIfCreated returns id if already constructed, without creating it.
func (s *Shell) pageIfCreated(id env.Page) pageView {
	s.pagesMu.RLock()
	p := s.pages[id]
	s.pagesMu.RUnlock()
	return p
}

// getPage returns the page view for id, instantiating it lazily on first use.
func (s *Shell) getPage(id env.Page) pageView {
	s.pagesMu.RLock()
	p := s.pages[id]
	s.pagesMu.RUnlock()
	if p != nil {
		return p
	}
	if !validPage(id) {
		return nil
	}
	var created pageView
	switch id {
	case env.Overview:
		created = overview.New(s.env)
	case env.Proxies:
		created = proxies.New(s.env)
	case env.Subs:
		created = subs.New(s.env)
	case env.Conns:
		created = conns.New(s.env)
	case env.Logs:
		created = logs.New(s.env)
	case env.Rules:
		created = rules.New(s.env)
	case env.Net:
		created = netpage.New(s.env)
	case env.Stats:
		created = stats.New(s.env)
	case env.Probe:
		created = probe.New(s.env)
	case env.Capture:
		created = capture.New(s.env)
	case env.Aggregate:
		created = subs.NewAggregates(s.env)
	case env.Settings:
		sp := settings.New(s.env)
		if s.relaunchFn != nil {
			sp.SetRelaunch(s.relaunchFn)
		}
		// 关于's 查看更新内容 opens the shell's update notes dialog.
		sp.SetShowUpdateNotes(s.showUpdateNotes)
		// A check that finds no newer version, automatic or manual, drops
		// the found line of the update-check stamp (shell_update.go).
		sp.SetOnUpToDate(s.forgetUpdateFound)
		created = sp
	default:
		return nil
	}
	var topicSet map[app.Topic]bool
	if tp, ok := created.(topicPage); ok {
		topicSet = make(map[app.Topic]bool, len(tp.Topics()))
		for _, t := range tp.Topics() {
			topicSet[t] = true
		}
	}
	s.pagesMu.Lock()
	if existing := s.pages[id]; existing != nil {
		s.pagesMu.Unlock()
		return existing
	}
	s.pages[id] = created
	if topicSet != nil {
		s.topics[id] = topicSet
	}
	s.pagesMu.Unlock()
	return created
}

// Env returns the environment pages see.
func (s *Shell) Env() *env.Env { return s.env }

// Page returns the page shown.
func (s *Shell) Page() env.Page { return s.page }

// Attach gives the shell its window, for redraws from other goroutines,
// and turns system notifications on (they need the running app).
func (s *Shell) Attach(win *mygo.Window) {
	s.win = win
	s.invalidate = win.Invalidate
	if s.appearance == nil {
		s.appearance = ApplyAppearance
	}
	if applogo.Chosen() != applogo.Auto {
		s.showLogo()
	}
	s.env.StoredLook() // known from now on, should the service go
	// Idle work follows the window: data frames come slower while it is
	// not focused, and the service slows its streams while it is hidden
	// or minimized (app.Service.SetBackground). Nothing draws at all
	// while the window is out of sight; that is MyGo's doing.
	win.OnFocus(func() { s.unsure.Store(false); s.setActive(true); s.cameToFront() })
	win.OnBlur(func() { s.unsure.Store(false); s.setActive(false) })
	win.OnHide(func() { s.setBackground(true) })
	win.OnMinimize(func() { s.setBackground(true) })
	win.OnShow(func() { s.setBackground(false) })
	win.OnRestore(func() { s.setBackground(false) })
	s.opens(win.IsFocused)
	s.sys.start(systemShow, systemRemove) // now that it knows of the window
	s.askNative = messageBox
}

const (
	// focusComes is how long a window that shows may take to have the focus.
	focusComes = 3 * time.Second
	// focusLook is how often it is asked until then.
	focusLook = 100 * time.Millisecond
)

// opens is told that the window is made, with whether it has the focus from now
// on. One that is hidden (SetBackground) is not in front; about another the
// system may say nothing when it opens behind others, so it is asked (look).
func (s *Shell) opens(focused func() bool) {
	s.focused = focused
	s.active.Store(true)
	switch {
	case s.opts.Mobile:
		if s.unseen.Load() {
			s.sys.expectWindow() // it is about to show, unless the app was started without
		}
	case s.hidden.Load():
		s.unsure.Store(true) // once it shows
	default:
		if !s.opts.Remote { // the service knows that one attached
			s.sys.expectWindow()
		}
		s.unsure.Store(true)
		s.look(focusComes)
	}
	s.tellFront()
}

// look asks for the focus until the window has it, or was given left to.
func (s *Shell) look(left time.Duration) {
	s.later(focusLook, func() {
		if !s.unsure.Load() || s.hidden.Load() {
			return // an event said so
		}
		on := s.focused()
		if left -= focusLook; !on && left > 0 {
			s.look(left)
			return
		}
		if !s.unsure.CompareAndSwap(true, false) {
			return
		}
		s.setActive(on)
		if now := s.focused(); now != on { // an event came in between
			on = now
			s.setActive(on)
		}
		if on {
			s.cameToFront()
		}
	})
}

// inFront reports whether the user is at the window, and it can tell what there
// is: with the disclaimer in the way it cannot. Safe from any goroutine.
func (s *Shell) inFront() bool {
	if s.opts.Mobile { // no window events there
		return !s.hidden.Load() && !s.unseen.Load()
	}
	return s.active.Load() && !s.hidden.Load() && !s.unsure.Load() && !s.gated.Load()
}

// setActive is told whether the window has the focus.
func (s *Shell) setActive(on bool) {
	s.active.Store(on)
	s.notes.away.set(!on)
	s.tellFront()
}

// tellFront tells who shows the system notifications whether the window is in
// front, once that is known, and has what waited for it shown (drain). Each time,
// changed or not: a service that has just started does not know.
func (s *Shell) tellFront() {
	if s.toldFront() {
		s.Redraw()
	}
}

// toldFront is tellFront, but for what the window shows: it reports whether that
// came to the front.
func (s *Shell) toldFront() (came bool) {
	s.frontMu.Lock()
	defer s.frontMu.Unlock()
	if (s.unsure.Load() || s.unseen.Load()) && !s.hidden.Load() {
		return false
	}
	front := s.inFront()
	was := s.front.Swap(front)
	if !s.opts.Remote {
		s.sys.setFront(front)
	} else if b, ok := s.api.(interface{ SetFront(bool) }); ok {
		b.SetFront(front)
	}
	return front && !was
}

// cameToFront has the system asked how the permissions stand, which the user
// may have changed in its settings, and does what waited for one.
func (s *Shell) cameToFront() {
	s.onUI(s.env.ResumePermitted) // known already, when it changed in the background
	s.env.RecheckPermissions()
}

// SetBackground updates the shell and service background visibility state.
// Phone builds wire OS suspend/resume events here directly because phone
// windows do not emit desktop hide/minimize events.
func (s *Shell) SetBackground(hidden bool) { s.setBackground(hidden) }

// Shown is told each time the app comes to the screen, with Options.Headless:
// the first time after a start with nothing there is no resume.
func (s *Shell) Shown() {
	s.unseen.Store(false)
	s.setBackground(false)
}

// setBackground passes the window's visibility to a service that adapts
// to it (the real one does, the fake does not), and tells the pages that
// hold caches for drawing (a page's Hidden method) when it goes out of
// sight, so that they free them until the window shows again.
func (s *Shell) setBackground(hidden bool) {
	if hidden && s.env != nil {
		// No one is there to take a deletion back, and a phone may end the
		// app without a word.
		s.env.FlushUndo()
	}
	if hidden && s.env != nil && s.env.Look.Busy() {
		s.onUI(s.env.Look.Stop) // a phone's window does not say that it is hidden
	}
	if s.opts.Mobile {
		s.notes.away.set(hidden)
	}
	wasHidden := s.hidden.Swap(hidden)
	if b, ok := s.api.(interface{ SetBackground(bool) }); ok {
		b.SetBackground(hidden)
	}
	if s.focused != nil && !s.opts.Mobile {
		if hidden && !wasHidden {
			s.unsure.Store(true) // where it shows again, until an event says so
		} else if !hidden && wasHidden && s.unsure.Load() {
			s.look(focusComes)
		}
	}
	s.tellFront()
	if !hidden {
		if wasHidden {
			s.back.Store(true)
			if s.opts.Mobile && s.env != nil {
				s.env.CameToFront()
				s.onUI(s.env.ResumePermitted) // the service looks anew itself
			}
			s.Redraw()
		}
		return
	}
	s.rdMu.Lock()
	if s.rdTimer != nil {
		s.rdTimer.Stop()
		s.rdTimer = nil
	}
	s.rdMu.Unlock()
	s.pagesMu.RLock()
	for _, p := range s.pages {
		if h, ok := p.(interface{ Hidden() }); ok {
			h.Hidden()
		}
	}
	s.pagesMu.RUnlock()
	if s.env != nil && s.env.ProcIcons != nil {
		s.env.ProcIcons.Clear()
	}
}

// uiStateDelay is how long the UI state waits for more changes before
// it is saved.
const uiStateDelay = 500 * time.Millisecond

// undoWait is the longest quitting waits for the deletions being committed.
// A page's next job waits as long as they take. A variable for the tests.
var undoWait = 3 * time.Second

// CommitUndo commits the deletions still waiting, and an appearance just
// chosen, and waits for them, undoWait at most: for a quit that ends the
// service before the window closes. Not on the UI thread.
func (s *Shell) CommitUndo() { s.commit()() }

// commit begins to commit what CommitUndo tells; wait waits for it.
func (s *Shell) commit() (wait func()) {
	s.mu.Lock()
	if !s.isLeaving() {
		close(s.leaving) // what fails from here on is seen by nobody
	}
	s.mu.Unlock()
	s.env.FlushUndo()
	s.env.FlushLook()
	return func() {
		end := time.Now().Add(undoWait)
		s.env.WaitUndo(undoWait)
		s.env.WaitLook(time.Until(end))
		s.waitKept(keepWait)
	}
}

// isLeaving reports whether the window goes for good. The system does not say
// that it leaves the front then.
func (s *Shell) isLeaving() bool {
	select {
	case <-s.leaving:
		return true
	default:
		return false
	}
}

// Close unregisters the shell from the API, commits the deletions still
// waiting and saves what the pages still had to remember.
func (s *Shell) Close() {
	defer s.commit()()
	if s.off != nil {
		s.off()
	}
	if s.offKeys != nil {
		s.offKeys()
		s.offKeys = nil
	}
	if s.env.UIState != nil {
		s.env.UIState.Close()
	}
	s.rdMu.Lock()
	if s.rdTimer != nil {
		s.rdTimer.Stop()
		s.rdTimer = nil
	}
	s.rdMu.Unlock()
	if s.tray != nil {
		s.tray.destroy()
	}
}

// Redraw asks for a new frame; safe from any goroutine.
func (s *Shell) Redraw() {
	if s.invalidate != nil {
		s.invalidate()
	}
}

// Data frames come at most every redrawActive while the window is
// focused and every redrawIdle while it is not: the traffic, connection,
// log and status streams each tick about once a second, out of step, and
// each frame builds the whole page. The first change after a quiet spell
// draws at once; the rest of the window waits for the next slot.
const (
	redrawActive       = 250 * time.Millisecond
	redrawActiveMobile = 250 * time.Millisecond
	redrawIdle         = time.Second
)

// redrawData asks for a frame for a change of the service's data, rate
// limited; safe from any goroutine.
func (s *Shell) redrawData() {
	if s.invalidate == nil || s.hidden.Load() {
		return
	}
	gap := redrawActive
	if s.opts.Mobile {
		gap = redrawActiveMobile
	}
	if !s.active.Load() {
		gap = redrawIdle
	}
	s.rdMu.Lock()
	defer s.rdMu.Unlock()
	if s.rdTimer != nil {
		return // a frame is already coming
	}
	now := time.Now()
	if wait := gap - now.Sub(s.rdLast); wait > 0 {
		s.rdTimer = time.AfterFunc(wait, func() {
			s.rdMu.Lock()
			s.rdTimer = nil
			s.rdLast = time.Now()
			s.rdMu.Unlock()
			s.Redraw()
		})
		return
	}
	s.rdLast = now
	s.Redraw()
}

// onChange is called by the API from any goroutine.
func (s *Shell) onChange(t app.Topic) {
	switch t {
	case app.TopicStatus:
		s.sbCapDirty.Store(true)
	case app.TopicNotice:
		s.takeNotices()
	case app.TopicMessages:
		s.msgsDirty.Store(true)
		if !s.opts.Remote {
			s.sys.messagesChanged()
		}
	case app.TopicProcIcons:
		s.env.ProcIcons.Changed()
	case app.TopicPerms:
		s.sys.permissionChanged()
		if s.agents.any.Load() { // their time stands still as the system asks for one
			s.listAsks()
		}
		s.onUI(s.env.ResumePermitted)
	case app.TopicCapture:
		s.sbCapDirty.Store(true)
		if s.win != nil { // docs/capture.md §7.2: 窗口标题加「· 解密中」
			title := "Lanflow"
			if s.api.CaptureStatus().Enabled {
				title += " · " + i18n.T("解密中")
			}
			s.post(func() {
				if s.win != nil {
					s.win.SetTitle(title)
				}
			})
		}
	case app.TopicSettings:
		s.sbSetDirty.Store(true)
		s.sbCapDirty.Store(true)
		set := s.api.Settings()
		if lang := i18n.Normalize(set.Language); lang != i18n.Lang() {
			// The service sets the language itself; a backend that does
			// not (the fake) is followed here. Pages say the new language
			// on the next frame, the tray rebuilds below.
			i18n.SetLang(lang)
		}
		if s.appearance != nil {
			s.onUI(func() { s.followLook(false) })
		}
		if s.win != nil { // mygo's locale needs the running app; tests have none
			language := set.Language
			title := "Lanflow"
			s.onUI(func() {
				ApplyLanguage(language)
				if s.win != nil {
					s.win.SetTitle(title)
				}
			})
		}
		if s.win != nil && !s.opts.Remote {
			openAtLogin, shortcut := set.OpenAtLogin, set.GlobalShortcut
			s.onUI(func() {
				ApplyOpenAtLogin(openAtLogin)
				// Settings changed behind the settings page (an import, another
				// window): follow the stored shortcut.
				if shortcut != s.keys.get(model.ShortcutSystemProxy) {
					if err := s.RegisterGlobalShortcut(); err != nil {
						log.Printf("lanflow: global shortcut: %v", err)
					}
				}
			})
		}
	}
	if s.tray != nil {
		s.tray.changed(t)
	}
	if s.wants(t) {
		s.redrawData()
	}
}

// shows is env.Env.Shows.
func (s *Shell) shows(p env.Page) bool {
	shown, _ := s.shown.Load().(env.Page)
	page, section, in := strings.Cut(string(p), "#")
	if shown != env.Page(page) || !in {
		return shown == env.Page(page)
	}
	set, ok := s.pageIfCreated(env.Settings).(*settings.Page)
	return ok && set.Shown() == section
}

// wants reports whether a change of t rebuilds the page shown: the
// shell's own topics always do, the rest only when the page reads them.
func (s *Shell) wants(t app.Topic) bool {
	page, _ := s.shown.Load().(env.Page)
	s.pagesMu.RLock()
	set, ok := s.topics[page]
	pv := s.pages[page]
	s.pagesMu.RUnlock()
	if !ok || slices.Contains(s.baseTopics(), t) {
		return true
	}
	if !set[t] {
		return false
	}
	if g, ok := pv.(topicGate); ok {
		return g.Wants(t)
	}
	return true
}

// topicGate lets a page drop, for now, a topic it lists (the 抓包 page
// while recording is paused). Wants is called from any goroutine.
type topicGate interface{ Wants(app.Topic) bool }

// post runs fn on the UI thread before the next build and redraws.
func (s *Shell) post(fn func()) {
	s.mu.Lock()
	s.pending = append(s.pending, fn)
	s.mu.Unlock()
	s.Redraw()
}

// toast queues the notification n, shown on the next build (from any
// goroutine).
func (s *Shell) toast(t env.Note) {
	q := queuedNote{Note: t}
	if t.Level == env.Attention && (s.isLeaving() || !s.inFront()) {
		q.kept = s.keepFailure(t)
	}
	s.mu.Lock()
	s.toasts = append(s.toasts, q)
	s.mu.Unlock()
	s.Redraw()
}

// queuedNote is a note of the window's own; kept is what 消息 has of it, nil for
// nothing: its card goes as that opens.
type queuedNote struct {
	env.Note
	kept *app.Notice
}

// keepWait is the longest quitting waits for the failures it still has to keep.
const keepWait = 500 * time.Millisecond

// keepFailure puts n in 消息: what the user started here failed once they had
// left, and its card may go before they read it. Not when the window says a
// moment later that it is in front: the user has just answered the system's
// prompt, which had the focus.
func (s *Shell) keepFailure(n env.Note) *app.Notice {
	kept := app.NewNotice(app.EvActionFailed, n.Title, n.Detail)
	kept.Raw, kept.At = n.Raw, time.Now()
	s.mu.Lock()
	s.keeping++
	s.mu.Unlock()
	s.goDo(func() {
		defer func() {
			s.mu.Lock()
			s.keeping--
			s.mu.Unlock()
		}()
		if !s.opts.Sync {
			select {
			case <-s.leaving:
			case <-time.After(focusLag):
			}
		}
		if !s.isLeaving() && s.inFront() {
			return
		}
		if err := s.api.KeepMessage(kept); err != nil {
			log.Printf("lanflow: keep the message of a failure: %v", err)
		}
	})
	return &kept
}

// waitKept waits for keepFailure, most at most.
func (s *Shell) waitKept(most time.Duration) {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		n := s.keeping
		s.mu.Unlock()
		if n == 0 {
			return
		}
	}
}

// run is Env.Run: the job off the UI thread, its outcome as a toast.
func (s *Shell) run(job func() error, okMsg string) {
	do := func() {
		err := job()
		switch {
		case app.Told(err): // by a notice
		case errors.Is(err, app.ErrAuthCanceled), errors.Is(err, app.ErrDelayTestsCancelled): // the user knows
		case env.AsksFirst(err) && s.env.InFront(): // not from the tray, over no window
			s.env.OnUI(func() { s.env.AskAgain(err, job, okMsg) })
		case errors.Is(err, app.ErrLocalNetwork): // with the way to the system settings
			s.env.ToastError(err)
		case err != nil:
			s.errorToast(err.Error(), "")
		case okMsg != "":
			s.toast(env.Note{Title: okMsg})
		}
		s.Redraw()
	}
	if s.opts.Sync {
		do() // the commits are done, or this is one of them
		return
	}
	go func() {
		s.env.WaitUndo(0)
		do()
	}()
}

// goDo is Env.Go: fn off the UI thread, or at once with Sync.
func (s *Shell) goDo(fn func()) {
	if s.opts.Sync {
		fn()
		return
	}
	go fn()
}

// runThen is Env.RunThen: the job off the UI thread, done on it (post).
// Sync runs both on the calling thread, which in tests is the UI thread.
func (s *Shell) runThen(job func() error, done func(err error)) {
	finish := func(err error) {
		if done != nil {
			done(err)
		}
	}
	if s.opts.Sync {
		var err error
		if job != nil {
			err = job()
		}
		finish(err)
		s.Redraw()
		return
	}
	if job == nil {
		s.onUI(func() { finish(nil) })
		return
	}
	go func() {
		s.env.WaitUndo(0)
		err := job()
		s.onUI(func() { finish(err) })
	}()
}

// onUI runs fn on the UI thread and redraws; safe from any goroutine.
// With a window it is Window.Update, which runs fn on the main thread
// even while the window is hidden and no frame is built (a queued
// settings save must not wait for the window to show); before Attach
// (tests) it is post, run by the next build.
func (s *Shell) onUI(fn func()) {
	if s.win != nil {
		s.win.Update(fn)
		return
	}
	s.post(fn)
}

func (s *Shell) navigate(p env.Page, arg string) {
	if !validPage(p) {
		return
	}
	if p != s.page {
		// The page left frees what it keeps for drawing (Hidden).
		s.pagesMu.RLock()
		cur := s.pages[s.page]
		s.pagesMu.RUnlock()
		if h, ok := cur.(interface{ Hidden() }); ok {
			h.Hidden()
		}
	}
	_ = s.getPage(p)
	s.page = p
	s.shown.Store(p)
	if env.PhoneUI && s.opts.Mobile { // on a tablet too: it may turn into a phone
		s.phoneNavigate(p)
	}
	if arg != "" {
		s.args[p] = arg
	}
	s.Redraw()
}

func (s *Shell) takeArg(p env.Page) string {
	a := s.args[p]
	delete(s.args, p)
	return a
}

// SetCloseWindow gives the shell the way to close the window (Remote:
// the window shortcut closes it, which ends the window's process).
func (s *Shell) SetCloseWindow(fn func()) { s.closeWindow = fn }

// ShowWindow shows and focuses the main window.
func (s *Shell) ShowWindow() {
	if s.win == nil {
		return
	}
	s.win.Restore()
	s.win.Show()
	s.win.Focus()
}

// NeedsQuitConfirm reports whether quitting should ask first: the system
// proxy is still on (docs/design.md §6.4).
func (s *Shell) NeedsQuitConfirm() bool {
	return s.api.Status().SystemProxy
}

// takeNotices takes the notices of the service, for the window and for the
// system, in their order however many call it at once: a withdrawal has to
// come after what it withdraws.
func (s *Shell) takeNotices() {
	s.noticeMu.Lock()
	defer s.noticeMu.Unlock()
	ns := s.api.TakeNotices()
	s.mu.Lock()
	if len(ns) > 0 {
		s.notices = app.StandingNotices(append(s.notices, ns...))
	}
	for _, n := range ns {
		if n.Resolved {
			s.overNotices = append(s.overNotices, n)
		}
	}
	s.mu.Unlock()
	if s.opts.Remote {
		if slices.ContainsFunc(ns, func(n app.Notice) bool { return n.Event == app.EvAgentAsks }) {
			s.listAsks()
		}
		return // the service process tells the system itself
	}
	for _, n := range ns {
		s.sys.tell(n) // which does not wait for the system
	}
}

// followLook gives the app the appearance stored, unless the user chose
// another that is still to be stored: until then the settings tell the old
// one. Once it is, or could not be, they count, as another window may have
// changed them meanwhile. Where they cannot be read, the window stays as it
// is, but after a choice (chosen), which goes back to the one before.
func (s *Shell) followLook(chosen bool) {
	if s.appearance == nil || s.env.LookUnsaved() {
		return
	}
	if a, read := s.env.StoredLook(); read || chosen && a != "" {
		s.appearance(a)
	}
}

// phoneBars are the system's bars on a phone. They follow ApplyAppearance, but
// while a change of the look spreads (LookChange.Bars) the picture under them.
var phoneBars struct {
	sync.Mutex
	held  bool
	style mygo.BarStyle // ApplyAppearance's; empty follows the appearance
}

// holdBars is LookChange.Bars.
func (s *Shell) holdBars(l *env.Look) {
	if !s.opts.Mobile || s.win == nil {
		return
	}
	phoneBars.Lock()
	phoneBars.held = l != nil
	style := phoneBars.style
	phoneBars.Unlock()
	switch {
	case l == nil:
		if style == "" {
			style = mygo.BarStyleAuto
		}
	case l.Dark:
		style = mygo.BarStyleLight
	default:
		style = mygo.BarStyleDark
	}
	mygo.SystemBars.SetStyle(style)
}

// ApplyAppearance applies the appearance setting ("system", "light", "dark").
func ApplyAppearance(appearance string) {
	var barStyle mygo.BarStyle
	switch appearance {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
		barStyle = mygo.BarStyleDark
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
		barStyle = mygo.BarStyleLight
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
		barStyle = mygo.BarStyleAuto
	}
	if runtime.GOOS == "android" {
		phoneBars.Lock()
		phoneBars.style = barStyle
		held := phoneBars.held
		phoneBars.Unlock()
		if !held {
			mygo.SystemBars.SetStyle(barStyle)
		}
	}
	keepAppearance(appearance)
}

// ApplyLanguage makes MyGo's own strings (its controls, menus and dialogs)
// follow the language setting, at once and for the next launches; the
// app's own texts follow i18n.Lang.
func ApplyLanguage(lang string) {
	if tag := i18n.Tag(lang); mygo.App.Locale() != tag {
		mygo.App.SetLocale(tag)
	}
}

// ApplyOpenAtLogin registers or removes the login item when it differs
// from the system's current state (macOS login item / Windows Run entry).
func ApplyOpenAtLogin(open bool) {
	if mygo.App.OpenAtLogin() == open {
		return
	}
	if err := mygo.App.SetOpenAtLogin(open); err != nil {
		log.Printf("lanflow: open at login: %v", err)
	}
}

// ---- the view ----

// setForm lays the window out as form, with its navigation as nav says. The
// pages, their state and the dialogs open stay as they are.
func (s *Shell) setForm(form env.Form, nav env.Nav) {
	if s.env.Kit != nil && form == s.form && nav == s.nav {
		return
	}
	s.form, s.nav = form, nav
	s.env.SetForm(form)
	s.env.Kit = newKit(s.env.Phone)
	s.phoneForm.Store(s.env.Phone)
	// A phone's 活动 › 地图 shows 概览's map over the page behind it.
	s.shown.Store(s.page)
	s.moveMessages()
}

// View draws the whole window, laid out for its size now: a tablet turned,
// a split view narrowed or a phone unfolded changes the layout, not what is
// shown.
func (s *Shell) View(c *ui.Context) {
	w, h := c.Size()
	s.setForm(env.FormFor(s.opts.Mobile, w, h))
	env.ApplyThemeAs(c, s.form, s.env.Look.Frame(c))
	c.SetMenuPresentation(ui.PopoverMenus)
	if s.gate.due {
		s.disclaimerView(c)
		return
	}
	if env.PhoneUI && s.env.Phone {
		s.phoneView(c)
		return
	}
	k := env.Tokens(c)
	s.drain(c)
	st := s.api.Status()
	root := ui.Row(c).Fill().AlignItems(ui.Stretch).Background(k.Bg)
	root.Children(func() {
		s.sideNav(c, st)
		content := ui.Column
		if s.opts.Mobile {
			// Keyed as the phone's page is (phoneView): a page keeps its
			// scroll positions and focus as the layout changes.
			content = func(c *ui.Context) ui.Element { return ui.Column(c.Key("phone:" + string(s.page))) }
		}
		// The clip reaches the window's edge, not what a tablet's system draws
		// over it: MyGo has what scrolls run on under that.
		_, _, bottom, _ := c.SafeArea()
		content(c).Grow(1).Background(k.Bg).Clip().Margin(0, 0, -bottom, 0).Padding(0, 0, bottom, 0).Children(func() {
			if p := s.getPage(s.page); p != nil {
				p.View(c)
			}
		})
	})
	if files := root.DroppedFiles(); len(files) > 0 {
		s.importFiles(files)
	}
	if root.FileDragOver() {
		s.dropOverlay(c)
	}
	s.shortcuts(c)
	s.dialogs(c, st)
	s.paletteDialog(c)
	s.leaveDialog(c)
	s.consentDialog(c)
	// Android's back, as on a phone (phoneView): on 概览 it is left to the
	// system, which leaves the app.
	if env.BackShortcut(c, s.opts.Mobile && s.tabletCanBack()) {
		s.tabletBack()
	}
	s.toastView(c)
}

// tabletCanBack reports whether tabletBack can go back inside the app.
func (s *Shell) tabletCanBack() bool {
	if s.page == env.Conns || s.page == env.Aggregate {
		if st, ok := s.pageIfCreated(s.page).(env.PhoneStack); ok {
			if _, _, open := st.PhoneSub(); open {
				return true
			}
		}
	}
	return s.page != env.Overview
}

// tabletBack goes back one step on a tablet: from what the page opened over
// its list, then to 概览.
func (s *Shell) tabletBack() {
	switch s.page {
	case env.Conns, env.Aggregate:
		// A connection's detail and the editor show on a tablet as well; what
		// other pages push shows on a phone only.
		if st, ok := s.getPage(s.page).(env.PhoneStack); ok {
			if _, _, open := st.PhoneSub(); open {
				st.PhonePop()
				s.Redraw()
				return
			}
		}
	}
	s.navigate(env.Overview, "")
}

// drain runs what other goroutines queued: pending functions, toasts and
// notices.
//
// While the window is not in front its notices wait: what needs the user is told
// by the system (delivery), and as the user comes back it is one card, not all
// that came meanwhile.
func (s *Shell) drain(c *ui.Context) {
	s.runPending()
	front := s.inFront()
	if s.win == nil && !s.opts.Mobile { // tests, without the window's events
		front = c.WindowActive() && !s.hidden.Load() && !s.unsure.Load()
	}
	var notices []app.Notice
	s.mu.Lock()
	toasts, over := s.toasts, s.overNotices
	s.toasts, s.overNotices = nil, nil
	if front {
		notices, s.notices = s.notices, nil
	}
	s.mu.Unlock()
	for _, n := range over {
		s.notes.withdraw(n)
	}
	if front && (s.back.Swap(false) || !s.wasFront) {
		s.openWith(c, notices, !s.began)
		s.began, notices = true, nil
	}
	s.wasFront = front
	for _, n := range notices {
		s.handleNotice(c, n)
	}
	s.askCards(c)
	s.serviceAway(c)
	for _, tr := range toasts {
		s.showNote(c, tr.Note, tr.kept)
	}
	if !s.recoveryHit {
		s.recoveryHit = true
		// iOS and Android have no system proxy to recover (docs/phone-ui.md).
		if !s.opts.Mobile && s.api.Status().PendingRecovery {
			s.recovery = true
		}
	}
}

// openWith shows what the user finds as the window comes to the front, of the
// notices that came while it was not: one card at most (missedNotice), what is
// in no list to be found later, what still goes on, and the question about the
// system proxy.
func (s *Shell) openWith(c *ui.Context, missed []app.Notice, first bool) {
	for _, n := range missed {
		if n.Record == app.RecordNone || n.Event == app.EvRecovery && s.api.Status().PendingRecovery {
			s.handleNotice(c, n)
		}
	}
	if n, ok := s.missedNotice(missed, first); ok {
		s.handleNotice(c, n)
	}
}

// runPending runs the functions queued by post.
func (s *Shell) runPending() {
	s.mu.Lock()
	pending := s.pending
	s.pending = nil
	s.mu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

// showNote shows n, which tells notice unless that is nil.
func (s *Shell) showNote(c *ui.Context, n env.Note, notice *app.Notice) {
	if env.PhoneUI && s.env.Phone && n.Unasked && n.Level == env.News && c.FocusTakesText() {
		return // not over what is being typed; the messages keep it
	}
	s.notes.add(n, notice)
}

// handleNotice shows a notice of the service while the window is in front: not
// where the page shown says it, nor one that is only kept. While 消息 is open,
// what is kept there shows there alone.
func (s *Shell) handleNotice(c *ui.Context, n app.Notice) {
	switch {
	case n.Resolved:
	case n.Event == app.EvAgentAsks: // askCards
	case n.Event == app.EvRecovery:
		s.recovery = !s.opts.Mobile
	case n.Form == app.FormNone || n.Form == app.FormBadge:
	case n.Form == app.FormCard && s.saidHere(n):
	case s.messagesShown() && cardListed(n):
	case n.Form == app.FormDialog: // content that did not work, which the user just asked for
		s.invalid, s.invalidOpen = &n, true
	default:
		s.showNote(c, s.noticeNote(n), &n)
	}
}

// saidHere reports whether the page shown says the same as n. The connection
// card of the overview has the reason why the VPN went down only when it is
// left in an error: not when Lanflow finds it down as it opens, say.
func (s *Shell) saidHere(n app.Notice) bool {
	if !n.SaidOn(s.noticePlace()) {
		return false
	}
	return n.Event != app.EvVPNDown || env.ConnStateOf(s.env.API.Status(), s.env.Mobile) == env.ConnError
}

// noticeText is all there is to read about n behind 「查看详情」.
func noticeText(n app.Notice) string {
	switch {
	case n.Raw == "" || n.Raw == n.Detail:
		return n.Detail
	case n.Detail == "":
		return n.Raw
	}
	return n.Detail + "\n" + n.Raw
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}
