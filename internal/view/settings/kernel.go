package settings

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// Core update (docs/design.md:519 「更新」) and settings export / import
// (docs/design.md:485). The download itself is API.DownloadCore; the page
// only decides when to ask first and shows the progress it publishes.

// updateCore downloads and installs version ("" = the pinned release).
// With the TUN helper installed, the helper has to be registered again
// for the new binary (it only runs the core recorded at install time), so
// the user is told about the administrator prompt first.
func (p *Page) updateCore(version string) {
	e := p.e
	ok := i18n.T("Mihomo 内核已下载完成")
	if version != "" {
		ok = i18n.Tf("内核已更新到 %s", version)
	}
	run := func() {
		e.Run(func() error { return e.API.DownloadCore(version) }, ok)
	}
	if !e.API.TUNHelperInstalled() {
		run()
		return
	}
	e.Confirm(i18n.T("更新内核"), i18n.T("会请求一次管理员权限；更新完成后内核重新启动。"), i18n.T("更新"), false, run)
}

// exportDialog is the 导出 options sheet.
type exportDialog struct {
	open bool
	subs bool // include subscription URLs (they carry access tokens)
}

func settingsFileFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: i18n.T("澜流设置"), Extensions: []string{"yaml", "yml", "json"}}}
}

// The export's notes, shared by the dialog and the phone's page.
func exportNote() string {
	return i18n.T("包含设置、覆写、链式代理和自定义规则，不含内核文件路径。")
}

func exportWarning() string {
	return i18n.T("订阅链接与手动节点含有你的访问令牌或凭据，导出的文件请勿分享给他人。")
}

func (p *Page) exportDialog(c *ui.Context, _ *ui.Theme) {
	env.Dialog(c.Key("export"), &p.export.open, env.DialogOptions{Title: i18n.T("导出设置"), Width: 420,
		OK: &env.Btn{Label: i18n.T("选择位置并导出…"), OnClick: func() {
			include := p.export.subs
			p.export.open = false
			go p.exportSettings(include)
		}}},
		func() {
			dialogNote(c, exportNote())
			env.Checkbox(c, &p.export.subs, i18n.T("包含订阅链接与手动节点"))
			if p.export.subs {
				env.Text(c, env.TextCaption, exportWarning()).TextColor(env.Tokens(c).WarnText)
			}
		}, nil)
}

// phoneExport is 导出设置 on a phone, a page in place of the sheet: the
// note, 包含订阅链接与手动节点 as a switch, 导出….
func (p *Page) phoneExport(c *ui.Context) {
	phoneFoot(c, exportNote())
	phoneGroup(c, func() {
		p.boundSwitchRow(c, "export-subs", i18n.T("包含订阅链接与手动节点"), "", &p.export.subs, false)
	})
	if p.export.subs {
		env.Text(c, env.TextCaption, exportWarning()).TextColor(env.Tokens(c).WarnText).PaddingX(4)
	}
	wideButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("导出…"), OnClick: func() {
		include := p.export.subs
		p.sub = nil
		go p.exportSettings(include)
	}})
}

// exportSettings asks where to save and writes the file. The system
// dialog blocks, so this runs on its own goroutine.
func (p *Page) exportSettings(includeSubs bool) {
	e := p.e
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       i18n.T("导出澜流设置"),
		DefaultPath: "lanflow.yaml",
		Filters:     settingsFileFilter(),
	})
	if err != nil || path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".yaml"
	}
	e.Run(func() error { return e.API.ExportSettings(path, includeSubs) }, i18n.Tf("已导出到 %s", filepath.Base(path)))
}

// importSettings picks a file and applies it; the summary is toasted.
func (p *Page) importSettings() {
	e := p.e
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("导入澜流设置"),
		Message: i18n.T("选择 lanflow.yaml 或旧版本导出的 JSON。其中的设置、覆写、手动节点、链式代理和自定义规则会应用到本机。"),
		Filters: settingsFileFilter(),
	})
	if err != nil || len(paths) == 0 {
		return
	}
	e.Run(func() error {
		summary, err := e.API.ImportSettings(paths[0])
		if err != nil {
			return err
		}
		p.mu.Lock()
		p.toast = summary
		p.mu.Unlock()
		return nil
	}, "")
}
