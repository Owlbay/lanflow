package probe

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// The 检测 page on a phone (docs/phone-ui.md): the exit (a row that pushes
// the list of exits), the one button the screen's width, and the same
// groups and lines as on the desktop, all scrolling. The report's actions
// are in the top bar's ⋯ (PhoneActions).

// PhoneActions are the top bar's: ⋯ with the report's, disabled until there
// is one.
func (p *Page) PhoneActions(c *ui.Context) {
	s := p.read()
	has := s.hasReport()
	env.IconButton(c, p.e.Kit, "more", i18n.T("更多")).Menu(func(m *ui.Menu) {
		if m.Item(i18n.T("复制报告")).Disabled(!has).Chosen() {
			p.copyReport(c, s.target)
		}
		if m.Item(i18n.T("导出报告")).Disabled(!has).Chosen() {
			p.exportReport(s.target, false)
		}
		if m.Item(i18n.T("导出完整报告…")).Disabled(!has).Chosen() {
			p.confirmFullReport(s.target)
		}
	})
}

// PhoneSub is the pushed list of exits.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	if !p.choosing.Load() {
		return "", "", false
	}
	return i18n.T("出口"), i18n.T("检测"), true
}

// PhonePop closes the list of exits.
func (p *Page) PhonePop() { p.choosing.Store(false) }

// Hidden is called by the shell when the page goes out of sight: coming
// back shows the page, not the list of exits it pushed, and follows the
// main group again unless the user chose an exit. It may run on another
// goroutine than the UI's (the app going to the background).
func (p *Page) Hidden() {
	p.choosing.Store(false)
	p.kept.Store(nil)
}

// phoneView draws the page on a phone.
func (p *Page) phoneView(c *ui.Context, t *ui.Theme, s state) {
	if p.choosing.Load() {
		p.phoneExits(c, t, targets(p.e.API.Proxies()), s.target)
		return
	}
	ui.Scroll(c.Key("phone-probe")).Fill().Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(4, env.PhoneGap, 24, env.PhoneGap).Gap(12).Children(func() {
			phoneGroup(c, t, "", func() {
				if env.NavRow(c, p.e.Kit, i18n.T("出口"), "", targetLabel(s.target)).Clicked() {
					opts := targets(p.e.API.Proxies())
					p.exitList = ui.ListState{}
					p.exitList.ScrollTo(slices.Index(opts, s.target), ui.Center)
					p.choosing.Store(true)
				}
			})
			if !s.reachable() {
				p.e.Kit.Banner(c, "warn", i18n.T("内核未启动：只能检测直连出口。"), nil)
			}
			label, disabled, run := p.primary(s)
			if phonePrimary(c, label, disabled).Clicked() {
				run()
			}
			for _, g := range s.groups() {
				p.phoneDrawGroup(c, t, s, g)
			}
			ui.Text(c, s.footnote()).FontSize(12).TextColor(t.TextMuted).PaddingX(4)
		})
	})
}

// phoneGroup is a rounded group of rows, hairlines between them; label,
// when set, names it for screen readers.
func phoneGroup(c *ui.Context, t *ui.Theme, label string, rows func()) {
	col := ui.Column(c).FillWidth().Shrink(0).Radius(env.PhoneRadius).Background(t.Surface).Clip().Dividers(0.5, t.Border)
	if env.Material() {
		col.MinWidth(0).Radius(16).Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))).Dividers(0.5, env.MaterialDividerColor(t))
	}
	if label != "" {
		col.Label(label)
	}
	col.Children(rows)
}

// phonePrimary is the page's one button, the screen's width.
func phonePrimary(c *ui.Context, label string, disabled bool) ui.Element {
	if env.Material() {
		return env.MaterialPrimaryButton(c, label, disabled)
	}
	return ui.PrimaryButton(c.Key("run"), label).Disabled(disabled).FillWidth().MinHeight(env.TouchSize).Radius(env.PhoneRadius).
		Justify(ui.Center).FontSize(16).FontWeight(600)
}

// phoneDrawGroup is a group: its title, state and refresh over its rows.
func (p *Page) phoneDrawGroup(c *ui.Context, t *ui.Theme, s state, g group) {
	ui.Column(c.Key(g.id)).FillWidth().MinWidth(0).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).PaddingStart(4).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
				ui.Text(c, g.title).FontSize(15).FontWeight(600).SingleLine().MinWidth(0)
				if g.hint != "" {
					hint := ui.Text(c, g.hint).FontSize(12).TextColor(t.TextMuted)
					if g.failed {
						hint.TextColor(env.StatusText(t, t.Danger))
					}
				}
				if g.summary != "" {
					ui.Text(c, g.summary).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
				}
			})
			if g.running {
				ui.Box(c).Size(env.TouchSize, env.TouchSize).Center().Shrink(0).Children(func() {
					ui.Spinner(c).Size(16, 16).Label(i18n.T("检测中…"))
				})
				return
			}
			if env.IconButton(c, p.e.Kit, "refresh", i18n.Tf("只重新检测 %s", g.title)).Disabled(g.blocked || s.run.Running).Clicked() {
				p.runGroup(g.id, s.target)
			}
		})
		phoneGroup(c, t, g.title, func() {
			for _, r := range g.rows {
				p.phoneRow(c, t, r)
			}
		})
	})
}

// phoneRow is a line on a phone: the name and state over the conclusion,
// the details opening under them, and a row to the fix when there is one.
func (p *Page) phoneRow(c *ui.Context, t *ui.Theme, r row) {
	line := func() {
		if !r.block {
			p.drawState(c, r)
		}
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
				name := ui.Text(c, r.name).FontSize(15).Shrink(1).MinWidth(0)
				if r.block {
					name.FontSize(14).FontWeight(600).FontFeatures("tnum")
					return
				}
				name.SingleLine()
				if r.service && !r.hint {
					ui.Spacer(c)
				}
				if r.word != "" {
					ui.Text(c, r.word).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
				}
			})
			if text := phoneText(r); text != "" {
				ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").MaxLines(3)
			}
		})
	}
	ui.Column(c.Key(r.id)).FillWidth().MinWidth(0).Children(func() {
		if r.opens() {
			p.phoneDetail(c, t, r, line)
		} else {
			ui.Row(c).FillWidth().Gap(10).Padding(10, 14).MinHeight(env.TouchSize).AlignItems(ui.Center).Children(line)
		}
		// A phone has no TUN section in Settings: its VPN always carries
		// all traffic.
		if f := r.fix; f != nil && f.arg != "tun" {
			if env.ActionRow(c, f.text, false, false).Label(f.label).Clicked() {
				f.follow(p.e)
			}
		}
	})
}

// phoneDetail is the line of a row with details, opening them under it.
func (p *Page) phoneDetail(c *ui.Context, t *ui.Theme, r row, line func()) {
	parts := ui.CollapsibleBase(c.Key("coll"), p.opened(r.id))
	tr := parts.Trigger.FillWidth().Gap(10).Padding(10, 14).MinHeight(env.TouchSize).AlignItems(ui.Center).Label(r.label())
	if tr.Pressed() {
		tr.Background(t.SurfaceHover)
	}
	tr.Children(func() {
		line()
		ui.Box(c).TextColor(t.TextMuted.Alpha(0.7)).Shrink(0).Children(func() { p.e.Kit.Icon(c, "chevron", 13) }).Rotate(90 * parts.Progress())
	})
	parts.Panel(func() {
		ui.Column(c).Gap(8).FillWidth().MinWidth(0).Padding(0, 14, 12, 34).Children(func() {
			drawConclusion(c, r)
			if r.domain {
				p.phoneDomain(c, t)
			}
			drawDetail(c, t, r, 92)
		})
		for _, l := range r.links {
			if env.ActionRow(c, l.text, false, false).Clicked() {
				l.follow(p.e)
			}
		}
	})
}

// phoneText is the second line of a row: a service's columns in one.
func phoneText(r row) string {
	if !r.service || r.hint {
		return r.text
	}
	var parts []string
	if r.region != "—" {
		parts = append(parts, r.region)
	}
	if r.millis > 0 {
		parts = append(parts, millis(r.millis))
	}
	if r.text != "" {
		parts = append(parts, r.text)
	}
	return strings.Join(parts, " · ")
}

// phoneDomain is the field for the domain DNS 对比 adds.
func (p *Page) phoneDomain(c *ui.Context, t *ui.Theme) {
	in := ui.TextInput(c.Key("leakdomain"), &p.leakDomain).Placeholder(i18n.T("附加对比的域名（可选）")).Label(i18n.T("附加对比的域名（可选）")).
		FillWidth().Height(env.TouchSize).PaddingX(12).Radius(8).FontSize(15).Background(t.Background).Border(0, ui.Transparent).
		Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
	if env.Material() {
		in.Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark)))
	}
}

// phoneExitRow is the height of a row of the list of exits, its hairline
// included.
func phoneExitRow() float32 {
	if env.Material() {
		return 54
	}
	return env.TouchSize + 1
}

// phoneExits is the pushed list of exits, the current one checked; a tap
// chooses one and goes back. Only the rows in view are built: a
// subscription may have hundreds of nodes.
func (p *Page) phoneExits(c *ui.Context, t *ui.Theme, opts []string, target string) {
	h := phoneExitRow()
	material := env.Material()
	border := t.Border
	if material {
		border = env.MaterialDividerColor(t)
	}
	p.exitList.RowHeight = h
	p.exitList.Key = func(i int) any { return opts[i] }
	ui.Column(c.Key("phone-exits")).Fill().Padding(12, env.PhoneGap, 16, env.PhoneGap).Children(func() {
		box := ui.Column(c).FillWidth().Height(h * float32(len(opts))).Shrink(1).MinHeight(0).Radius(env.PhoneRadius).Background(t.Surface).Clip()
		if material {
			box.Radius(16)
		}
		box.Children(func() {
			ui.List(c.Key("exits"), &p.exitList, len(opts), func(i int) {
				o := opts[i]
				ui.Column(c).FillWidth().Height(h).Children(func() {
					if i > 0 {
						ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(border)
					}
					if p.phoneExit(c, t, targetLabel(o), o == target) {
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

// phoneExit is one exit of the list; it reports a tap.
func (p *Page) phoneExit(c *ui.Context, t *ui.Theme, label string, on bool) bool {
	row := ui.ButtonBase(c.Key("exit")).Row().Grow(1).PaddingX(14).Gap(10).AlignItems(ui.Center).Justify(ui.Start).FillWidth().
		Label(label).Role(ui.RoleRadio).Checked(on).Cursor(ui.CursorPointer)
	if row.Pressed() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		tx := ui.Text(c, label).FontSize(15).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if on {
			tx.FontWeight(600).TextColor(t.Accent)
			ui.Box(c).TextColor(t.Accent).Shrink(0).Children(func() { p.e.Kit.Icon(c, "check", 16) })
		}
	})
	return row.Clicked()
}

var _ interface {
	env.PhoneBar
	env.PhoneStack
	Hidden()
} = (*Page)(nil)
