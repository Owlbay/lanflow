package settings

import (
	"errors"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
	"lanflow/internal/view/env"
)

// 用口令加密链接 (docs/config-sync.md), in 设置 › 同步 › 配置同步: the
// switch that seals the sync file's links and WebDAV password with a
// passphrase, changing it, forgetting it on this machine, and the dialog
// that sets, changes or enters it. The passphrase is typed here only:
// the API methods are window-only, an agent can neither set nor enter it.

// passMode is what the passphrase dialog does.
type passMode int

const (
	passSet    passMode = iota // turn sealing on
	passChange                 // a new passphrase
	passUnlock                 // enter it on this device
	passImport                 // unlock and import a sealed config file directly
)

// passDialog is the passphrase dialog's state, read and written on the
// UI thread only (a job's outcome arrives through Env.Then).
type passDialog struct {
	mode          passMode
	open          bool
	pass, confirm string
	importPath    string // file path for passImport ("" = iCloud Drive)
	err           string // what is wrong with the passphrase, on its row; it keeps the dialog open
	errAgain      bool   // on the row to type it again
	failed        string // why the job failed otherwise
	busy          bool
	session       int  // bumps the inputs' keys so they start empty
	paged         bool // opened as a phone's page (phonePassPage)
}

func (p *Page) openPassDialog(mode passMode) {
	p.openPassDialogWithPath(mode, "")
}

func (p *Page) openImportPassDialog(path string) {
	p.openPassDialogWithPath(passImport, path)
}

func (p *Page) openPassDialogWithPath(mode passMode, importPath string) {
	n := 0
	if was := p.sync.pass; was != nil {
		n = was.session + 1
		if was.importPath != importPath {
			p.e.DropTemp(was.importPath)
		}
	}
	d := &passDialog{mode: mode, open: true, importPath: importPath, session: n}
	p.sync.pass = d
	if env.PhoneUI && p.e.Phone { // a page in place of the dialog; back closes it
		d.paged = true
		title, _, _ := p.passTexts(mode)
		p.pushPage(title, p.phonePassPage)
		p.sub.back = func() { d.open = false }
	}
}

// passTexts are the passphrase dialog's title, its note and its button
// for mode.
func (p *Page) passTexts(mode passMode) (title, intro, okLabel string) {
	title, intro, okLabel = i18n.T("设置同步口令"), i18n.T("其他设备开启同步后，输入同一口令即可取回订阅链接和 WebDAV 密码。"), i18n.T("加密")
	switch mode {
	case passChange:
		title, intro, okLabel = i18n.T("修改同步口令"), i18n.T("修改后，其他设备需要输入新口令。"), i18n.T("修改口令")
	case passUnlock:
		title, okLabel = i18n.T("输入同步口令"), i18n.T("解锁")
		intro = i18n.T("输入在其他设备上设置的口令，解锁同步文件中的订阅链接。只需输入一次。")
	case passImport:
		title, okLabel = i18n.T("输入同步口令以导入"), i18n.T("导入")
		intro = i18n.T("文件中的订阅链接或密码已用同步口令加密。")
	}
	return title, intro, okLabel
}

// passDanger warns what a lost passphrase costs.
func passDanger() string {
	return i18n.T("口令丢失后无法找回，同步文件中的链接只能在各设备上重新输入。同步文件放在第三方云盘上，请使用足够长、不与其他服务共用的口令（至少 8 个字符）。")
}

func (m passMode) needsConfirm() bool {
	return m == passSet || m == passChange
}

// phonePassPage is the passphrase dialog as a phone's page: the note,
// the inputs in a group, the button as a row. It closes when the job
// succeeds.
func (p *Page) phonePassPage(c *ui.Context) {
	d := p.sync.pass
	if d == nil || (!d.open && !d.busy) {
		p.sub = nil
		return
	}
	_, intro, okLabel := p.passTexts(d.mode)
	phoneFoot(c, intro)
	if d.mode.needsConfirm() {
		phoneDangerNote(c, passDanger())
	}
	if p.passRows(c, d) {
		env.ShowErrors(c)
		p.submitPass()
	}
	if d.failed != "" {
		phoneDangerNote(c, d.failed)
	}
	label := okLabel
	if d.busy {
		label = i18n.T("正在处理")
	}
	wideSubmit(c, env.Btn{Kind: env.Primary, Label: label, Busy: d.busy, Disabled: d.busy || d.pass == "", OnClick: p.submitPass})
}

// passRows are the fields of the passphrase, with what is wrong with them. It
// reports Enter in one.
func (p *Page) passRows(c *ui.Context, d *passDialog) (submitted bool) {
	row := func(label string, value *string, wrong bool) {
		o := env.RowInputOptions{Label: label, Disabled: d.busy}
		if wrong {
			o.Err = d.err
		}
		submitted = env.RowInput(c, value, o).Password().Submitted() || submitted
	}
	env.RowGroup(c.Key(d.session), func() {
		row(i18n.T("同步口令"), &d.pass, !d.errAgain)
		if d.mode.needsConfirm() {
			row(i18n.T("再次输入口令"), &d.confirm, d.errAgain)
		}
	})
	return submitted
}

// syncPassphraseRows draws the 用口令加密链接 row and its actions.
func (p *Page) syncPassphraseRows(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	e := p.e
	desc := i18n.T("其他设备输入同一口令即可取回订阅链接和 WebDAV 密码。口令丢失后无法恢复，只能在各设备上重新输入。")
	if !st.Encrypted {
		desc = i18n.T("把订阅链接和 WebDAV 密码加密写进同步文件，其他设备输入口令即可取回；口令丢失后无法恢复。")
	}
	on := st.Encrypted
	if p.boundSwitchRow(c, "sync-seal", i18n.T("用口令加密链接"), desc, &on, busy) {
		if on {
			p.openPassDialog(passSet)
		} else {
			e.Confirm(i18n.T("关闭口令加密？"),
				i18n.T("加密的链接和 WebDAV 密码会从同步文件中移除。还没有取回链接的设备，需要重新输入。"),
				i18n.T("关闭加密"), true, func() {
					p.syncJob(i18n.T("口令加密没有关闭"), func() error { return e.API.SetSyncPassphrase("") }, nil)
				})
		}
	}
	if !st.Encrypted {
		return
	}
	if st.Locked {
		p.syncLockedRow(c, st, busy)
		return
	}
	forget := func() {
		e.Confirm(i18n.T("在本机忘记同步口令？"),
			i18n.T("本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。"),
			i18n.T("忘记口令"), false, func() {
				p.syncJob(i18n.T("没能忘记同步口令"), func() error { return e.API.ForgetSyncPassphrase() }, p.sayAway(i18n.T("已在本机忘记同步口令")))
			})
	}
	passDesc := i18n.T("本机已解锁，启动时无需输入")
	if env.PhoneUI && e.Phone { // the row says what is kept, each action is a row
		infoRow(c, i18n.T("同步口令"), passDesc, "")
		if actionRow(c, i18n.T("修改口令…"), false, busy).Clicked() {
			p.openPassDialog(passChange)
		}
		if actionRow(c, i18n.T("在本机忘记口令"), false, busy).Clicked() {
			forget()
		}
		return
	}
	wrapRow(c, i18n.T("同步口令"), passDesc, func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			cardButton(c, i18n.T("修改口令…"), busy, func() { p.openPassDialog(passChange) })
			cardButton(c, i18n.T("在本机忘记口令"), busy, forget)
		})
	})
}

// syncLockedRow is the 同步口令 row of a device that has no key for the
// sync file (a new computer, or the passphrase changed elsewhere): the
// place to enter it, right under the switch that shows encryption is on.
func (p *Page) syncLockedRow(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	msg := i18n.Tf("同步文件中有 %d 项加密的链接或密码，本机还不能读取", st.LockedSecrets)
	if st.PassphraseChanged {
		msg = i18n.T("口令已在另一台设备上修改；输入新口令前，本机已有的链接照常使用")
	}
	if env.PhoneUI && p.e.Phone {
		infoRow(c, i18n.T("同步口令"), msg, "")
		if actionRow(c, i18n.T("输入口令…"), false, busy).Clicked() {
			p.openPassDialog(passUnlock)
		}
		return
	}
	p.e.Kit.Row(c, i18n.T("同步口令"), msg, func() {
		env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("输入口令…"), Disabled: busy, OnClick: func() { p.openPassDialog(passUnlock) }})
	})
}

// promptUnlockIfLocked opens the 输入同步口令 dialog when the sync file
// that was just brought in is sealed and this device has no key for it,
// so a new computer is asked for the passphrase right away instead of
// leaving its subscriptions without links. Off the UI thread.
func (p *Page) promptUnlockIfLocked() {
	if st := p.e.API.ConfigSyncStatus(); st.Encrypted && st.Locked {
		p.e.OnUI(func() { p.openPassDialog(passUnlock) })
	}
}

// submitPass runs the dialog's action off the UI thread (the key
// derivation takes a moment); errors stay in the dialog.
func (p *Page) submitPass() {
	e := p.e
	d := p.sync.pass
	if d == nil || d.busy {
		return
	}
	mode, pass, confirm, importPath := d.mode, d.pass, d.confirm, d.importPath
	d.errAgain, d.failed = false, ""
	switch {
	case pass == "":
		d.err = i18n.T("请输入同步口令。")
	case mode.needsConfirm() && utf8.RuneCountInString(pass) < syncfile.MinPassphraseLen:
		d.err = syncfile.ErrShortPassphrase.Error()
	case mode.needsConfirm() && pass != confirm:
		d.err, d.errAgain = i18n.T("两次输入的口令不一致。"), true
	default:
		d.err = ""
	}
	if d.err != "" {
		return
	}
	// It may be another's by the end of it, but the file not written or loaded.
	failed, ok := i18n.T("解锁没有完成"), i18n.T("同步口令正确，已解锁订阅链接")
	switch mode {
	case passSet:
		failed, ok = i18n.T("口令加密没有完成"), i18n.T("已用口令加密同步文件中的链接")
	case passChange:
		failed, ok = i18n.T("同步口令的修改没有完成"), i18n.T("同步口令已修改；其他设备需要输入新口令")
	case passImport:
		failed, ok = i18n.T("文件没有导入"), i18n.T("配置已导入")
	}
	away := p.away()
	var importSummary string
	e.WithKey(env.KeyWork{Name: "sync-pass", Do: func() error {
		switch mode {
		case passUnlock:
			return e.API.UnlockSync(pass)
		case passImport:
			res, err := e.API.ImportConfigFile(importPath, pass)
			if err == nil {
				e.DropTemp(importPath)
			}
			if err == nil && res.Summary != "" {
				importSummary = res.Summary
			}
			return err
		default:
			return e.API.SetSyncPassphrase(pass)
		}
	}, Busy: func(on bool) { d.busy = on }, Refused: func(err error, _ func()) {
		d.failed = e.RefusedText(err)
		if !d.open {
			e.Failed(failed, env.Explained(d.failed))
		}
	}, Done: func(err error) {
		// d is the dialog the job started from, which Escape may have
		// closed meanwhile: its error is then notified instead.
		closed := !d.open
		defer func() {
			if closed && d.err != "" {
				err = env.Explained(d.err)
			}
			if closed {
				e.Failed(failed, err)
			}
		}()
		switch {
		case errors.Is(err, syncfile.ErrWrongPassphrase):
			d.err = i18n.T("同步口令不正确，请重新输入。")
			d.pass = ""
			d.session++
		case err != nil:
			d.failed = err.Error()
		default:
			d.open, d.pass, d.confirm = false, "", ""
			if importSummary != "" {
				ok = importSummary
			}
			if mode == passImport || away() { // else the section shows it
				e.Toast(ok, false)
			}
		}
	}})
}

// passphraseDialog draws the dialog that sets, changes or enters the
// sync passphrase.
func (p *Page) passphraseDialog(c *ui.Context, _ *ui.Theme) {
	d := p.sync.pass
	if d != nil && !d.open && !d.busy {
		p.e.DropTemp(d.importPath)
		p.sync.pass = nil
		d = nil
	}
	if d == nil {
		return
	}
	if p.e.Phone && d.paged { // phonePassPage shows it
		return
	}
	title, intro, okLabel := p.passTexts(d.mode)
	env.Dialog(c.Key("sync-pass"), &d.open, env.DialogOptions{Title: title, Unsaved: d.pass != "" || d.confirm != "",
		OK:      &env.Btn{Label: okLabel, Busy: d.busy, Disabled: d.pass == "", OnClick: p.submitPass}, // the work runs off the UI thread
		Working: i18n.T("正在处理"), Enter: true, Err: d.failed},
		func() {
			dialogNote(c, intro)
			if d.mode.needsConfirm() {
				env.Text(c, env.TextCaption, passDanger()).TextColor(env.Tokens(c).BadText)
			}
			p.passRows(c, d)
		}, nil)
}
