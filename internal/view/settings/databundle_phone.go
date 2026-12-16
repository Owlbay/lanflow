// 数据包 on a phone (specs/data-bundle-sync): the same entries as the
// desktop — move the local file subscriptions, aggregate subscriptions
// and templates to the sync folder, export them to a .lanflow file,
// import one — and the plan to confirm, as pages pushed inside 常规.
// The plan is one column of cards for a narrow screen, its batch choices
// on top; nothing is written before 确认.

package settings

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
	"lanflow/internal/view/env"
)

// The choices of an item (syncfile.DataChoice) and the states of a plan
// item (syncfile.DataState), as the API passes them.
const (
	dbKeepLocal = "keepLocal"
	dbUseRemote = "useRemote"
	dbKeepBoth  = "keepBoth"
	dbSkip      = "skip"
)

// dataPhoneUI is the state of 数据包 on a phone. Guarded by Page.mu where
// a goroutine touches it.
type dataPhoneUI struct {
	busy    bool
	show    string // a page a goroutine asks for: "plan", "pass", "result"
	plan    model.DataPlan
	choices map[string]string // item key → choice
	decided map[string]bool   // conflicts the user has chosen on
	pack    string            // the .lanflow being imported; "" for a sync plan
	pass    string            // its passphrase
	passErr string
	result  model.DataApplyResult

	exp struct {
		pass, pass2 string
		secrets     bool
		err         string
	}
}

// dbGroup is a group of a plan: its title and the states it holds.
type dbGroup struct {
	title  string
	states []string
}

func dbGroups() []dbGroup {
	return []dbGroup{
		{i18n.T("冲突"), []string{"conflict", "kindMismatch"}},
		{i18n.T("将上传"), []string{"localOnly", "localChanged"}},
		{i18n.T("将下载"), []string{"remoteOnly", "remoteChanged"}},
		{i18n.T("将删除"), []string{"localDeleted", "remoteDeleted"}},
		{i18n.T("已一致"), []string{"same"}},
		{i18n.T("有问题"), []string{"tooLarge", "incomplete"}},
	}
}

func dbIsConflict(st string) bool {
	return st == string(syncfile.DataConflict) || st == string(syncfile.DataKindMismatch)
}

// dbChoiceNames returns the names of the choices and their values; the
// remote side is the file when a .lanflow is imported.
func dbChoiceNames(pack bool) (names, vals []string) {
	remote := i18n.T("使用云端")
	if pack {
		remote = i18n.T("使用导入文件")
	}
	return []string{i18n.T("保留本机"), remote, i18n.T("两份都保留"), i18n.T("跳过")},
		[]string{dbKeepLocal, dbUseRemote, dbKeepBoth, dbSkip}
}

func dbKindName(kind string) string {
	switch kind {
	case "local":
		return i18n.T("本地订阅")
	case "aggregate":
		return i18n.T("聚合订阅")
	case "template":
		return i18n.T("聚合模板")
	case "content":
		return i18n.T("订阅内容")
	}
	return kind
}

func dbStateName(st string) string {
	switch st {
	case "conflict":
		return i18n.T("两边都改了")
	case "kindMismatch":
		return i18n.T("两边的类型不同")
	case "localOnly":
		return i18n.T("仅在本机")
	case "localChanged":
		return i18n.T("本机已修改")
	case "remoteOnly":
		return i18n.T("仅在云端")
	case "remoteChanged":
		return i18n.T("云端已修改")
	case "localDeleted":
		return i18n.T("本机已删除")
	case "remoteDeleted":
		return i18n.T("云端已删除")
	case "same":
		return i18n.T("已一致")
	case "tooLarge":
		return i18n.T("超出大小上限")
	case "incomplete":
		return i18n.T("文件未下载完整")
	}
	return st
}

// dbPackFilter is the file type of an export pack.
func dbPackFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: i18n.T("澜流数据包"), Extensions: []string{"lanflow"}}}
}

// phoneDataBundle is 数据包 in 常规: move the data to the sync folder (or
// iCloud), 导出… and 导入…, and the pages a goroutine asks for.
func (p *Page) phoneDataBundle(c *ui.Context) {
	e := p.e
	st := e.API.ConfigSyncStatus()
	p.dbpShow()
	p.mu.Lock()
	busy := p.dbp.busy
	p.mu.Unlock()
	foot := i18n.T("本地文件订阅、聚合订阅和聚合模板不在 lanflow.yaml 里；迁移后其他设备开启同步即可使用。内容已加密，需要先设置同步口令")
	phoneBlock(c, i18n.T("数据包"), foot, func() {
		if st.Path != "" {
			// Shared with the desktop's checkbox; ticked by default.
			p.switchRow(c, i18n.T("包含链接订阅的已下载内容"), "", p.sync.data.includeContent, func(on bool) {
				p.sync.data.includeContent = on
			})
			label := i18n.T("同步数据到同步文件夹…")
			// ICloudAvailable is false where there is no iCloud Drive
			// client (Android, Linux), so the entry never names iCloud there.
			if st.Mode == model.SyncICloud && st.ICloudAvailable {
				label = i18n.T("迁移数据到 iCloud…")
			}
			if env.ActionRow(c, label, false, busy).Clicked() {
				go p.dbpSyncPlan()
			}
		}
		if st.Path != "" && st.Data.Unverified != "" {
			infoRow(c, i18n.T("数据包清单未验证"), i18n.Tf("%s查看计划并确认。", st.Data.Unverified), "")
			if env.ActionRow(c, i18n.T("查看计划…"), false, busy).Clicked() {
				go p.dbpSyncPlan()
			}
		}
		if env.ActionRow(c, i18n.T("导出数据包…"), false, busy).Clicked() {
			p.dbp.exp.pass, p.dbp.exp.pass2, p.dbp.exp.err = "", "", ""
			p.pushPage(i18n.T("导出数据包"), p.phoneDataExport)
		}
		if env.ActionRow(c, i18n.T("导入数据包…"), false, busy).Clicked() {
			go p.dbpPickImport()
		}
	})
}

// dbpShow pushes the page a goroutine asked for (also from a pushed
// page, which replaces it); true when it did.
func (p *Page) dbpShow() bool {
	p.mu.Lock()
	show := p.dbp.show
	p.dbp.show = ""
	p.mu.Unlock()
	switch show {
	case "plan":
		p.pushPage(i18n.T("检查数据"), p.phoneDataPlan)
	case "pass":
		p.pushPage(i18n.T("输入口令"), p.phoneDataPass)
	case "result":
		p.pushPage(i18n.T("数据已处理"), p.phoneDataResult)
	default:
		return false
	}
	p.e.Redraw()
	return true
}

// dbpBegin takes the busy flag; false when a job is already running.
func (p *Page) dbpBegin() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dbp.busy {
		return false
	}
	p.dbp.busy = true
	return true
}

func (p *Page) dbpEnd() {
	p.mu.Lock()
	p.dbp.busy = false
	p.mu.Unlock()
	p.e.Redraw()
}

// dbpSetPlan keeps plan with the defaults as the choices; conflicts are
// still undecided.
func (p *Page) dbpSetPlan(plan model.DataPlan, pack string) {
	p.mu.Lock()
	p.dbp.plan = plan
	p.dbp.pack = pack
	p.dbp.choices = map[string]string{}
	p.dbp.decided = map[string]bool{}
	for _, it := range plan.Items {
		p.dbp.choices[it.Key] = valueOr(it.Default, dbSkip)
	}
	p.dbp.show = "plan"
	p.mu.Unlock()
}

// dbpSyncPlan plans the sync folder's data; nothing is written.
func (p *Page) dbpSyncPlan() {
	if !p.dbpBegin() {
		return
	}
	defer p.dbpEnd()
	p.mu.Lock()
	include := p.sync.data.includeContent
	p.mu.Unlock()
	plan, err := p.e.API.DataBundlePlan(include)
	if err != nil {
		p.e.Toast(err.Error(), true)
		return
	}
	p.dbpSetPlan(plan, "")
}

// dbpPickImport picks a .lanflow and plans its import; the passphrase is
// asked for when the file needs one.
func (p *Page) dbpPickImport() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("导入数据包"),
		Message: i18n.T("选择用「导出数据包…」保存的 .lanflow 文件。导入前会先列出与本机的差异，由你确认。"),
		Filters: dbPackFilter(),
	})
	if err != nil || len(paths) == 0 {
		return
	}
	p.mu.Lock()
	p.dbp.pass, p.dbp.passErr = "", ""
	p.mu.Unlock()
	p.dbpImportPlan(paths[0], "")
}

func (p *Page) dbpImportPlan(path, pass string) {
	if !p.dbpBegin() {
		return
	}
	defer p.dbpEnd()
	plan, err := p.e.API.ImportLanflowPackPlan(path, pass)
	if err != nil {
		switch {
		case isErr(err, syncfile.ErrBackupPassphraseRequired), isErr(err, syncfile.ErrBackupWrongPassphrase):
			p.mu.Lock()
			p.dbp.pack = path
			p.dbp.passErr = ""
			if pass != "" {
				p.dbp.passErr = err.Error()
			}
			p.dbp.show = "pass"
			p.mu.Unlock()
		default:
			p.e.Toast(err.Error(), true)
		}
		return
	}
	p.dbpSetPlan(plan, path)
}

// isErr reports whether err is target, also when it came over the RPC as
// its text only.
func isErr(err, target error) bool {
	return errors.Is(err, target) || err.Error() == target.Error()
}

// phoneDataPass asks for the passphrase of the file being imported.
func (p *Page) phoneDataPass(c *ui.Context) {
	if p.dbpShow() {
		return
	}
	phoneFoot(c, i18n.T("这个文件已加密，输入导出时设置的口令。"))
	phoneGroup(c, func() {
		phoneField(c, "dbp-pass", i18n.T("导出口令"), i18n.T("导出口令"), &p.dbp.pass, true, false)
	})
	if p.dbp.passErr != "" {
		phoneDangerNote(c, p.dbp.passErr)
	}
	phoneActions(c, func() {
		if env.ActionRow(c, i18n.T("继续"), false, p.dbp.pass == "").Clicked() {
			path, pass := p.dbp.pack, p.dbp.pass
			p.sub = nil
			go p.dbpImportPlan(path, pass)
		}
	})
}

// phoneDataPlan is the plan as one column of cards: the batch choices on
// top, then a group of items each with its state and, where there is one,
// its choice. 确认 waits until every conflict has been chosen on.
func (p *Page) phoneDataPlan(c *ui.Context) {
	if p.dbpShow() {
		return
	}
	t := c.Theme()
	p.mu.Lock()
	plan, pack := p.dbp.plan, p.dbp.pack != ""
	p.mu.Unlock()
	names, vals := dbChoiceNames(pack)

	conflicts, open, changes := 0, 0, 0
	for _, it := range plan.Items {
		if dbIsConflict(it.State) {
			conflicts++
			if !p.dbp.decided[it.Key] {
				open++
			}
		}
		if it.State != "same" && p.dbp.choices[it.Key] != dbSkip {
			changes++
		}
	}
	if len(plan.Items) == 0 {
		phoneFoot(c, i18n.T("没有需要同步的数据。"))
	}
	for _, w := range plan.Warnings {
		ui.Text(c, w).FontSize(12).TextColor(t.Warning).PaddingX(14)
	}
	if conflicts > 0 {
		phoneBlock(c, i18n.Tf("批量处理 %d 项冲突", conflicts), i18n.T("也可以在下面逐项选择；每个冲突都要选过才能确认"), func() {
			for i, v := range vals[:3] {
				if env.ActionRow(c, names[i], false, false).Clicked() {
					p.dbpBatch(v)
				}
			}
		})
	}
	for _, g := range dbGroups() {
		var items []model.DataPlanItem
		for _, it := range plan.Items {
			for _, s := range g.states {
				if it.State == s {
					items = append(items, it)
				}
			}
		}
		if len(items) == 0 {
			continue
		}
		phoneBlock(c, i18n.Tf("%s（%d）", g.title, len(items)), "", func() {
			for _, it := range items {
				it := it
				ui.Column(c.Key("dbi-" + it.Key)).FillWidth().Children(func() {
					p.dbpItem(c, it, names, vals)
				})
			}
		})
	}
	foot := ""
	if open > 0 {
		foot = i18n.Tf("还有 %d 项冲突没有选择", open)
	}
	phoneBlock(c, "", foot, func() {
		if env.ActionRow(c, i18n.T("确认并应用"), false, open > 0 || p.dbpBusy()).Clicked() {
			p.dbpConfirm(changes)
		}
	})
}

func (p *Page) dbpBusy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dbp.busy
}

// dbpItem is a card: the name, its kind and state under it, the problems,
// and the choice as a row that pushes the list of what is allowed.
func (p *Page) dbpItem(c *ui.Context, it model.DataPlanItem, names, vals []string) {
	t := c.Theme()
	desc := dbKindName(it.Kind) + " · " + dbStateName(it.State)
	if it.State == "kindMismatch" && it.RemoteKind != "" {
		desc += " (" + dbKindName(it.Kind) + " ↔ " + dbKindName(it.RemoteKind) + ")"
	}
	cur := valueOr(p.dbp.choices[it.Key], dbSkip)
	if len(it.Allowed) <= 1 || it.State == "same" {
		p.e.Kit.Row(c, valueOr(it.Name, it.ID), desc, nil)
	} else {
		var opts []string
		for i, v := range vals {
			for _, a := range it.Allowed {
				if a == v {
					opts = append(opts, names[i])
				}
			}
		}
		value := mapName(cur, vals, names)
		if dbIsConflict(it.State) && !p.dbp.decided[it.Key] {
			value = i18n.T("请选择")
		}
		key := it.Key
		p.selectRow(c, valueOr(it.Name, it.ID), desc, value, opts, func(v string) {
			p.mu.Lock()
			p.dbp.choices[key] = mapValue(v, names, vals)
			p.dbp.decided[key] = true
			p.mu.Unlock()
		})
	}
	for _, pr := range it.Problems {
		ui.Text(c, pr).FontSize(12).TextColor(t.Danger).PaddingX(14)
	}
}

// dbpBatch sets choice on every conflict that allows it.
func (p *Page) dbpBatch(choice string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, it := range p.dbp.plan.Items {
		if !dbIsConflict(it.State) {
			continue
		}
		for _, a := range it.Allowed {
			if a == choice {
				p.dbp.choices[it.Key] = choice
				p.dbp.decided[it.Key] = true
			}
		}
	}
}

// dbpConfirm asks, then applies the plan as chosen.
func (p *Page) dbpConfirm(changes int) {
	e := p.e
	p.mu.Lock()
	plan, pack := p.dbp.plan, p.dbp.pack
	choices := map[string]string{}
	for k, v := range p.dbp.choices {
		choices[k] = v
	}
	p.mu.Unlock()
	body := i18n.Tf("将按所选处理 %d 项；会被覆盖的内容先备份到本机的 sync-backups 目录。", changes)
	e.Confirm(i18n.T("应用这些更改？"), body, i18n.T("应用"), false, func() {
		go func() {
			if !p.dbpBegin() {
				return
			}
			defer p.dbpEnd()
			var res model.DataApplyResult
			var err error
			if pack != "" {
				res, err = e.API.ImportLanflowPackApply(plan.ID, choices)
			} else {
				res, err = e.API.DataBundleApply(plan.ID, choices)
			}
			if err != nil {
				e.Toast(err.Error(), true)
				return
			}
			p.mu.Lock()
			p.dbp.result = res
			p.dbp.show = "result"
			p.mu.Unlock()
		}()
	})
}

// phoneDataResult shows what the apply did and where the backup is.
func (p *Page) phoneDataResult(c *ui.Context) {
	if p.dbpShow() {
		return
	}
	p.mu.Lock()
	res := p.dbp.result
	p.mu.Unlock()
	phoneGroup(c, func() {
		infoRow(c, i18n.T("已应用"), "", i18n.Tf("%d 项", res.Applied))
		infoRow(c, i18n.T("已跳过"), "", i18n.Tf("%d 项", res.Skipped))
		if res.BackupDir != "" {
			infoRow(c, i18n.T("备份位置"), res.BackupDir, "")
		}
	})
	for _, msg := range res.Errors {
		phoneDangerNote(c, msg)
	}
	phoneActions(c, func() {
		if env.ActionRow(c, i18n.T("完成"), false, false).Clicked() {
			p.sub = nil
		}
	})
}

// phoneDataExport is the page of 导出数据包: whether to take the links
// and credentials, the passphrase that seals the file (empty exports it
// in plain, which is confirmed).
func (p *Page) phoneDataExport(c *ui.Context) {
	t := c.Theme()
	x := &p.dbp.exp
	phoneFoot(c, i18n.T("把全部设置连同本地订阅、聚合订阅和聚合模板打包成一个 .lanflow 文件，可在任意平台导入。"))
	phoneGroup(c, func() {
		label := i18n.T("包含订阅链接与手动节点")
		p.e.Kit.Row(c, label, "", func() { ui.Switch(c.Key("dbp-secrets"), &x.secrets).Label(label) })
	})
	if x.secrets {
		ui.Text(c, i18n.T("订阅链接与手动节点含有你的访问令牌或凭据，导出的文件请勿分享给他人。")).FontSize(12).TextColor(t.Warning).PaddingX(14)
	}
	phoneSpacer(c)
	phoneGroup(c, func() {
		phoneField(c, "dbp-xpass", i18n.T("导出口令"), i18n.T("导出口令（至少 8 个字符）"), &x.pass, true, false)
		phoneField(c, "dbp-xpass2", i18n.T("再输入一次"), i18n.T("再输入一次"), &x.pass2, true, false)
	})
	phoneFoot(c, i18n.T("文件用这个口令加密；留空则以明文导出，数据包里的订阅内容和凭据不再受保护。"))
	if x.err != "" {
		phoneDangerNote(c, x.err)
	}
	phoneActions(c, func() {
		if env.ActionRow(c, i18n.T("导出…"), false, p.dbpBusy()).Clicked() {
			p.dbpExportClick()
		}
	})
}

// dbpExportClick checks the passphrase, confirms a plain export, then
// asks where to save.
func (p *Page) dbpExportClick() {
	x := &p.dbp.exp
	x.err = ""
	pass, secrets := x.pass, x.secrets
	switch {
	case pass != x.pass2:
		x.err = i18n.T("两次输入的口令不一致")
		return
	case pass != "" && len([]rune(pass)) < 8:
		x.err = i18n.T("导出口令至少需要 8 个字符")
		return
	case pass == "":
		p.e.Confirm(i18n.T("明文导出？"), i18n.T("没有口令，数据包里的订阅内容和凭据不会加密，任何拿到文件的人都能读取。"), i18n.T("明文导出"), true, func() {
			p.sub = nil
			go p.dbpExport("", secrets)
		})
		return
	}
	p.sub = nil
	go p.dbpExport(pass, secrets)
}

func (p *Page) dbpExport(pass string, secrets bool) {
	e := p.e
	if !p.dbpBegin() {
		return
	}
	defer p.dbpEnd()
	// A phone's save dialog only gives a path in the app's temp folder:
	// the file is made there, then handed to the system's picker (Files,
	// the storage access framework) and removed, since a plain export
	// holds credentials.
	const name = "lanflow.lanflow"
	saved, err := func() (string, error) {
		dir, err := os.MkdirTemp("", "lanflow-pack")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir)
		tmp := filepath.Join(dir, name)
		if err := e.API.ExportLanflowPack(tmp, pass, secrets); err != nil {
			return "", err
		}
		return mygo.Dialog.SaveCopy(tmp, name)
	}()
	switch {
	case err != nil:
		e.Toast(err.Error(), true)
	case saved != "": // "" is a cancel
		e.Toast(i18n.T("数据包已导出"), false)
	}
	p.mu.Lock()
	p.dbp.exp.pass, p.dbp.exp.pass2 = "", ""
	p.mu.Unlock()
}
