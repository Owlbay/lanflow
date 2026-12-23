package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// runtimeDialog is the state of 运行时配置 (design §6.10).
type runtimeDialog struct {
	session int // numbers this opening, as overrideDialog's
	open    bool
	loading bool
	lines   []model.RuntimeLine
	err     string
	list    ui.ListState // the lines, virtualized: a config has tens of thousands
}

// ---- 运行时配置 (§6.10) ----

func (p *Page) openRuntime() {
	e := p.e
	session := p.rt.session + 1
	p.rt = runtimeDialog{session: session, open: true, loading: true}
	var lines []model.RuntimeLine
	e.Then(func() (err error) {
		lines, err = e.API.RuntimeConfig()
		return err
	}, func(err error) {
		if p.rt.session != session {
			return // opened again since: that opening's own job answers
		}
		p.rt.loading = false
		if err != nil {
			p.rt.err = err.Error()
			return
		}
		p.rt.lines = lines
	})
}

// runtimeSource words a line's source: the layer names of
// internal/profile (its layer… constants) are Chinese and translated here; any other
// is the user's own name of an override, shown as it is.
func runtimeSource(src string) string {
	key := i18n.KeyOf(src+"|layer", []string{
		"订阅|layer", "订阅覆写|layer", "全局覆写|layer", "自定义规则|layer", "澜流设置|layer",
		"手动节点|layer", "链式代理|layer", "抓包|layer", "aTrust 兼容|layer", "Tailscale 兼容|layer", "内置 Tailscale|layer",
	})
	if !i18n.Has(key) {
		return src
	}
	return i18n.T(key)
}

func (p *Page) runtimeDialog(c *ui.Context, t *ui.Theme) {
	e := p.e
	d := &p.rt
	if !d.open {
		if len(d.lines) > 0 {
			d.lines = nil
		}
		return
	}
	env.Modal(c, &d.open, func() {
		w, h := dialogSize(c, 620, 480, p.dlgFull)
		ui.Column(c.Key("runtime")).Width(w).Height(h).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("运行时配置")).FontSize(15).FontWeight(600).SingleLine().Shrink(1)
				ui.Spacer(c)
				env.ExpandButton(c, &p.dlgFull)
			})
			ui.Text(c, i18n.T("最终交给内核的配置（只读）。右侧灰字标注每段的来源。")).FontSize(12).TextColor(t.TextMuted)
			if d.loading || d.err != "" {
				ui.Scroll(c).Grow(1).Basis(0).MinHeight(120).Padding(8, 10).Radius(6).Background(t.Surface).Border(1, t.Border).Selectable().Children(func() {
					if d.loading {
						ui.Row(c).Gap(6).Children(func() {
							ui.Spinner(c)
							ui.Text(c, i18n.T("正在合成…")).TextColor(t.TextMuted)
						})
						return
					}
					ui.Text(c, d.err).TextColor(t.Danger)
				})
			} else {
				// A virtual list: only the lines in view are built. A
				// subscription with ten thousand rules made thirty thousand
				// elements a frame as a plain scroll of rows.
				lines := d.lines
				ui.List(c.Key("runtime-lines"), &d.list, len(lines), func(i int) {
					l := lines[i]
					ui.Row(c).Gap(12).MinHeight(20).PaddingX(10).Children(func() {
						ui.Text(c, l.Text).Font("monospace").FontSize(12).NoWrap().Grow(1).PreserveSpaces()
						if l.Source != "" {
							ui.Text(c, runtimeSource(l.Source)).FontSize(11).TextColor(t.TextMuted).Unselectable()
						}
					})
				}).Grow(1).Basis(0).MinHeight(120).Padding(8, 0).Radius(6).Background(t.Surface).Border(1, t.Border).Selectable().KeepScrollbars(true).Label(i18n.T("运行时配置"))
			}
			ui.Row(c).Gap(8).Children(func() {
				env.DialogButton(ui.Button(c, i18n.T("复制")), p.e.Phone).Disabled(len(d.lines) == 0).OnClick(func() {
					var b strings.Builder
					for _, l := range d.lines {
						b.WriteString(l.Text + "\n")
					}
					c.WriteClipboard(b.String())
					e.Toast(i18n.T("已复制"), false)
				})
				ui.Spacer(c)
				if env.DialogButton(ui.Button(c, i18n.T("关闭")), p.e.Phone).Clicked() {
					d.open = false
				}
			})
		})
	})
}
