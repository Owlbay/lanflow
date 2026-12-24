package subs

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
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
	errShown string // the err scrolled to last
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
	bad      editField
	err      string // what is wrong with the field bad
	errShown string // the err scrolled to last
}

// editField is a field of 编辑订阅 that can hold what it must not.
type editField uint8

const (
	editName editField = iota
	editURL
	editTimeout
)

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
	// The viewer grows with the window and the 放大 button in its title
	// row fills the window with it: a subscription's YAML runs to
	// thousands of lines (env.Dialog).
	big := p.rawBig
	_, winH := c.Size()
	edH := min(env.DialogMaxHeight(c, 150), max(380, winH*0.6))
	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.Tf("查看配置 · %s", d.name), Width: 640, Expanded: &big}, func() {
		note := i18n.T("原始内容，未应用覆写。")
		switch {
		case p.e.Mobile: // no key to name: a touch screen, or an iPad's ⌘F
		case p.e.Mac:
			note = i18n.Tf("原始内容，未应用覆写。%s 查找。", "⌘F")
		default:
			note = i18n.Tf("原始内容，未应用覆写。%s 查找。", "Ctrl+F")
		}
		env.Text(c, env.TextCaption, note).TextColor(k.Muted).Shrink(0)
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
			body = ui.Column(c).FillWidth().Radius(env.Sizes(c).FieldRadius).Border(1, k.Line).Clip().Children(func() {
				editor.View(c.Key("raw-yaml"), d.state).Grow(1).Basis(0).MinHeight(0).FillWidth().AutoFocus()
			})
		}
		if big {
			body.Grow(1).MinHeight(0)
		} else {
			body.Height(edH)
		}
	}, func() {
		if env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("复制"), Disabled: d.text == ""}).Clicked() {
			c.WriteClipboard(d.text)
			p.e.Toast(i18n.T("已复制"), false)
		}
		ui.Spacer(c)
		if env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("关闭")}).Clicked() {
			d.open = false
		}
	})
	p.rawBig = big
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

// openImport opens the URL import dialog, prefilled from the clipboard
// when it holds a link. 导入后立即使用 starts off, so an import does not
// replace the subscription in use; the first one is always used, and is not
// asked about.
func (p *Page) openImport(c *ui.Context) {
	first := !p.e.API.Status().HasSubscriptions
	p.imp = importDialog{open: true, use: first, first: first}
	if clip := strings.TrimSpace(c.ReadClipboard()); isURL(clip) {
		p.imp.url = clip
	}
	p.imp.opened = p.imp.form()
}

// openFirst opens the dialog for the first-run screen of 概览, which shows again
// as it closes. With env.ImportNoLink the clipboard was read there and has no
// link, which the dialog says; it is not read again, as iOS may ask for each
// time.
func (p *Page) openFirst(c *ui.Context, arg string) {
	if arg == env.ImportNoLink {
		p.imp = importDialog{open: true, use: true, first: true, phase: phaseError, err: i18n.T("剪贴板里没有订阅链接")}
		p.imp.opened = p.imp.form()
	} else {
		p.openImport(c)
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
}

func (p *Page) importView(c *ui.Context) {
	d := &p.imp
	loading := d.phase == phaseLoading
	// The download cannot be stopped once started: while OK is Busy the
	// dialog stays, for a dialog hidden would not keep the import from
	// landing.
	ok := env.Btn{Label: i18n.T("导入"), Busy: loading, OnClick: p.doImport}
	switch {
	case loading && p.e.API.Status().ImportPhase == model.ImportValidating:
		ok.Label = i18n.T("正在校验…")
	case loading:
		ok.Label = i18n.T("正在下载…")
	}
	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.T("从链接导入"), OK: &ok, Unsaved: d.form() != d.opened}, func() {
		field(c, i18n.T("订阅链接"), func() {
			in := env.Input(c.Key("url"), &d.url, d.err).Placeholder("https://").Label(i18n.T("订阅链接")).AutoFocus().ReadOnly(loading)
			if in.Changed() && d.phase == phaseError {
				d.phase, d.err = phaseIdle, ""
				c.Invalidate() // drawn with the error already
			}
			p.submits(in, p.doImport)
			toError(in, d.err, &d.errShown)
		})
		field(c, i18n.T("名称"), func() {
			in := env.Input(c.Key("name"), &d.name, "").Placeholder(i18n.T("留空则使用订阅提供的名称")).Label(i18n.T("订阅名称")).ReadOnly(loading)
			p.submits(in, p.doImport)
		})
		if !d.first {
			option(c, &d.use, i18n.T("导入后立即使用"), loading)
		}
		advanced(c, i18n.T("高级：User-Agent、通过代理下载"), &d.advanced, func() {
			field(c, "User-Agent", func() {
				in := env.Input(c.Key("ua"), &d.ua, "").Placeholder(i18n.T("留空使用默认值")).Label("User-Agent").ReadOnly(loading)
				p.submits(in, p.doImport)
			})
			option(c, &d.viaProxy, i18n.T("通过代理下载"), loading)
		})
	}, nil)
}

// submits has Enter in a dialog's field do what its button does.
func (p *Page) submits(in ui.Element, do func()) {
	if in.Submitted() {
		do()
	}
}

// toError scrolls to the field in when err, what is wrong with it, is new:
// shown is the one before.
func toError(in ui.Element, err string, shown *string) {
	if err != "" && err != *shown {
		in.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
	}
	*shown = err
}

// field is a dialog's field under its label.
func field(c *ui.Context, label string, control func()) {
	ui.Column(c).Gap(8).Children(func() {
		env.Text(c, env.TextBodyStrong, label)
		control()
	})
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

// advanced shows fn's fields under a title that opens and closes them.
func advanced(c *ui.Context, title string, open *bool, fn func()) {
	ui.Column(c.Key("advanced")).Gap(8).Children(func() {
		parts := ui.CollapsibleBase(c, open)
		parts.Trigger.Gap(6).MinHeight(env.Sizes(c).Control).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		parts.Trigger.Children(func() {
			ui.Icon(c, env.Icon("chevron")).Size(10, 10).Rotate(90 * parts.Progress()).TextColor(env.Tokens(c).Muted)
			env.Text(c, env.TextControl, title).Shrink(1)
		})
		parts.Panel(func() { ui.Column(c).Gap(12).Children(fn) })
	})
}

// doImport checks the link, then downloads and validates through the API.
func (p *Page) doImport() {
	d := &p.imp
	if d.phase == phaseLoading {
		return
	}
	if err := CheckLink(d.url); err != nil {
		d.phase, d.err, d.errShown = phaseError, err.Error(), ""
		return
	}
	d.phase, d.err = phaseLoading, ""
	p.impSeq++
	d.session = p.impSeq
	session := d.session
	link := Link{URL: d.url, Name: d.name, UserAgent: d.ua, ViaProxy: d.viaProxy, Use: d.use}
	p.e.FlushUndo()
	p.async(func() {
		r, err := ImportLink(p.e.API, link)
		p.e.OnUI(func() { p.imported(session, link.Use, r, err) })
	})
}

// imported shows one import's outcome: in the dialog that started it, or,
// when that dialog is gone or another one took its place (a deep link opened
// a new one meanwhile), as a notification only, leaving the dialog shown as
// the user has it. What the page's own list shows is not said again.
func (p *Page) imported(session int, use bool, r Imported, err error) {
	d := &p.imp
	mine := d.open && d.phase == phaseLoading && d.session == session
	switch {
	case err != nil && mine:
		d.phase, d.err, d.errShown = phaseError, err.Error(), ""
		return
	case err != nil:
		p.e.Toast(err.Error(), true)
		return
	case mine:
		home := d.from != "" && p.shown
		d.open, d.from = false, ""
		if home { // 概览 says how the start of the core goes
			p.e.Navigate(env.Overview, "")
			return
		}
	}
	switch {
	case r.StartErr != nil:
		p.e.Toast(r.StartMessage(), true)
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
	ok := env.Btn{Label: i18n.T("保存"), OnClick: p.saveEdit}
	bad := func(f editField) string {
		if d.bad == f {
			return d.err
		}
		return ""
	}
	input := func(f editField, key, label string, value *string) ui.Element {
		in := env.Input(c.Key(key), value, bad(f)).Label(label)
		if bad(f) != "" {
			if in.Changed() {
				d.err = ""
				c.Invalidate() // drawn with the error already
			}
			toError(in, d.err, &d.errShown)
		}
		p.submits(in, p.saveEdit)
		return in
	}
	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.T("编辑订阅"), OK: &ok, Unsaved: d.form() != d.opened}, func() {
		field(c, i18n.T("名称"), func() { input(editName, "name", i18n.T("名称"), &d.name).AutoFocus() })
		if !d.isURL {
			return
		}
		field(c, i18n.T("链接"), func() { input(editURL, "url", i18n.T("链接"), &d.url) })
		field(c, i18n.T("自动更新"), func() { p.autoChoice(c, &d.auto) })
		field(c, "User-Agent", func() {
			p.submits(env.Input(c.Key("ua"), &d.ua, "").Placeholder(i18n.T("留空使用默认值")).Label("User-Agent"), p.saveEdit)
		})
		option(c, &d.viaProxy, i18n.T("通过代理更新"), false)
		field(c, i18n.T("下载超时（秒）"), func() {
			input(editTimeout, "timeout", i18n.T("下载超时（秒）"), &d.timeout).
				Placeholder(i18n.Tf("留空为 %d 秒", defaultTimeoutSec)).FontFeatures("tnum")
		})
	}, nil)
}

// autoChoice is the 自动更新 control of the edit dialog: segments, or a menu
// on a phone, where they run past the sheet.
func (p *Page) autoChoice(c *ui.Context, auto *int) {
	opts := i18n.Options(autoLabels...)
	at := min(max(*auto, 0), len(opts)-1)
	ui.Row(c).Children(func() {
		if env.FormOf(c) == env.FormPhone {
			sel := opts[at]
			if env.Select(c, i18n.T("自动更新"), &sel, opts).Changed() {
				*auto = max(indexOf(opts, sel), 0)
			}
			return
		}
		env.Segment(c, opts, at, func(i int) { *auto = i }).Label(i18n.T("自动更新"))
	})
}

// saveEdit validates and saves the edited subscription.
func (p *Page) saveEdit() {
	d := &p.edit
	d.err, d.errShown = "", ""
	if strings.TrimSpace(d.name) == "" {
		d.bad, d.err = editName, i18n.T("请填写名称。")
		return
	}
	if d.isURL {
		if err := CheckLink(d.url); err != nil {
			d.bad, d.err = editURL, err.Error()
			return
		}
		if !validTimeout(d.timeout) {
			d.bad, d.err = editTimeout, i18n.Tf("下载超时须为 1–%d 之间的秒数，或留空。", maxTimeoutSec)
			return
		}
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
	d.open = false
	p.e.FlushUndo()
	p.e.Run(func() error { return p.e.API.EditSubscription(cur) }, "")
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
