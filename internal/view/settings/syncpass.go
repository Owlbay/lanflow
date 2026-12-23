package settings

import (
	"errors"
	"strconv"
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
	err           string // shown in the dialog: a wrong passphrase keeps it open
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
	if p.sync.pass != nil {
		n = p.sync.pass.session + 1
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
	title, intro, okLabel = i18n.T("设置同步口令"), i18n.T("订阅链接和 WebDAV 密码会用这个口令加密后写进同步文件。其他设备开启同步后输入同一口令即可取回。"), i18n.T("加密")
	switch mode {
	case passChange:
		title, intro, okLabel = i18n.T("修改同步口令"), i18n.T("所有链接会用新口令重新加密并写回同步文件；其他设备读到新文件后，需要输入新口令。"), i18n.T("修改口令")
	case passUnlock:
		title = i18n.T("输入同步口令")
		switch {
		case p.e.Mobile:
			intro = i18n.T("输入在其他设备上设置的同步口令，以解锁同步文件中的订阅链接。口令正确后，链接存入本机的安全存储，之后启动无需再次输入。")
		case p.e.Mac:
			intro = i18n.T("输入在其他设备上设置的同步口令，以解锁同步文件中的订阅链接。口令正确后，链接存入本机钥匙串，之后启动无需再次输入。")
		default:
			intro = i18n.T("输入在其他设备上设置的同步口令，以解锁同步文件中的订阅链接。口令正确后，链接存入本机凭据管理器，之后启动无需再次输入。")
		}
		okLabel = i18n.T("解锁")
	case passImport:
		title = i18n.T("输入同步口令以导入")
		intro = i18n.T("配置文件中的订阅链接或密码已用同步口令加密。输入同步口令即可解密并导入本机。")
		okLabel = i18n.T("导入")
	}
	return title, intro, okLabel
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
		phoneDangerNote(c, i18n.T("口令不会保存在任何地方，澜流也无法找回。口令丢失后，同步文件中的链接无法恢复，只能在各设备上重新输入。同步文件放在第三方云盘上，请使用足够长、不与其他服务共用的口令（至少 8 个字符）。"))
	}
	phoneSpacer(c)
	submitted := false
	phoneGroup(c, func() {
		s := strconv.Itoa(d.session)
		submitted = phoneField(c, "sync-pass-1-"+s, i18n.T("同步口令"), i18n.T("同步口令"), &d.pass, true, d.busy).Submitted()
		if d.mode.needsConfirm() {
			submitted = phoneField(c, "sync-pass-2-"+s, i18n.T("再次输入口令"), i18n.T("再次输入口令"), &d.confirm, true, d.busy).Submitted() || submitted
		}
	})
	if d.err != "" {
		phoneDangerNote(c, d.err)
	}
	if env.Material() {
		ui.Box(c).Margin(6, 0, 0, 0).FillWidth().Children(func() { // design-ok: Android Material 3 手机端规范
			label := okLabel
			if d.busy {
				label = i18n.T("正在处理")
			}
			if env.MaterialPrimaryButton(c, label, d.busy || d.pass == "").Clicked() || submitted {
				p.submitPass()
			}
		})
		return
	}
	phoneSpacer(c)
	phoneGroup(c, func() {
		label := okLabel
		if d.busy {
			label = i18n.T("正在处理")
		}
		if env.ActionRow(c, label, false, d.busy || d.pass == "").Clicked() || submitted {
			p.submitPass()
		}
	})
}

// syncPassphraseRows draws the 用口令加密链接 row and its actions.
func (p *Page) syncPassphraseRows(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	e := p.e
	desc := i18n.T("把订阅链接和 WebDAV 密码用口令加密后写进同步文件，其他设备（包括 Windows）输入同一口令即可取回。口令本身不保存；丢失口令后，文件中的链接无法恢复，只能在各设备上重新输入。")
	if !st.Encrypted {
		if e.Mac {
			desc = i18n.T("关闭时同步文件只写钥匙串引用，另一台设备需要重新输入订阅链接。开启后，链接和 WebDAV 密码用口令加密写进文件；口令丢失后无法恢复这些链接。")
		} else {
			desc = i18n.T("关闭时同步文件只写凭据引用，另一台设备需要重新输入订阅链接。开启后，链接和 WebDAV 密码用口令加密写进文件；口令丢失后无法恢复这些链接。")
		}
	}
	on := st.Encrypted
	if p.boundSwitchRow(c, "sync-seal", i18n.T("用口令加密链接"), desc, &on, busy) {
		if on {
			p.openPassDialog(passSet)
		} else {
			confirmBody := i18n.T("同步文件改回只写钥匙串引用，加密的链接和 WebDAV 密码从文件中移除，本机钥匙串里的派生密钥也会删除。其他设备之后需要自己的钥匙串里有链接，否则要重新输入。")
			doneMsg := i18n.T("已关闭口令加密；同步文件改回钥匙串引用")
			if !e.Mac {
				confirmBody = i18n.T("同步文件改回只写凭据引用，加密的链接和 WebDAV 密码从文件中移除，本机凭据管理器里的派生密钥也会删除。其他设备之后需要自己的凭据存储里有链接，否则要重新输入。")
				doneMsg = i18n.T("已关闭口令加密；同步文件改回凭据引用")
			}
			if e.Mobile {
				confirmBody = i18n.T("同步文件改回只写凭据引用，加密的链接和 WebDAV 密码从文件中移除，本机安全存储里的派生密钥也会删除。其他设备之后需要自己的凭据存储里有链接，否则要重新输入。")
			}
			e.Confirm(i18n.T("关闭口令加密？"),
				confirmBody,
				i18n.T("关闭加密"), true, func() {
					p.syncJob(func() error { return e.API.SetSyncPassphrase("") }, doneMsg)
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
		forgetBody := i18n.T("本机钥匙串中由口令派生的密钥会被删除。本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。")
		if !e.Mac {
			forgetBody = i18n.T("本机凭据管理器中由口令派生的密钥会被删除。本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。")
		}
		if e.Mobile {
			forgetBody = i18n.T("本机安全存储中由口令派生的密钥会被删除。本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。")
		}
		e.Confirm(i18n.T("在本机忘记同步口令？"),
			forgetBody,
			i18n.T("忘记口令"), false, func() {
				p.syncJob(func() error { return e.API.ForgetSyncPassphrase() }, i18n.T("已在本机忘记同步口令"))
			})
	}
	passDesc := i18n.T("已在本机保存由口令派生的密钥，启动时无需再次输入。修改口令后，其他设备需要输入新口令。")
	if env.PhoneUI && e.Phone { // the row says what is kept, each action is a row
		infoRow(c, i18n.T("同步口令"), passDesc, "")
		if env.ActionRow(c, i18n.T("修改口令…"), false, busy).Clicked() {
			p.openPassDialog(passChange)
		}
		if env.ActionRow(c, i18n.T("在本机忘记口令"), false, busy).Clicked() {
			forget()
		}
		return
	}
	e.Kit.Row(c, i18n.T("同步口令"), passDesc, func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Button(c, i18n.T("修改口令…")).Disabled(busy).OnClick(func() { p.openPassDialog(passChange) })
			ui.Button(c, i18n.T("在本机忘记口令")).Disabled(busy).OnClick(forget)
		})
	})
}

// syncLockedRow is the 同步口令 row of a device that has no key for the
// sync file (a new computer, or the passphrase changed elsewhere): the
// place to enter it, right under the switch that shows encryption is on.
func (p *Page) syncLockedRow(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	msg := i18n.Tf("输入同步口令以解锁订阅链接（同步文件中有 %d 项加密的链接或密码，本机还不能读取）。", st.LockedSecrets)
	if st.PassphraseChanged {
		msg = i18n.T("同步口令已在另一台设备上修改。输入新口令以解锁订阅链接；在此之前，本机已有的链接照常使用。")
	}
	if env.PhoneUI && p.e.Phone {
		infoRow(c, i18n.T("同步口令"), msg, "")
		if env.ActionRow(c, i18n.T("输入口令…"), false, busy).Clicked() {
			p.openPassDialog(passUnlock)
		}
		return
	}
	p.e.Kit.Row(c, i18n.T("同步口令"), msg, func() {
		if ui.PrimaryButton(c, i18n.T("输入口令…")).Disabled(busy).Clicked() {
			p.openPassDialog(passUnlock)
		}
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
	switch {
	case pass == "":
		d.err = i18n.T("请输入同步口令。")
	case mode.needsConfirm() && utf8.RuneCountInString(pass) < syncfile.MinPassphraseLen:
		d.err = syncfile.ErrShortPassphrase.Error()
	case mode.needsConfirm() && pass != confirm:
		d.err = i18n.T("两次输入的口令不一致。")
	default:
		d.err, d.busy = "", true
	}
	if !d.busy {
		return
	}
	ok := i18n.T("同步口令正确，已解锁订阅链接")
	switch mode {
	case passSet:
		ok = i18n.T("已用口令加密同步文件中的链接")
	case passChange:
		ok = i18n.T("同步口令已修改；其他设备需要输入新口令")
	case passImport:
		ok = i18n.T("配置已导入")
	}
	var importSummary string
	e.Then(func() error {
		switch mode {
		case passUnlock:
			return e.API.UnlockSync(pass)
		case passImport:
			res, err := e.API.ImportConfigFile(importPath, pass)
			if err == nil && res.Summary != "" {
				importSummary = res.Summary
			}
			return err
		default:
			return e.API.SetSyncPassphrase(pass)
		}
	}, func(err error) {
		// d is the dialog the job started from, which Escape may have
		// closed meanwhile: its error is then toasted instead.
		closed := !d.open
		defer func() {
			if closed && err != nil {
				e.Toast(d.err, true)
			}
		}()
		d.busy = false
		switch {
		case errors.Is(err, syncfile.ErrWrongPassphrase):
			d.err = i18n.T("同步口令不正确，请重新输入。")
			d.pass = ""
			d.session++
		case err != nil:
			d.err = err.Error()
		default:
			d.open, d.pass, d.confirm = false, "", ""
			if importSummary != "" {
				ok = importSummary
			}
			e.Toast(ok, false)
		}
	})
}

// passphraseDialog draws the dialog that sets, changes or enters the
// sync passphrase.
func (p *Page) passphraseDialog(c *ui.Context, t *ui.Theme) {
	d := p.sync.pass
	if d != nil && !d.open && !d.busy {
		p.sync.pass = nil
		d = nil
	}
	if d == nil {
		return
	}
	if p.e.Phone && d.paged { // phonePassPage shows it
		return
	}
	busy, errText, session := d.busy, d.err, d.session
	title, intro, okLabel := p.passTexts(d.mode)
	env.Modal(c, &d.open, func() {
		ui.Column(c.Key("sync-pass")).Width(env.DialogWidth(c, 440)).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(15).FontWeight(600)
			ui.Text(c, intro).FontSize(12).TextColor(t.TextMuted)
			if d.mode.needsConfirm() {
				ui.Text(c, i18n.T("口令不会保存在任何地方，澜流也无法找回。口令丢失后，同步文件中的链接无法恢复，只能在各设备上重新输入。同步文件放在第三方云盘上，请使用足够长、不与其他服务共用的口令（至少 8 个字符）。")).FontSize(12).TextColor(t.Danger)
			}
			key := func(k string) *ui.Context { return c.Key(k + "-" + strconv.Itoa(session)) }
			in := ui.TextInput(key("sync-pass-1"), &d.pass).Password().Disabled(busy).Placeholder(i18n.T("同步口令")).Label(i18n.T("同步口令"))
			submitted := in.Submitted()
			if d.mode.needsConfirm() {
				in2 := ui.TextInput(key("sync-pass-2"), &d.confirm).Password().Disabled(busy).Placeholder(i18n.T("再次输入口令")).Label(i18n.T("再次输入口令"))
				submitted = submitted || in2.Submitted()
			}
			if errText != "" {
				ui.Text(c, errText).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if busy {
					ui.Spinner(c).Label(i18n.T("正在处理")).Size(14, 14)
				}
				ui.Spacer(c)
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Touch).Disabled(busy).Clicked() {
					d.open = false
				}
				if env.DialogButton(ui.PrimaryButton(c, okLabel), p.e.Touch).Disabled(busy || d.pass == "").Clicked() || submitted {
					p.submitPass() // the work runs in e.Run, off the UI thread
				}
			})
		})
	})
}
