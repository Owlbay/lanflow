package settings

import (
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// 备份与同步 (Settings.WebDAV), in 设置 › 常规: two rows. 「WebDAV 网盘」
// summarises the server and opens the 配置… dialog (server, account,
// password — kept in the system keychain, or obfuscated in the settings
// directory where there is none — remote directory, how many backups to
// keep, automatic backup, 测试连接). 「备份」 shows the last backup, backs up
// now and opens the 管理备份… dialog, which lists the remote backups with
// 恢复 and 删除, each confirmed first. Remote calls run off the UI thread.

func (p *Page) backupSection(c *ui.Context, _ *ui.Theme, s model.Settings) {
	e := p.e
	f := &p.f2
	info := e.API.WebDAVInfo()
	busy := f.davBusy != "" || info.Busy
	w := s.WebDAV
	e.Kit.Section(c, i18n.T("备份与同步"), i18n.T("把设置、覆写、自定义规则和订阅链接备份到 WebDAV 网盘"), func() {
		server := i18n.T("未配置")
		if strings.TrimSpace(w.URL) != "" {
			server = strings.TrimSpace(w.URL)
			if w.User != "" {
				server = w.User + " @ " + server
			}
		}
		e.Kit.Row(c, i18n.T("WebDAV 网盘"), server, func() {
			cardButton(c, i18n.T("配置…"), false, func() { f.davOpen, f.davTested = true, env.RowResult{} })
		})
		last := i18n.T("还没有备份过")
		if !info.LastBackupAt.IsZero() {
			last = i18n.Tf("上次备份：%s", env.FmtDateTime(info.LastBackupAt.Local()))
		}
		if info.LastError != "" {
			last = i18n.Tf("上次自动备份失败：%s", info.LastError)
		}
		// Without a server neither can work; the tooltip says what is missing.
		noServer, tip := strings.TrimSpace(w.URL) == "", ""
		if noServer {
			tip = i18n.T("请先填写 WebDAV 服务器地址。")
		}
		wrapRow(c, i18n.T("备份"), last, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if busy {
					env.Spinner(c, 14, i18n.T("正在处理"))
				}
				cardButton(c, i18n.T("管理备份…"), busy || noServer, func() {
					f.davListOpen = true
					if !f.davListed {
						p.davListJob("list", "", nil, "")
					}
				}).Tooltip(tip)
				cardButton(c, i18n.T("立即备份"), busy || noServer, func() {
					p.davListJob("backup", i18n.T("备份没有完成"), e.API.BackupNow, i18n.T("已备份到 WebDAV"))
				}).Tooltip(tip)
			})
		})
	})
}

// keepDesc says what 保留份数 does, when it deletes at all.
func keepDesc(keep int) string {
	if keep == 0 {
		return ""
	}
	return i18n.T("备份成功后删除更早的备份")
}

// phoneBackup is 备份与同步 on a phone: the 配置… sheet's fields as rows
// in the list, each with its editor behind, then the last backup and the
// actions; the remote backups are a page.
func (p *Page) phoneBackup(c *ui.Context, s model.Settings) {
	e := p.e
	f := &p.f2
	info := e.API.WebDAVInfo()
	busy := f.davBusy != "" || info.Busy
	w := s.WebDAV
	phoneBlock(c, i18n.T("备份与同步"), i18n.T("把设置、覆写、自定义规则和订阅链接备份到 WebDAV 网盘"), func() {
		if p.navRow(c, i18n.T("服务器地址"), "", valueOr(w.URL, i18n.T("未配置"))) {
			p.pushEdit(i18n.T("服务器地址"), i18n.T("例如 https://dav.jianguoyun.com/dav/"), w.URL, func(v string) error {
				v = strings.TrimSpace(v)
				if msg := davURLError(v); msg != "" {
					return errors.New(msg)
				}
				if s := p.current(); v != s.WebDAV.URL {
					s.WebDAV.URL = v
					p.save(s, "", nil)
				}
				return nil
			}, address, placeholderOpt("https://"), doneOpt(i18n.T("保存")))
		}
		if p.navRow(c, i18n.T("用户名"), "", valueOr(w.User, i18n.T("未设置"))) {
			p.pushEdit(i18n.T("用户名"), "", w.User, func(v string) error {
				if s := p.current(); strings.TrimSpace(v) != s.WebDAV.User {
					s.WebDAV.User = strings.TrimSpace(v)
					p.save(s, "", nil)
				}
				return nil
			}, doneOpt(i18n.T("保存")))
		}
		pw := i18n.T("未设置")
		if info.HasPassword {
			pw = i18n.T("已设置")
		}
		if p.navRow(c, i18n.T("密码"), "", pw) {
			f.davPass = ""
			p.pushPage(i18n.T("密码"), p.phoneDavPassword)
		}
		if p.navRow(c, i18n.T("远程目录"), "", valueOr(w.Dir, model.WebDAVDefaultDir)) {
			p.pushEdit(i18n.T("远程目录"), i18n.Tf("留空为 %s", model.WebDAVDefaultDir), w.Dir, func(v string) error {
				if s := p.current(); strings.Trim(strings.TrimSpace(v), "/") != s.WebDAV.Dir {
					s.WebDAV.Dir = strings.Trim(strings.TrimSpace(v), "/")
					p.save(s, "", nil)
				}
				return nil
			}, mono, placeholderOpt(model.WebDAVDefaultDir), doneOpt(i18n.T("保存")))
		}
		keepOpts := []string{i18n.T("全部保留"), "3", "5", "10", "20"}
		keepVals := []int{0, 3, 5, 10, 20}
		keepCur := keepOpts[0]
		for i, v := range keepVals {
			if v == w.Keep {
				keepCur = keepOpts[i]
			}
		}
		p.selectRow(c, i18n.T("保留份数"), keepDesc(w.Keep), keepCur, keepOpts, func(v string) {
			s := p.current()
			for i, o := range keepOpts {
				if o == v {
					s.WebDAV.Keep = keepVals[i]
				}
			}
			p.save(s, "", nil)
		})
		autoOpts := []string{i18n.T("关闭|开关"), i18n.T("每天"), i18n.T("每周")}
		autoVals := []string{"", model.WebDAVDaily, model.WebDAVWeekly}
		p.selectRow(c, i18n.T("自动备份"), i18n.T("仅在 Lanflow 运行时备份"), mapName(w.AutoBackup, autoVals, autoOpts), autoOpts, func(v string) {
			s := p.current()
			s.WebDAV.AutoBackup = mapValue(v, autoOpts, autoVals)
			p.save(s, "", nil)
		})
	})
	last := i18n.T("还没有备份过")
	if !info.LastBackupAt.IsZero() {
		last = i18n.Tf("上次备份：%s", env.FmtDateTime(info.LastBackupAt.Local()))
	}
	if info.LastError != "" {
		last = i18n.Tf("上次自动备份失败：%s", info.LastError)
	}
	if busy {
		last = i18n.T("正在处理")
	}
	phoneBlock(c, "", last, func() {
		if actionRow(c, i18n.T("立即备份"), false, busy).Clicked() {
			p.davListJob("backup", i18n.T("备份没有完成"), e.API.BackupNow, i18n.T("已备份到 WebDAV"))
		}
		if actionRow(c, i18n.T("测试连接"), false, busy).Clicked() {
			p.davTest()
		}
		if p.navRow(c, i18n.T("服务器上的备份"), "", "") {
			p.pushPage(i18n.T("服务器上的备份"), p.phoneBackupList)
			if !f.davListed && !busy {
				p.davListJob("list", "", nil, "")
			}
		}
	})
}

// mobilePasswordStore says where iOS and Android keep the WebDAV password.
func mobilePasswordStore(info model.WebDAVInfo) string {
	if info.PasswordStore == model.PasswordStoreFile {
		return i18n.T("本机没有可用的安全存储：密码经混淆后保存在应用的数据目录，并非加密")
	}
	return i18n.T("保存在本机的安全存储中")
}

// phoneDavPassword is the WebDAV password's page on a phone: a new one
// to type and 保存, 清除 when one is set.
func (p *Page) phoneDavPassword(c *ui.Context) {
	e := p.e
	f := &p.f2
	info := e.API.WebDAVInfo()
	ph := i18n.T("输入新密码")
	if info.HasPassword {
		ph = "••••••••"
	}
	save := func() { p.phoneSaveDavPassword(f.davPass) }
	env.RowGroup(c, func() {
		if env.RowInput(c, &f.davPass, env.RowInputOptions{Label: i18n.T("密码"), Placeholder: ph}).Password().Submitted() && f.davPass != "" {
			save()
		}
	}, env.RowGroupOptions{Note: davPasswordNote(e, info)})
	wideSubmit(c, env.Btn{Kind: env.Primary, Label: i18n.T("保存"), Disabled: f.davPass == "", OnClick: save})
	if info.HasPassword || p.lost(model.UnreadableWebDAV) {
		env.RowGroup(c.Key("clear"), func() {
			env.RowAction(c, env.Btn{Kind: env.Danger, Label: i18n.T("清除密码"), OnClick: func() {
				p.sub = nil
				p.setDavPassword("", nil)
			}})
		})
	}
}

// phoneSaveDavPassword stores pw and closes its page then.
func (p *Page) phoneSaveDavPassword(pw string) {
	page := p.sub
	p.setDavPassword(pw, func() {
		if p.sub == page {
			p.sub = nil
		}
	})
}

// setDavPassword stores pw, or with "" forgets the one stored. Until it is
// stored it stays in its field; saved runs then, nil for nothing.
func (p *Page) setDavPassword(pw string, saved func()) {
	e, f := p.e, &p.f2
	f.davEdits++
	e.WithKey(env.KeyWork{Name: "webdav-password", Do: func() error { return e.API.SetWebDAVPassword(pw) }, Done: func(err error) {
		f.davEdits++                                   // which of the two a test since had is not known
		if err == nil && pw != "" && f.davPass == pw { // not another typed since
			f.davPass = ""
			f.davPassSession++
		}
		if err == nil && saved != nil {
			saved()
		}
		failed := i18n.T("密码没有保存")
		if pw == "" {
			failed = i18n.T("密码没有清除")
		}
		e.Failed(failed, err) // else its field shows it
	}})
}

// phoneBackupList is 管理备份… on a phone, a page of what backupListDialog has.
func (p *Page) phoneBackupList(c *ui.Context) {
	p.backupList(c, p.f2.davBusy != "" || p.e.API.WebDAVInfo().Busy, phoneFoot)
}

// backupList is 刷新 and the remote backups; say draws a line on them.
func (p *Page) backupList(c *ui.Context, busy bool, say func(c *ui.Context, text string)) {
	f := &p.f2
	env.RowGroup(c.Key("refresh"), func() {
		env.RowAction(c, env.Btn{Label: i18n.T("刷新"), Busy: busy, OnClick: func() { p.davListJob("list", "", nil, "") }})
	})
	if f.davErr != "" {
		errorText(c, f.davErr)
	}
	switch {
	case !f.davListed && f.davErr != "":
	case !f.davListed:
		say(c, i18n.T("正在读取服务器上的备份…"))
	case len(f.davBackups) == 0:
		say(c, i18n.T("服务器上还没有备份"))
	default:
		env.RowGroup(c.Key("backups"), func() {
			for _, b := range f.davBackups {
				p.backupRow(c, b, busy)
			}
		})
	}
}

// davPasswordNote says where the WebDAV password is kept.
func davPasswordNote(e *env.Env, info model.WebDAVInfo) string {
	file := info.PasswordStore == model.PasswordStoreFile
	switch {
	case e.Mobile:
		return mobilePasswordStore(info)
	case e.Mac && file:
		return i18n.T("本机没有可用的钥匙串：密码保存在设置目录（仅当前用户可读），没有加密")
	case !e.Windows && !file:
		return i18n.T("保存在本机的安全存储中")
	case file:
		return i18n.T("本机没有可用的凭据管理器：密码保存在设置目录（仅当前用户可读），没有加密")
	}
	return i18n.T("保存在系统凭据管理器中")
}

// backupConfigDialog is the 配置… dialog. Its fields save as they commit, and
// as it closes; 测试连接 is its last row, which says what came of it.
func (p *Page) backupConfigDialog(c *ui.Context, _ *ui.Theme, s model.Settings, info model.WebDAVInfo, busy bool) {
	e := p.e
	f := &p.f2
	if !f.davOpen {
		return
	}
	w := s.WebDAV
	save := func() { p.save(s, "", nil) }
	edits := func(in ui.Element) ui.Element {
		if in.Changed() {
			f.davEdits++
		}
		return in
	}
	env.Dialog(c.Key("dav-config"), &f.davOpen, env.DialogOptions{Title: i18n.T("WebDAV 网盘|标题")}, func() {
		f.davFields.view(c, func() {
			env.RowGroup(c, func() {
				edits(env.AddressKeys(f.davFields.row(c, &f.davURL, w.URL, env.RowInputOptions{Label: i18n.T("服务器地址"), Placeholder: "https://dav.example.com/dav/"}, func(v string) string {
					if wrong := davURLError(v); wrong != "" {
						return wrong
					}
					s.WebDAV.URL = v
					save()
					return ""
				})))
				edits(f.davFields.row(c, &f.davUser, w.User, env.RowInputOptions{Label: i18n.T("用户名")}, func(v string) string {
					s.WebDAV.User = v
					save()
					return ""
				}).Autocorrect(false).Capitalize(ui.CapitalizeNone))
			})
			env.RowGroup(c, func() {
				secretRow(c, i18n.T("密码"), i18n.T("输入新密码"), f.davPassSession, &f.davPass, info.HasPassword, func() { p.setDavPassword(f.davPass, nil) })
				if info.HasPassword || p.lost(model.UnreadableWebDAV) {
					env.RowAction(c, env.Btn{Label: i18n.T("清除密码"), OnClick: func() { p.setDavPassword("", nil) }})
				}
			}, env.RowGroupOptions{Note: davPasswordNote(e, info)})
			var notes []string
			if d := keepDesc(w.Keep); d != "" {
				notes = append(notes, d)
			}
			if w.AutoBackup != "" {
				notes = append(notes, i18n.T("仅在 Lanflow 运行时备份"))
			}
			env.RowGroup(c, func() {
				edits(f.davFields.row(c, &f.davDir, w.Dir, env.RowInputOptions{Label: i18n.T("远程目录"), Placeholder: i18n.Tf("留空为 %s", model.WebDAVDefaultDir)}, func(v string) string {
					s.WebDAV.Dir = strings.Trim(v, "/")
					save()
					return ""
				}).Autocorrect(false).Capitalize(ui.CapitalizeNone))
				keepVals := []int{0, 3, 5, 10, 20}
				env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("保留份数"), Value: keepName(w.Keep),
					Options: []string{keepName(0), "3", "5", "10", "20"}, OnPick: func(i int) {
						s.WebDAV.Keep = keepVals[i]
						p.save(s, "", nil)
					}})
				autoOpts := []string{i18n.T("关闭|开关"), i18n.T("每天"), i18n.T("每周")}
				autoVals := []string{"", model.WebDAVDaily, model.WebDAVWeekly}
				env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("自动备份"), Value: mapName(w.AutoBackup, autoVals, autoOpts),
					Options: autoOpts, OnPick: func(i int) {
						s.WebDAV.AutoBackup = autoVals[i]
						p.save(s, "", nil)
					}})
			}, env.RowGroupOptions{Note: strings.Join(notes, "\n")})
			tested := f.davTested
			if f.davTestedOf != f.davConfig(w) {
				tested = env.RowResult{}
			}
			env.RowGroup(c, func() {
				env.RowAction(c, env.Btn{Label: i18n.T("测试连接"), Busy: f.davBusy == "test", Disabled: busy && f.davBusy != "test", OnClick: func() {
					if !f.davFields.save() {
						env.ShowErrors(c)
						return
					}
					p.davTest()
				}}, tested)
				if f.davTestedLAN && tested.Failed {
					env.RowAction(c.Key("lan"), env.Btn{Label: e.OpenSettingsLabel(), OnClick: func() { e.OpenPermissionSettings(perm.LocalNetwork) }})
				}
			})
		})
	}, nil)
	f.davFields.closing(c, &f.davOpen)
}

// keepName is a number of backups to keep as its choice says it.
func keepName(n int) string {
	if n == 0 {
		return i18n.T("全部保留")
	}
	return strconv.Itoa(n)
}

// backupListDialog is the 管理备份… dialog.
func (p *Page) backupListDialog(c *ui.Context, _ *ui.Theme, busy bool) {
	f := &p.f2
	if !f.davListOpen {
		return
	}
	env.Dialog(c.Key("dav-list"), &f.davListOpen, env.DialogOptions{Title: i18n.T("服务器上的备份"), Width: env.DialogWideWidth}, func() {
		env.DialogFields(c, 12, func() {
			p.backupList(c, busy, dialogNote)
		})
	}, nil)
}

// backupRow is one remote backup, with 恢复 and 删除 in its ⋯.
func (p *Page) backupRow(c *ui.Context, b model.WebDAVBackup, busy bool) {
	e := p.e
	when := env.FmtDateTime(b.Modified.Local())
	desc := when
	if b.Size > 0 {
		desc += " · " + env.FmtBytes(b.Size)
	}
	env.RowOf(c, b.Name).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			env.Text(c, env.TextBody, b.Name)
			env.Num(c, env.TextCaption, desc).TextColor(env.Tokens(c).Muted)
		})
		more := env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多"), Disabled: busy}).Description(b.Name)
		env.Menu(c, more, func(m *ui.Menu) {
			if env.Item(m, i18n.T("恢复")).Chosen() {
				e.Confirm(i18n.Tf("恢复 %s 的备份？", when), i18n.T("会替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。"), i18n.T("恢复"), false, func() {
					summary := ""
					p.davJobThen("restore", func() string { return i18n.T("备份没有恢复") }, func() (err error) {
						summary, err = e.API.RestoreBackup(b.Name)
						return err
					}, func() { e.Toast(summary, false) })
				})
			}
			if env.DeleteItem(m, i18n.T("删除")).Chosen() {
				e.Confirm(i18n.Tf("删除 %s 的备份？", when), i18n.T("此操作无法撤销。"), i18n.T("删除"), true, func() {
					p.davListJob("delete", i18n.T("备份没有删除"), func() error { return e.API.DeleteBackup(b.Name) }, i18n.T("备份已删除"))
				})
			}
		}, env.MenuOptions{End: true})
	})
}

// davURLError says what is wrong with v as the server's address, "" when
// nothing is; an empty one is none.
func davURLError(v string) string {
	if v != "" && !httpURL(v) {
		return i18n.T("WebDAV 地址须是以 http:// 或 https:// 开头的完整地址")
	}
	return ""
}

// davConfig is what 测试连接 tests: what came of it holds as long as this is the
// same.
type davConfig struct {
	url, user, dir string
	edits          int // also of the password, which is not here
}

func (f *feat2UI) davConfig(w model.WebDAVSettings) davConfig {
	return davConfig{w.URL, w.User, w.Dir, f.davEdits}
}

// davTest is 测试连接. The service tests what is stored, so the changes
// still being saved come first; when one fails there is nothing to test.
// The dialog's row says what came of it, and without the dialog a toast; nothing
// does if what it tested changed meanwhile.
func (p *Page) davTest() {
	f := &p.f2
	f.davBusy, f.davTested = "test", env.RowResult{}
	edits := f.davEdits
	p.afterSaves(func(err error) {
		if err != nil {
			f.davBusy = ""
			return
		}
		of := f.davConfig(p.e.API.Settings().WebDAV)
		of.edits = edits
		p.e.WithKey(env.KeyWork{Name: "webdav", Do: p.e.API.TestWebDAV, Busy: func(on bool) {
			f.davBusy = ""
			if on {
				f.davBusy = "test"
			}
		}, Refused: func(err error, again func()) {
			if f.davOpen { // the row does it again
				f.davTested, f.davTestedOf, f.davTestedLAN = env.RowResult{Text: p.e.RefusedText(err), Failed: true}, of, false
			} else {
				p.e.NoteRefused("webdav", err, again)
			}
		}, Done: func(err error) {
			if of != f.davConfig(p.e.API.Settings().WebDAV) {
				return
			}
			res := env.RowResult{Text: i18n.T("连接成功，远程目录可用")}
			if err != nil {
				res = env.RowResult{Text: err.Error(), Failed: true}
			}
			switch {
			case f.davOpen:
				f.davTested, f.davTestedOf = res, of
				_, f.davTestedLAN = app.LocalNetworkHost(err)
			case err != nil:
				p.e.Failed(i18n.T("WebDAV 连接失败"), err)
			default:
				p.e.Toast(res.Text, false)
			}
		}})
	})
}

// davJobThen runs one job on the backups and marks the section busy meanwhile;
// done is what a success does, on the UI thread. The busy mark and the error are the page's state:
// they are written there too, not by the job. The error is notified as well,
// titled as failed says then.
func (p *Page) davJobThen(kind string, failed func() string, job func() error, done func()) {
	p.f2.davErr = ""
	p.e.WithKey(env.KeyWork{Name: "webdav", Do: job, Busy: func(on bool) {
		p.f2.davBusy = ""
		if on {
			p.f2.davBusy = kind
		}
	}, Done: func(err error) {
		if err != nil {
			p.f2.davErr = err.Error()
			p.e.Failed(failed(), err)
			return
		}
		if done != nil {
			done()
		}
	}})
}

// davListJob runs first (nil: nothing), which fails as failed, then fetches the
// remote list and shows it.
func (p *Page) davListJob(kind, failed string, first func() error, ok string) {
	var list []model.WebDAVBackup
	var title string
	done := p.sayAway(ok)
	p.davJobThen(kind, func() string { return title }, func() (err error) {
		if first != nil {
			title = failed
			if err = first(); err != nil {
				return err
			}
		}
		title = i18n.T("没能读取服务器上的备份")
		list, err = p.e.API.ListBackups()
		return err
	}, func() {
		p.f2.davBackups, p.f2.davListed = list, true
		if kind == "backup" && p.e.API.WebDAVInfo().LastError != "" {
			p.e.Toast(ok, false) // the page still has the automatic one that failed
			return
		}
		done()
	})
}
