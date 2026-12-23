package probe

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// The 检测 page on a phone (docs/phone-ui.md): the exit (a row that pushes
// the list of exits), the one button the screen's width, the verdict and the
// same groups and lines as on the desktop, all scrolling. Nothing is said in
// a tooltip only. The report's actions
// and 检测设置, which is pushed too, are in the top bar's ⋯ (PhoneActions).

// PhoneActions are the top bar's: ⋯ with the report's, disabled until there
// is one, and 检测设置.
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
		m.Separator()
		if m.Item(i18n.T("检测设置")).Chosen() {
			p.openSettings()
		}
	})
}

// PhoneSub is the pushed list of exits, or 检测设置.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	switch {
	case p.choosing.Load():
		return i18n.T("出口"), i18n.T("检测"), true
	case p.phoneSettings.Load():
		return i18n.T("检测设置"), i18n.T("检测"), true
	}
	return "", "", false
}

// PhonePop closes what is pushed.
func (p *Page) PhonePop() {
	p.choosing.Store(false)
	p.phoneSettings.Store(false)
}

// Hidden is called by the shell when the page goes out of sight: coming
// back shows the page, not what it pushed, and follows the
// main group again unless the user chose an exit. It may run on another
// goroutine than the UI's (the app going to the background).
func (p *Page) Hidden() {
	p.PhonePop()
	p.kept.Store(nil)
}

// phoneView draws the page on a phone.
func (p *Page) phoneView(c *ui.Context, t *ui.Theme, s state) {
	if p.choosing.Load() {
		p.phoneExits(c, t, p.exits(), s.target)
		return
	}
	if p.phoneSettings.Load() {
		ui.Scroll(c.Key("phone-probe-settings")).Fill().Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(12, env.PhoneGap, 24, env.PhoneGap).Gap(24).Children(func() { p.settingsBody(c, t) })
		})
		return
	}
	ui.Scroll(c.Key("phone-probe")).TrackScroll(&p.scroll).Fill().Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(4, env.PhoneGap, 24, env.PhoneGap).Gap(12).Children(func() {
			phoneGroup(c, t, "", func() {
				if env.NavRow(c, p.e.Kit, i18n.T("出口"), "", targetLabel(s.target)).Clicked() {
					opts := p.exits()
					p.exitList = ui.ListState{}
					p.exitList.ScrollTo(slices.Index(opts, s.target), ui.Center)
					p.choosing.Store(true)
				}
			})
			if !s.reachable() {
				p.e.Kit.Banner(c, "warn", s.unreachable(), nil)
			}
			label, disabled, run := p.primary(s)
			if phonePrimary(c, label, disabled).Clicked() {
				run()
			}
			p.phoneVerdict(c, t, s.verdict())
			by := map[string]group{}
			for _, g := range s.groups() {
				by[g.id] = g
			}
			for _, id := range []string{groupExit, groupLeak, groupUnlock, groupReach, groupMore} {
				p.phoneDrawGroup(c, t, s, by[id])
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

// phoneVerdict is the verdict: what the exit is over the figures, two by two.
func (p *Page) phoneVerdict(c *ui.Context, t *ui.Theme, v verdict) {
	line := t.Border
	if env.Material() {
		line = env.MaterialDividerColor(t)
	}
	phoneGroup(c, t, i18n.T("结论"), func() {
		ui.Column(c).FillWidth().MinWidth(0).Padding(14).Gap(6).Children(func() { p.drawIdentity(c, t, v) })
		for cells := range slices.Chunk(v.cells, 2) {
			ui.Row(c.Key(cells[0].name)).FillWidth().AlignItems(ui.Stretch).Dividers(0.5, line).Children(func() {
				for _, l := range cells {
					ui.Column(c.Key(l.name)).Grow(1).Shrink(1).Basis(0).MinWidth(0).Padding(10, 14).Children(func() { drawCell(c, t, l, 0) })
				}
			})
		}
	})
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
				ui.Text(c, g.name).FontSize(15).FontWeight(600).SingleLine().MinWidth(0)
				if text := g.aside(); text != "" {
					aside := ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
					switch {
					case g.warn:
						aside.TextColor(env.StatusText(t, t.Warning))
					case g.failed:
						aside.TextColor(env.StatusText(t, t.Danger))
					}
				}
			})
			if g.act != nil {
				p.phoneAct(c, t, g.act)
			}
			if g.act != nil || g.single {
				return
			}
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
		if len(g.rows) == 0 {
			return
		}
		phoneGroup(c, t, g.title, func() {
			if g.id == groupUnlock || g.id == groupReach {
				p.phoneTiles(c, t, g)
				return
			}
			if g.notice != "" {
				ui.Row(c.Key("notice")).FillWidth().MinHeight(env.TouchSize).Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() { p.drawNotice(c, t, g) })
			}
			for _, r := range g.rows {
				p.phoneRow(c, t, r)
			}
		})
	})
}

// phoneTiles are the services, two in a row, and under them what is to be
// said of them (reasons).
func (p *Page) phoneTiles(c *ui.Context, t *ui.Theme, g group) {
	line := t.Border
	if env.Material() {
		line = env.MaterialDividerColor(t)
	}
	p.drawTileRows(c, g.rows, 2, 0.5, line, func(r row) {
		ui.Row(c.Key(r.id)).Grow(1).Shrink(1).Basis(0).MinWidth(0).MinHeight(56).Padding(8, 10).Gap(6).AlignItems(ui.Center).
			Role(ui.RoleGroup).Label(r.label()).Children(func() {
			p.e.Kit.Mark(c, r.dot)
			ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
				ui.Text(c, r.name).FontSize(14).FontWeight(500).TextColor(r.color(t))
				ui.Text(c, r.tileText()).FontSize(12).TextColor(r.tileColor(t))
			})
		})
	})
	if why := reasons(g.rows); len(why) > 0 {
		ui.Column(c).FillWidth().MinWidth(0).Gap(6).Padding(10, 14).Children(func() {
			for _, w := range why {
				drawReason(c, t, w, len(g.rows))
			}
		})
	}
}

// phoneRow is a line on a phone: the name and state over the conclusion,
// the details opening under them, and a row to the fix when there is one.
func (p *Page) phoneRow(c *ui.Context, t *ui.Theme, r row) {
	line := func() {
		if !r.block {
			p.e.Kit.Mark(c, r.dot)
		}
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
				name := ui.Text(c, r.name).FontSize(15).TextColor(r.color(t)).Shrink(1).MinWidth(0)
				if r.block {
					name.FontSize(14).FontWeight(600).FontFeatures("tnum")
					return
				}
				name.SingleLine()
				if r.word != "" && !r.quiet {
					ui.Text(c, r.word).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
				}
			})
			if r.text != "" && !(r.opens() && *p.opened(r.id)) { // the details begin with it
				ui.Text(c, r.text).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").MaxLines(3)
			}
		})
	}
	ui.Column(c.Key(r.id)).FillWidth().MinWidth(0).Children(func() {
		if r.opens() {
			ui.Column(c).FillWidth().MinWidth(0).Children(func() {
				p.phoneDetail(c, t, r, line)
				if r.act != nil {
					ui.Row(c).Absolute().Top(4).Right(0).Children(func() { p.phoneAct(c, t, r.act) })
				}
			})
		} else {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Gap(10).Padding(10, 14).MinHeight(env.TouchSize).AlignItems(ui.Center).Children(line)
				if r.act != nil {
					p.phoneAct(c, t, r.act)
				}
			})
		}
		// A phone has no TUN section in Settings: its VPN always carries
		// all traffic.
		if f := r.fix; f != nil && f.arg != "tun" {
			if env.ActionRow(c, f.text, false, false).Label(f.label).Clicked() {
				f.follow(p)
			}
		}
	})
}

// phoneActWidth is the width of a phoneAct.
func phoneActWidth() float32 { return byLang(60, 80) }

// phoneAct is what a line can do, a button of a finger's size at its end.
func (p *Page) phoneAct(c *ui.Context, t *ui.Theme, l *link) {
	b := ui.ButtonBase(c.Key("act")).Width(phoneActWidth()).MinHeight(env.TouchSize).Shrink(0).Center().
		Label(l.label).Disabled(l.disabled).Cursor(ui.CursorPointer)
	if b.Pressed() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		tx := ui.Text(c, l.text).FontSize(15).FontWeight(500).TextColor(t.Accent).SingleLine()
		if l.disabled {
			tx.TextColor(t.TextMuted)
		}
	})
	if b.Clicked() {
		l.follow(p)
	}
}

// phoneKeyWidth is the column of the names in a line's details.
const phoneKeyWidth = 92

// phoneDetail is the line of a row with details, opening them under it.
func (p *Page) phoneDetail(c *ui.Context, t *ui.Theme, r row, line func()) {
	parts := ui.CollapsibleBase(c.Key("coll"), p.opened(r.id))
	tr := parts.Trigger.FillWidth().Gap(10).Padding(10, 14).MinHeight(env.TouchSize).AlignItems(ui.Center).Label(r.label())
	if r.act != nil { // the button lies over this end, beside what opens
		tr.Padding(10, phoneActWidth(), 10, 14)
	}
	if tr.Pressed() {
		tr.Background(t.SurfaceHover)
	}
	tr.Children(func() {
		line()
		ui.Box(c).TextColor(t.TextMuted.Alpha(0.7)).Shrink(0).Children(func() { p.e.Kit.Icon(c, "chevron", 13) }).Rotate(90 * parts.Progress())
	})
	parts.Panel(func() {
		ui.Column(c).Gap(8).FillWidth().MinWidth(0).Padding(0, 14, 12, 40).Children(func() {
			drawConclusion(c, r)
			if r.domain {
				p.phoneDomain(c, t)
			}
			drawDetail(c, t, r, phoneKeyWidth)
		})
		for _, l := range r.links {
			if env.ActionRow(c, l.text, l.danger, l.disabled).Clicked() {
				l.follow(p)
			}
		}
	})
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

// phoneSwitch is a row that is a switch as a whole, so that a finger finds
// it; it reports a change of on. Screen readers read desc as its
// description: they do not go into a switch.
func phoneSwitch(c *ui.Context, label, desc string, on *bool, disabled bool) bool {
	if env.Material() {
		return env.MaterialSwitchRow(c, label, label, desc, on, disabled)
	}
	t := c.Theme()
	row := ui.SwitchBase(c.Key("sw:"+label), on).Row().FillWidth().MinWidth(0).MinHeight(env.TouchSize).Padding(8, 14).Gap(12).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Description(desc).Disabled(disabled)
	if row.Pressed() {
		row.Background(t.SurfaceHover)
	}
	to := float32(0)
	if *on {
		to = 1
	}
	pos := row.Animate("knob", to, 150*time.Millisecond)
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(15)
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
			}
		})
		ui.Box(c).Size(51, 31).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, t.TextMuted.Alpha(0.35).Mix(t.Accent, pos), r.H/2)
			d := r.H - 4
			p.Fill(ui.Rect{X: r.X + 2 + pos*(r.W-r.H), Y: r.Y + 2, W: d, H: d}, t.AccentText, d/2)
		})
	})
	return row.Changed()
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
