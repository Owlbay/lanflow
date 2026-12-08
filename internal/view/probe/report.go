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
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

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

// hasReport reports whether the current tab has result data ready to copy or export.
func (p *Page) hasReport(snap model.ProxySnapshot, target string) bool {
	switch p.tab {
	case tabIP:
		rep, has := p.e.API.Probe().IP[target]
		return has && !rep.Running && (rep.IP != "" || rep.Error != "")
	case tabUnlock:
		rep, has := p.e.API.Probe().Unlock[target]
		return has && len(rep.Results) > 0
	case tabRegion:
		return len(p.e.API.Probe().Region.Nodes) > 0
	default:
		return len(p.e.API.LeakCheck().Items) > 0
	}
}

// formatReport formats the current tab's result as readable Markdown.
func (p *Page) formatReport(snap model.ProxySnapshot, target string) string {
	switch p.tab {
	case tabIP:
		rep, has := p.e.API.Probe().IP[target]
		if !has || (rep.IP == "" && rep.Error == "") {
			return ""
		}
		return formatIPReport(target, rep)
	case tabUnlock:
		rep, has := p.e.API.Probe().Unlock[target]
		if !has || len(rep.Results) == 0 {
			return ""
		}
		return formatUnlockReport(target, rep)
	case tabRegion:
		rep := p.e.API.Probe().Region
		if len(rep.Nodes) == 0 {
			return ""
		}
		return formatRegionReport(rep, snap, p.regionSort)
	default:
		lk := p.e.API.LeakCheck()
		if len(lk.Items) == 0 {
			return ""
		}
		return formatLeakReport(lk)
	}
}

// reportFileName returns a suggested filename for exporting the current tab's report.
func (p *Page) reportFileName() string {
	stamp := time.Now().Format("20060102-1504")
	return fmt.Sprintf("lanflow-%s-report-%s.md", tabKeys[p.tab], stamp)
}

// reportTools renders the 复制报告 and 导出报告 header buttons.
func (p *Page) reportTools(c *ui.Context, snap model.ProxySnapshot, target string, hasRep bool) {
	e := p.e
	copyBtn := ui.Button(c.Key("copy-report"), "").Label(i18n.T("复制报告")).Tooltip(i18n.T("复制当前检测报告到剪贴板")).Disabled(!hasRep)
	copyBtn.Children(func() {
		e.Kit.Icon(c, "copy", 13)
		ui.Text(c, i18n.T("复制报告")).SingleLine()
	})
	if copyBtn.Clicked() {
		if txt := p.formatReport(snap, target); txt != "" {
			c.WriteClipboard(txt)
			e.Toast(i18n.T("已复制"), false)
		}
	}

	exportBtn := ui.Button(c.Key("export-report"), "").Label(i18n.T("导出报告")).Tooltip(i18n.T("将当前检测报告保存为文件")).Disabled(!hasRep)
	exportBtn.Children(func() {
		e.Kit.Icon(c, "down", 13)
		ui.Text(c, i18n.T("导出报告")).SingleLine()
	})
	if exportBtn.Clicked() {
		if txt := p.formatReport(snap, target); txt != "" {
			p.exportReport(txt, p.reportFileName())
		}
	}
}

// exportReport asks for a destination path and writes content off the UI thread.
func (p *Page) exportReport(content, defaultName string) {
	e := p.e
	p.async(func() {
		path, ok := p.saveFile(defaultName)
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

func leakStatusText(status string) string {
	switch status {
	case model.LeakOK:
		return i18n.T("正常")
	case model.LeakWarn:
		return i18n.T("部分")
	case model.LeakFail:
		return i18n.T("泄漏")
	case model.LeakSkipped:
		return i18n.T("跳过")
	default:
		return i18n.T("未检查")
	}
}

func nativeText(native string) string {
	switch native {
	case model.NativeYes:
		return i18n.T("原生")
	case model.NativeBroadcast:
		return i18n.T("广播")
	default:
		return i18n.T("未知")
	}
}

func yesNoText(v bool) string {
	if v {
		return i18n.T("是")
	}
	return i18n.T("否")
}

func mdCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return s
}

// formatLeakReport formats a 泄漏检查 result as readable Markdown.
func formatLeakReport(lk model.LeakResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.T("泄漏检查报告"))
	if !lk.CheckedAt.IsZero() {
		fmt.Fprintf(&b, "\n- %s: %s\n", i18n.T("检查时间"), lk.CheckedAt.Format("2006-01-02 15:04:05"))
	}
	if lk.Error != "" {
		fmt.Fprintf(&b, "- %s: %s\n", i18n.T("错误"), lk.Error)
	}
	for _, it := range lk.Items {
		name := it.Title
		if name == "" {
			name = it.Name
		}
		fmt.Fprintf(&b, "\n## %s — %s\n", name, leakStatusText(it.Status))
		if it.Summary != "" {
			fmt.Fprintf(&b, "%s\n", it.Summary)
		}
		for _, r := range it.Rows {
			fmt.Fprintf(&b, "- %s: %s\n", r.Label, r.Value)
		}
		if it.Detail != "" {
			fmt.Fprintf(&b, "\n> %s\n", it.Detail)
		}
	}
	return b.String()
}

// formatIPReport formats an IP 纯净度 result as readable Markdown.
func formatIPReport(target string, rep model.IPReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.Tf("IP 纯净度报告 · %s", targetLabel(target)))
	if !rep.CheckedAt.IsZero() {
		fmt.Fprintf(&b, "\n- %s: %s\n", i18n.T("检查时间"), rep.CheckedAt.Format("2006-01-02 15:04:05"))
	}
	if rep.Error != "" {
		fmt.Fprintf(&b, "- %s: %s\n", i18n.T("错误"), rep.Error)
		return b.String()
	}
	fmt.Fprintf(&b, "- %s: %s\n", i18n.T("出口 IP"), env.Dash(rep.IP))
	fmt.Fprintf(&b, "- %s: %s\n", i18n.T("位置"), placeText(false, rep.Place))
	fmt.Fprintf(&b, "- %s: %s\n", i18n.T("运营商"), orgText(rep.ASN, rep.Org))
	fmt.Fprintf(&b, "- %s: %s\n", i18n.T("IP 类型"), kindText(rep.Kind))
	nat := nativeText(rep.Native)
	if rep.NativeWhy != "" {
		nat += " (" + rep.NativeWhy + ")"
	}
	fmt.Fprintf(&b, "- %s: %s\n", i18n.T("原生 IP"), nat)
	if rep.Colo != "" {
		fmt.Fprintf(&b, "- %s: %s\n", i18n.T("CF 机房"), rep.Colo)
	}
	if len(rep.Sources) > 0 {
		fmt.Fprintf(&b, "- %s: %s\n", i18n.T("来源"), strings.Join(rep.Sources, " · "))
	}
	if len(rep.Risk) > 0 || rep.RiskError != "" {
		fmt.Fprintf(&b, "\n## %s\n", i18n.T("风险评估"))
		for _, r := range rep.Risk {
			fmt.Fprintf(&b, "\n### %s\n", i18n.Tf("来源 %s", r.Source))
			if r.HasScore {
				fmt.Fprintf(&b, "- %s: %d / 100\n", i18n.T("风险分"), r.Score)
				fmt.Fprintf(&b, "- %s: %s\n", i18n.T("住宅 IP"), yesNoText(r.Residential))
				if r.HasBroadcast {
					fmt.Fprintf(&b, "- %s: %s\n", i18n.T("广播 IP"), yesNoText(r.Broadcast))
				}
			}
			if r.HasFlags {
				fmt.Fprintf(&b, "- %s: %s\n", i18n.T("代理 / VPN"), yesNoText(r.Proxy))
				fmt.Fprintf(&b, "- %s: %s\n", i18n.T("机房"), yesNoText(r.Hosting))
				fmt.Fprintf(&b, "- %s: %s\n", i18n.T("移动网络"), yesNoText(r.Mobile))
			}
			if r.RegionOfBlock != "" {
				fmt.Fprintf(&b, "- %s: %s\n", i18n.T("判定地区"), countryText(r.RegionOfBlock))
			}
		}
		if rep.RiskError != "" {
			fmt.Fprintf(&b, "\n- %s\n", i18n.Tf("在线来源读取失败：%s", rep.RiskError))
		}
	}
	return b.String()
}

// formatUnlockReport formats an 解锁检测 result as a Markdown table.
func formatUnlockReport(target string, rep model.UnlockReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.Tf("解锁检测报告 · %s", targetLabel(target)))
	if !rep.CheckedAt.IsZero() {
		fmt.Fprintf(&b, "\n- %s: %s\n", i18n.T("检查时间"), rep.CheckedAt.Format("2006-01-02 15:04:05"))
	}
	if rep.Error != "" {
		fmt.Fprintf(&b, "- %s: %s\n", i18n.T("错误"), rep.Error)
	}
	fmt.Fprintf(&b, "\n| %s | %s | %s | %s | %s |\n",
		i18n.T("服务"), i18n.T("结果"), i18n.T("地区"), i18n.T("说明"), i18n.T("耗时"))
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, r := range rep.Results {
		ms := "—"
		if r.Millis > 0 {
			ms = fmt.Sprintf("%d ms", r.Millis)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
			mdCell(i18n.T(r.Service)),
			mdCell(unlockText(r.Status)),
			mdCell(countryText(r.Region)),
			mdCell(env.Dash(r.Note)),
			ms)
	}
	return b.String()
}

// formatRegionReport formats a 地区探查 result as a Markdown table.
func formatRegionReport(rep model.RegionReport, snap model.ProxySnapshot, sortOrder ui.SortOrder) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.Tf("地区探查报告 · %s", countryText(rep.Country)))
	if !rep.CheckedAt.IsZero() {
		fmt.Fprintf(&b, "\n- %s: %s\n", i18n.T("探查时间"), rep.CheckedAt.Format("2006-01-02 15:04:05"))
	}
	if rep.Error != "" {
		fmt.Fprintf(&b, "- %s: %s\n", i18n.T("错误"), rep.Error)
	}
	rows := make([]regionRow, len(rep.Nodes))
	for i, n := range rep.Nodes {
		if px, ok := snap.Proxies[n.Node]; ok && (n.Testing || n.Delay == 0) {
			n.Delay, n.Testing = px.Delay, px.Testing || n.Testing
		}
		r := regionRow{RegionNode: n}
		for _, u := range n.Unlock {
			r.total++
			if u.Status == model.UnlockYes || u.Status == model.UnlockPartial {
				r.unlocked++
			}
		}
		rows[i] = r
	}
	sortRows(rows, sortOrder)

	fmt.Fprintf(&b, "\n| %s | %s | %s | %s | %s |\n",
		i18n.T("节点"), i18n.T("延迟"), i18n.T("出口 IP"), i18n.T("出口位置"), i18n.T("解锁"))
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		ip := "—"
		place := "—"
		if r.Error != "" {
			ip = i18n.T("失败") + " (" + r.Error + ")"
		} else if r.Probed {
			ip = env.Dash(r.Exit.IP)
			place = placeText(false, r.Exit.Place)
		}
		unlock := "—"
		if rep.WithUnlock && r.total > 0 {
			unlock = i18n.Tf("%d / %d 可用", r.unlocked, r.total)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
			mdCell(r.Node),
			mdCell(env.FmtDelay(r.Delay, r.Testing)),
			mdCell(ip),
			mdCell(place),
			mdCell(unlock))
	}
	return b.String()
}
