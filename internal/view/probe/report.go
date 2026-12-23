package probe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// reportTime is how a report writes when a group was checked.
const reportTime = "2006-01-02 15:04:05"

// defaultSaveFile opens the system save dialog for exporting a probe report.
func defaultSaveFile(defaultName string) (string, bool) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       i18n.T("导出检测报告"),
		DefaultPath: defaultName,
		Filters: []mygo.FileFilter{
			{Name: "Markdown", Extensions: []string{"md"}},
			{Name: i18n.T("文本文件"), Extensions: []string{"txt"}},
		},
	})
	if err != nil || path == "" {
		return "", false
	}
	return path, true
}

// SetReportIO replaces how report export runs off the UI thread and how the
// destination path is chosen (tests make export synchronous).
func (p *Page) SetReportIO(async func(fn func()), saveFile func(defaultName string) (string, bool)) {
	if async != nil {
		p.async = async
	}
	if saveFile != nil {
		p.saveFile = saveFile
	}
}

// hasReport reports whether a group has something to report.
func (s state) hasReport() bool {
	for _, g := range s.groups() {
		if g.checked {
			return true
		}
	}
	return false
}

// report writes the groups down as Markdown. Unless full it is redacted.
func (s state) report(full bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.Tf("检测报告 · %s", targetLabel(s.target)))
	for _, g := range s.groups() {
		writeGroup(&b, g, full)
	}
	if full {
		return b.String()
	}
	return redact(b.String(), s.secrets())
}

func writeGroup(b *strings.Builder, g group, full bool) {
	fmt.Fprintf(b, "\n## %s\n\n", g.title)
	if g.off {
		fmt.Fprintf(b, "%s\n", i18n.T("未启用"))
		return
	}
	if !g.checked {
		if g.failed {
			fmt.Fprintf(b, "%s: %s\n", i18n.T("未检测"), g.hint)
		} else {
			fmt.Fprintf(b, "%s\n", i18n.T("未检测"))
		}
		return
	}
	if g.at != "" {
		fmt.Fprintf(b, "- %s: %s\n", i18n.T("检查时间"), g.at)
	}
	if g.hint != "" {
		fmt.Fprintf(b, "- %s\n", g.hint)
	}
	if g.id == groupUnlock || g.id == groupReach {
		writeServices(b, g.rows)
		return
	}
	for _, r := range g.rows {
		head := "###"
		if r.nested {
			head = "####"
		}
		switch {
		case r.word != "":
			fmt.Fprintf(b, "\n%s %s — %s\n", head, r.name, r.word)
		default:
			fmt.Fprintf(b, "\n%s %s\n", head, r.name)
		}
		if r.text != "" && !(r.hint && r.dot == "") {
			fmt.Fprintf(b, "%s\n", r.text)
		}
		if len(r.detail) > 0 {
			b.WriteString("\n")
		}
		for _, d := range r.detail {
			if full || !d.full {
				fmt.Fprintf(b, "- %s: %s\n", d.k, d.v)
			}
		}
		for _, n := range r.notes {
			if n != r.text {
				fmt.Fprintf(b, "\n> %s\n", n)
			}
		}
	}
}

func writeServices(b *strings.Builder, rows []row) {
	fmt.Fprintf(b, "\n| %s | %s | %s | %s | %s |\n",
		i18n.T("服务"), i18n.T("结果"), i18n.T("地区"), i18n.T("说明"), i18n.T("耗时"))
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s |\n", mdCell(r.name), mdCell(r.word), mdCell(env.Dash(r.region)), mdCell(env.Dash(r.text)), millis(r.millis))
	}
}

func mdCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return s
}

// reportFileName returns a suggested filename for exporting the report.
func reportFileName() string {
	return fmt.Sprintf("lanflow-probe-report-%s.md", time.Now().Format("20060102-1504"))
}

// reportTools renders the 复制报告 and 导出报告 header buttons.
func (p *Page) reportTools(c *ui.Context, s state) {
	e, has := p.e, s.hasReport()
	copyBtn := ui.Button(c.Key("copy-report"), "").Label(i18n.T("复制报告")).Tooltip(i18n.T("复制打码后的检测报告")).Disabled(!has).Shrink(0)
	copyBtn.Children(func() {
		e.Kit.Icon(c, "copy", 13)
		ui.Text(c, i18n.T("复制报告")).SingleLine()
	})
	if copyBtn.Clicked() {
		p.copyReport(c, s.target)
	}

	exportBtn := ui.Button(c.Key("export-report"), "").Label(i18n.T("导出报告")).Tooltip(i18n.T("将检测报告保存为文件")).Disabled(!has).Shrink(0)
	exportBtn.Children(func() {
		e.Kit.Icon(c, "down", 13)
		ui.Text(c, i18n.T("导出报告")).SingleLine()
	})
	if exportBtn.Clicked() {
		p.exporting = true
	}
}

// exportDialog offers the redacted report, and the complete one behind a
// confirmation.
func (p *Page) exportDialog(c *ui.Context, target string) {
	env.Dialog(c, &p.exporting, env.DialogOptions{Title: i18n.T("导出检测报告"), Width: 460}, func() {
		ui.Text(c, i18n.T("报告默认打码：公网 IPv4 只留前两段，IPv6 只留前 32 位，反向域名只留注册域，节点名写成「节点」。")).FontSize(13)
	}, func() {
		if env.DialogButton(ui.Button(c, i18n.T("导出完整报告…")), false).Clicked() {
			p.exporting = false
			p.confirmFullReport(target)
		}
		ui.Spacer(c)
		if env.DialogButton(ui.Button(c, i18n.T("取消")), false).Clicked() {
			p.exporting = false
		}
		if env.DialogButton(ui.PrimaryButton(c, i18n.T("导出")), false).Clicked() {
			p.exporting = false
			p.exportReport(target, false)
		}
	})
}

// confirmFullReport exports the complete report once the user has agreed to
// what it holds; it is not even written before.
func (p *Page) confirmFullReport(target string) {
	p.e.Confirm(i18n.T("导出完整报告？"), i18n.T("完整报告含本机和出口的完整 IP 地址、反向域名与节点名，看到它的人都能认出你的线路。"), i18n.T("导出"), false, func() {
		p.exportReport(target, true)
	})
}

// reportOf is the report about target as things are now, "" without one.
func (p *Page) reportOf(target string, full bool) string {
	s := p.readFor(target, p.e.API.Status())
	if !s.hasReport() {
		return ""
	}
	return s.report(full)
}

// copyReport copies the redacted report, if any.
func (p *Page) copyReport(c *ui.Context, target string) {
	if txt := p.reportOf(target, false); txt != "" {
		c.WriteClipboard(txt)
		p.e.Toast(i18n.T("已复制"), false)
	}
}

// exportReport asks for a destination path and writes the report there off
// the UI thread.
func (p *Page) exportReport(target string, full bool) {
	e := p.e
	content := p.reportOf(target, full)
	if content == "" {
		return
	}
	p.async(func() {
		path, ok := p.saveFile(reportFileName())
		if !ok {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".md"
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			e.Toast(err.Error(), true)
			return
		}
		e.Toast(i18n.Tf("已导出到 %s", filepath.Base(path)), false)
	})
}
