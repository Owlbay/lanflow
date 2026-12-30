package probe

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// What the 检测 page has of its own on a phone (docs/phone-ui.md): the exit, a
// row that pushes the list of exits, and the one button the screen's width,
// over the same verdict and cards as elsewhere. Nothing is said in a tooltip
// only. The report's actions and 检测设置, which is pushed too, are in the top
// bar's ⋯ (PhoneActions).

// PhoneActions are the top bar's: ⋯ with the report's, disabled until there
// is one, and 检测设置.
func (p *Page) PhoneActions(c *ui.Context) {
	s := p.read()
	env.Menu(c, env.IconButton(c, p.e.Kit, "more", i18n.T("更多")), func(m *ui.Menu) {
		p.reportMenu(c, m, s, i18n.T("导出报告"))
		m.Separator()
		if env.Item(m, i18n.T("检测设置")).Chosen() {
			p.openSettings()
		}
	}, env.MenuOptions{End: true})
}

// PhoneSub is the pushed list of exits, or 检测设置.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	switch {
	case p.choosing.Load():
		return i18n.T("出口"), i18n.T("检测"), true
	case p.settings.Load() == settingsPushed:
		return i18n.T("检测设置"), i18n.T("检测"), true
	}
	return "", "", false
}

// PhonePop closes what is pushed.
func (p *Page) PhonePop() {
	p.choosing.Store(false)
	p.settings.CompareAndSwap(settingsPushed, settingsShut)
}

// Hidden is called by the shell when the page goes out of sight: coming
// back shows the page, not what it pushed (a dialog stays), and follows the
// main group again unless the user chose an exit. It may run on another
// goroutine than the UI's (the app going to the background).
func (p *Page) Hidden() {
	p.PhonePop()
	p.kept.Store(nil)
}

// phoneView draws the page on a phone.
func (p *Page) phoneView(c *ui.Context, l layout, s state) {
	z := env.Sizes(c)
	if p.choosing.Load() {
		p.phoneExits(c, p.exits(), s.target)
		return
	}
	if p.settings.Load() == settingsPushed {
		room := env.BarRoom(c)
		ui.Scroll(c.Key("phone-probe-settings")).Fill().Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(0, z.PagePad, 16+room, z.PagePad).Gap(24).Children(func() { p.settingsBody(c) })
		})
		return
	}
	p.e.Scroll(c, env.Probe).Fill().Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(0, z.PagePad, 16, z.PagePad).Gap(z.CardGap).Children(func() {
			card(c.Key("exit")).Children(func() { p.phoneExitRow(c, s.target) })
			if !s.reachable() {
				p.e.Kit.Banner(c, "warn", s.unreachable(), nil)
			}
			label, disabled, run := p.primary(s)
			env.Button(c.Key("run"), env.Btn{Kind: env.Primary, Label: label, Busy: s.run.Running, Disabled: disabled, OnClick: run}).FillWidth().Justify(ui.Center)
			p.drawVerdict(c, l, s.verdict())
			p.drawCards(c, l, s)
			env.Text(c, env.TextCaption, s.footnote()).TextColor(env.Tokens(c).Muted).PaddingX(4)
		})
	})
}

// phoneExitRow shows the exit and pushes the list of them.
func (p *Page) phoneExitRow(c *ui.Context, target string) {
	k, z := env.Tokens(c), env.Sizes(c)
	name, value := i18n.T("出口"), p.label(target)
	snap, _ := p.nodes(p.e.API.Status())
	code := p.exitCountry(target, snap, p.e.API.Probe())
	row := ui.ButtonBase(c.Key("exits")).Row().FillWidth().MinWidth(0).MinHeight(z.SettingRow).Padding(8, z.CardPad).Gap(12).
		AlignItems(ui.Center).Justify(ui.Start).Label(name).Value(value).Cursor(ui.CursorPointer)
	if row.Pressed() {
		row.Background(k.Hover)
	}
	row.Children(func() {
		env.Text(c, env.TextBodyStrong, name).Shrink(0)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.End).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			if code != "" && env.HasFlag(code) {
				env.FlagIcon(c, code, 16)
			}
			env.Text(c, env.TextBody, value).TextColor(k.Muted).TextAlign(ui.End).Shrink(1).MinWidth(0)
		})
		ui.Box(c).Size(chevronSize, chevronSize).Shrink(0).TextColor(k.Muted).Children(func() { p.e.Kit.Icon(c, "chevron", chevronSize) })
	})
	if row.Clicked() {
		opts := p.exits()
		p.exitList, p.exitFind, p.query = ui.ListState{}, false, ""
		p.exitList.ScrollTo(slices.Index(opts, target), ui.Center)
		p.choosing.Store(true)
	}
}

// phoneExits is the pushed list of exits, the current one checked; a tap
// chooses one and goes back. Only the rows in view are built: a
// subscription may have hundreds of nodes. The search over them stays as they
// get fewer.
func (p *Page) phoneExits(c *ui.Context, opts []string, target string) {
	z := env.Sizes(c)
	snap, _ := p.nodes(p.e.API.Status())
	probe := p.e.API.Probe()
	size, _ := env.TextStyle(c, env.TextBodyStrong)
	h := max(z.SettingRow, exitLines*size*1.4+12)
	ui.Column(c.Key("phone-exits")).Fill().Padding(0, z.PagePad, 16, z.PagePad).Children(func() {
		if p.exitFind = p.exitFind || len(opts) > env.MenuMost; p.exitFind {
			if env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索")).Shrink(0).Margin(0, 0, 12, 0).Changed() {
				p.exitList.ScrollTo(0, ui.Start)
			}
			finds := env.Finds(p.query)
			opts = slices.DeleteFunc(opts, func(o string) bool { return !finds(p.label(o)) })
		}
		if len(opts) == 0 {
			env.Text(c, env.TextBody, i18n.T("没有找到匹配的结果")).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center).Padding(24, 0).Role(ui.RoleStatus)
			return
		}
		p.exitList.RowHeight = h
		p.exitList.Key = func(i int) any { return opts[i] }
		card(c).FillWidth().Height(h * float32(len(opts))).Shrink(1).MinHeight(0).Children(func() {
			ui.List(c.Key("exits"), &p.exitList, len(opts), func(i int) {
				o := opts[i]
				ui.Column(c).FillWidth().Height(h).Children(func() {
					if i > 0 {
						ui.Box(c).FillWidth().Height(1).Shrink(0).Background(env.Tokens(c).Hair)
					}
					if p.phoneExit(c, o, p.label(o), p.exitCountry(o, snap, probe), o == target) {
						p.choosing.Store(false)
						if o != target {
							p.choose(o)
						}
					}
				})
			}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(i18n.T("出口"))
		})
	})
}

// exitLines is how many lines a name may take in the list of exits, whose
// rows are all as high.
const exitLines = 2

// phoneExit is one exit of the list; it reports a tap.
func (p *Page) phoneExit(c *ui.Context, target, label, code string, on bool) bool {
	k, z := env.Tokens(c), env.Sizes(c)
	row := ui.ButtonBase(c.Key("exit")).Row().Grow(1).PaddingX(z.CardPad).Gap(12).AlignItems(ui.Center).Justify(ui.Start).FillWidth().
		Label(label).Role(ui.RoleRadio).Checked(on).Cursor(ui.CursorPointer).
		KeepFocus() // the keyboard of the search going would move the row from under the finger
	if row.Pressed() {
		row.Background(k.Hover)
	}
	row.Children(func() {
		ui.Row(c).Shrink(0).IgnoreInput(true).Children(func() {
			if target == model.ProbeDirect {
				env.IconTile(c, "proxies")
			} else {
				env.FlagTile(c, cmp.Or(code, "–"))
			}
		})
		env.Text(c, env.TextBodyStrong, label).MaxLines(exitLines).TruncateMiddle().Grow(1).Shrink(1).MinWidth(0)
		if on {
			ui.Box(c).TextColor(k.Accent).Shrink(0).Children(func() { p.e.Kit.Icon(c, "check", z.Icon) })
		}
	})
	return row.Clicked()
}

var _ interface {
	env.PhoneBar
	env.PhoneStack
	Hidden()
} = (*Page)(nil)
