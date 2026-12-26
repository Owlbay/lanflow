package subs

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// Import phases.
const (
	phaseIdle = iota
	phaseLoading
	phaseError
)

// importDialog is the state of 从链接导入 (docs/design.md §6.1).
type importDialog struct {
	open     bool
	url      string
	name     string
	use      bool
	first    bool   // there is no subscription yet: this one is used
	from     string // the arg 概览 opened it with, which shows again as it closes; "" when opened here
	advanced bool
	ua       string
	viaProxy bool
	opened   importForm // what it opened with
	phase    int
	err      string // what is wrong with the link
	fail     string // why the last import failed
	lan      bool   // fail is of the local network, with a way to the system settings
	// session numbers the import this dialog started (Page.impSeq), so
	// the result of an import started by an earlier dialog is not taken
	// for this one's.
	session int
}

// importForm is what the user fills in.
type importForm struct {
	url, name, ua string
	use, viaProxy bool
}

func (d *importDialog) form() importForm {
	return importForm{d.url, d.name, d.ua, d.use, d.viaProxy}
}

// editDialog is the state of 编辑订阅 (docs/design.md §6.2).
type editDialog struct {
	open     bool
	id       string
	name     string
	url      string
	isURL    bool
	auto     int // index into autoLabels
	ua       string
	viaProxy bool
	timeout  string   // download timeout in seconds, "" = default
	opened   editForm // what it opened with

	urlErr, timeoutErr string // what is wrong with them

	saving  bool
	fail    string   // why the last save failed
	failOf  editForm // the form it was of
	session int      // numbers the save this dialog started (Page.editSeq)
}

// editForm is what the user fills in.
type editForm struct {
	name, url, ua, timeout string
	auto                   int
	viaProxy               bool
}

func (d *editDialog) form() editForm {
	return editForm{d.name, d.url, d.ua, d.timeout, d.auto, d.viaProxy}
}

// Download timeout bounds (seconds) of the edit dialog.
const (
	defaultTimeoutSec = 30
	maxTimeoutSec     = 600
)

// rawDialog is the state of 查看配置 (docs/design.md §5.3): the stored YAML
// of a subscription, read-only.
type rawDialog struct {
	open    bool
	name    string
	loading bool
	err     string
	text    string
	state   *editor.State
}

var (
	autoLabels = []string{"关闭|开关", "每 6 小时", "每 12 小时", "每 24 小时"}
	autoHours  = []int{0, 6, 12, 24}
	yamlLang   = env.YAMLLanguage()
)

// openRaw opens 查看配置 and loads the subscription's YAML.
func (p *Page) openRaw(s model.Subscription) {
	p.mu.Lock()
	p.raw = rawDialog{open: true, name: s.Name, loading: true}
	p.mu.Unlock()
	p.e.Run(func() error {
		text, err := p.e.API.SubscriptionRaw(s.ID)
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.raw.open || p.raw.name != s.Name {
			return nil // closed, or another one opened meanwhile
		}
		p.raw.loading = false
		if err != nil {
			p.raw.err = err.Error()
			return nil // shown in the dialog
		}
		buf := editor.NewBuffer(text)
		buf.SetLanguage(yamlLang)
		p.raw.text = text
		p.raw.state = &editor.State{Buffer: buf, ReadOnly: true, SoftWrap: true, NoActiveLine: true, KeepScrollbars: true, NoScrollPastEnd: true, Label: i18n.T("订阅配置")}
		return nil
	}, "")
}

// rawView draws 查看配置: a read-only monospace YAML viewer with copy and
// the editor's own find bar (⌘F).
func (p *Page) rawView(c *ui.Context) {
	k := env.Tokens(c)
	p.mu.Lock()
	d := p.raw // the loader writes it from another goroutine
	p.mu.Unlock()
	// The viewer grows with the window, and 放大 fills the window with it: a
	// subscription's YAML runs to thousands of lines.
	_, winH := c.Size()
	edH := min(env.DialogMaxHeight(c, 60), max(380, winH*0.6))
	o := env.DialogOptions{Title: d.name, Sub: i18n.T("原始内容，未应用覆写"), Width: env.DialogWideWidth, Expanded: &p.rawBig}
	if d.text != "" {
		o.Copy = func() string { return d.text }
	}
	panel := env.Dialog(c, &d.open, o, func() {
		var body ui.Element
		switch {
		case d.loading:
			body = ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				env.Spinner(c, env.Sizes(c).IconInline, "")
				env.Text(c, env.TextBody, i18n.T("正在读取…")).TextColor(k.Muted)
			})
		case d.err != "":
			body = env.LongText(c, d.err, false).TextColor(k.BadText).Role(ui.RoleAlert)
		default:
			// The editor paints its background over its own border, so the
			// box around it draws the border.
			d.state.Theme = env.CodeTheme(c)
			body = env.Frame(c, ui.Column(c)).FillWidth().Clip().Children(func() {
				editor.View(c.Key("raw-yaml"), d.state).Grow(1).Basis(0).MinHeight(0).FillWidth()
			})
		}
		if p.rawBig {
			body.Grow(1).MinHeight(0)
		} else {
			body.Height(edH)
		}
	}, nil)
	// The focus is on ×: the editor does not see its keys then.
	if d.state != nil && panel.Shortcut(ui.Cmd, ui.KeyF) {
		d.state.Run(editor.Find)
	}
	if !d.open {
		p.mu.Lock()
		p.raw.open = false
		p.raw.text = ""
		p.raw.state = nil
		p.mu.Unlock()
	}
}

// autoIndex maps a stored interval to the nearest offered choice, so a
// value the server set (e.g. profile-update-interval: 8) shows as 每 6 小时
// rather than 关闭, and saving the dialog keeps auto-update on
// (docs/design.md:345, §6.2). Only ≤ 0 means 关闭; ties round down.
func autoIndex(hours int) int {
	if hours <= 0 {
		return 0
	}
	diff := func(i int) int {
		d := autoHours[i] - hours
		if d < 0 {
			d = -d
		}
		return d
	}
	best := 1
	for i := 2; i < len(autoHours); i++ {
		if diff(i) < diff(best) {
			best = i
		}
	}
	return best
}

// openImport opens the URL import dialog. The clipboard is read by its 粘贴
// alone: iOS and Android tell the user of each time. 导入后立即使用 starts off,
// so an import does not replace the subscription in use; the first one is
// always used, and is not asked about.
func (p *Page) openImport() {
	first := !p.e.API.Status().HasSubscriptions
	p.imp = importDialog{open: true, use: first, first: first}
	p.imp.opened = p.imp.form()
}

// openFirst opens the dialog for the first-run screen of 概览, which shows again
// as it closes. With env.ImportNoLink the clipboard was read there and has no
// link, which the dialog says.
func (p *Page) openFirst(arg string) {
	if arg == env.ImportNoLink {
		p.imp = importDialog{open: true, use: true, first: true, phase: phaseError, err: i18n.T("剪贴板里没有订阅链接")}
		p.imp.opened = p.imp.form()
	} else {
		p.openImport()
	}
	p.imp.from = arg
}

// dialogs draws the import, edit and 查看配置 dialogs.
func (p *Page) dialogs(c *ui.Context) {
	if p.imp.open {
		p.importView(c)
	}
	if d := &p.imp; !d.open && d.from != "" { // given up: imported clears from
		p.e.Navigate(env.Overview, d.from)
		d.from = ""
	}
	if p.edit.open {
		p.editView(c)
	}
	if p.raw.open {
		p.rawView(c)
	}
	if p.refill {
		p.refillDialog(c)
	}
}

func (p *Page) importView(c *ui.Context) {
	d := &p.imp
	// The download cannot be stopped once started: while OK is Busy the
	// dialog stays, for a dialog hidden would not keep the import from
	// landing.
	loading := d.phase == phaseLoading
	working := i18n.T("正在下载…")
	if loading && p.e.API.Status().ImportPhase == model.ImportValidating {
		working = i18n.T("正在校验…")
	}
	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.T("从链接导入"), Unsaved: d.form() != d.opened, Enter: true, Working: working, Err: d.fail,
		OK: &env.Btn{Label: i18n.T("导入"), Busy: loading, Disabled: blank(d.url), OnClick: p.doImport}}, func() {
		env.RowGroup(c, func() {
			in := env.AddressKeys(env.RowInput(c, &d.url, env.RowInputOptions{Label: i18n.T("订阅链接"), Placeholder: "https://", Err: d.err,
				Button: &env.Btn{Label: i18n.T("粘贴"), OnClick: func() { d.paste(p.readClip(c)) }}}))
			if in.Changed() {
				d.settle()
				c.Invalidate() // drawn with the error already
			}
			env.RowInput(c, &d.name, env.RowInputOptions{Label: i18n.T("名称"), Placeholder: i18n.T("留空则使用订阅提供的名称")})
		})
		if !d.first {
			env.RowGroup(c.Key("use"), func() { env.RowSwitch(c, i18n.T("导入后立即使用"), "", &d.use) })
		}
		env.RowGroup(c.Key("advanced"), func() {
			foldRow(c, i18n.T("高级"), &d.advanced)
			if d.advanced {
				env.RowInput(c, &d.ua, env.RowInputOptions{Label: "User-Agent", Placeholder: i18n.T("留空使用默认值")})
				env.RowSwitch(c, i18n.T("通过代理下载"), "", &d.viaProxy)
			}
		})
		if d.lan && d.fail != "" {
			env.RowGroup(c.Key("lan"), func() {
				env.RowAction(c, env.Btn{Label: p.e.OpenSettingsLabel(), OnClick: func() { p.e.OpenPermissionSettings(perm.LocalNetwork) }})
			})
		}
	}, nil)
}

// settle drops what was wrong: it was about another link.
func (d *importDialog) settle() {
	if d.phase == phaseError {
		d.phase = phaseIdle
	}
	d.err, d.fail, d.lan = "", "", false
}

// paste puts the clipboard's link in place of the one there is. Without one it
// says so and changes nothing.
func (d *importDialog) paste(clip string) {
	d.settle()
	if clip = strings.TrimSpace(clip); isURL(clip) {
		d.url = clip
		return
	}
	d.phase, d.err = phaseError, i18n.T("剪贴板里没有订阅链接")
}

// option is a dialog's switch after its label, which switches it too.
func option(c *ui.Context, on *bool, label string, disabled bool) {
	ui.Row(c.Key(label)).Gap(12).AlignItems(ui.Center).FillWidth().MinHeight(env.Sizes(c).Control).Children(func() {
		flip := func() { *on = !*on }
		// The switch tells screen readers the label.
		words := ui.Column(c).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).Justify(ui.Center).
			AccessHidden(true).Disabled(disabled).Cursor(ui.CursorPointer).KeepFocus().OnClick(flip)
		words.Children(func() { env.Text(c, env.TextBodyStrong, label) })
		env.Switch(c, env.SwitchRow, env.SwitchOf(*on), label, flip).Disabled(disabled).KeepFocus().Shrink(0)
	})
}

// doImport checks the link, then downloads and validates through the API.
func (p *Page) doImport() {
	d := &p.imp
	if d.phase == phaseLoading {
		return
	}
	if err := CheckLink(d.url); err != nil {
		d.phase, d.err, d.fail = phaseError, err.Error(), ""
		return
	}
	d.phase, d.err, d.fail, d.lan = phaseLoading, "", "", false
	p.impSeq++
	d.session = p.impSeq
	session := d.session
	link := Link{URL: d.url, Name: d.name, UserAgent: d.ua, ViaProxy: d.viaProxy, Use: d.use}
	p.e.FlushUndo()
	var r Imported
	p.e.WithKey(env.KeyWork{Name: "import:" + strconv.Itoa(session), Do: func() (err error) {
		r, err = ImportLink(p.e, link)
		return err
	}, Busy: func(on bool) {
		if d := &p.imp; d.session == session {
			d.phase = phaseIdle
			if on {
				d.phase = phaseLoading
			}
		}
	}, Done: func(err error) { p.imported(session, link.Use, r, err) }})
}

// imported shows one import's outcome: in the dialog that started it, or,
// when that dialog is gone or another one took its place (a deep link opened
// a new one meanwhile), as a notification only, leaving the dialog shown as
// the user has it. What the page's own list shows is not said again.
func (p *Page) imported(session int, use bool, r Imported, err error) {
	d := &p.imp
	mine := d.open && d.session == session
	switch {
	case err != nil && mine:
		d.phase, d.fail = phaseError, err.Error()
		_, d.lan = app.LocalNetworkHost(err)
		return
	case err != nil:
		p.e.Failed(i18n.T("订阅没有导入"), err)
		return
	case mine:
		home := d.from != "" && p.shown
		d.open, d.from = false, ""
		if home { // 概览 says how the start of the core goes
			p.e.Navigate(env.Overview, "")
			return
		}
	}
	if p.shown {
		p.show = r.Sub.ID
	}
	switch {
	case r.StartErr != nil:
		p.e.Note(r.NotStarted())
	case r.Started:
		p.e.Toast(i18n.T("已导入并启动"), false)
	case p.shown:
	case use:
		p.e.Toast(i18n.Tf("已导入并切换到 %s", r.Sub.Name), false)
	default:
		p.e.Toast(i18n.T("订阅已导入"), false)
	}
}

func (p *Page) editView(c *ui.Context) {
	d := &p.edit
	if d.form() != d.failOf {
		d.fail = ""
	}
	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.T("编辑订阅"), Unsaved: d.form() != d.opened, Enter: true, Working: i18n.T("正在保存"), Err: d.fail,
		OK: &env.Btn{Label: i18n.T("保存"), Busy: d.saving, Disabled: blank(d.name) || d.isURL && blank(d.url), OnClick: p.saveEdit}}, func() {
		env.RowGroup(c, func() {
			env.RowInput(c, &d.name, env.RowInputOptions{Label: i18n.T("名称")})
			if d.isURL {
				env.AddressKeys(env.RowInput(c, &d.url, env.RowInputOptions{Label: i18n.T("链接"), Placeholder: "https://", Err: d.urlErr}))
			}
		})
		if !d.isURL {
			return
		}
		env.RowGroup(c.Key("update"), func() {
			opts := i18n.Options(autoLabels...)
			env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("自动更新"), Value: opts[min(max(d.auto, 0), len(opts)-1)], Options: opts,
				OnPick: func(i int) { d.auto = i }})
			env.RowSwitch(c, i18n.T("通过代理更新"), "", &d.viaProxy)
		})
		env.RowGroup(c.Key("download"), func() {
			env.RowInput(c, &d.ua, env.RowInputOptions{Label: "User-Agent", Placeholder: i18n.T("留空使用默认值")})
			env.RowInput(c, &d.timeout, env.RowInputOptions{Label: i18n.T("下载超时（秒）"), Placeholder: i18n.Tf("留空为 %d 秒", defaultTimeoutSec), Err: d.timeoutErr}).
				FontFeatures("tnum").Keyboard(ui.KeyboardNumber)
		})
	}, nil)
}

// saveEdit validates and saves the edited subscription. The dialog closes once
// that is done; when it fails it stays as it is and says why.
func (p *Page) saveEdit() {
	d := &p.edit
	if d.saving {
		return
	}
	d.fail, d.urlErr, d.timeoutErr = "", "", ""
	if d.isURL {
		if err := CheckLink(d.url); err != nil {
			d.urlErr = err.Error()
		}
		if !validTimeout(d.timeout) {
			d.timeoutErr = i18n.Tf("下载超时须为 1–%d 之间的秒数，或留空。", maxTimeoutSec)
		}
	}
	if d.urlErr != "" || d.timeoutErr != "" {
		return
	}
	var cur model.Subscription
	for _, s := range p.e.API.Subscriptions() {
		if s.ID == d.id {
			cur = s
		}
	}
	cur.Name, cur.UserAgent, cur.ViaProxy = strings.TrimSpace(d.name), strings.TrimSpace(d.ua), d.viaProxy
	cur.AutoUpdateHours = autoHours[min(d.auto, len(autoHours)-1)]
	if d.isURL {
		cur.URL = strings.TrimSpace(d.url)
		cur.TimeoutSec = timeoutSec(d.timeout)
	}
	p.editSeq++
	d.session = p.editSeq
	session := d.session
	mine := func() bool { return p.edit.open && p.edit.session == session } // else another is being edited by now
	p.e.FlushUndo()
	p.e.WithKey(env.KeyWork{Name: "save-edit:" + strconv.Itoa(session), Do: func() error { return p.e.API.EditSubscription(cur) }, Busy: func(on bool) {
		if mine() {
			p.edit.saving = on
		}
	}, Done: func(err error) {
		d, mine := &p.edit, mine()
		switch {
		case err == nil && mine:
			d.open = false
		case err == nil:
		case mine:
			d.fail, d.failOf = err.Error(), d.form()
			if p.shown {
				return
			}
			fallthrough
		default:
			p.e.Failed(i18n.Tf("「%s」没有保存", cur.Name), err)
		}
	}})
}

// timeoutText is the edit dialog's text of a stored timeout ("" = default).
func timeoutText(sec int) string {
	if sec <= 0 {
		return ""
	}
	return strconv.Itoa(sec)
}

// timeoutSec parses the dialog's text; "" means the default (0).
func timeoutSec(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0
	}
	return n
}

// validTimeout accepts an empty text or 1–maxTimeoutSec.
func validTimeout(text string) bool {
	if strings.TrimSpace(text) == "" {
		return true
	}
	n, err := strconv.Atoi(strings.TrimSpace(text))
	return err == nil && n >= 1 && n <= maxTimeoutSec
}
