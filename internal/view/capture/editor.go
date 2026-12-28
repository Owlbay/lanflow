package capture

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// edit opens the selection's editor.
func (p *Page) edit(set model.CaptureSettings) {
	p.loadEditor(set)
	p.editing = true
}

// doneEditing is 完成: it saves what was edited; an invalid value keeps the
// editor open with its message (save).
func (p *Page) doneEditing(st model.CaptureStatus) {
	if !st.Settings.Acknowledged {
		p.editing = false // only the first-run explanation showed
		return
	}
	p.save(st.Settings)
}

// editorView is what the editor's page holds.
func (p *Page) editorView(c *ui.Context, st model.CaptureStatus) {
	ui.Column(c.Key("banners")).Gap(8).Shrink(0).Children(func() { p.banners(c, st) })
	if !st.Settings.Acknowledged {
		p.intro(c, st)
		return
	}
	p.editor(c)
}

// intro is the first-run explanation (docs/capture.md §8 法律).
func (p *Page) intro(c *ui.Context, st model.CaptureStatus) {
	e, z := p.e, env.Sizes(c)
	e.Kit.Section(c, i18n.T("开始之前"), "", func() {
		ui.Column(c).Padding(z.CardPad, z.CardPadWide).Gap(10).AlignItems(ui.Start).Children(func() {
			points := []string{
				i18n.T("只解密本机上你选中的网站和程序，不解密局域网中其他设备的流量。"),
				i18n.T("Lanflow 会安装一个只属于本机的根证书；它能为你选中的网站签发证书。私钥不离开本机，关闭解密 7 天后自动移除。"),
				i18n.T("解密期间会看到网页中他人的内容（例如消息、评论）。导出或分享记录前，请检查打码是否覆盖了凭据。"),
				i18n.T("公司设备上安装根证书可能违反管理规定，或被安全软件拦截。"),
				i18n.T("证书固定的应用、Firefox / Java / Node 等自带信任库的程序不会信任 Lanflow 根证书，它们的请求会失败或原样透传。"),
			}
			if !e.Mobile { // iOS and Android have the VPN alone
				points = append(points, i18n.T("系统代理模式下 HTTP/3（QUIC）不经过代理，看不到。"))
			}
			for _, l := range points {
				env.Text(c, env.TextBody, "• "+l)
			}
			checkbox(c, "ack", &p.ack, i18n.T("我已了解，仅用于审计本机本人的应用"))
			env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("继续"), Disabled: !p.ack, OnClick: func() {
				set := st.Settings
				set.Acknowledged = true
				e.Try(i18n.T("抓包设置没有生效"), func() error { return e.API.SaveCaptureSettings(set) }, nil)
				p.edit(set)
			}})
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
	p.autoOff, p.autoOffErr = strconv.Itoa(autoOffShown(set)), ""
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

// area is a text box for several lines, in the monospaced font.
func area(c *ui.Context, key, label string, text *string, least, most int) ui.Element {
	return env.TextArea(c.Key(key), text, true, "").Lines(least, most).Label(label).Padding(10, 14)
}

// field is an input field w wide.
func field(c *ui.Context, key, label string, text *string, w float32) (in ui.Element) {
	ui.Column(c.Key(key)).Width(w).Children(func() { in = env.Input(c, text, "").Label(label) })
	return in
}

// editor is the selection: domains, programs, skip list, timer.
func (p *Page) editor(c *ui.Context) {
	e, z := p.e, env.Sizes(c)
	group := func(title, about string, body func()) {
		head := about
		if p.phone() {
			head = "" // a narrow column beside the title: in the card instead
		}
		e.Kit.Section(c, title, head, func() {
			ui.Column(c).Padding(z.CardPad).Gap(10).Children(func() {
				if p.phone() {
					note(c, about)
				}
				body()
			})
		})
	}
	group(i18n.T("要解密的域名"), i18n.T("每行一个：example.com 只匹配它自己，*.example.com 只匹配子域名，+.example.com 匹配它和全部子域名"), func() {
		area(c, "domains", i18n.T("要解密的域名"), &p.domains, 3, 10)
	})
	group(i18n.T("允许内网地址"), i18n.T("每行一个，必须与上面的某一行完全相同。它们解析到内网地址（10.x、172.16-31.x、192.168.x 等）或是 .local/.lan/.corp 时仍然抓包"), func() {
		area(c, "lanok", i18n.T("允许内网地址"), &p.lanOK, 2, 6)
	})
	p.checker(c, group)
	appNote := i18n.T("在「连接」页右键一行选择「解密此程序…」添加")
	switch {
	case e.Touch:
		appNote = i18n.T("在「连接」页长按一行选择「解密此程序…」添加")
	case e.Mac:
		appNote = i18n.T("在「连接」页右键一行选择「解密此程序…」添加；会匹配整个 .app，包括其辅助进程")
	}
	group(i18n.T("要解密的程序"), appNote, func() {
		if len(p.apps) == 0 {
			note(c, i18n.T("暂无"))
		}
		for i, a := range p.apps {
			ui.Row(c.Key(fmt.Sprintf("app%d", i))).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
					env.Text(c, env.TextBodyStrong, a.Name).SingleLine()
					note(c, a.Match).SingleLine()
				})
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("移除"), OnClick: func() {
					p.apps = append(p.apps[:i:i], p.apps[i+1:]...)
				}}).Shrink(0)
			})
		}
		note(c, i18n.T("Electron 应用（Slack、VS Code、Discord…）主进程的请求不信任系统根证书，会失败或透传；Node 程序可设置 NODE_EXTRA_CA_CERTS 指向导出的根证书。"))
	})
	group(i18n.T("跳过"), i18n.T("这些主机从不解密"), func() {
		area(c, "bypass", i18n.T("自定义跳过"), &p.bypass, 2, 8)
		ui.Row(c).Children(func() { p.builtinList(c) })
	})
	e.Kit.Section(c, i18n.T("选项"), "", func() {
		e.Kit.Row(c, i18n.T("自动关闭（分钟）"), i18n.T("0 表示不自动关闭"), func() {
			ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
				if field(c, "autooff", i18n.T("自动关闭（分钟）"), &p.autoOff, 96).Bind(&p.autoOffBox).Changed() {
					p.autoOffErr = ""
				}
				if p.autoOffErr != "" {
					says := env.ErrorText(c, p.autoOffErr)
					if p.autoOffSeek { // it may be out of sight
						p.autoOffBox.Focus(c)
						says.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
					}
				}
				p.autoOffSeek = false
			})
		})
		e.Kit.Row(c, i18n.T("端口"), i18n.T("用 / 分隔，默认 80/443/8443"), func() {
			field(c, "ports", i18n.T("端口"), &p.ports, 176).Placeholder(model.CaptureDefaultPorts)
		})
	})
}

// builtinList is the button and the list of the hosts skipped by itself: those
// ticked are.
func (p *Page) builtinList(c *ui.Context) {
	b := env.Button(c.Key("builtin"), env.Btn{Kind: env.Secondary, OnCard: true, Chevron: true,
		Label: i18n.Tf("内置跳过列表（%d 条，停用 %d 条）", len(model.CaptureBuiltinBypass), len(p.off))})
	items := make([]env.PickItem, len(model.CaptureBuiltinBypass))
	p.on = p.on[:0]
	for i, host := range model.CaptureBuiltinBypass {
		items[i].Label = host
		if !slices.Contains(p.off, host) {
			p.on = append(p.on, host)
		}
	}
	if env.Pick(c, b, env.PickOptions{Title: i18n.T("内置跳过列表"), Items: items, Values: &p.on}).Changed() {
		// The order stays, for what is turned off and on again to be no change.
		off := slices.DeleteFunc(slices.Clone(p.off), func(h string) bool { return slices.Contains(p.on, h) })
		for _, host := range model.CaptureBuiltinBypass {
			if !slices.Contains(p.on, host) && !slices.Contains(off, host) {
				off = append(off, host)
			}
		}
		p.off = off
		c.Invalidate() // the button is drawn already
	}
}

// checker runs CheckCaptureTarget and lists its stages.
func (p *Page) checker(c *ui.Context, group func(title, note string, body func())) {
	e, k := p.e, env.Tokens(c)
	group(i18n.T("检查目标"), i18n.T("输入域名、域名:端口或网址，检查它能否抓包。只按已保存的选择检查"), func() {
		p.chk.Lock()
		running, res := p.chk.running, p.chk.res
		p.chk.Unlock()
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				env.AddressKeys(env.Input(c.Key("chktarget"), &p.chk.target, "")).Placeholder("https://example.com").Label(i18n.T("检查目标"))
			})
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("检查"), Busy: running,
				Disabled: running || strings.TrimSpace(p.chk.target) == "", OnClick: func() {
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
				}}).Shrink(0)
		})
		if res == nil {
			return
		}
		col := k.Text
		if res.Reason != model.CaptureOK {
			col = k.BadText
		}
		env.Text(c, env.TextBodyStrong, fmt.Sprintf("%s:%d · %s (%s)", res.Host, res.Port, res.Summary, res.Reason)).TextColor(col)
		if res.Advice != "" {
			env.Text(c, env.TextBody, res.Advice)
		}
		for i, st := range res.Steps {
			mark := "green"
			switch {
			case st.Skip:
				mark = "gray"
			case !st.OK:
				mark = "red"
			}
			ui.Row(c.Key(fmt.Sprintf("chk%d", i))).Gap(8).AlignItems(ui.Center).Children(func() {
				e.Kit.Mark(c, mark)
				env.Text(c, env.TextControl, st.Stage).Shrink(0)
				note(c, st.Detail).Shrink(1).MinWidth(0)
			})
		}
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
		p.autoOffErr, p.autoOffSeek = i18n.T("自动关闭时间应为不小于 0 的分钟数"), true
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
		e.Try(i18n.T("抓包设置没有生效"), func() error { return e.API.SaveCaptureSettings(set) }, nil)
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
	add := func(job func() error) {
		if enable && !st.Enabled && !p.turn.busy() {
			p.switchDecryption(true, job)
		} else {
			e.Try(i18n.T("解密列表没有生效"), job, nil)
		}
		p.afterAdd(st)
	}
	switch {
	case strings.HasPrefix(a, "add-host:"):
		host := strings.TrimPrefix(a, "add-host:")
		e.Confirm(i18n.Tf("解密 %s？", inTitle(host)), i18n.Tf("只匹配这个主机名；要包含子域名，请在选择中写成 +.%s。", host)+tail, okLabel, false, func() {
			add(func() error { return e.API.AddCaptureDomain(host, enable) })
		})
	case strings.HasPrefix(a, "add-app:"):
		path, name, _ := strings.Cut(strings.TrimPrefix(a, "add-app:"), "\n")
		body := i18n.T("这个程序访问的所有 HTTPS 主机都会解密，跳过列表除外。")
		if e.Mac {
			body = i18n.T("这个程序（及其辅助进程）访问的所有 HTTPS 主机都会解密，跳过列表除外。")
		}
		e.ConfirmNamed(i18n.T("解密程序 %s？"), app.CaptureAppFor(path, name).Name, body+tail, okLabel, func() {
			add(func() error { return e.API.AddCaptureApp(path, name, enable) })
		})
	}
}

// inTitle is a host as a confirmation's title has it, which has two lines: one
// too long loses its middle, both ends being what tell it from others. The
// body has it whole.
func inTitle(host string) string {
	return env.CutMiddle(host, func(s string) bool { return utf8.RuneCountInString(s) <= 26 })
}

// exportHAR and exportCA ask where to save, then export. They are called
// from a menu item or a confirmation, while the view builds: the system
// dialog blocks, so it runs on its own goroutine (as the 日志 page's
// ExportDiagnostics), not inside the build.
func (p *Page) exportHAR(bodies bool) {
	e, title := p.e, i18n.T("导出 HAR")
	p.spawn(func() {
		e.Export(env.Export{
			Title:   title,
			Name:    "lanflow-capture.har",
			Filters: []mygo.FileFilter{{Name: "HAR", Extensions: []string{"har"}}},
			Write:   func(path string) error { return e.API.ExportHAR(path, bodies) },
		})
	})
}

func (p *Page) exportCA() {
	e, title, name := p.e, i18n.T("导出根证书"), "lanflow-ca.pem"
	if e.Linux {
		name = "lanflow-ca.crt" // update-ca-certificates takes no other
	}
	p.spawn(func() {
		e.Export(env.Export{
			Title:   title,
			Name:    name,
			Filters: []mygo.FileFilter{{Name: "PEM / CRT", Extensions: []string{"pem", "crt"}}},
			Write:   e.API.ExportCACert,
		})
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
