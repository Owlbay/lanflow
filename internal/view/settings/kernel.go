package settings

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Core update (docs/design.md:519 「更新」) and settings export / import
// (docs/design.md:485). The download itself is API.DownloadCore; the page
// only decides when to ask first and shows the progress it publishes.

// updateCore downloads and installs version ("" = the pinned release, for
// want of any core), and switches to it. With TUN on the user agrees to that
// first (env.SwitchCore).
func (p *Page) updateCore(version string) {
	e := p.e
	if version == "" {
		e.Try(i18n.T("内核安装没有完成"), func() error { return e.API.DownloadCore("") }, p.sayAway(i18n.T("Mihomo 内核已下载完成")))
		return
	}
	e.SwitchCore(version, func() (string, error) { return version, e.API.DownloadCore(version) }, p.coreBusy(version),
		p.coreEnded(i18n.T("内核没有更新"), i18n.Tf("内核已更新到 %s", version)))
}

// exportDialog is the state of 导出设置.
type exportDialog struct {
	open bool
	subs bool // include subscription URLs (they carry access tokens)
}

func settingsFileFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: i18n.T("Lanflow 设置"), Extensions: []string{"yaml", "yml", "json"}}}
}

// The export's notes, shared by the dialog and the phone's page.
func exportNote() string {
	return i18n.T("包含设置、覆写、链式代理和自定义规则，不含内核文件路径。")
}

func exportWarning() string {
	return i18n.T("订阅链接与手动节点含有你的访问令牌或凭据，导出的文件请勿分享给他人。")
}

// exportRows are what 导出设置 shows, in the dialog and on the phone's page.
func (p *Page) exportRows(c *ui.Context, say func(c *ui.Context, text string)) {
	say(c, exportNote())
	env.RowGroup(c, func() { env.RowSwitch(c, i18n.T("包含订阅链接与手动节点"), "", &p.export.subs) })
	if p.export.subs {
		env.Text(c, env.TextCaption, exportWarning()).TextColor(env.Tokens(c).WarnText)
	}
}

func (p *Page) exportDialog(c *ui.Context, _ *ui.Theme) {
	env.Dialog(c.Key("export"), &p.export.open, env.DialogOptions{Title: i18n.T("导出设置"),
		OK: &env.Btn{Label: i18n.T("导出…"), OnClick: func() {
			include := p.export.subs
			p.readingConfig(func() {
				p.export.open = false
				go p.exportSettings(include)
			})
		}}},
		func() { p.exportRows(c, dialogNote) }, nil)
}

// phoneExport is 导出设置 on a phone, a page in place of the dialog.
func (p *Page) phoneExport(c *ui.Context) {
	p.exportRows(c, phoneFoot)
	wideButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("导出…"), OnClick: func() {
		include := p.export.subs
		p.readingConfig(func() {
			p.sub = nil
			go p.exportSettings(include)
		})
	}})
}

// readingConfig does then, an export of the settings, once what that holds can
// be read (app's configLocked); until then the form stays.
func (p *Page) readingConfig(then func()) {
	p.e.Reading("export", func(u model.Unreadable) bool { return u.Auth || len(u.Links)+len(u.Nodes) > 0 }, then, nil)
}

// exportSettings asks where to save and writes the file. The system
// dialog blocks, so this runs on its own goroutine.
func (p *Page) exportSettings(includeSubs bool) {
	p.e.Export(env.Export{
		Title:   i18n.T("导出 Lanflow 设置"),
		Name:    "lanflow.yaml",
		Filters: settingsFileFilter(),
		Write:   func(path string) error { return p.e.API.ExportSettings(path, includeSubs) },
	})
}

// importSettings picks a file and applies it; the summary, which says what was
// not imported too, is notified.
func (p *Page) importSettings() {
	e := p.e
	paths, err := e.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("导入 Lanflow 设置"),
		Message: i18n.T("选择 lanflow.yaml 或旧版本导出的 JSON。其中的设置、覆写、手动节点、链式代理和自定义规则会应用到本机。"),
		Filters: settingsFileFilter(),
	})
	if err != nil || len(paths) == 0 {
		return
	}
	e.OnUI(func() {
		var summary string
		e.WithKey(env.KeyWork{Do: func() (err error) {
			summary, err = e.API.ImportSettings(paths[0])
			e.UsedTemp(paths[0], err)
			return err
		}, Done: e.Ended(i18n.T("设置没有导入"), func() { e.Toast(summary, false) })})
	})
}
