package settings

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
	"lanflow/internal/view/env"
)

// 数据包 (specs/data-bundle-sync), in 设置 › 同步 › 配置同步: moving the
// data lanflow.yaml does not carry (local file subscriptions, aggregate
// subscriptions and templates) to the sync folder, exporting everything to
// a .lanflow file and importing one. Every change is a plan first: the
// dialog groups the items (冲突 / 将上传 / 将下载 / 将删除 / 已一致 / 有问题),
// the user picks one of 保留本机 / 使用云端 / 两份都保留 per item or for all
// conflicts at once, and nothing is written until 确认 — which stays
// disabled while a conflict has no choice.
//
// All of the state is read and written on the UI thread; a job's outcome
// arrives through Env.Then.

// dataBundleUI is the data bundle's state in syncUI.
type dataBundleUI struct {
	includeContent bool // 包含链接订阅的已下载内容
	busy           bool // a plan or an apply is running
	plan           *dataPlanDialog
	export         *dataExportDialog
	pass           *dataImportPass
}

// dataPlanDialog is the plan dialog: a plan, and the choices made so far.
// Items not in choices take the plan's default (which for a conflict
// means nothing is chosen yet).
type dataPlanDialog struct {
	open    bool
	plan    model.DataPlan
	choices map[string]string
	err     string
	busy    bool
	pack    bool // an import of a .lanflow file (else a sync folder migration)
}

// dataExportDialog is the 导出 .lanflow dialog.
type dataExportDialog struct {
	open          bool
	pass, confirm string
	plain         bool // no passphrase: the file is readable by anyone
	secrets       bool // links and credentials inside
	err           string
	errAgain      bool // it is about the passphrase typed again
}

// dataImportPass asks the passphrase of an encrypted .lanflow file.
type dataImportPass struct {
	open    bool
	path    string
	pass    string
	err     string
	busy    bool
	session int
}

// dataGroup is a group of plan items.
type dataGroup struct {
	id    string
	title string
	items []model.DataPlanItem
}

// Group ids, in display order.
const (
	dgConflict = "conflict"
	dgUpload   = "upload"
	dgDownload = "download"
	dgDelete   = "delete"
	dgSame     = "same"
	dgProblem  = "problem"
)

func dataGroupTitle(id string) string {
	switch id {
	case dgConflict:
		return i18n.T("冲突")
	case dgUpload:
		return i18n.T("将上传")
	case dgDownload:
		return i18n.T("将下载")
	case dgDelete:
		return i18n.T("将删除")
	case dgSame:
		return i18n.T("已一致")
	}
	return i18n.T("有问题")
}

// dataGroupOf is the group a plan item's state belongs to.
func dataGroupOf(state string) string {
	switch syncfile.DataState(state) {
	case syncfile.DataConflict, syncfile.DataKindMismatch:
		return dgConflict
	case syncfile.DataLocalOnly, syncfile.DataLocalChanged:
		return dgUpload
	case syncfile.DataRemoteOnly, syncfile.DataRemoteChanged:
		return dgDownload
	case syncfile.DataLocalDeleted, syncfile.DataRemoteDeleted:
		return dgDelete
	case syncfile.DataSame:
		return dgSame
	}
	return dgProblem // tooLarge, incomplete, and any state this version does not know
}

// groupDataPlan splits items into the groups, in display order, leaving
// out the empty ones.
func groupDataPlan(items []model.DataPlanItem) []dataGroup {
	order := []string{dgConflict, dgUpload, dgDownload, dgDelete, dgProblem, dgSame}
	by := map[string][]model.DataPlanItem{}
	for _, it := range items {
		g := dataGroupOf(it.State)
		by[g] = append(by[g], it)
	}
	var out []dataGroup
	for _, id := range order {
		if len(by[id]) > 0 {
			out = append(out, dataGroup{id: id, title: dataGroupTitle(id), items: by[id]})
		}
	}
	return out
}

// choiceOf is the choice for it: the user's, else the plan's default.
func (d *dataPlanDialog) choiceOf(it model.DataPlanItem) string {
	if c, ok := d.choices[it.Key]; ok {
		return c
	}
	return it.Default
}

// unresolved counts the conflicts nobody has chosen for yet.
func (d *dataPlanDialog) unresolved() int {
	n := 0
	for _, it := range d.plan.Items {
		if dataGroupOf(it.State) != dgConflict {
			continue
		}
		if _, ok := d.choices[it.Key]; !ok {
			n++
		}
	}
	return n
}

// allChoices is the map handed to the apply: every item that can be
// acted on, with its choice.
func (d *dataPlanDialog) allChoices() map[string]string {
	out := map[string]string{}
	for _, it := range d.plan.Items {
		if dataGroupOf(it.State) == dgSame {
			continue
		}
		out[it.Key] = d.choiceOf(it)
	}
	return out
}

// setAll chooses choice for every conflict that allows it.
func (d *dataPlanDialog) setAll(choice string) {
	for _, it := range d.plan.Items {
		if dataGroupOf(it.State) != dgConflict {
			continue
		}
		for _, a := range it.Allowed {
			if a == choice {
				d.choices[it.Key] = choice
			}
		}
	}
}

func dataChoiceLabel(choice string, pack bool) string {
	switch syncfile.DataChoice(choice) {
	case syncfile.DataKeepLocal:
		return i18n.T("保留本机")
	case syncfile.DataUseRemote:
		if pack {
			return i18n.T("使用导入包")
		}
		return i18n.T("使用云端")
	case syncfile.DataKeepBoth:
		return i18n.T("两份都保留")
	}
	return i18n.T("跳过")
}

func dataKindLabel(kind string) string {
	switch syncfile.DataKind(kind) {
	case syncfile.DataLocal:
		return i18n.T("本地订阅")
	case syncfile.DataAggregate:
		return i18n.T("聚合订阅")
	case syncfile.DataTemplate:
		return i18n.T("聚合模板")
	case syncfile.DataContent:
		return i18n.T("已下载内容")
	}
	return kind
}

func dataItemName(it model.DataPlanItem) string {
	if it.Name != "" {
		return it.Name
	}
	return it.ID
}

// dataBundleRows draws the data bundle's rows of 配置同步: the migration
// (only when sync is on), export and import, and the banner of items
// waiting to be synced.
func (p *Page) dataBundleRows(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	d := &p.sync.data
	busy = busy || d.busy
	if st.Path != "" {
		desc := i18n.T("把本地文件订阅、聚合订阅和聚合模板加密后放进同步文件夹，供其他设备使用。")
		if st.Data.Error != "" {
			desc = st.Data.Error
		}
		wrapRow(c, i18n.T("订阅数据"), desc, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				env.Checkbox(c.Key("data-content"), &d.includeContent, i18n.T("包含链接订阅的已下载内容")).Disabled(busy)
				label := i18n.T("迁移数据到同步文件夹…")
				if st.Mode == model.SyncICloud && st.ICloudAvailable {
					label = i18n.T("迁移数据到 iCloud…")
				}
				cardButton(c, label, busy, func() { p.openDataPlan(st) })
			})
		})
		if st.Data.Unverified != "" {
			wrapRow(c, i18n.T("数据包清单未验证"), i18n.Tf("%s查看计划并确认。", st.Data.Unverified), func() {
				cardButton(c, i18n.T("查看计划…"), busy, func() { p.openDataPlan(st) })
			})
		}
		if st.Data.Conflicts > 0 || st.Data.Pending > 0 {
			msg := i18n.Tf("%d 项", st.Data.Pending)
			if st.Data.Conflicts > 0 {
				msg = i18n.Tf("%d 项与其他设备冲突，需要你选择", st.Data.Conflicts)
			}
			wrapRow(c, i18n.T("有待同步的数据"), msg, func() {
				cardButton(c, i18n.T("查看计划…"), busy, func() { p.openDataPlan(st) })
			})
		}
	}
	wrapRow(c, i18n.T("导出与导入"), i18n.T("全部配置和订阅数据，可在任意平台导入"), func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			cardButton(c, i18n.T("导出 .lanflow…"), busy, func() { d.export = &dataExportDialog{open: true, secrets: true} })
			cardButton(c, i18n.T("导入 .lanflow…"), busy, func() { go p.pickLanflowPack() })
		})
	})
}

// openDataPlan makes the migration plan off the UI thread and shows it.
func (p *Page) openDataPlan(st model.ConfigSyncStatus) {
	e := p.e
	d := &p.sync.data
	include := d.includeContent
	var plan model.DataPlan
	e.WithKey(env.KeyWork{Name: "data-plan", Do: func() (err error) {
		plan, err = e.API.DataBundlePlan(include)
		return err
	}, Busy: func(on bool) { d.busy = on }, Done: func(err error) {
		switch {
		case errors.Is(err, app.ErrDataNeedsPassphrase):
			e.Failed(planFailed(), err)
			if st.Encrypted {
				p.openPassDialog(passUnlock)
			} else {
				p.openPassDialog(passSet)
			}
		case err != nil:
			e.Failed(planFailed(), err)
		default:
			d.plan = newDataPlanDialog(plan, false)
		}
	}})
}

// planFailed is the title when the plan of the sync folder's data, which writes
// nothing, was not made.
func planFailed() string { return i18n.T("没能列出数据差异") }

func newDataPlanDialog(plan model.DataPlan, pack bool) *dataPlanDialog {
	return &dataPlanDialog{open: true, plan: plan, choices: map[string]string{}, pack: pack}
}

// pickLanflowPack asks for a .lanflow file (the system dialog blocks: own
// goroutine) and plans its import.
func (p *Page) pickLanflowPack() {
	paths, err := p.e.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("选择 .lanflow 文件"),
		Filters: []mygo.FileFilter{{Name: i18n.T("Lanflow 数据包"), Extensions: []string{"lanflow"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	path := filepath.Clean(paths[0])
	p.e.OnUI(func() { p.planLanflowImport(path, "") })
}

// needsPackPass reports whether err, of the plan of an import, asks for the
// passphrase, with which the file is read again. The plan made, it is not.
func needsPackPass(err error) bool {
	return errors.Is(err, syncfile.ErrBackupPassphraseRequired) || errors.Is(err, syncfile.ErrBackupWrongPassphrase)
}

// planLanflowImport opens path (with pass for an encrypted file) and shows
// the import plan; an encrypted file asks for its passphrase first.
func (p *Page) planLanflowImport(path, pass string) {
	e := p.e
	d := &p.sync.data
	ip := d.pass
	var plan model.DataPlan
	e.WithKey(env.KeyWork{Name: "data-import-plan", Do: func() (err error) {
		plan, err = e.API.ImportLanflowPackPlan(path, pass)
		if !needsPackPass(err) {
			e.UsedTemp(path, err)
		}
		return err
	}, Busy: func(on bool) {
		d.busy = on
		if ip != nil {
			ip.busy = on
		}
	}, Refused: func(err error, again func()) {
		if ip != nil && ip.open {
			ip.err = e.RefusedText(err) // the dialog's button does it again
		} else {
			e.NoteRefused("data-import-plan", err, again)
		}
	}, Done: func(err error) {
		switch {
		case needsPackPass(err):
			n := 0
			if ip != nil {
				n = ip.session + 1
			}
			np := &dataImportPass{open: true, path: path, session: n}
			if errors.Is(err, syncfile.ErrBackupWrongPassphrase) {
				np.err = err.Error()
			}
			d.pass = np
		case err != nil:
			if ip != nil {
				ip.open = false
			}
			e.Failed(i18n.T("文件没有导入"), err)
		default:
			if ip != nil {
				ip.open = false
			}
			d.plan = newDataPlanDialog(plan, true)
		}
	}})
}

// applyDataPlan applies the plan with the choices made.
func (p *Page) applyDataPlan(pd *dataPlanDialog) {
	e := p.e
	if pd.busy || pd.unresolved() > 0 {
		return
	}
	pd.err = ""
	id, choices, pack := pd.plan.ID, pd.allChoices(), pd.pack
	var res model.DataApplyResult
	e.WithKey(env.KeyWork{Name: "data-apply", Do: func() (err error) {
		if pack {
			res, err = e.API.ImportLanflowPackApply(id, choices)
		} else {
			res, err = e.API.DataBundleApply(id, choices)
		}
		return err
	}, Busy: func(on bool) { pd.busy = on }, Refused: func(err error, _ func()) { pd.err = e.RefusedText(err) }, Done: func(err error) {
		switch {
		case errors.Is(err, app.ErrDataPlanStale):
			pd.open = false
			e.Failed(i18n.T("更改没有应用"), err)
		case err != nil:
			pd.err = err.Error()
		default:
			pd.open = false
			msg := i18n.Tf("已应用 %d 项，跳过 %d 项", res.Applied, res.Skipped)
			if res.BackupDir != "" {
				msg += i18n.Tf("；被替换的内容已备份到 %s", res.BackupDir)
			}
			if len(res.Errors) == 0 {
				e.Toast(msg, false)
				return
			}
			n := env.Failure(i18n.T("有数据没有应用"), errors.New(strings.Join(res.Errors, "\n")))
			n.Detail = strings.TrimPrefix(n.Detail+"\n"+msg, "\n")
			e.Note(n)
		}
	}})
}

// submitExport asks where to save, then writes the pack off the UI
// thread. A plaintext export asks once more first.
func (p *Page) submitExport(x *dataExportDialog) {
	x.errAgain = false
	switch {
	case x.plain:
	case x.pass == "":
		x.err = i18n.T("请输入导出口令。")
		return
	case utf8.RuneCountInString(x.pass) < syncfile.MinPassphraseLen:
		x.err = i18n.T("导出口令至少需要 8 个字符")
		return
	case x.pass != x.confirm:
		x.err, x.errAgain = i18n.T("两次输入的口令不一致。"), true
		return
	}
	x.err = ""
	pass, secrets := x.pass, x.secrets
	if x.plain {
		pass = ""
		p.confirmPlainExport(secrets, func() {
			p.readingAll(func() {
				x.open = false
				go p.saveLanflowPack("", secrets)
			})
		})
		return
	}
	p.readingAll(func() {
		x.open = false
		go p.saveLanflowPack(pass, secrets)
	})
}

// readingAll does then, an export of a data bundle, once all that is stored can
// be read; until then the form stays.
func (p *Page) readingAll(then func()) {
	p.e.Reading("export-pack", func(u model.Unreadable) bool {
		return u.Auth || len(u.Links)+len(u.Nodes)+len(u.Aggregates) > 0 // no password is in one
	}, then, nil)
}

// confirmPlainExport asks before a pack is written that anyone can read.
func (p *Page) confirmPlainExport(secrets bool, then func()) {
	body := i18n.T("文件不加密，任何拿到它的人都能读到订阅内容。")
	if secrets {
		body = i18n.T("文件不加密，并且包含订阅链接和凭据，任何拿到它的人都能直接使用。")
	}
	p.e.Confirm(i18n.T("不加密导出？"), body, i18n.T("不加密导出"), true, then)
}

// saveLanflowPack asks for the file (the system dialog blocks) and writes
// the pack.
func (p *Page) saveLanflowPack(pass string, secrets bool) {
	e := p.e
	e.Export(env.Export{
		Title:   i18n.T("导出 .lanflow"),
		Name:    "lanflow-" + time.Now().Format("20060102") + ".lanflow",
		Filters: []mygo.FileFilter{{Name: i18n.T("Lanflow 数据包"), Extensions: []string{"lanflow"}}},
		Write: func(path string) error {
			e.OnUI(func() { p.sync.data.busy = true })
			defer e.OnUI(func() { p.sync.data.busy = false })
			return e.API.ExportLanflowPack(path, pass, secrets)
		},
		Note: func(path string) string { return i18n.Tf("已导出到 %s", path) },
	})
}

// dataBundleDialogs draws whichever of the data bundle's dialogs is open.
func (p *Page) dataBundleDialogs(c *ui.Context, _ *ui.Theme, _ model.ConfigSyncStatus) {
	d := &p.sync.data
	if d.plan != nil && !d.plan.open {
		d.plan = nil
	}
	if d.export != nil && !d.export.open {
		d.export = nil
	}
	if d.pass != nil && !d.pass.open {
		if !d.pass.busy { // else the plan being made drops it
			p.e.DropTemp(d.pass.path)
		}
		d.pass = nil
	}
	if d.plan != nil {
		p.dataPlanDialogView(c, d.plan)
	}
	if d.export != nil {
		p.dataExportDialogView(c, d.export)
	}
	if d.pass != nil {
		p.dataImportPassView(c, d.pass)
	}
}

func (p *Page) dataPlanDialogView(c *ui.Context, pd *dataPlanDialog) {
	title := i18n.T("迁移数据到同步文件夹")
	switch {
	case pd.pack:
		title = i18n.T("导入 .lanflow")
	case pd.plan.Target == model.DataTargetICloud:
		title = i18n.T("迁移数据到 iCloud")
	}
	groups := groupDataPlan(pd.plan.Items)
	unresolved := pd.unresolved()
	env.Dialog(c.Key("data-plan"), &pd.open, env.DialogOptions{Title: title, Width: env.DialogWideWidth, Expanded: &p.dlgFull, Unsaved: len(pd.choices) > 0,
		OK:      &env.Btn{Label: i18n.T("确认并应用"), Busy: pd.busy, Disabled: unresolved > 0, OnClick: func() { p.applyDataPlan(pd) }},
		Working: i18n.T("正在处理"), Err: pd.err},
		func() {
			k := env.Tokens(c)
			dialogNote(c, i18n.T("会被覆盖的内容先备份到数据目录的 sync-backups 文件夹。"))
			for _, w := range pd.plan.Warnings {
				env.Text(c, env.TextCaption, w).TextColor(k.BadText)
			}
			if len(groups) == 0 {
				dialogNote(c, i18n.T("没有可同步的数据。"))
				return
			}
			if groups[0].id == dgConflict {
				choices := []string{string(syncfile.DataKeepLocal), string(syncfile.DataUseRemote), string(syncfile.DataKeepBoth)}
				names := make([]string, len(choices))
				for i, ch := range choices {
					names[i] = dataChoiceLabel(ch, pd.pack)
				}
				var chosen []string // of each conflict
				for _, it := range groups[0].items {
					chosen = append(chosen, pd.choices[it.Key])
				}
				planBatch(c, names, batchValue(chosen, func(one string) string { return dataChoiceLabel(one, pd.pack) }), unresolved, func(i int) { pd.setAll(choices[i]) })
			}
			for _, g := range groups {
				p.dataGroupView(c, pd, g)
			}
		}, nil)
}

// batchValue is what planBatch shows for conflicts of which chosen, "" for none
// yet: the name of the one that all have, 自定义 for several, and "" while one has
// none.
func batchValue(chosen []string, name func(choice string) string) string {
	if len(chosen) == 0 || slices.Contains(chosen, "") {
		return ""
	}
	for _, one := range chosen {
		if one != chosen[0] {
			return i18n.T("自定义")
		}
	}
	return name(chosen[0])
}

// planBatch is one choice for all conflicts of a plan, of which left have none
// yet; value is the one they share.
func planBatch(c *ui.Context, names []string, value string, left int, pick func(i int)) {
	note := ""
	if left > 0 {
		note = i18n.Tf("还有 %d 项冲突没有选择", left)
	}
	env.RowGroup(c.Key("batch"), func() {
		env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("全部冲突"), Value: value, Empty: i18n.T("请选择"), Options: names, OnPick: pick})
	}, env.RowGroupOptions{Note: note})
}

func (p *Page) dataGroupView(c *ui.Context, pd *dataPlanDialog, g dataGroup) {
	env.RowGroup(c.Key("data-g-"+g.id), func() {
		for _, it := range g.items {
			if g.id == dgSame || len(it.Allowed) == 0 {
				planRow(c, dataItemName(it), dataKindLabel(it.Kind), it.Problems, "", nil, nil)
				continue
			}
			// A conflict shows nothing chosen until the user chooses.
			value := i18n.T("请选择")
			if _, picked := pd.choices[it.Key]; picked || g.id != dgConflict {
				value = dataChoiceLabel(pd.choiceOf(it), pd.pack)
			}
			labels := make([]string, len(it.Allowed))
			for i, a := range it.Allowed {
				labels[i] = dataChoiceLabel(a, pd.pack)
			}
			planRow(c, dataItemName(it), dataKindLabel(it.Kind), it.Problems, value, labels, func(v string) {
				pd.choices[it.Key] = mapValue(v, labels, it.Allowed)
			})
		}
	}, env.RowGroupOptions{Title: i18n.Tf("%s · %d", g.title, len(g.items))})
}

// passphraseRows are a new passphrase and the same again; err is about the
// second when again is set.
func passphraseRows(c *ui.Context, label string, pass, confirm *string, err string, again bool) (submitted bool) {
	first, second := err, ""
	if again {
		first, second = "", err
	}
	env.RowGroup(c.Key("passphrase"), func() {
		submitted = env.RowInput(c, pass, env.RowInputOptions{Label: label, Placeholder: i18n.T("至少 8 个字符"), Err: first}).Password().Submitted()
		submitted = env.RowInput(c, confirm, env.RowInputOptions{Label: i18n.T("再次输入口令"), Err: second}).Password().Submitted() || submitted
	})
	return submitted
}

func (p *Page) dataExportDialogView(c *ui.Context, x *dataExportDialog) {
	env.Dialog(c.Key("data-export"), &x.open, env.DialogOptions{Title: i18n.T("导出 .lanflow"), Unsaved: x.pass != "" || x.confirm != "", Enter: true,
		OK: &env.Btn{Label: i18n.T("导出…"), OnClick: func() { p.submitExport(x) }}},
		func() {
			dialogNote(c, i18n.T("包含全部配置、本地文件订阅、聚合订阅和聚合模板。导出口令与同步口令无关，丢失后文件无法打开。"))
			env.RowGroup(c, func() {
				env.RowSwitch(c, i18n.T("包含订阅链接和凭据"), "", &x.secrets)
				env.RowSwitch(c, i18n.T("不加密（任何拿到文件的人都能读取）"), "", &x.plain)
			})
			if !x.plain {
				passphraseRows(c, i18n.T("导出口令"), &x.pass, &x.confirm, x.err, x.errAgain)
			}
		}, nil)
}

func (p *Page) dataImportPassView(c *ui.Context, ip *dataImportPass) {
	env.Dialog(c.Key("data-import-pass"), &ip.open, env.DialogOptions{Title: i18n.T("输入导出口令"), Enter: true, Working: i18n.T("正在处理"),
		OK: &env.Btn{Label: i18n.T("打开"), Busy: ip.busy, Disabled: ip.pass == "", OnClick: func() { p.planLanflowImport(ip.path, ip.pass) }}},
		func() {
			env.RowGroup(c.Key(ip.session), func() {
				env.RowInput(c, &ip.pass, env.RowInputOptions{Label: i18n.T("导出口令"), Err: ip.err}).Password()
			})
		}, nil)
}
