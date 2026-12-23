package capture

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// intro is the first-run explanation (docs/capture.md §8 法律).
func (p *Page) intro(c *ui.Context, t *ui.Theme, st model.CaptureStatus) {
	e := p.e
	e.Kit.Section(c, i18n.T("开始之前"), "", func() {
		ui.Column(c).Padding(12).Gap(8).Children(func() {
			for _, l := range []string{
				i18n.T("HTTPS 解密只用于查看本机上你自己的应用发出了什么。不会解密局域网中其他设备的流量。"),
				i18n.T("澜流会安装一个只属于本机的根证书；它能为你选中的网站签发证书。私钥不离开本机，关闭解密 7 天后自动移除。"),
				i18n.T("解密期间会看到网页中他人的内容（例如消息、评论）。导出或分享记录前，请检查打码是否覆盖了凭据。"),
				i18n.T("公司设备上安装根证书可能违反管理规定，或被安全软件拦截。"),
				i18n.T("证书固定的应用、Firefox / Java / Node 等自带信任库的程序不会信任澜流根证书，它们的请求会失败或原样透传。系统代理模式下 HTTP/3（QUIC）不经过代理，看不到。"),
			} {
				ui.Text(c, "• "+l).FontSize(12).TextColor(t.Text)
			}
			ui.Checkbox(c.Key("ack"), &p.ack, i18n.T("我已了解，仅用于审计本机本人的应用"))
			ui.PrimaryButton(c, i18n.T("继续")).Disabled(!p.ack).OnClick(func() {
				set := st.Settings
				set.Acknowledged = true
				e.Run(func() error { return e.API.SaveCaptureSettings(set) }, "")
				p.loadEditor(set)
				p.editing = true
			})
		})
	})
}

func (p *Page) loadEditor(set model.CaptureSettings) {
	p.domains = strings.Join(set.Domains, "\n")
	p.bypass = strings.Join(set.Bypass, "\n")
	p.lanOK = strings.Join(set.AllowPrivate, "\n")
	p.apps = append([]model.CaptureApp(nil), set.Apps...)
	p.off = append([]string(nil), set.DisabledBuiltin...)
	p.ports = set.Ports
	p.autoOff = strconv.Itoa(autoOffShown(set))
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ',' || r == ' ' }) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// editor is the selection: domains, programs, skip list, timer.
func (p *Page) editor(c *ui.Context, t *ui.Theme, st model.CaptureStatus) {
	e := p.e
	if !st.Settings.Acknowledged {
		return
	}
	e.Kit.Section(c, i18n.T("要解密的域名"), i18n.T("每行一个：example.com 只匹配它自己，*.example.com 只匹配子域名，+.example.com 匹配它和全部子域名"), func() {
		ui.Column(c).Padding(12).Children(func() {
			ui.TextArea(c.Key("domains"), &p.domains).Font("monospace").FontSize(12).Lines(3, 10).Label(i18n.T("要解密的域名"))
		})
	})
	e.Kit.Section(c, i18n.T("允许内网地址"), i18n.T("每行一个，写法与上面的域名相同且必须已在上面选中：这些目标解析到内网地址（10.x、172.16-31.x、192.168.x 等）或是 .local/.lan/.corp 时仍然抓包，回流后照常按企业直连出站"), func() {
		ui.Column(c).Padding(12).Children(func() {
			ui.TextArea(c.Key("lanok"), &p.lanOK).Font("monospace").FontSize(12).Lines(2, 6).Label(i18n.T("允许内网地址"))
		})
	})
	p.checker(c, t)
	appNote := i18n.T("在「连接」页右键一行选择「解密此程序…」添加")
	if e.Mac {
		appNote = i18n.T("在「连接」页右键一行选择「解密此程序…」添加；会匹配整个 .app，包括其辅助进程")
	}
	e.Kit.Section(c, i18n.T("要解密的程序"), appNote, func() {
		ui.Column(c).Padding(12).Gap(6).Children(func() {
			if len(p.apps) == 0 {
				ui.Text(c, i18n.T("暂无")).FontSize(12).TextColor(t.TextMuted)
			}
			for i, a := range p.apps {
				i := i
				ui.Row(c.Key(fmt.Sprintf("app%d", i))).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.Name).FontWeight(600).FontSize(12)
					ui.Text(c, a.Match).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
					ui.Spacer(c)
					ui.Button(c, i18n.T("移除")).OnClick(func() { p.apps = append(p.apps[:i:i], p.apps[i+1:]...) })
				})
			}
			ui.Text(c, i18n.T("Electron 应用（Slack、VS Code、Discord…）主进程的请求不信任系统根证书，会失败或透传；Node 程序可设置 NODE_EXTRA_CA_CERTS 指向导出的根证书。")).FontSize(11).TextColor(t.TextMuted)
		})
	})
	e.Kit.Section(c, i18n.T("跳过"), i18n.T("这些主机从不解密；内置条目可逐条停用"), func() {
		ui.Column(c).Padding(12).Gap(8).Children(func() {
			ui.TextArea(c.Key("bypass"), &p.bypass).Font("monospace").FontSize(12).Lines(2, 8).Label(i18n.T("自定义跳过"))
			ui.Row(c).Children(func() {
				ui.MenuButton(c, i18n.Tf("内置跳过列表（%d 条，停用 %d 条）", len(model.CaptureBuiltinBypass), len(p.off)), func(m *ui.Menu) {
					for _, b := range model.CaptureBuiltinBypass {
						b := b
						on := true
						for _, o := range p.off {
							if o == b {
								on = false
							}
						}
						if m.Item(b).Checked(on).Chosen() {
							if on {
								p.off = append(p.off, b)
							} else {
								var keep []string
								for _, o := range p.off {
									if o != b {
										keep = append(keep, o)
									}
								}
								p.off = keep
							}
						}
					}
				})
			})
		})
	})
	e.Kit.Section(c, i18n.T("选项"), "", func() {
		e.Kit.Row(c, i18n.T("自动关闭（分钟）"), i18n.T("0 表示不自动关闭"), func() {
			ui.TextInput(c.Key("autooff"), &p.autoOff).Width(80).Label(i18n.T("自动关闭（分钟）"))
		})
		e.Kit.Row(c, i18n.T("端口"), i18n.T("用 / 分隔，默认 80/443/8443"), func() {
			ui.TextInput(c.Key("ports"), &p.ports).Width(160).Placeholder(model.CaptureDefaultPorts).Label(i18n.T("端口"))
		})
	})
	ui.Row(c).Gap(8).Children(func() {
		ui.Spacer(c)
		ui.PrimaryButton(c, i18n.T("保存")).OnClick(func() { p.save(st.Settings) })
	})
}

// checker runs CheckCaptureTarget and lists its stages.
func (p *Page) checker(c *ui.Context, t *ui.Theme) {
	e := p.e
	e.Kit.Section(c, i18n.T("检查目标"), i18n.T("输入域名、域名:端口或网址，逐项说明为什么能或不能抓包（检查的是已保存的选择）"), func() {
		ui.Column(c).Padding(12).Gap(6).Children(func() {
			p.chk.Lock()
			running, res := p.chk.running, p.chk.res
			p.chk.Unlock()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("chktarget"), &p.chk.target).Placeholder("https://example.com").Label(i18n.T("检查目标")).Grow(1)
				ui.Button(c, i18n.T("检查")).Disabled(running || strings.TrimSpace(p.chk.target) == "").OnClick(func() {
					target, api, redraw := p.chk.target, e.API, e.Redraw
					p.chk.Lock()
					p.chk.running = true
					p.chk.Unlock()
					go func() {
						r := api.CheckCaptureTarget(target)
						p.chk.Lock()
						p.chk.running, p.chk.res = false, &r
						p.chk.Unlock()
						redraw()
					}()
				})
			})
			if running {
				ui.Text(c, i18n.T("检查中…")).FontSize(12).TextColor(t.TextMuted)
			}
			if res == nil {
				return
			}
			col := t.Text
			if res.Reason != model.CaptureOK {
				col = t.Danger
			}
			ui.Text(c, fmt.Sprintf("%s:%d · %s (%s)", res.Host, res.Port, res.Summary, res.Reason)).FontWeight(600).FontSize(12).TextColor(col)
			if res.Advice != "" {
				ui.Text(c, res.Advice).FontSize(12).TextColor(t.Text)
			}
			for i, st := range res.Steps {
				mark, mc := "✓", t.Text
				switch {
				case st.Skip:
					mark, mc = "–", t.TextMuted
				case !st.OK:
					mark, mc = "✗", t.Danger
				}
				ui.Row(c.Key(fmt.Sprintf("chk%d", i))).Gap(8).Children(func() {
					ui.Text(c, mark).FontSize(12).TextColor(mc).Shrink(0)
					ui.Text(c, st.Stage).FontSize(12).FontWeight(600).Shrink(0)
					ui.Text(c, st.Detail).FontSize(12).TextColor(t.TextMuted).Shrink(1)
				})
			}
		})
	})
}

func (p *Page) save(prev model.CaptureSettings) {
	e := p.e
	set := prev
	set.Domains = lines(p.domains)
	set.Bypass = lines(p.bypass)
	set.AllowPrivate = lines(p.lanOK)
	set.Apps = append([]model.CaptureApp(nil), p.apps...)
	set.DisabledBuiltin = append([]string(nil), p.off...)
	set.Ports = strings.TrimSpace(p.ports)
	n, err := strconv.Atoi(strings.TrimSpace(p.autoOff))
	if err != nil || n < 0 {
		e.Toast(i18n.T("自动关闭时间应为不小于 0 的分钟数"), true)
		return
	}
	if sameSelection(set, prev) && n == autoOffShown(prev) {
		// Nothing was edited: leave without saving again (a save makes a
		// running capture follow the selection anew).
		p.editing = false
		return
	}
	save := func() {
		set.AutoOffMin = n
		e.Run(func() error { return e.API.SaveCaptureSettings(set) }, i18n.T("已保存"))
		p.editing = false
	}
	if n == 0 && prev.AutoOffMin != 0 {
		e.Confirm(i18n.T("不自动关闭解密？"), i18n.T("解密会一直开着，直到你手动关闭。根证书在开启期间始终受信任。"), i18n.T("不自动关闭"), true, save)
		return
	}
	save()
}

// autoOffShown is the automatic turn-off the editor shows for set.
func autoOffShown(set model.CaptureSettings) int {
	if set.AutoOffMin < 0 {
		return model.CaptureDefaultAutoOff
	}
	return set.AutoOffMin
}

// sameSelection reports whether a and b hold the same of what the editor
// edits, the automatic turn-off aside.
func sameSelection(a, b model.CaptureSettings) bool {
	return slices.Equal(a.Domains, b.Domains) && slices.Equal(a.Bypass, b.Bypass) && slices.Equal(a.AllowPrivate, b.AllowPrivate) &&
		slices.Equal(a.Apps, b.Apps) && slices.Equal(a.DisabledBuiltin, b.DisabledBuiltin) && a.Ports == b.Ports
}

// handleArg: "add-host:<host>" or "add-app:<path>\n<name>", from the 连接
// page or a row here. Before the first-run explanation is accepted the
// selection editor opens with it after adding.
func (p *Page) handleArg(a string, st model.CaptureStatus) {
	e := p.e
	enable := st.CA == model.CATrusted && st.Settings.Acknowledged
	okLabel := i18n.T("添加")
	tail := ""
	if enable && !st.Enabled {
		okLabel = i18n.T("添加并开启解密")
	}
	if !enable {
		tail = "\n\n" + i18n.T("添加后请先在本页安装根证书并阅读说明，再开启解密。")
	}
	switch {
	case strings.HasPrefix(a, "add-host:"):
		host := strings.TrimPrefix(a, "add-host:")
		e.Confirm(i18n.Tf("解密 %s？", host), i18n.Tf("将添加选择项「%s」（只匹配这个主机名；要包含子域名请在选择中写成 +.%s）。", host, host)+tail, okLabel, false, func() {
			e.Run(func() error { return e.API.AddCaptureDomain(host, enable) }, "")
			p.afterAdd(st)
		})
	case strings.HasPrefix(a, "add-app:"):
		path, name, _ := strings.Cut(strings.TrimPrefix(a, "add-app:"), "\n")
		sel := app.CaptureAppFor(path, name)
		body := i18n.Tf("将添加选择项「%s」：这个程序（及其辅助进程）访问的所有 HTTPS 主机都会解密，跳过列表除外。", sel.Match)
		if !e.Mac {
			body = i18n.Tf("将添加选择项「%s」：这个程序访问的所有 HTTPS 主机都会解密，跳过列表除外。", sel.Match)
		}
		e.Confirm(i18n.Tf("解密程序 %s？", sel.Name), body+tail, okLabel, false, func() {
			e.Run(func() error { return e.API.AddCaptureApp(path, name, enable) }, "")
			p.afterAdd(st)
		})
	}
}

// saveDialog asks where to save a file; tests replace it.
var saveDialog = func(o mygo.SaveDialogOptions) (string, error) { return mygo.Dialog.Save(o) }

// exportHAR and exportCA ask where to save, then export. They are called
// from a menu item or a confirmation, while the view builds: the system
// dialog blocks, so it runs on its own goroutine (as the 日志 page's
// ExportDiagnostics), not inside the build.
func (p *Page) exportHAR(bodies bool) {
	e, title := p.e, i18n.T("导出 HAR")
	p.spawn(func() {
		path, err := saveDialog(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: "lanflow-capture.har",
			Filters:     []mygo.FileFilter{{Name: "HAR", Extensions: []string{"har"}}},
		})
		if err != nil || path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".har"
		}
		e.Run(func() error { return e.API.ExportHAR(path, bodies) }, i18n.Tf("已导出到 %s", filepath.Base(path)))
	})
}

func (p *Page) exportCA() {
	e, title := p.e, i18n.T("导出根证书")
	p.spawn(func() {
		path, err := saveDialog(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: "lanflow-ca.pem",
			Filters:     []mygo.FileFilter{{Name: "PEM / CRT", Extensions: []string{"pem", "crt"}}},
		})
		if err != nil || path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".pem"
		}
		e.Run(func() error { return e.API.ExportCACert(path) }, i18n.Tf("已导出到 %s", filepath.Base(path)))
	})
}

// spawn runs fn on its own goroutine (go, unless a test set p.async).
func (p *Page) spawn(fn func()) {
	if p.async != nil {
		p.async(fn)
		return
	}
	go fn()
}
