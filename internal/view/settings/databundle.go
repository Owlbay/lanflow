package settings

import (
	"errors"
	"path/filepath"
	"strconv"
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
	session       int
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
	e := p.e
	d := &p.sync.data
	busy = busy || d.busy
	if st.Path != "" {
		desc := i18n.T("把本地文件订阅、聚合订阅和聚合模板加密后放进同步文件夹的 data 目录，其他设备开启同步后即可直接使用。写入前会先列出计划，由你逐项确认。")
		if st.Data.Error != "" {
			desc = st.Data.Error
		}
		e.Kit.Row(c, i18n.T("订阅数据"), desc, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Checkbox(c.Key("data-content"), &d.includeContent, i18n.T("包含链接订阅的已下载内容")).Disabled(busy)
				label := i18n.T("迁移数据到同步文件夹…")
				if st.Mode == model.SyncICloud && st.ICloudAvailable {
					label = i18n.T("迁移数据到 iCloud…")
				}
				if ui.PrimaryButton(c, label).Disabled(busy).Clicked() {
					p.openDataPlan(st)
				}
			})
		})
		if st.Data.Unverified != "" {
			e.Kit.Row(c, i18n.T("数据包清单未验证"), i18n.Tf("%s查看计划并确认。", st.Data.Unverified), func() {
				if ui.Button(c, i18n.T("查看计划…")).Disabled(busy).Clicked() {
					p.openDataPlan(st)
				}
			})
		}
		if st.Data.Conflicts > 0 || st.Data.Pending > 0 {
			msg := i18n.Tf("有 %d 项数据待同步", st.Data.Pending)
			if st.Data.Conflicts > 0 {
				msg = i18n.Tf("有 %d 项数据与其他设备冲突，需要你选择", st.Data.Conflicts)
			}
			e.Kit.Row(c, i18n.T("有待同步的数据"), msg, func() {
				if ui.Button(c, i18n.T("查看计划…")).Disabled(busy).Clicked() {
					p.openDataPlan(st)
				}
			})
		}
	}
	e.Kit.Row(c, i18n.T("导出与导入"), i18n.T("把全部配置和订阅数据打包成一个 .lanflow 文件，可以在任意平台导入。默认用口令加密。"), func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if ui.Button(c, i18n.T("导出 .lanflow…")).Disabled(busy).Clicked() {
				d.export = &dataExportDialog{open: true, secrets: true}
			}
			if ui.Button(c, i18n.T("导入 .lanflow…")).Disabled(busy).Clicked() {
				go p.pickLanflowPack()
			}
		})
	})
}

// openDataPlan makes the migration plan off the UI thread and shows it.
func (p *Page) openDataPlan(st model.ConfigSyncStatus) {
	e := p.e
	d := &p.sync.data
	d.busy = true
	include := d.includeContent
	var plan model.DataPlan
	e.Then(func() (err error) {
		plan, err = e.API.DataBundlePlan(include)
		return err
	}, func(err error) {
		d.busy = false
		switch {
		case errors.Is(err, app.ErrDataNeedsPassphrase):
			e.Toast(err.Error(), true)
			if st.Encrypted {
				p.openPassDialog(passUnlock)
			} else {
				p.openPassDialog(passSet)
			}
		case err != nil:
			e.Toast(err.Error(), true)
		default:
			d.plan = newDataPlanDialog(plan, false)
		}
	})
}

func newDataPlanDialog(plan model.DataPlan, pack bool) *dataPlanDialog {
	return &dataPlanDialog{open: true, plan: plan, choices: map[string]string{}, pack: pack}
}

// pickLanflowPack asks for a .lanflow file (the system dialog blocks: own
// goroutine) and plans its import.
func (p *Page) pickLanflowPack() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("选择 .lanflow 文件"),
		Filters: []mygo.FileFilter{{Name: i18n.T("澜流数据包"), Extensions: []string{"lanflow"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	path := filepath.Clean(paths[0])
	p.e.OnUI(func() { p.planLanflowImport(path, "") })
}

// planLanflowImport opens path (with pass for an encrypted file) and shows
// the import plan; an encrypted file asks for its passphrase first.
func (p *Page) planLanflowImport(path, pass string) {
	e := p.e
	d := &p.sync.data
	ip := d.pass
	d.busy = true
	if ip != nil {
		ip.busy = true
	}
	var plan model.DataPlan
	e.Then(func() (err error) {
		plan, err = e.API.ImportLanflowPackPlan(path, pass)
		return err
	}, func(err error) {
		d.busy = false
		if ip != nil {
			ip.busy = false
		}
		switch {
		case errors.Is(err, syncfile.ErrBackupPassphraseRequired), errors.Is(err, syncfile.ErrBackupWrongPassphrase):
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
			e.Toast(err.Error(), true)
		default:
			if ip != nil {
				ip.open = false
			}
			d.plan = newDataPlanDialog(plan, true)
		}
	})
}

// applyDataPlan applies the plan with the choices made.
func (p *Page) applyDataPlan(pd *dataPlanDialog) {
	e := p.e
	if pd.busy || pd.unresolved() > 0 {
		return
	}
	pd.busy, pd.err = true, ""
	id, choices, pack := pd.plan.ID, pd.allChoices(), pd.pack
	var res model.DataApplyResult
	e.Then(func() (err error) {
		if pack {
			res, err = e.API.ImportLanflowPackApply(id, choices)
		} else {
			res, err = e.API.DataBundleApply(id, choices)
		}
		return err
	}, func(err error) {
		pd.busy = false
		switch {
		case errors.Is(err, app.ErrDataPlanStale):
			pd.open = false
			e.Toast(err.Error(), true)
		case err != nil:
			pd.err = err.Error()
		default:
			pd.open = false
			msg := i18n.Tf("已应用 %d 项，跳过 %d 项", res.Applied, res.Skipped)
			if res.BackupDir != "" {
				msg += i18n.Tf("；被替换的内容已备份到 %s", res.BackupDir)
			}
			e.Toast(msg, len(res.Errors) > 0)
			for _, m := range res.Errors {
				e.Toast(m, true)
			}
		}
	})
}

// submitExport asks where to save, then writes the pack off the UI
// thread. A plaintext export asks once more first.
func (p *Page) submitExport(x *dataExportDialog) {
	e := p.e
	switch {
	case x.plain:
	case x.pass == "":
		x.err = i18n.T("请输入导出口令。")
		return
	case utf8.RuneCountInString(x.pass) < syncfile.MinPassphraseLen:
		x.err = syncfile.ErrShortPassphrase.Error()
		return
	case x.pass != x.confirm:
		x.err = i18n.T("两次输入的口令不一致。")
		return
	}
	x.err = ""
	pass, secrets := x.pass, x.secrets
	if x.plain {
		pass = ""
		body := i18n.T("文件不加密，任何拿到它的人都能读到订阅内容。")
		if secrets {
			body = i18n.T("文件不加密，并且包含订阅链接和凭据，任何拿到它的人都能直接使用。")
		}
		e.Confirm(i18n.T("不加密导出？"), body, i18n.T("不加密导出"), true, func() {
			x.open = false
			go p.saveLanflowPack("", secrets)
		})
		return
	}
	x.open = false
	go p.saveLanflowPack(pass, secrets)
}

// saveLanflowPack asks for the file (the system dialog blocks) and writes
// the pack.
func (p *Page) saveLanflowPack(pass string, secrets bool) {
	e := p.e
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       i18n.T("导出 .lanflow"),
		DefaultPath: "lanflow-" + time.Now().Format("20060102") + ".lanflow",
		Filters:     []mygo.FileFilter{{Name: i18n.T("澜流数据包"), Extensions: []string{"lanflow"}}},
	})
	if err != nil || path == "" {
		return
	}
	e.OnUI(func() {
		p.sync.data.busy = true
		e.Then(func() error { return e.API.ExportLanflowPack(path, pass, secrets) }, func(err error) {
			p.sync.data.busy = false
			if err != nil {
				e.Toast(err.Error(), true)
				return
			}
			e.Toast(i18n.Tf("已导出到 %s", path), false)
		})
	})
}

// dataBundleDialogs draws whichever of the data bundle's dialogs is open.
func (p *Page) dataBundleDialogs(c *ui.Context, t *ui.Theme, st model.ConfigSyncStatus) {
	d := &p.sync.data
	if d.plan != nil && !d.plan.open {
		d.plan = nil
	}
	if d.export != nil && !d.export.open {
		d.export = nil
	}
	if d.pass != nil && !d.pass.open {
		d.pass = nil
	}
	if d.plan != nil {
		p.dataPlanDialogView(c, t, st, d.plan)
	}
	if d.export != nil {
		p.dataExportDialogView(c, t, d.export)
	}
	if d.pass != nil {
		p.dataImportPassView(c, t, d.pass)
	}
}

func (p *Page) dataPlanDialogView(c *ui.Context, t *ui.Theme, st model.ConfigSyncStatus, pd *dataPlanDialog) {
	title := i18n.T("迁移数据到同步文件夹")
	switch {
	case pd.pack:
		title = i18n.T("导入 .lanflow")
	case pd.plan.Target == model.DataTargetICloud:
		title = i18n.T("迁移数据到 iCloud")
	}
	groups := groupDataPlan(pd.plan.Items)
	unresolved := pd.unresolved()
	env.Modal(c, &pd.open, func() {
		ui.Column(c.Key("data-plan")).Width(env.DialogWidth(c, 640)).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(15).FontWeight(600)
			ui.Text(c, i18n.T("确认之前不会写入任何东西。会被覆盖的内容先备份到数据目录的 sync-backups 文件夹。")).FontSize(12).TextColor(t.TextMuted)
			for _, w := range pd.plan.Warnings {
				ui.Text(c, w).FontSize(12).TextColor(t.Danger)
			}
			if len(groups) == 0 {
				ui.Text(c, i18n.T("没有可同步的数据。")).FontSize(12).TextColor(t.TextMuted)
			}
			if unresolved > 0 {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, i18n.Tf("还有 %d 个冲突项未选择；全部：", unresolved)).FontSize(12).TextColor(t.Danger)
					for _, ch := range []syncfile.DataChoice{syncfile.DataKeepLocal, syncfile.DataUseRemote, syncfile.DataKeepBoth} {
						if ui.Button(c.Key("data-all-"+string(ch)), dataChoiceLabel(string(ch), pd.pack)).Disabled(pd.busy).Clicked() {
							pd.setAll(string(ch))
						}
					}
				})
			}
			ui.Scroll(c.Key("data-plan-scroll")).MaxHeight(380).Radius(8).Border(1, t.Border).Background(t.Surface).Padding(8, 10).Children(func() {
				ui.Column(c).Gap(10).Children(func() {
					for _, g := range groups {
						p.dataGroupView(c, t, pd, g)
					}
				})
			})
			if pd.err != "" {
				ui.Text(c, pd.err).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if pd.busy {
					ui.Spinner(c).Label(i18n.T("正在处理")).Size(14, 14)
				}
				ui.Spacer(c)
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Phone).Disabled(pd.busy).Clicked() {
					pd.open = false
				}
				if env.DialogButton(ui.PrimaryButton(c, i18n.T("确认并应用")), p.e.Phone).Disabled(pd.busy || unresolved > 0).Clicked() {
					p.applyDataPlan(pd)
				}
			})
		})
	})
}

func (p *Page) dataGroupView(c *ui.Context, t *ui.Theme, pd *dataPlanDialog, g dataGroup) {
	ui.Column(c.Key("data-g-" + g.id)).Gap(6).Children(func() {
		col := t.TextMuted
		if g.id == dgConflict || g.id == dgProblem {
			col = t.Danger
		}
		ui.Text(c, i18n.Tf("%s · %d", g.title, len(g.items))).FontSize(12).FontWeight(600).TextColor(col)
		for _, it := range g.items {
			ui.Row(c.Key("data-i-" + it.Key)).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, dataItemName(it)).FontSize(12)
					ui.Text(c, dataKindLabel(it.Kind)).FontSize(11).TextColor(t.TextMuted)
					for _, pr := range it.Problems {
						ui.Text(c, pr).FontSize(11).TextColor(t.Danger)
					}
				})
				ui.Spacer(c)
				if g.id == dgSame {
					return
				}
				cur := pd.choiceOf(it)
				_, picked := pd.choices[it.Key]
				for _, a := range it.Allowed {
					k := c.Key("data-c-" + it.Key + "-" + a)
					label := dataChoiceLabel(a, pd.pack)
					if a == cur && (picked || g.id != dgConflict) {
						ui.PrimaryButton(k, label).Disabled(pd.busy)
					} else if ui.Button(k, label).Disabled(pd.busy).Clicked() {
						pd.choices[it.Key] = a
					}
				}
			})
		}
	})
}

func (p *Page) dataExportDialogView(c *ui.Context, t *ui.Theme, x *dataExportDialog) {
	env.Modal(c, &x.open, func() {
		ui.Column(c.Key("data-export")).Width(env.DialogWidth(c, 460)).Gap(12).Children(func() {
			ui.Text(c, i18n.T("导出 .lanflow")).FontSize(15).FontWeight(600)
			ui.Text(c, i18n.T("把全部配置、本地文件订阅、聚合订阅和聚合模板打包成一个文件，可以在任意平台导入。导出口令只用于这个文件，与同步口令无关；口令不会保存，丢失后文件无法打开。")).FontSize(12).TextColor(t.TextMuted)
			ui.Checkbox(c.Key("data-export-secrets"), &x.secrets, i18n.T("包含订阅链接和凭据"))
			ui.Checkbox(c.Key("data-export-plain"), &x.plain, i18n.T("不加密（任何拿到文件的人都能读取）"))
			submitted := false
			if !x.plain {
				key := func(k string) *ui.Context { return c.Key(k + "-" + strconv.Itoa(x.session)) }
				submitted = ui.TextInput(key("data-export-1"), &x.pass).Password().Placeholder(i18n.T("导出口令")).Label(i18n.T("导出口令")).Submitted()
				submitted = ui.TextInput(key("data-export-2"), &x.confirm).Password().Placeholder(i18n.T("再次输入口令")).Label(i18n.T("再次输入口令")).Submitted() || submitted
			} else {
				ui.Text(c, i18n.T("不加密时，文件里的订阅内容和节点凭据都是明文。")).FontSize(12).TextColor(t.Danger)
			}
			if x.err != "" {
				ui.Text(c, x.err).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Phone).Clicked() {
					x.open = false
				}
				if env.DialogButton(ui.PrimaryButton(c, i18n.T("导出…")), p.e.Phone).Clicked() || submitted {
					p.submitExport(x)
				}
			})
		})
	})
}

func (p *Page) dataImportPassView(c *ui.Context, t *ui.Theme, ip *dataImportPass) {
	env.Modal(c, &ip.open, func() {
		ui.Column(c.Key("data-import-pass")).Width(env.DialogWidth(c, 440)).Gap(12).Children(func() {
			ui.Text(c, i18n.T("输入导出口令")).FontSize(15).FontWeight(600)
			ui.Text(c, i18n.T("这个 .lanflow 文件已加密。输入导出时设置的口令即可打开。")).FontSize(12).TextColor(t.TextMuted)
			in := ui.TextInput(c.Key("data-import-pass-"+strconv.Itoa(ip.session)), &ip.pass).Password().Disabled(ip.busy).Placeholder(i18n.T("导出口令")).Label(i18n.T("导出口令"))
			submitted := in.Submitted()
			if ip.err != "" {
				ui.Text(c, ip.err).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ip.busy {
					ui.Spinner(c).Label(i18n.T("正在处理")).Size(14, 14)
				}
				ui.Spacer(c)
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Phone).Disabled(ip.busy).Clicked() {
					ip.open = false
				}
				if env.DialogButton(ui.PrimaryButton(c, i18n.T("打开")), p.e.Phone).Disabled(ip.busy || ip.pass == "").Clicked() || submitted {
					p.planLanflowImport(ip.path, ip.pass)
				}
			})
		})
	})
}
