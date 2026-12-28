// Package env is the contract between the window shell (package view) and
// the page packages (view/overview, view/proxies, …).
//
// The exported API of this package is a stable contract between pages.
//
// Every page package exports:
//
//	type Page struct{ ... }            // page-local UI state (filters, selections)
//	func New(e *env.Env) *Page
//	func (p *Page) View(c *ui.Context) // draws the whole content area incl. header
//
// Pages read state from e.API on every build (reads are cheap snapshots)
// and run actions with e.Run (never call API actions on the UI thread).
// A page's own state is read and written on the UI thread only: a job
// that has a result for it runs through e.Then, whose done function
// writes the state there (the job itself must not).
package env

import (
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/procicon"
)

// Page identifies a sidebar destination.
type Page string

const (
	Overview Page = "overview"
	Proxies  Page = "proxies"
	Subs     Page = "subs"
	Conns    Page = "conns"
	Logs     Page = "logs"
	Rules    Page = "rules"
	Net      Page = "net"
	Stats    Page = "stats"
	Probe    Page = "probe"
	Capture  Page = "capture" // 抓包 (docs/capture.md §7.2)
	// Aggregate lists the aggregate subscriptions and edits them
	// (docs/aggregate.md); its arg is "new" or a subscription ID.
	Aggregate Page = "aggregate"
	Settings  Page = "settings"
	// SettingsTUN is a section of 设置, for Shows alone.
	SettingsTUN Page = Settings + "#tun"
)

// Order is the sidebar order (⌘1…⌘9 map to the first nine).
var Order = []Page{Overview, Proxies, Subs, Conns, Logs, Rules, Net, Stats, Probe, Capture, Aggregate, Settings}

// ImportURLPrefix starts the Subs navigation arg that opens the
// import-from-link dialog with a link prefilled (a lanflow:// or clash://
// deep link, docs/design.md §6.1 / §9): ImportURLPrefix + url, optionally
// followed by "\n" + name. The plain arg "import-url" opens it empty.
const ImportURLPrefix = "import-url:"

// The Subs args of 概览's first-run screen: the import-from-link dialog, which
// goes back to 概览 with the subscription in, and also when it is closed
// without one; 概览 then gets the same arg and focuses the button that opened
// it. ImportNoLink says in it that the clipboard, read already, has no link.
const (
	ImportFirst  = "import-first"
	ImportNoLink = "import-no-link"
)

// OpenGuide is the Overview arg that shows the guide for new users again.
const OpenGuide = "guide"

// ImportURLArg builds the Subs arg for ParseImportURL.
func ImportURLArg(url, name string) string {
	if name != "" {
		return ImportURLPrefix + url + "\n" + name
	}
	return ImportURLPrefix + url
}

// ParseImportURL reads an import arg: ok is true for both the plain
// "import-url" (empty url) and the prefixed form.
func ParseImportURL(arg string) (url, name string, ok bool) {
	if arg == "import-url" {
		return "", "", true
	}
	if !strings.HasPrefix(arg, ImportURLPrefix) {
		return "", "", false
	}
	url, name, _ = strings.Cut(arg[len(ImportURLPrefix):], "\n")
	return url, name, true
}

// Title returns the page's localized title.
func Title(p Page) string {
	switch p {
	case Overview:
		return i18n.T("概览")
	case Proxies:
		return i18n.T("代理")
	case Subs:
		return i18n.T("订阅")
	case Conns:
		return i18n.T("连接")
	case Logs:
		return i18n.T("日志")
	case Rules:
		return i18n.T("规则|页")
	case Net:
		return i18n.T("网络")
	case Stats:
		return i18n.T("统计")
	case Probe:
		return i18n.T("检测")
	case Capture:
		return i18n.T("抓包")
	case Aggregate:
		return i18n.T("聚合订阅|页")
	case Settings:
		return i18n.T("设置")
	}
	return ""
}

// I18nColumns returns cols with their titles translated (i18n.T), for a
// table whose column list is a package-level table of Chinese titles.
func I18nColumns(cols []ui.TableColumn) []ui.TableColumn {
	out := make([]ui.TableColumn, len(cols))
	for i, col := range cols {
		col.Title = i18n.T(col.Title)
		out[i] = col
	}
	return out
}

// Env is shared by all pages of one window.
type Env struct {
	API       app.API
	ProcIcons *procicon.Cache // shared application icon cache across conns/stats/capture

	// Navigate switches the sidebar page; arg is an optional page-specific
	// target (e.g. a group name for Proxies, a settings tab for Settings).
	Navigate func(p Page, arg string)
	// Arg returns and clears the pending navigation arg for p.
	Arg func(p Page) string

	// Notify shows a transient notification (docs/notifications.md): its
	// Level decides how long it shows and how it looks, the shell where.
	// Safe from any goroutine. Nil in Env values built before the shell
	// existed.
	Notify func(n Note)

	// Toast is Notify for the common cases: Done, or Attention with
	// 「查看详情」 opening the full text when isError.
	Toast func(msg string, isError bool)

	// ToastDetail is Toast with a separate detail: the toast shows msg and
	// 「查看详情」 opens a dialog with detail (the full error, a command's
	// output…). Nil in Env values built before the shell existed.
	ToastDetail func(msg, detail string, isError bool)

	// Run runs job off the UI thread; on error it toasts the error text,
	// on success it toasts okMsg (if non-empty); it always redraws. A job
	// that lacks the key of the stored links and passwords (AsksFirst) runs
	// again once the user has said yes.
	Run func(job func() error, okMsg string)

	// RunThen runs job off the UI thread and then done, with job's error,
	// on the UI thread before the next build; it redraws. Nothing is
	// toasted: done says what the outcome means. It is how a page changes
	// its own state after background work: job only computes (into
	// variables done reads), done writes the fields the view reads, so the
	// view needs no lock. A nil job just queues done for the UI thread,
	// from any goroutine. Nil in Env values without a shell (tests): use
	// the Then method, which then runs both at once.
	RunThen func(job func() error, done func(err error))

	// Go runs fn off the UI thread; nil in Env values without a shell
	// (tests), where it runs at once.
	Go func(fn func())

	// Confirm shows a modal confirmation; onOK runs on the UI thread.
	Confirm func(title, body, okLabel string, danger bool, onOK func())
	// Shows reports whether p, a page or a section of 设置 (SettingsTUN), is what
	// the user is on; nil: it is. Safe from any goroutine.
	Shows func(p Page) bool
	// AskKeychain, where the keychain cannot be asked about, does so elsewhere
	// for TUN, which is to be turned on, or off: that is called off here
	// (PermissionWork.AskKeychain). nil asks as for any permission.
	AskKeychain func(on bool)
	// ConfirmOnce is Confirm for a question that is asked once however often
	// it comes up while it waits, told by key; nil uses Confirm.
	ConfirmOnce func(key, title, body, okLabel string, onOK func())
	// AskDiscard shows DiscardAlert; pages call ConfirmDiscard.
	AskDiscard func(title, body string, onDiscard func())
	// AskNamed shows a confirmation with AlertOptions.Name; pages call
	// ConfirmNamed.
	AskNamed func(title, name, body, okLabel string, onOK func())

	// InFront reports whether the user has the window in front, for what may
	// only be done then (ResumePermitted); nil: they have.
	InFront func() bool

	// Redraw requests a new frame (safe from any goroutine).
	Redraw func()

	// RedrawData requests a frame as Redraw does, but rate limited the
	// way the shell limits frames for service data: for progress that
	// ticks many times a second. Nil without a shell; use the Progress
	// method.
	RedrawData func()

	// Mac is true on macOS (labels: 访达/菜单栏 vs 资源管理器/通知区域, ⌘ vs Ctrl).
	Mac bool
	// Windows is true on Windows (administrator launch & Task Scheduler autostart).
	Windows bool
	// Linux is true on Linux desktops (file manager, keyring and Wi-Fi
	// wording; no tray accelerators).
	Linux bool
	// Phone, Mobile and Touch say what the window is (SetForm): all false
	// on a desktop, Mobile and Touch on a tablet, all three on a phone.
	// On iOS and Android the shell sets them again whenever the window's
	// size asks for another layout (FormFor), so a page reads them as it
	// draws, on the UI thread, and keeps nothing made from Phone.
	//
	// Phone is the narrow layout: one column under the shell's top bar,
	// above its bar of tabs (docs/phone-ui.md). Look at it for layout only.
	Phone bool
	// Mobile is iOS and Android: the system VPN in place of the system
	// proxy and TUN, and no tray, global shortcuts, login item, helper or
	// core versions. What a page offers or leaves out follows it.
	Mobile bool
	// Touch makes controls a finger's size (TouchSize).
	Touch bool
	// PhoneScroll returns the scroll state of page p's main scroll
	// container on a phone, which the shell reads to swap the large title
	// for the small one (Env.Scroll); nil on a desktop.
	PhoneScroll func(p Page) *ui.ScrollState

	// SetGlobalShortcut makes acc (a MyGo accelerator, "" = none) the
	// system-wide shortcut that toggles the system proxy, replacing the
	// one registered. It returns a user-facing error, and keeps the
	// previous shortcut, when the system refuses the keys (held by
	// another app). Nil in Env values without a shell (tests): the
	// settings page then accepts any shortcut.
	SetGlobalShortcut func(acc string) error

	// SaveDialog and SaveCopy are the system's dialogs of Export, OpenDialog
	// that of Open, and ShowFile what ShowSaved calls; nil is MyGo's own,
	// tests set theirs.
	SaveDialog func(mygo.SaveDialogOptions) (string, error)
	SaveCopy   func(path, name string) (string, error)
	OpenDialog func(mygo.OpenDialogOptions) ([]string, error)
	ShowFile   func(path string)

	// OpenFeedback opens the 反馈问题 dialog (internal/view/feedback.go);
	// nil in Env values without a shell (tests).
	OpenFeedback func()

	// SetLogo has the app and the system show a look of the app's icon
	// (applogo.Looks); nil in Env values without a shell (tests).
	SetLogo func(id string)

	// Look changes the window between light and dark (ChangeLook); nil in
	// Env values without a shell (tests).
	Look *LookChange

	// Kit draws shared components so all pages look alike.
	Kit Kit

	// UIState saves the remembered presentation state through one
	// debounced writer (SaveUIState); nil in Env values without a shell
	// (tests), which then save at once.
	UIState *UIStateSaver

	// panes holds each PaneSize key's last loaded or saved size.
	panes map[string]float32

	undo        undos       // undo.go
	looks       lookStore   // lookstore.go
	shared      shared      // tempfile.go
	permissions permissions // permission.go
	notifyAsked *notifyAsk  // notify_switches.go; nil for none
	notifyOver  bool        // nobody is asked about them any more
	// fronts counts CameToFront (Fronts).
	fronts atomic.Uint32
}

// Then is RunThen: job off the UI thread, then done(err) on the UI
// thread. In an Env without RunThen (tests without a shell) both run at
// once on the calling goroutine.
func (e *Env) Then(job func() error, done func(err error)) {
	if e.RunThen != nil {
		e.RunThen(job, done)
		return
	}
	var err error
	if job != nil {
		err = job()
	}
	if done != nil {
		done(err)
	}
	if e.Redraw != nil {
		e.Redraw()
	}
}

// OnUI runs fn on the UI thread before the next build; safe from any
// goroutine (a job reporting progress, a system dialog's goroutine).
func (e *Env) OnUI(fn func()) { e.Then(nil, func(error) { fn() }) }

// Progress requests a rate-limited frame (RedrawData), or a plain one in
// an Env without it; safe from any goroutine.
func (e *Env) Progress() {
	switch {
	case e.RedrawData != nil:
		e.RedrawData()
	case e.Redraw != nil:
		e.Redraw()
	}
}

// Kit draws the shared, native-looking building blocks (see docs/design.md §3).
// The shell provides the real implementation; Basic() is a plain fallback
// used by tests.
type Kit interface {
	// Header draws a page's title row: the title (TextTitle), the muted
	// subtitle after it, if any, and tools, laid out by HeaderTools, at the end.
	Header(c *ui.Context, title, subtitle string, tools func())
	// Section draws a group's heading (TextSection), with a muted note after
	// it, if any, and body in a Card, its rows separated by hairlines. Without
	// both it is the card alone.
	Section(c *ui.Context, title, note string, body func())
	// Row draws one settings-style row: label (TextBodyStrong), with desc
	// muted below it (TextCaption), on the left, control on the right; on a
	// phone, and with enlarged text, a wide control goes under the label.
	Row(c *ui.Context, label, desc string, control func())
	// Empty draws a centered empty state: the icon of that name, the title
	// (TextSection), the description and the actions.
	Empty(c *ui.Context, icon, title, desc string, actions func())
	// Banner draws an inline message bar; kind is "info", "warn" or "error".
	Banner(c *ui.Context, kind, msg string, actions func())
	// Tag draws a small pill (TextMini); kind is "accent", "gray", "green", "orange", "red".
	Tag(c *ui.Context, text, kind string)
	// Delay draws a latency label (TextCaption): green ≤300, orange ≤800, red
	// above and "超时" for -1, "—" for 0. While testing, the old value
	// breathes, or a spinner turns where there is none.
	Delay(c *ui.Context, ms int, testing bool)
	// Mark draws how a check came out, by shape and color: a thin check
	// ("green"), a filled disc with an exclamation mark ("orange") or a cross
	// ("red"), an empty ring for what is not known ("gray"), a spinner while it
	// is awaited (""). What needs attention stands out over what is fine.
	Mark(c *ui.Context, kind string)
	// Icon draws a monochrome line icon by name (overview, proxies, subs,
	// conns, logs, rules, net, settings, search, more, plus, refresh, bolt,
	// pause, play, copy, close, down, warn, check, doc, power, link).
	Icon(c *ui.Context, name string, size float32)
}

// MarkSize is the width and height of a Kit.Mark.
const MarkSize = 16

// basic is a minimal Kit used until the shell provides the real one.
type basic struct{}

// Basic returns a minimal Kit.
func Basic() Kit { return basic{} }

func (basic) Header(c *ui.Context, title, subtitle string, tools func()) {
	ui.Row(c).Gap(8).Padding(12).Children(func() {
		Text(c, TextTitle, title)
		if subtitle != "" {
			ui.Text(c, subtitle).TextColor(Tokens(c).Muted)
		}
		ui.Spacer(c)
		if tools != nil {
			tools()
		}
	})
}
func (basic) Section(c *ui.Context, title, note string, body func()) {
	ui.Column(c).Gap(6).Children(func() {
		Text(c, TextSection, title)
		if body != nil {
			body()
		}
	})
}
func (basic) Row(c *ui.Context, label, desc string, control func()) {
	ui.Row(c).Gap(10).Children(func() {
		ui.Text(c, label)
		ui.Spacer(c)
		if control != nil {
			control()
		}
	})
}
func (basic) Empty(c *ui.Context, icon, title, desc string, actions func()) {
	ui.Column(c).Fill().Center().Gap(8).Children(func() {
		Text(c, TextSection, title)
		ui.Text(c, desc).TextColor(Tokens(c).Muted)
		if actions != nil {
			ui.Row(c).Gap(8).Children(actions)
		}
	})
}
func (basic) Banner(c *ui.Context, kind, msg string, actions func()) {
	ui.Row(c).Gap(8).Children(func() {
		ui.Text(c, msg)
		if actions != nil {
			actions()
		}
	})
}
func (basic) Tag(c *ui.Context, text, kind string)          { ui.Badge(c, text) }
func (basic) Delay(c *ui.Context, ms int, testing bool)     { ui.Text(c, FmtDelay(ms, testing)) }
func (basic) Mark(c *ui.Context, kind string)               { ui.Box(c).Size(MarkSize, MarkSize).Shrink(0) }
func (basic) Icon(c *ui.Context, name string, size float32) {}

// CoreDownloadText describes a core download in progress, e.g.
// "正在下载 Mihomo v1.19.33… 12.3 MB / 20.1 MB（61%）"; "" when idle.
func CoreDownloadText(dl model.CoreDownload) string {
	if !dl.Active {
		return ""
	}
	switch dl.Phase {
	case "下载":
		s := i18n.Tf("正在下载 Mihomo %s…", dl.Version)
		switch {
		case dl.Total > 0:
			s += i18n.Tf(" %s / %s（%d%%）", FmtBytes(dl.Bytes), FmtBytes(dl.Total), dl.Bytes*100/dl.Total)
		case dl.Bytes > 0:
			s += " " + FmtBytes(dl.Bytes)
		}
		return s
	case "校验":
		return i18n.Tf("正在校验 Mihomo %s…", dl.Version)
	case "安装":
		return i18n.Tf("正在安装 Mihomo %s…", dl.Version)
	case "启动":
		return i18n.T("正在启动新内核…")
	}
	return i18n.Tf("正在处理 Mihomo %s…", dl.Version)
}

// RuleTypeLabel is the way a rule type is shown: model.RuleTypeLabel.
func RuleTypeLabel(rule string) string { return model.RuleTypeLabel(rule) }
