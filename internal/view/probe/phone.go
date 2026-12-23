package probe

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 检测 page on a phone (docs/phone-ui.md): the tabs stay on the first
// line; under them, scrolling, the exit (a row that pushes the list of
// exits), the check's button the screen's width and the results. The
// report's actions are in the top bar's ⋯ (PhoneActions).

// PhoneActions are the top bar's: ⋯ with 复制报告 and 导出报告, disabled
// until the tab has a report.
func (p *Page) PhoneActions(c *ui.Context) {
	p.restore() // the bar is drawn before the page
	e := p.e
	snap := e.API.Proxies()
	target := p.current(snap, e.API.Status())
	has := p.hasReport(snap, target)
	env.IconButton(c, e.Kit, "more", i18n.T("更多")).Menu(func(m *ui.Menu) {
		if m.Item(i18n.T("复制报告")).Disabled(!has).Chosen() {
			p.copyReport(c, target)
		}
		if m.Item(i18n.T("导出报告")).Disabled(!has).Chosen() {
			p.exportCurrent(target)
		}
	})
}

// PhoneSub is the pushed list of exits.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	if !p.choosing {
		return "", "", false
	}
	return i18n.T("出口"), i18n.T("检测"), true
}

// PhonePop closes the list of exits.
func (p *Page) PhonePop() { p.choosing = false }

// phoneView draws the page on a phone.
func (p *Page) phoneView(c *ui.Context, t *ui.Theme, st model.Status, snap model.ProxySnapshot, target string) {
	if p.choosing {
		p.phoneExits(c, t, targets(snap), target)
		return
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Padding(4, env.PhoneGap, 10, env.PhoneGap).Shrink(0).Children(func() {
			tabs := env.SegmentStrip(c, "probe-tabs", &p.tab, &p.tabsScroll, i18n.T("泄漏检查"), i18n.T("IP 纯净度"), i18n.T("解锁检测"))
			if tabs.Label(i18n.T("检测项目")).Changed() {
				p.persist()
			}
		})
		// Keyed by the tab: each starts at its top.
		ui.Scroll(c.Key("phone-probe:" + tabKeys[p.tab])).Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(2, env.PhoneGap, 24, env.PhoneGap).Gap(12).Children(func() {
				if targetTab(p.tab) {
					phoneGroup(c, t, "", func() {
						if env.NavRow(c, p.e.Kit, i18n.T("出口"), "", targetLabel(target)).Clicked() {
							p.choosing = true
							p.exitList = ui.ListState{}
							p.exitList.ScrollTo(slices.Index(targets(snap), target), ui.Center)
						}
					})
					if st.Core != model.CoreRunning && target != model.ProbeDirect {
						p.e.Kit.Banner(c, "warn", i18n.T("内核未启动：只能检测直连出口。"), nil)
					}
				}
				switch p.tab {
				case tabIP:
					p.phoneIP(c, t, target)
				case tabUnlock:
					p.phoneUnlock(c, t, target)
				default:
					p.phoneLeak(c, t, st)
				}
			})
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

// phonePrimary is the tab's one button, the screen's width.
func phonePrimary(c *ui.Context, label string, disabled bool) ui.Element {
	if env.Material() {
		return env.MaterialPrimaryButton(c, label, disabled)
	}
	return ui.PrimaryButton(c.Key("run"), label).Disabled(disabled).FillWidth().MinHeight(env.TouchSize).Radius(env.PhoneRadius).
		Justify(ui.Center).FontSize(16).FontWeight(600)
}

// phoneNote is a muted line under the button.
func phoneNote(c *ui.Context, t *ui.Theme, text string) {
	ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").PaddingX(4)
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
						p.choosing = false
						if o != target {
							p.target = o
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

// phoneLeak is 泄漏检查: the domain to compare, the button, and the items,
// each opening its details on a tap.
func (p *Page) phoneLeak(c *ui.Context, t *ui.Theme, st model.Status) {
	e := p.e
	running := st.Core == model.CoreRunning
	lk := e.API.LeakCheck()
	in := ui.TextInput(c.Key("leakdomain"), &p.leakDomain).Placeholder(i18n.T("附加对比的域名（可选）")).Label(i18n.T("附加对比的域名（可选）")).
		FillWidth().Height(env.TouchSize).PaddingX(14).Radius(env.PhoneRadius).FontSize(15).Background(t.Surface).Border(0, ui.Transparent).
		Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
	if env.Material() {
		in.Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark)))
	}
	label := leakButton(lk)
	if lk.Checking {
		label = i18n.T("检查中…")
	}
	if phonePrimary(c, label, !running || lk.Checking).Clicked() {
		p.runLeakCheck()
	}
	if lk.Error != "" {
		e.Kit.Banner(c, "error", lk.Error, nil)
	}
	phoneNote(c, t, leakNote(lk, running))
	if len(lk.Items) == 0 {
		p.leakEmpty(c, lk.Checking, running)
		return
	}
	phoneGroup(c, t, i18n.T("泄漏检查"), func() {
		for _, it := range lk.Items {
			p.phoneLeakRow(c, t, it, st.TUN)
		}
	})
}

// phoneLeakRow is a leak item: the name and state over the summary, the
// details opening under them, and a row to the fix when there is one.
func (p *Page) phoneLeakRow(c *ui.Context, t *ui.Theme, it model.LeakItem, tun bool) {
	e := p.e
	dot, word := leakState(it.Status)
	name := leakName(it)
	ui.Column(c.Key(it.Name)).Children(func() {
		parts := ui.CollapsibleBase(c.Key("coll"), p.leakOpened(it.Name))
		parts.Trigger.FillWidth().Gap(10).Padding(10, 14).MinHeight(env.TouchSize).AlignItems(ui.Center).Label(name + " · " + word).Children(func() {
			e.Kit.Dot(c, dot)
			ui.Column(c).Gap(2).Grow(1).Basis(0).MinWidth(0).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, name).FontSize(15).SingleLine().Shrink(1).MinWidth(0)
					ui.Text(c, word).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
				})
				if parts.Progress() < 1 { // the open panel repeats it in full
					ui.Text(c, it.Summary).FontSize(12).TextColor(t.TextMuted).MaxLines(2)
				}
			})
			ui.Box(c).TextColor(t.TextMuted.Alpha(0.7)).Shrink(0).Children(func() { e.Kit.Icon(c, "chevron", 13) }).Rotate(90 * parts.Progress())
		})
		parts.Panel(func() {
			ui.Column(c).Gap(4).Padding(0, 14, 12, 32).Children(func() { leakDetail(c, t, it, 88) })
		})
		// A phone has no TUN section in Settings: its VPN always carries
		// all traffic.
		if key := leakFix(it, tun); key != "" && key != "tun" {
			place := env.SettingsPlace(key)
			if env.ActionRow(c, i18n.Tf("前往%s", place), false, false).Label(i18n.Tf("%s：前往%s", name, place)).Clicked() {
				e.Navigate(env.Settings, key)
			}
		}
	})
}

// phoneIP is IP 纯净度: the button, the two cards one under the other, and
// the rows that ask the online sources.
func (p *Page) phoneIP(c *ui.Context, t *ui.Theme, target string) {
	rep, has := p.e.API.Probe().IP[target]
	label := i18n.T("检测出口")
	switch {
	case rep.Running:
		label = i18n.T("检测中…")
	case has:
		label = i18n.T("重新检测")
	}
	if phonePrimary(c, label, rep.Running).Clicked() {
		p.probeIP(target, false)
	}
	card := func(title string, body func()) {
		env.PhoneCard(c).FillWidth().Shrink(0).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600)
			body()
		})
	}
	card(i18n.T("出口信息")+" · "+targetLabel(target), func() { p.ipInfo(c, t, rep, has) })
	card(i18n.T("风险评估"), func() { p.ipRisk(c, t, rep, has) })
	phoneGroup(c, t, "", func() {
		if env.ActionRow(c, i18n.T("在线检测"), false, !has || rep.Running || rep.Error != "").Clicked() {
			p.probeIP(target, true)
		}
		// The finer score in the browser: handed to it, never requested
		// by the app.
		if env.ActionRow(c, i18n.T("在浏览器中检查 IP 纯净度"), false, false).Clicked() {
			_ = mygo.Shell.OpenExternal(ippureURL)
		}
	})
}

// phoneUnlock is 解锁检测: the button and a row per service, its verdict at
// the end, the region, time and note under its name.
func (p *Page) phoneUnlock(c *ui.Context, t *ui.Theme, target string) {
	rep, has := p.e.API.Probe().Unlock[target]
	label := i18n.T("开始检测")
	switch {
	case rep.Running:
		label = i18n.T("检测中…") + " " + i18n.Tf("%d / %d", rep.Done, len(rep.Results))
	case has:
		label = i18n.T("重新检测")
	}
	if phonePrimary(c, label, rep.Running).Clicked() {
		p.probeUnlock(target)
	}
	if rep.Error != "" {
		p.e.Kit.Banner(c, "error", rep.Error, nil)
	}
	note := i18n.T("经所选出口各访问一次，不登录账号")
	if has && !rep.Running && !rep.CheckedAt.IsZero() {
		note = i18n.Tf("上次检测 %s", rep.CheckedAt.Format("15:04:05"))
	}
	phoneNote(c, t, note)
	if !has {
		p.unlockEmpty(c)
		return
	}
	phoneGroup(c, t, i18n.T("解锁检测"), func() {
		for _, r := range rep.Results {
			ui.Column(c.Key(r.Service)).Gap(2).MinHeight(env.TouchSize).Padding(10, 14).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T(r.Service)).FontSize(15).SingleLine().Shrink(1)
					ui.Spacer(c)
					p.statusCell(c, t, r)
				})
				sub := countryText(r.Region)
				if r.Millis > 0 {
					sub += " · " + fmt.Sprintf("%d ms", r.Millis)
				}
				if note := unlockNote(r); note != "" {
					sub += " · " + note
				}
				ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").Selectable()
			})
		}
	})
}
