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
		"订阅|layer", "订阅覆写|layer", "全局覆写|layer", "自定义规则|layer", "Lanflow 设置|layer",
		"手动节点|layer", "链式代理|layer", "抓包|layer", "aTrust 兼容|layer", "Tailscale 兼容|layer", "内置 Tailscale|layer",
	})
	if !i18n.Has(key) {
		return src
	}
	return i18n.T(key)
}

func (p *Page) runtimeDialog(c *ui.Context, _ *ui.Theme) {
	d := &p.rt
	if !d.open {
		if len(d.lines) > 0 {
			d.lines = nil
		}
		return
	}
	k := env.Tokens(c)
	o := env.DialogOptions{Title: i18n.T("运行时配置"), Width: env.DialogWideWidth, Expanded: &p.dlgFull}
	if len(d.lines) > 0 {
		o.Copy = func() string {
			var b strings.Builder
			for _, l := range d.lines {
				b.WriteString(l.Text + "\n")
			}
			return b.String()
		}
	}
	env.Dialog(c.Key("runtime"), &d.open, o, func() {
		if d.err != "" {
			env.LongText(c, d.err, false).TextColor(k.BadText).Role(ui.RoleAlert)
			return
		}
		h := codeHeight(c, 480, 150, p.dlgFull)
		if d.loading {
			env.Frame(c, ui.Column(c)).Height(h).Shrink(1).MinHeight(0).Padding(8, 12).Background(env.Groove(c)).Children(func() {
				dialogStatus(c, i18n.T("正在合成…"))
			})
			return
		}
		// A virtual list: only the lines in view are built. A
		// subscription with ten thousand rules made thirty thousand
		// elements a frame as a plain scroll of rows.
		lines := d.lines
		size, _ := env.TextStyle(c, env.TextCaption)
		phone := env.FormOf(c) == env.FormPhone
		above := phone || env.TextScale(c) >= 1.5 // no room for the source beside a line
		source := func(l model.RuntimeLine) ui.Element {
			return env.Text(c, env.TextMini, runtimeSource(l.Source)).TextColor(k.Muted).Unselectable()
		}
		list := ui.List(c.Key("runtime-lines"), &d.list, len(lines), func(i int) {
			l := lines[i]
			ui.Column(c).Children(func() {
				if above && l.Source != "" {
					source(l).Padding(6, 10, 0, 10)
				}
				ui.Row(c).Gap(12).MinHeight(20).PaddingX(10).Children(func() {
					text := ui.Text(c, l.Text).Font("monospace").FontSize(size).Grow(1).PreserveSpaces()
					if !phone {
						text.NoWrap()
					}
					if !above && l.Source != "" {
						source(l)
					}
				})
			})
		}).Height(h).Shrink(1).MinHeight(0).Padding(8, 0).Background(env.Groove(c)).Selectable().KeepScrollbars(true).Label(i18n.T("运行时配置"))
		env.Frame(c, list)
	}, nil)
}
