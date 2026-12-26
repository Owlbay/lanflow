// 数据包 on a phone (specs/data-bundle-sync): the same entries as the
// desktop — move the local file subscriptions, aggregate subscriptions
// and templates to the sync folder, export them to a .lanflow file,
// import one — and the plan to confirm, as pages pushed inside 常规.
// The plan is one column of cards for a narrow screen, its batch choices
// on top; nothing is written before 确认.

package settings

import (
	"errors"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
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
		errAgain    bool // it is about the passphrase typed again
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
	return []mygo.FileFilter{{Name: i18n.T("Lanflow 数据包"), Extensions: []string{"lanflow"}}}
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
	foot := ""
	if st.Path != "" {
		foot = i18n.T("把本地文件订阅、聚合订阅和聚合模板加密后放进同步文件夹，供其他设备使用；需要先设置同步口令")
	}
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
			if actionRow(c, label, false, busy).Clicked() {
				p.dbpSyncPlan()
			}
		}
		if st.Path != "" && st.Data.Unverified != "" {
			infoRow(c, i18n.T("数据包清单未验证"), i18n.Tf("%s查看计划并确认。", st.Data.Unverified), "")
			if actionRow(c, i18n.T("查看计划…"), false, busy).Clicked() {
				p.dbpSyncPlan()
			}
		}
		if actionRow(c, i18n.T("导出数据包…"), false, busy).Clicked() {
			p.dbp.exp.pass, p.dbp.exp.pass2, p.dbp.exp.err = "", "", ""
			p.pushPage(i18n.T("导出数据包"), p.phoneDataExport)
		}
		if actionRow(c, i18n.T("导入数据包…"), false, busy).Clicked() {
			go p.dbpPickImport()
		}
	})
}

// dbpShow pushes the page a goroutine asked for (also from a pushed
// page, which replaces it); true when it did.
func (p *Page) dbpShow() bool {
	p.mu.Lock()
	show, pack := p.dbp.show, p.dbp.pack
	p.dbp.show = ""
	p.mu.Unlock()
	switch show {
	case "plan":
		p.pushPage(i18n.T("检查数据"), p.phoneDataPlan)
	case "pass":
		p.pushPage(i18n.T("输入口令"), p.phoneDataPass)
		p.sub.back = func() { p.e.DropTemp(pack) }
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

func (p *Page) dbpEnd() { p.dbpSetBusy(false) }

func (p *Page) dbpSetBusy(on bool) {
	p.mu.Lock()
	p.dbp.busy = on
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
	if p.dbpBusy() {
		return
	}
	p.dbpDropPack("")
	p.mu.Lock()
	include := p.sync.data.includeContent
	p.mu.Unlock()
	var plan model.DataPlan
	p.e.WithKey(env.KeyWork{Name: "data-plan", Do: func() (err error) {
		plan, err = p.e.API.DataBundlePlan(include)
		return err
	}, Busy: p.dbpSetBusy, Done: func(err error) {
		if err != nil {
			p.e.Failed(planFailed(), err)
			return
		}
		p.dbpSetPlan(plan, "")
	}})
}

// dbpPickImport picks a .lanflow and plans its import; the passphrase is
// asked for when the file needs one.
func (p *Page) dbpPickImport() {
	paths, err := p.e.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("导入数据包"),
		Message: i18n.T("选择 .lanflow 文件，应用前会列出与本机的差异。"),
		Filters: dbPackFilter(),
	})
	if err != nil || len(paths) == 0 {
		return
	}
	p.e.OnUI(func() {
		p.mu.Lock()
		p.dbp.pass, p.dbp.passErr = "", ""
		p.mu.Unlock()
		p.dbpImportPlan(paths[0], "")
	})
}

// dbpDropPack drops the file of an import left at its passphrase or at the
// question about the keychain, once the plan of another one, or of the sync
// folder (""), is made.
func (p *Page) dbpDropPack(next string) {
	p.mu.Lock()
	left := p.dbp.pack
	p.mu.Unlock()
	if left != next {
		p.e.DropTemp(left)
	}
}

func (p *Page) dbpImportPlan(path, pass string) {
	if p.dbpBusy() {
		p.e.DropTemp(path)
		return
	}
	p.dbpDropPack(path)
	p.mu.Lock()
	p.dbp.pack = path
	p.mu.Unlock()
	var plan model.DataPlan
	p.e.WithKey(env.KeyWork{Name: "data-import-plan", Do: func() (err error) {
		plan, err = p.e.API.ImportLanflowPackPlan(path, pass)
		return err
	}, Busy: p.dbpSetBusy, Done: func(err error) {
		if err != nil && (isErr(err, syncfile.ErrBackupPassphraseRequired) || isErr(err, syncfile.ErrBackupWrongPassphrase)) {
			p.mu.Lock()
			p.dbp.passErr = "" // read again with the passphrase
			if pass != "" {
				p.dbp.passErr = err.Error()
			}
			p.dbp.show = "pass"
			p.mu.Unlock()
			return
		}
		p.e.DropTemp(path)
		if err != nil {
			p.e.Failed(i18n.T("文件没有导入"), err)
			return
		}
		p.dbpSetPlan(plan, path)
	}})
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
	next := func() {
		path, pass := p.dbp.pack, p.dbp.pass
		p.sub = nil
		p.dbpImportPlan(path, pass)
	}
	env.RowGroup(c, func() {
		if env.RowInput(c, &p.dbp.pass, env.RowInputOptions{Label: i18n.T("导出口令"), Err: p.dbp.passErr}).Password().Submitted() && p.dbp.pass != "" {
			next()
		}
	})
	wideSubmit(c, env.Btn{Kind: env.Primary, Label: i18n.T("继续|授权"), Disabled: p.dbp.pass == "", OnClick: next})
}

// phoneDataPlan is the plan as one column of cards: the batch choices on
// top, then a group of items each with its state and, where there is one,
// its choice. 确认 waits until every conflict has been chosen on.
func (p *Page) phoneDataPlan(c *ui.Context) {
	if p.dbpShow() {
		return
	}
	k := env.Tokens(c)
	p.mu.Lock()
	plan, pack := p.dbp.plan, p.dbp.pack != ""
	p.mu.Unlock()
	names, vals := dbChoiceNames(pack)

	conflicts, open, changes := 0, 0, 0
	var chosen []string // of each conflict
	for _, it := range plan.Items {
		if dbIsConflict(it.State) {
			conflicts++
			one := ""
			if p.dbp.decided[it.Key] {
				one = p.dbp.choices[it.Key]
			} else {
				open++
			}
			chosen = append(chosen, one)
		}
		if it.State != "same" && p.dbp.choices[it.Key] != dbSkip {
			changes++
		}
	}
	if len(plan.Items) == 0 {
		phoneFoot(c, i18n.T("没有需要同步的数据。"))
	}
	for _, w := range plan.Warnings {
		env.Text(c, env.TextCaption, w).TextColor(k.WarnText).PaddingX(4)
	}
	if conflicts > 0 {
		planBatch(c, names[:3], batchValue(chosen, func(one string) string { return mapName(one, vals, names) }), open, func(i int) { p.dbpBatch(vals[i]) })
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
		env.RowGroup(c.Key(g.title), func() {
			for _, it := range items {
				p.dbpItem(c, it, names, vals)
			}
		}, env.RowGroupOptions{Title: i18n.Tf("%s · %d", g.title, len(items))})
	}
	busy := p.dbpBusy()
	wideButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("确认并应用"), Busy: busy, Disabled: open > 0 || busy, OnClick: func() { p.dbpConfirm(changes) }})
}

func (p *Page) dbpBusy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dbp.busy
}

// dbpItem is an item: the name, its kind and state under it, the problems, and
// what to do with it.
func (p *Page) dbpItem(c *ui.Context, it model.DataPlanItem, names, vals []string) {
	desc := dbKindName(it.Kind) + " · " + dbStateName(it.State)
	if it.State == "kindMismatch" && it.RemoteKind != "" {
		desc += " (" + dbKindName(it.Kind) + " ↔ " + dbKindName(it.RemoteKind) + ")"
	}
	var opts []string
	if len(it.Allowed) > 1 && it.State != "same" {
		for i, v := range vals {
			if slices.Contains(it.Allowed, v) {
				opts = append(opts, names[i])
			}
		}
	}
	value := mapName(valueOr(p.dbp.choices[it.Key], dbSkip), vals, names)
	if dbIsConflict(it.State) && !p.dbp.decided[it.Key] {
		value = i18n.T("请选择")
	}
	planRow(c, valueOr(it.Name, it.ID), desc, it.Problems, value, opts, func(v string) {
		p.mu.Lock()
		p.dbp.choices[it.Key] = mapValue(v, names, vals)
		p.dbp.decided[it.Key] = true
		p.mu.Unlock()
	})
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
		if p.dbpBusy() {
			return
		}
		var res model.DataApplyResult
		e.WithKey(env.KeyWork{Name: "data-apply", Do: func() (err error) {
			if pack != "" {
				res, err = e.API.ImportLanflowPackApply(plan.ID, choices)
			} else {
				res, err = e.API.DataBundleApply(plan.ID, choices)
			}
			return err
		}, Busy: func(on bool) {
			p.mu.Lock()
			p.dbp.busy = on
			p.mu.Unlock()
		}, Done: func(err error) {
			if err != nil {
				failed := i18n.T("应用更改没有完成") // some may be
				if isErr(err, app.ErrDataPlanStale) {
					failed = i18n.T("更改没有应用")
				}
				e.Failed(failed, err)
				return
			}
			p.mu.Lock()
			p.dbp.result = res
			p.dbp.show = "result"
			p.mu.Unlock()
		}})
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
	wideButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("完成"), OnClick: func() { p.sub = nil }})
}

// phoneDataExport is the page of 导出数据包: whether to take the links
// and credentials, the passphrase that seals the file (empty exports it
// in plain, which is confirmed).
func (p *Page) phoneDataExport(c *ui.Context) {
	x := &p.dbp.exp
	phoneFoot(c, i18n.T("包含全部设置、本地订阅、聚合订阅和聚合模板，可在任意平台导入。"))
	env.RowGroup(c, func() { env.RowSwitch(c, i18n.T("包含订阅链接与手动节点"), "", &x.secrets) })
	if x.secrets {
		env.Text(c, env.TextCaption, exportWarning()).TextColor(env.Tokens(c).WarnText).PaddingX(4)
	}
	submitted := passphraseRows(c, i18n.T("导出口令"), &x.pass, &x.pass2, x.err, x.errAgain)
	phoneFoot(c, i18n.T("留空则以明文导出，任何拿到文件的人都能读取订阅内容和凭据。"))
	busy := p.dbpBusy()
	if submitted && !busy {
		env.ShowErrors(c)
		p.dbpExportClick()
	}
	wideSubmit(c, env.Btn{Kind: env.Primary, Label: i18n.T("导出…"), Disabled: busy, OnClick: p.dbpExportClick})
}

// dbpExportClick checks the passphrase, confirms a plain export, then
// asks where to save.
func (p *Page) dbpExportClick() {
	x := &p.dbp.exp
	x.err, x.errAgain = "", false
	pass, secrets := x.pass, x.secrets
	switch {
	case pass != x.pass2:
		x.err, x.errAgain = i18n.T("两次输入的口令不一致"), true
		return
	case pass != "" && len([]rune(pass)) < 8:
		x.err = i18n.T("导出口令至少需要 8 个字符")
		return
	case pass == "":
		p.confirmPlainExport(secrets, func() {
			p.readingAll(func() {
				p.sub = nil
				go p.dbpExport("", secrets)
			})
		})
		return
	}
	p.readingAll(func() {
		p.sub = nil
		go p.dbpExport(pass, secrets)
	})
}

func (p *Page) dbpExport(pass string, secrets bool) {
	if !p.dbpBegin() {
		return
	}
	p.mu.Lock()
	p.dbp.exp.pass, p.dbp.exp.pass2 = "", ""
	p.mu.Unlock()
	p.e.Export(env.Export{
		Title:   i18n.T("导出数据包"),
		Name:    "lanflow.lanflow",
		Filters: dbPackFilter(),
		Write:   func(path string) error { return p.e.API.ExportLanflowPack(path, pass, secrets) },
		Done:    p.dbpEnd,
	})
}
