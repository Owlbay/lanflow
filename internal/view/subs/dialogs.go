package subs

import (
	"strconv"
	"strings"
	"time"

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
	phaseDone
	phaseError
)

// importDialog is the state of 从链接导入 (docs/design.md §6.1).
type importDialog struct {
	open     bool
	url      string
	name     string
	use      bool
	advanced bool
	ua       string
	viaProxy bool
	phase    int
	step     int // 0 下载, 1 校验, 2 完成
	err      string
	errShown string // the err drawn last (env.DialogError)
	result   string // the imported subscription's name
	doneAt   time.Time
	// session numbers the import this dialog started (Page.impSeq), so
	// the result of an import started by an earlier dialog is not taken
	// for this one's.
	session int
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
	timeout  string // download timeout in seconds, "" = default
	err      string
	errShown string // the err drawn last (env.DialogError)
	saving   bool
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
	t := c.Theme()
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
		find := "⌘F"
		if !p.e.Mac {
			find = "Ctrl+F"
		}
		ui.Text(c, i18n.Tf("订阅下载到本地的原始 YAML（只读，未应用覆写）。%s 查找。", find)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		var body ui.Element
		switch {
		case d.loading:
			body = ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, i18n.T("正在读取…")).TextColor(t.TextMuted)
			})
		case d.err != "":
			body = env.LongText(c, d.err, false).TextColor(t.Danger).Role(ui.RoleAlert)
		default:
			// The editor paints its background over its own border, so the
			// box around it draws the border.
			body = ui.Column(c).FillWidth().Radius(6).Border(1, t.Border).Clip().Children(func() {
				editor.View(c.Key("raw-yaml"), d.state).Grow(1).Basis(0).MinHeight(0).FillWidth().AutoFocus()
			})
		}
		if big {
			body.Grow(1).MinHeight(0)
		} else {
			body.Height(edH)
		}
	}, func() {
		env.DialogButton(ui.Button(c, i18n.T("复制")).Disabled(d.text == ""), p.e.Phone).OnClick(func() {
			c.WriteClipboard(d.text)
			p.e.Toast(i18n.T("已复制"), false)
		})
		ui.Spacer(c)
		if env.DialogButton(ui.Button(c, i18n.T("关闭")), p.e.Phone).Clicked() {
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
// replace the subscription in use; only the first one, which the service
// always switches to, starts with it on.
func (p *Page) openImport(c *ui.Context) {
	p.imp = importDialog{open: true, use: !p.e.API.Status().HasSubscriptions}
	if clip := strings.TrimSpace(c.ReadClipboard()); isURL(clip) {
		p.imp.url = clip
	}
}

// dialogs draws the import, edit and 查看配置 dialogs.
func (p *Page) dialogs(c *ui.Context) {
	p.finishImport(c)
	if p.imp.open {
		switch p.imp.phase {
		case phaseLoading:
			// The service reports where the import is (下载 → 校验).
			p.imp.step = 0
			if p.e.API.Status().ImportPhase == model.ImportValidating {
				p.imp.step = 1
			}
		case phaseDone:
			if left := 400*time.Millisecond - c.Now().Sub(p.imp.doneAt); left > 0 {
				c.After(left)
			} else {
				p.imp.open = false
			}
		}
	}
	if p.imp.open {
		p.importView(c)
	}
	if p.edit.open {
		p.editView(c)
	}
	if p.raw.open {
		p.rawView(c)
	}
}

func (p *Page) importView(c *ui.Context) {
	t := c.Theme()
	d := &p.imp
	loading := d.phase == phaseLoading || d.phase == phaseDone
	md := env.Modal(c, &d.open, func() {
		ui.Column(c).Width(env.DialogWidth(c, 420)).Gap(10).MinHeight(0).Shrink(1).Children(func() {
			ui.Text(c, i18n.T("从链接导入订阅")).FontSize(15).FontWeight(600)
			env.DialogFields(c, 10, func() {
				field(c, i18n.T("订阅链接"), func() {
					in := ui.TextInput(c.Key("url"), &d.url).Placeholder("https://").Label(i18n.T("订阅链接")).AutoFocus().ReadOnly(loading).Invalid(d.phase == phaseError)
					if in.Submitted() {
						p.doImport()
					}
				})
				field(c, i18n.T("名称（可选）"), func() {
					ui.TextInput(c.Key("name"), &d.name).Placeholder(i18n.T("留空则使用订阅提供的名称")).Label(i18n.T("订阅名称")).ReadOnly(loading)
				})
				p.dialogCheckbox(c, &d.use, i18n.T("导入后立即使用")).Disabled(loading)
				ui.Collapsible(c, i18n.T("高级：User-Agent、通过代理下载"), &d.advanced, func() {
					ui.Column(c).Gap(8).Padding(4, 0, 0, 0).Children(func() {
						field(c, "User-Agent", func() {
							ui.TextInput(c.Key("ua"), &d.ua).Placeholder(i18n.T("留空使用默认 User-Agent")).Label("User-Agent").ReadOnly(loading)
						})
						p.dialogCheckbox(c, &d.viaProxy, i18n.T("通过代理下载")).Disabled(loading)
					})
				})
				if loading {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						for i, s := range []string{i18n.T("下载"), i18n.T("校验"), i18n.T("完成")} {
							if i > 0 {
								ui.Text(c, "→").FontSize(12).TextColor(t.TextMuted)
							}
							txt, col := s, t.TextMuted
							switch {
							case i < d.step:
								txt, col = "✓ "+s, t.Success
							case i == d.step:
								col = t.Text
							}
							ui.Text(c, txt).FontSize(12).TextColor(col)
						}
					})
				}
				err := d.err
				if d.phase != phaseError {
					err = ""
				}
				env.DialogError(c, err, &d.errShown)
			})
			ui.Row(c).Gap(8).Justify(ui.End).Margin(6, 0, 0, 0).Shrink(0).Children(func() {
				// The download cannot be stopped once started: 取消 would
				// only hide a dialog whose import still lands.
				if env.DialogButton(ui.Button(c, i18n.T("取消")).Disabled(loading), p.e.Phone).Clicked() {
					d.open = false
				}
				b := env.DialogButton(ui.PrimaryButton(c, "").Label(i18n.T("开始导入")).Disabled(loading), p.e.Phone)
				b.Children(func() {
					if loading {
						ui.Spinner(c).Size(12, 12)
						ui.Text(c, []string{i18n.T("正在下载…"), i18n.T("正在校验…"), i18n.T("完成")}[min(d.step, 2)]).SingleLine()
					} else {
						ui.Text(c, i18n.T("导入")).SingleLine()
					}
				})
				if b.Clicked() {
					p.doImport()
				}
			})
		})
	})
	if md.Dismissed() && loading {
		d.open = true // stay open while the import runs
	}
}

func field(c *ui.Context, label string, control func()) {
	t := c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
		control()
	})
}

// doImport validates the link, then downloads and validates through the API.
func (p *Page) doImport() {
	d := &p.imp
	if d.phase == phaseLoading {
		return
	}
	url := strings.TrimSpace(d.url)
	if !isURL(url) {
		d.phase, d.err = phaseError, i18n.T("请输入以 http:// 或 https:// 开头的订阅链接。")
		return
	}
	d.phase, d.step, d.err = phaseLoading, 0, ""
	p.impSeq++
	d.session = p.impSeq
	session := d.session
	name, ua, viaProxy, use := strings.TrimSpace(d.name), strings.TrimSpace(d.ua), d.viaProxy, d.use
	before := p.e.API.Status()
	first := !before.HasSubscriptions
	p.async(func() {
		sub, err := p.e.API.ImportSubscriptionURL(url, name, ua, viaProxy, use)
		var startErr error
		if err == nil {
			if first {
				startErr = startFirst(p.e.API, before)
			} else {
				startErr = coreNotStarted(p.e.API, before, sub.ID)
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.impResults = append(p.impResults, &importResult{session: session, sub: sub, err: err, startErr: startErr, first: first, use: use})
		p.e.Redraw()
	})
}

// importResult is what the import goroutine hands back to the view.
type importResult struct {
	session  int // importDialog.session of the dialog that started it
	sub      model.Subscription
	err      error
	startErr error
	first    bool
	use      bool
}

// finishImport applies the import result on the UI thread.
func (p *Page) finishImport(c *ui.Context) {
	p.mu.Lock()
	results := p.impResults
	p.impResults = nil
	p.mu.Unlock()
	for _, r := range results {
		p.applyImport(c, r)
	}
}

// applyImport shows one import's result: in the dialog that started it,
// or, when that dialog is gone or another one took its place (a deep link
// opened a new one meanwhile), as a toast only, leaving the dialog shown
// as the user has it.
func (p *Page) applyImport(c *ui.Context, r *importResult) {
	d := &p.imp
	mine := d.open && d.phase == phaseLoading && d.session == r.session
	if r.err != nil {
		if mine {
			d.phase, d.err = phaseError, r.err.Error()
		} else {
			p.e.Toast(r.err.Error(), true)
		}
		return
	}
	if mine {
		d.phase, d.step, d.result, d.doneAt = phaseDone, 2, r.sub.Name, c.Now()
		c.After(400 * time.Millisecond)
	}
	switch {
	case r.startErr != nil:
		p.e.Toast(importedNotStarted(r.sub.Name, r.startErr), true)
	case r.first:
		p.e.Toast(i18n.T("已导入并启动"), false)
	case r.use:
		p.e.Toast(i18n.Tf("已导入并切换到 %s", r.sub.Name), false)
	default:
		p.e.Toast(i18n.T("订阅已导入"), false)
	}
}

func (p *Page) editView(c *ui.Context) {
	d := &p.edit
	env.Modal(c, &d.open, func() {
		ui.Column(c).Width(env.DialogWidth(c, 420)).Gap(10).MinHeight(0).Shrink(1).Children(func() {
			ui.Text(c, i18n.T("编辑订阅")).FontSize(15).FontWeight(600)
			env.DialogFields(c, 10, func() {
				field(c, i18n.T("名称"), func() {
					ui.TextInput(c.Key("name"), &d.name).Label(i18n.T("名称")).AutoFocus().Invalid(d.err != "" && strings.TrimSpace(d.name) == "")
				})
				if d.isURL {
					field(c, i18n.T("链接"), func() {
						ui.TextInput(c.Key("url"), &d.url).Label(i18n.T("链接")).Invalid(d.err != "" && !isURL(d.url))
					})
					field(c, i18n.T("自动更新"), func() {
						p.autoChoice(c, &d.auto)
					})
					field(c, "User-Agent", func() {
						ui.TextInput(c.Key("ua"), &d.ua).Placeholder(i18n.T("留空使用默认 User-Agent")).Label("User-Agent")
					})
					p.dialogCheckbox(c, &d.viaProxy, i18n.T("通过代理更新"))
					field(c, i18n.T("下载超时（秒）"), func() {
						ui.TextInput(c.Key("timeout"), &d.timeout).Placeholder(i18n.Tf("留空为 %d 秒", defaultTimeoutSec)).Width(120).FontFeatures("tnum").
							Label(i18n.T("下载超时（秒）")).Invalid(d.err != "" && !validTimeout(d.timeout))
					})
				}
				env.DialogError(c, d.err, &d.errShown)
			})
			ui.Row(c).Gap(8).Justify(ui.End).Margin(6, 0, 0, 0).Shrink(0).Children(func() {
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Phone).Clicked() {
					d.open = false
				}
				if env.DialogButton(ui.PrimaryButton(c, i18n.T("保存")).Disabled(d.saving), p.e.Phone).Clicked() || c.Shortcut(0, ui.KeyEnter) {
					p.saveEdit()
				}
			})
		})
	})
}

// dialogCheckbox is a checkbox among a dialog's fields: on a phone a tap on it
// leaves the keyboard up, as on env.DialogButton.
func (p *Page) dialogCheckbox(c *ui.Context, on *bool, label string) ui.Element {
	box := ui.Checkbox(c, on, label)
	if p.e.Phone {
		box.KeepFocus()
	}
	return box
}

// autoChoice is the 自动更新 control of the edit dialog: segments as wide
// as their labels, or on a phone, where they run past the dialog, the
// select the aggregate editor has.
func (p *Page) autoChoice(c *ui.Context, auto *int) {
	opts := i18n.Options(autoLabels...)
	if env.PhoneUI && p.e.Phone {
		sel := opts[min(max(*auto, 0), len(opts)-1)]
		if ui.Select(c.Key("auto"), &sel, opts).Label(i18n.T("自动更新")).MinHeight(env.TouchSize).Changed() {
			*auto = max(indexOf(opts, sel), 0)
		}
		return
	}
	ui.Segmented(c, auto, opts...).AlignSelf(ui.Start).Label(i18n.T("自动更新"))
}

// saveEdit validates and saves the edited subscription.
func (p *Page) saveEdit() {
	d := &p.edit
	if strings.TrimSpace(d.name) == "" {
		d.err = i18n.T("请填写名称。")
		return
	}
	if d.isURL && !isURL(d.url) {
		d.err = i18n.T("请输入以 http:// 或 https:// 开头的订阅链接。")
		return
	}
	if d.isURL && !validTimeout(d.timeout) {
		d.err = i18n.Tf("下载超时须为 1–%d 之间的秒数，或留空。", maxTimeoutSec)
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
	d.open, d.err = false, ""
	p.e.Run(func() error { return p.e.API.EditSubscription(cur) }, i18n.T("已保存"))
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
