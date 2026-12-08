package view

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

const (
	trayPanelWidth  = 352
	trayPanelMinH   = 260
	trayPanelMaxH   = 580
	trayNodeRowH    = 38
	trayGroupRowH   = 42
	trayMaxNodeRows = 5
	trayGroupIconSz = 14
	trayGroupIconPx = 3 * trayGroupIconSz
	trayLocateTime  = 1500 * time.Millisecond
	trayCopiedTime  = 1800 * time.Millisecond
)

var trayModes = []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect}

// trayPanel renders the scrollable popover/flyout panel anchored to the
// system tray icon.
type trayPanel struct {
	tr     *tray
	h      host
	redraw func()
	close  func()

	group       string
	lastMode    model.Mode
	query       string
	groupQuery  string
	groupView   bool
	revealGroup bool
	groupScroll ui.ScrollState
	groupList   ui.ListState
	nodeList    ui.ListState
	locateUntil time.Time
	locateShown bool
	copiedUntil time.Time

	icons    map[string]ui.ImageSource
	iconFail map[string]bool

	mu           sync.Mutex
	pendingCore  *bool
	pendingProxy *bool
	pendingTUN   *bool
	pendingMode  *model.Mode
	pendingGroup string
	pendingNode  string
	iconBusy     map[string]bool
	iconDone     map[string]image.Image
}

func newTrayPanel(tr *tray, h host) *trayPanel {
	var icons map[string]ui.ImageSource
	var iconFail map[string]bool
	if tr != nil {
		if tr.panelIcons == nil {
			tr.panelIcons = map[string]ui.ImageSource{}
		}
		if tr.panelIconFail == nil {
			tr.panelIconFail = map[string]bool{}
		}
		icons = tr.panelIcons
		iconFail = tr.panelIconFail
	} else {
		icons = map[string]ui.ImageSource{}
		iconFail = map[string]bool{}
	}
	p := &trayPanel{
		tr:          tr,
		h:           h,
		revealGroup: true,
		icons:       icons,
		iconFail:    iconFail,
		iconBusy:    map[string]bool{},
		iconDone:    map[string]image.Image{},
	}
	p.groupList.KeepOffset = true
	p.nodeList.KeepOffset = true
	return p
}

func (p *trayPanel) selectGroup(name string) {
	if p.group != name {
		p.group = name
		p.nodeList = ui.ListState{KeepOffset: true}
	}
	p.groupView = false
	p.revealGroup = true
	p.locateUntil = time.Time{}
	p.locateShown = false
}

// togglePanel opens the tray flyout panel, or closes it if already open.
// Must be called on the main thread.
func (tr *tray) togglePanel() {
	tr.mu.Lock()
	existing := tr.panel
	closed := tr.closed
	tr.mu.Unlock()
	if closed {
		return
	}
	if existing != nil {
		existing.Close()
		return
	}

	p := newTrayPanel(tr, tr.h)
	opts := mygo.FlyoutOptions{
		Tray:         tr.t,
		Placement:    mygo.PlacementBottom,
		Gap:          6,
		Width:        trayPanelWidth,
		Height:       480,
		FitContent:   true,
		MinWidth:     trayPanelWidth,
		MaxWidth:     trayPanelWidth,
		MinHeight:    trayPanelMinH,
		MaxHeight:    trayPanelMaxH,
		Focusable:    true,
		Shadow:       true,
		Popover:      true,
		CornerRadius: 12,
		Content:      ui.View(p.View),
	}
	if tr.h.mac() {
		opts.Vibrancy = mygo.VibrancyPopover
	}
	win := mygo.NewFlyout(opts)
	p.redraw = win.Invalidate
	p.close = win.Close

	tr.mu.Lock()
	if tr.closed {
		tr.mu.Unlock()
		win.Close()
		return
	}
	tr.panel = win
	tr.panelUI = p
	tr.mu.Unlock()

	win.OnClosed(func() {
		tr.mu.Lock()
		if tr.panel == win {
			tr.panel = nil
			tr.panelUI = nil
		}
		tr.mu.Unlock()
	})
}

func (tr *tray) closePanel() {
	tr.mu.Lock()
	p := tr.panel
	tr.mu.Unlock()
	if p != nil {
		p.Close()
	}
}

func (tr *tray) invalidatePanel() {
	tr.mu.Lock()
	p := tr.panel
	tr.mu.Unlock()
	if p != nil {
		p.Invalidate()
	}
}

// View builds the tray popover panel UI.
func (p *trayPanel) View(c *ui.Context) {
	t := c.Theme()
	api := p.h.hostAPI()
	st := api.Status()
	px := api.Proxies()
	subs := api.Subscriptions()
	set := api.Settings()
	capSt := api.CaptureStatus()
	extra := p.h.extraItems()

	p.mu.Lock()
	pc, pp, pt, pm := p.pendingCore, p.pendingProxy, p.pendingTUN, p.pendingMode
	pGroup, pNode := p.pendingGroup, p.pendingNode
	p.mu.Unlock()

	c.Root().Background(ui.Transparent)
	// Never taller than the window: when the fonts run taller than the row
	// budget of trayMaxVisibleRows assumes (Noto CJK on Linux), the node list
	// gives up the difference so the footer stays on screen.
	box := ui.Column(c).FillWidth().MaxHeightPercent(100).Padding(10, 12, 10, 12).Gap(7)
	switch {
	case c.Vibrancy():
	case runtime.GOOS == "windows":
		box.Background(t.Background)
	default:
		box.Background(t.Background).Radius(12).Border(1, t.Border)
	}

	cardBg, cardBorder := t.Surface, t.Border
	if c.Vibrancy() {
		cardBg = t.Surface.Alpha(0.74)
		cardBorder = t.Border.Alpha(0.65)
	}

	box.Children(func() {
		p.header(c, t, st, capSt)
		if len(extra) > 0 {
			p.consentBanner(c, t, extra)
		}
		p.controlsCard(c, t, cardBg, cardBorder, st, set, capSt, pc, pp, pt, pm)
		p.nodesCard(c, t, cardBg, cardBorder, st, px, set.CaptureEnabled || capSt.Enabled, len(extra) > 0, pGroup, pNode)
		p.subscriptionCard(c, t, cardBg, cardBorder, subs)
		p.footer(c, t, st)
	})
}

func (p *trayPanel) header(c *ui.Context, t *ui.Theme, st model.Status, capSt model.CaptureStatus) {
	run := st.Core == model.CoreRunning
	k := kit{}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(2, 2, 0, 2).Shrink(0).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				switch st.Core {
				case model.CoreRunning:
					k.Dot(c, "green")
				case model.CoreStarting:
					ui.Spinner(c).Size(10, 10).Label(i18n.T("启动中"))
				case model.CoreError, model.CoreMissing:
					k.Dot(c, "red")
				default:
					k.Dot(c, "gray")
				}
				title := trayStatusTitle(st)
				titleCol := t.Text
				if st.Core == model.CoreError || st.Core == model.CoreMissing {
					titleCol = t.Danger
				} else if st.Core == model.CoreStopped {
					titleCol = t.TextMuted
				}
				ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(titleCol).SingleLine().Shrink(1)
				if run && st.TUN {
					k.Tag(c, "TUN", "green")
				}
				if capSt.Enabled {
					k.Tag(c, i18n.T("解密中"), "orange")
				}
			})
			subText := i18n.T("澜流 Lanflow")
			if run {
				port := st.MixedPort
				if port == 0 {
					port = 7890
				}
				subText = fmt.Sprintf("127.0.0.1:%d", port)
				if st.CoreVersion != "" {
					subText += " · " + st.CoreVersion
				}
			} else if st.CoreError != "" {
				subText = st.CoreError
			}
			ui.Text(c, subText).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Tooltip(subText)
		})

		if run {
			ui.Column(c).AlignItems(ui.End).Gap(1).Shrink(0).Children(func() {
				ui.Text(c, "↑ "+env.FmtSpeed(st.Up)).FontSize(10.5).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				ui.Text(c, "↓ "+env.FmtSpeed(st.Down)).FontSize(10.5).TextColor(t.Text).FontWeight(500).FontFeatures("tnum").SingleLine()
			})
		}

		openBtn := ui.ButtonBase(c.Key("tray-open-top")).Size(28, 28).Radius(7).Center().
			Label(i18n.T("打开澜流")).Tooltip(i18n.T("打开澜流")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
		if openBtn.Hovered() {
			openBtn.Background(t.SurfaceHover).TextColor(t.Text)
		}
		openBtn.Children(func() { k.Icon(c, "expand", 13) })
		if openBtn.Clicked() {
			p.openWindow("")
		}
	})
}

func (p *trayPanel) consentBanner(c *ui.Context, t *ui.Theme, extra []*mygo.MenuItem) {
	k := kit{}
	ui.Column(c).Gap(4).Padding(7, 10).Radius(9).Background(t.Warning.Alpha(0.12)).Border(1, t.Warning.Alpha(0.35)).Shrink(0).Children(func() {
		for i, it := range extra {
			it := it
			row := ui.ButtonBase(c.Key(fmt.Sprintf("consent:%d", i))).FillWidth().Padding(3, 4).Gap(6).Radius(6).AlignItems(ui.Center).
				Label(it.Label).Tooltip(it.ToolTip).Cursor(ui.CursorPointer)
			if row.Hovered() {
				row.Background(t.Warning.Alpha(0.16))
			}
			row.Children(func() {
				ui.Box(c).TextColor(t.Warning).Shrink(0).Children(func() { k.Icon(c, "warn", 13) })
				ui.Text(c, it.Label).FontSize(12).FontWeight(500).Grow(1).Shrink(1).SingleLine()
				ui.Text(c, i18n.T("处理")).FontSize(11).TextColor(t.Warning).FontWeight(600).Shrink(0)
			})
			if row.Clicked() && it.Click != nil {
				it.Click(it, nil)
			}
		}
	})
}

func (p *trayPanel) controlsCard(c *ui.Context, t *ui.Theme, bg, border ui.Color, st model.Status, set model.Settings, capSt model.CaptureStatus, pc, pp, pt *bool, pm *model.Mode) {
	api := p.h.hostAPI()
	run := st.Core == model.CoreRunning
	busy := st.Core == model.CoreStarting || st.Core == model.CoreMissing

	coreOn := run || st.Core == model.CoreStarting
	if pc != nil {
		coreOn = *pc
	}
	proxyOn := run && st.SystemProxy
	if pp != nil {
		proxyOn = *pp
	}
	tunOn := st.TUN
	if pt != nil {
		tunOn = *pt
	}
	mode := st.Mode
	if pm != nil {
		mode = *pm
	}

	capShown := set.CaptureEnabled || capSt.Enabled

	ui.Column(c).Radius(10).Background(bg).Border(1, border).Dividers(1, border).Shrink(0).Children(func() {
		// Top row: 3 equal toggle tiles (内核 / 系统代理 / TUN 模式)
		ui.Row(c).Padding(8, 8).Gap(6).Shrink(0).Children(func() {
			p.toggleTile(c, t, "core", "power", i18n.T("内核"), "", coreOn, busy, t.Accent, func() {
				next := !coreOn
				p.mu.Lock()
				p.pendingCore = &next
				p.mu.Unlock()
				okMsg := i18n.T("内核已停止")
				if next {
					okMsg = i18n.T("内核已启动")
				}
				p.runWithClear(func() error {
					if next {
						return api.StartCore()
					}
					return api.StopCore()
				}, okMsg, func() {
					p.mu.Lock()
					p.pendingCore = nil
					p.mu.Unlock()
				})
			})

			proxyTip := i18n.T("开关系统代理")
			if set.GlobalShortcut != "" {
				proxyTip += " (" + set.GlobalShortcut + ")"
			}
			p.toggleTile(c, t, "sysproxy", "net", i18n.T("系统代理"), proxyTip, proxyOn, busy, t.Accent, func() {
				next := !proxyOn
				p.mu.Lock()
				p.pendingProxy = &next
				p.mu.Unlock()
				okMsg := i18n.T("系统代理已关闭")
				if next {
					okMsg = i18n.T("系统代理已开启")
				}
				p.runWithClear(func() error {
					return api.SetSystemProxy(next)
				}, okMsg, func() {
					p.mu.Lock()
					p.pendingProxy = nil
					p.mu.Unlock()
				})
			})

			p.toggleTile(c, t, "tun", "tun", i18n.T("TUN 模式"), i18n.T("接管系统全部流量"), tunOn, busy, t.Success, func() {
				next := !tunOn
				if next && !api.TUNHelperInstalled() {
					p.openWindow(OpenTUN)
					return
				}
				p.mu.Lock()
				p.pendingTUN = &next
				p.mu.Unlock()
				okMsg := i18n.T("TUN 模式已关闭")
				if next {
					okMsg = i18n.T("TUN 模式已开启")
				}
				p.runWithClear(func() error {
					return api.SetTUN(next)
				}, okMsg, func() {
					p.mu.Lock()
					p.pendingTUN = nil
					p.mu.Unlock()
				})
			})
		})

		// Optional capture row when HTTPS capture feature is enabled
		if capShown {
			k := kit{}
			ui.Row(c).Padding(6, 10).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				col := t.TextMuted
				if capSt.Enabled {
					col = t.Warning
				}
				ui.Box(c).TextColor(col).Shrink(0).Children(func() { k.Icon(c, "capture", 13) })
				ui.Text(c, i18n.T("HTTPS 解密")).FontSize(12).Grow(1).SingleLine()
				on := capSt.Enabled
				if ui.Switch(c.Key("tray-capture"), &on).Label(i18n.T("HTTPS 解密")).Changed() {
					if !on {
						p.h.runJob(func() error { return api.SetCapture(false) }, i18n.T("已关闭解密"))
					} else {
						p.openWindow(OpenCapture)
					}
				}
			})
		}

		// Bottom row: Mode segmented control
		ui.Box(c).Padding(7, 8).Shrink(0).Children(func() {
			idx := trayModeIndex(mode)
			if ui.Segmented(c.Key("tray-mode"), &idx, i18n.T("规则"), i18n.T("全局"), i18n.T("直连")).FillEqually().Label(i18n.T("模式")).Changed() {
				target := trayModes[idx]
				p.mu.Lock()
				p.pendingMode = &target
				p.mu.Unlock()
				p.runWithClear(func() error {
					return api.SetMode(target)
				}, i18n.Tf("已切换到%s模式", env.ModeName(target)), func() {
					p.mu.Lock()
					p.pendingMode = nil
					p.mu.Unlock()
				})
			}
		})
	})
}

func (p *trayPanel) toggleTile(c *ui.Context, t *ui.Theme, key, icon, label, tip string, on, disabled bool, activeCol ui.Color, onClick func()) {
	k := kit{}
	btn := ui.ButtonBase(c.Key("tile:"+key)).Column().Grow(1).Basis(0).Padding(7, 6).Gap(4).Radius(8).
		AlignItems(ui.Center).Label(label).Disabled(disabled).Cursor(ui.CursorPointer)
	if tip != "" {
		btn.Tooltip(tip)
	}

	fg := t.TextMuted
	labelCol := t.Text
	if on {
		fg = activeCol
		labelCol = activeCol
		btn.Background(activeCol.Alpha(0.14)).Border(1, activeCol.Alpha(0.35))
		if btn.Hovered() && !disabled {
			btn.Background(activeCol.Alpha(0.20))
		}
	} else {
		btn.Background(t.Background.Alpha(0.45)).Border(1, t.Border.Alpha(0.75))
		if btn.Hovered() && !disabled {
			btn.Background(t.SurfaceHover)
		}
	}
	if disabled {
		btn.Opacity(0.55)
	}

	btn.Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Box(c).TextColor(fg).Shrink(0).Children(func() { k.Icon(c, icon, 13) })
			dotCol := t.TextMuted.Alpha(0.45)
			if on {
				dotCol = activeCol
			}
			ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
		})
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(labelCol).SingleLine()
	})
	if btn.Clicked() {
		onClick()
	}
}

func (p *trayPanel) nodesCard(c *ui.Context, t *ui.Theme, bg, border ui.Color, st model.Status, px model.ProxySnapshot, capRow, consentRow bool, pendingGroup, pendingNode string) {
	api := p.h.hostAPI()
	run := st.Core == model.CoreRunning
	k := kit{}

	ui.Column(c).Radius(10).Background(bg).Border(1, border).Clip().Shrink(1).MinHeight(0).Children(func() {
		if !st.HasSubscriptions {
			ui.Column(c).Padding(16, 14).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "subs", 22) })
				ui.Text(c, i18n.T("还没有订阅")).FontSize(13).FontWeight(600)
				ui.Text(c, i18n.T("导入订阅或添加节点后，即可在此快速切换")).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
				if ui.PrimaryButton(c, i18n.T("打开澜流导入")).Clicked() {
					p.openWindow("")
				}
			})
			return
		}
		if !run {
			ui.Column(c).Padding(16, 14).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "power", 22) })
				ui.Text(c, i18n.T("内核未启动")).FontSize(13).FontWeight(600)
				ui.Text(c, i18n.T("启动内核后可浏览与切换节点")).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
				if st.Core == model.CoreStarting {
					ui.Spinner(c).Label(i18n.T("启动中…"))
				} else if ui.PrimaryButton(c, i18n.T("启动内核")).Disabled(st.Core == model.CoreMissing).Clicked() {
					p.h.runJob(api.StartCore, i18n.T("内核已启动"))
				}
			})
			return
		}

		groups := visibleTrayGroups(px, st)
		g, ok := p.activeGroup(groups, px, st)
		if !ok {
			ui.Column(c).Padding(16, 14).Gap(4).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Text(c, i18n.T("暂无可用代理组")).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}
		if len(groups) <= 1 {
			p.groupView = false
		}

		if len(groups) > 1 {
			p.groupStrip(c, t, border, groups, g.Name, px.MainGroup)
		}

		maxRows := trayMaxVisibleRows(len(groups) > 1, capRow, consentRow, st.Mode == model.ModeDirect)
		if p.groupView {
			p.allGroupsBrowser(c, t, border, groups, g.Name, px, maxRows, pendingGroup, pendingNode)
			return
		}

		now := g.Now
		if pendingGroup == g.Name && pendingNode != "" {
			now = pendingNode
		}
		nodes := filterTrayNodes(g, p.query)
		groupNames := make(map[string]bool, len(px.Groups))
		for _, gr := range px.Groups {
			groupNames[gr.Name] = true
		}
		groupTesting := false
		for _, n := range g.All {
			if px.Proxies[n].Testing {
				groupTesting = true
				break
			}
		}

		// Active group header row
		ui.Row(c).Padding(7, 10, 5, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					p.groupIcon(c, g.Icon)
					ui.Text(c, g.Name).FontSize(12.5).FontWeight(600).SingleLine().Shrink(1).MinWidth(0).Tooltip(g.Name)
					ui.Box(c).Shrink(0).Children(func() { k.Tag(c, env.GroupTypeName(g.Type), "gray") })
					if g.Name == px.MainGroup {
						ui.Box(c).Shrink(0).Children(func() { k.Tag(c, i18n.T("主"), "accent") })
					}
				})
				summary := i18n.Tn(len(g.All), "%d 个节点", len(g.All))
				if now != "" {
					summary = i18n.Tn(len(g.All), "当前：%s · %d 个节点", now, len(g.All))
				}
				ui.Text(c, summary).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0).Tooltip(summary)
			})

			ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
				if now != "" {
					loc := ui.ButtonBase(c.Key("tray-locate")).Size(24, 24).Radius(6).Center().
						Label(i18n.T("定位当前节点")).Tooltip(i18n.T("定位当前节点")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
					if loc.Hovered() {
						loc.Background(t.SurfaceHover).TextColor(t.Text)
					}
					loc.Children(func() { k.Icon(c, "locate", 13) })
					if loc.Clicked() {
						p.locateUntil = c.Now().Add(trayLocateTime)
						p.locateShown = false
					}
				}

				test := ui.ButtonBase(c.Key("tray-test-group")).Size(24, 24).Radius(6).Center().
					Label(i18n.T("测试当前组延迟")).Tooltip(i18n.T("测试当前组延迟")).Disabled(groupTesting).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
				if test.Hovered() && !groupTesting {
					test.Background(t.SurfaceHover).TextColor(t.Text)
				}
				test.Children(func() {
					if groupTesting {
						ui.Spinner(c).Size(12, 12).Label(i18n.T("测速中"))
					} else {
						k.Icon(c, "bolt", 13)
					}
				})
				if test.Clicked() {
					name := g.Name
					p.h.runJob(func() error { return api.TestGroupDelay(name) }, i18n.Tf("「%s」测速完成", name))
				}
			})
		})

		// Search field + optional direct mode notice
		ui.Column(c).Padding(0, 10, 6, 10).Gap(4).Shrink(0).Children(func() {
			ui.SearchField(c.Key("tray-node-search"), &p.query).Placeholder(i18n.T("搜索节点…")).Label(i18n.T("搜索节点")).FillWidth()
			if st.Mode == model.ModeDirect {
				ui.Text(c, i18n.T("当前为直连模式，节点选择不生效")).FontSize(11).TextColor(t.Warning).SingleLine()
			}
		})

		ui.Box(c).Height(1).Background(border).Shrink(0)

		if len(nodes) == 0 {
			ui.Column(c).Height(68).Center().FillWidth().Children(func() {
				msg := i18n.T("该代理组暂无节点")
				if strings.TrimSpace(p.query) != "" {
					msg = i18n.Tf("没有匹配“%s”的节点", p.query)
				}
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}

		// Scrollable virtualized node list
		listH := float32(min(len(nodes), maxRows)) * trayNodeRowH
		selectable := g.Type == model.GroupSelect

		p.nodeList.Key = func(i int) any { return g.Name + "\x00" + nodes[i] }
		if !p.locateUntil.IsZero() && !p.locateShown {
			if idx := slices.Index(nodes, now); idx >= 0 {
				p.nodeList.ScrollTo(idx, ui.Center)
			}
			p.locateShown = true
		}

		ui.List(c.Key("tray-nodes"), &p.nodeList, len(nodes), func(i int) {
			p.nodeRow(c, t, g, nodes[i], now, selectable, px, groupNames)
		}).Height(listH).Shrink(1).MinHeight(min(listH, 2*trayNodeRowH)).FillWidth().Label(g.Name)
	})
}

func (p *trayPanel) groupStrip(c *ui.Context, t *ui.Theme, border ui.Color, groups []model.ProxyGroup, active, mainName string) {
	k := kit{}
	ui.Column(c).Shrink(0).Children(func() {
		ui.Row(c).Padding(6, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				sc := env.HorizontalWheel(ui.ScrollHorizontal(c.Key("tray-group-strip")).Scrollbars(false).FillWidth(), &p.groupScroll)
				sc.Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						for _, gr := range groups {
							cur := gr.Name == active && !p.groupView
							pill := ui.ButtonBase(c.Key("tg:"+gr.Name)).Height(25).Padding(0, 8).Gap(5).Radius(7).
								AlignItems(ui.Center).Shrink(0).Label(gr.Name).Cursor(ui.CursorPointer)
							tip := gr.Name + " · " + env.GroupTypeName(gr.Type)
							if gr.Now != "" {
								tip += " · " + gr.Now
							}
							pill.Tooltip(tip)
							if cur {
								pill.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.42))
							} else {
								pill.Background(t.Background.Alpha(0.5)).Border(1, t.Border.Alpha(0.65))
								if pill.Hovered() {
									pill.Background(t.SurfaceHover)
								}
							}
							pill.Children(func() {
								p.groupIcon(c, gr.Icon)
								lbl := ui.Text(c, gr.Name).FontSize(11.5).SingleLine().MaxWidth(112)
								if cur {
									lbl.FontWeight(600).TextColor(t.Accent)
								}
								if gr.Name == mainName && !cur {
									ui.Box(c).Size(5, 5).Radius(3).Background(t.Accent.Alpha(0.7)).Shrink(0)
								}
							})
							if cur && p.revealGroup {
								pill.ScrollIntoView(ui.ScrollIntoViewOptions{Inline: ui.ScrollCenter})
								p.revealGroup = false
							}
							if pill.Clicked() {
								p.selectGroup(gr.Name)
							}
						}
					})
				})
			})

			btnLabel := i18n.T("全部代理组")
			if p.groupView {
				btnLabel = i18n.T("返回节点列表")
			}
			allBtn := ui.ButtonBase(c.Key("tray-groups-toggle")).Height(25).Padding(0, 7).Gap(4).Radius(7).
				AlignItems(ui.Center).Shrink(0).Label(btnLabel).Tooltip(btnLabel).Cursor(ui.CursorPointer)
			if p.groupView {
				allBtn.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.42)).TextColor(t.Accent)
			} else {
				allBtn.Background(t.Background.Alpha(0.5)).Border(1, t.Border.Alpha(0.65)).TextColor(t.TextMuted)
				if allBtn.Hovered() {
					allBtn.Background(t.SurfaceHover).TextColor(t.Text)
				}
			}
			allBtn.Children(func() {
				k.Icon(c, "layers", 12)
				ui.Text(c, fmt.Sprintf("%d", len(groups))).FontSize(10.5).FontWeight(500).FontFeatures("tnum").SingleLine()
			})
			if allBtn.Clicked() {
				p.groupView = !p.groupView
			}
		})
		ui.Box(c).Height(1).Background(border).Shrink(0)
	})
}

func (p *trayPanel) allGroupsBrowser(c *ui.Context, t *ui.Theme, border ui.Color, groups []model.ProxyGroup, active string, px model.ProxySnapshot, maxRows int, pendingGroup, pendingNode string) {
	k := kit{}
	ui.Row(c).Padding(7, 10, 5, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).TextColor(t.Accent).Shrink(0).Children(func() { k.Icon(c, "layers", 13) })
		ui.Text(c, i18n.T("全部代理组")).FontSize(12.5).FontWeight(600).SingleLine()
		ui.Text(c, fmt.Sprintf("%d", len(groups))).FontSize(10.5).Padding(1, 5).Radius(999).
			Background(t.TextMuted.Alpha(0.14)).TextColor(t.TextMuted).FontFeatures("tnum").Shrink(0)
		ui.Spacer(c)
		backBtn := ui.ButtonBase(c.Key("tray-groups-back")).Padding(2, 7).Radius(6).Center().
			Label(i18n.T("返回")).Tooltip(i18n.T("返回节点列表")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
		if backBtn.Hovered() {
			backBtn.Background(t.SurfaceHover).TextColor(t.Text)
		}
		backBtn.Children(func() { ui.Text(c, i18n.T("返回")).FontSize(11).SingleLine() })
		if backBtn.Clicked() {
			p.groupView = false
		}
	})

	ui.Column(c).Padding(0, 10, 6, 10).Shrink(0).Children(func() {
		ui.SearchField(c.Key("tray-group-search"), &p.groupQuery).Placeholder(i18n.T("搜索代理组…")).Label(i18n.T("搜索代理组")).FillWidth()
	})
	ui.Box(c).Height(1).Background(border).Shrink(0)

	filtered := filterTrayGroups(groups, p.groupQuery)
	if len(filtered) == 0 {
		ui.Column(c).Height(68).Center().FillWidth().Children(func() {
			ui.Text(c, i18n.Tf("没有匹配“%s”的代理组", p.groupQuery)).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}

	budgetH := float32(maxRows)*trayNodeRowH + 6
	shown := min(len(filtered), max(2, int(budgetH/trayGroupRowH)))
	listH := float32(shown) * trayGroupRowH

	p.groupList.Key = func(i int) any { return filtered[i].Name }
	ui.List(c.Key("tray-groups-list"), &p.groupList, len(filtered), func(i int) {
		p.groupBrowserRow(c, t, filtered[i], filtered[i].Name == active, px, pendingGroup, pendingNode)
	}).Height(listH).Shrink(1).MinHeight(min(listH, 2*trayGroupRowH)).FillWidth().Label(i18n.T("全部代理组"))
}

func (p *trayPanel) groupBrowserRow(c *ui.Context, t *ui.Theme, gr model.ProxyGroup, cur bool, px model.ProxySnapshot, pendingGroup, pendingNode string) {
	k := kit{}
	now := gr.Now
	if pendingGroup == gr.Name && pendingNode != "" {
		now = pendingNode
	}

	row := ui.ButtonBase(c.Key("tgr:"+gr.Name)).Row().Height(trayGroupRowH).Padding(4, 10).Gap(8).
		AlignItems(ui.Center).FillWidth().Label(gr.Name).Cursor(ui.CursorPointer)
	if cur {
		row.Background(t.Accent.Alpha(0.10))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		if gr.Icon != "" && !p.iconFail[strings.TrimSpace(gr.Icon)] {
			p.groupIcon(c, gr.Icon)
		} else {
			ui.Box(c).Size(trayGroupIconSz, trayGroupIconSz).Center().TextColor(t.TextMuted).Shrink(0).Children(func() {
				k.Icon(c, "proxies", 12)
			})
		}

		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				nameEl := ui.Text(c, gr.Name).FontSize(12).SingleLine().Shrink(1).MinWidth(0).Tooltip(gr.Name)
				if cur {
					nameEl.FontWeight(600).TextColor(t.Accent)
				} else {
					nameEl.FontWeight(500)
				}
				if gr.Name == px.MainGroup {
					ui.Box(c).Shrink(0).Children(func() { k.Tag(c, i18n.T("主"), "accent") })
				}
			})
			meta := i18n.Tn(len(gr.All), "%s · %d 个节点", env.GroupTypeName(gr.Type), len(gr.All))
			ui.Text(c, meta).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
		})

		ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
			if now == "" {
				ui.Text(c, "—").FontSize(11).TextColor(t.TextMuted).SingleLine()
			} else {
				nowCol := t.TextMuted
				if cur {
					nowCol = t.Accent
				}
				ui.Text(c, now).FontSize(11).TextColor(nowCol).SingleLine().MaxWidth(104).Tooltip(now)
				if pr, ok := px.Proxies[now]; ok && pr.Delay != 0 {
					col := statusColor(t, env.DelayKind(pr.Delay))
					ui.Text(c, env.FmtDelay(pr.Delay, false)).FontSize(10).FontWeight(500).TextColor(col).
						Padding(1, 5).Radius(999).Background(col.Alpha(0.13)).FontFeatures("tnum").SingleLine().Shrink(0)
				}
			}
			ui.Box(c).TextColor(t.TextMuted).Shrink(0).Children(func() { k.Icon(c, "chevron", 11) })
		})
	})
	if row.Clicked() {
		p.selectGroup(gr.Name)
	}
}

func trayMaxVisibleRows(multiGroup, capRow, consentRow, directMode bool) int {
	maxRows := trayMaxNodeRows
	if multiGroup || capRow || consentRow {
		maxRows = 4
	}
	if capRow && consentRow {
		maxRows = 3
	}
	if directMode && maxRows > 3 {
		maxRows--
	}
	return maxRows
}

func filterTrayGroups(groups []model.ProxyGroup, query string) []model.ProxyGroup {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return groups
	}
	out := make([]model.ProxyGroup, 0, len(groups))
	for _, g := range groups {
		if strings.Contains(strings.ToLower(g.Name+" "+g.Now+" "+env.GroupTypeName(g.Type)), q) {
			out = append(out, g)
		}
	}
	return out
}

func (p *trayPanel) nodeRow(c *ui.Context, t *ui.Theme, g model.ProxyGroup, n, now string, selectable bool, px model.ProxySnapshot, groupNames map[string]bool) {
	api := p.h.hostAPI()
	pr := px.Proxies[n]
	cur := n == now
	k := kit{}

	tint := false
	if cur && !p.locateUntil.IsZero() {
		if c.Now().Before(p.locateUntil) {
			c.After(p.locateUntil.Sub(c.Now()))
			tint = true
		} else {
			p.locateUntil = time.Time{}
			p.locateShown = false
		}
	}

	row := ui.Row(c.Key("tn:"+n)).Height(trayNodeRowH).Padding(4, 10).Gap(8).AlignItems(ui.Center)
	switch {
	case tint:
		row.Background(t.Accent.Alpha(0.18))
	case cur:
		row.Background(t.Accent.Alpha(0.08))
	}

	selHovered := false
	selClicked := false
	row.Children(func() {
		var sel ui.Element
		if selectable {
			sel = ui.ButtonBase(c.Key("sel")).Label(n).Cursor(ui.CursorPointer)
			selHovered = sel.Hovered()
		} else {
			sel = ui.Row(c.Key("sel"))
		}
		sel.Row().Grow(1).Shrink(1).Gap(8).AlignItems(ui.Center).Children(func() {
			if selectable {
				radio := ui.Box(c).Size(10, 10).Radius(5).Shrink(0)
				if cur {
					radio.Border(3, t.Accent).Background(t.Background)
				} else {
					radio.Border(1.5, t.TextMuted.Alpha(0.55))
				}
			} else {
				dotCol := t.TextMuted.Alpha(0.35)
				if cur {
					dotCol = t.Accent
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
			}

			ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
				nameEl := ui.Text(c, n).FontSize(12).SingleLine().Shrink(1).Tooltip(n)
				if cur {
					nameEl.FontWeight(600).TextColor(t.Accent)
				}
				meta := trayNodeMeta(n, pr, groupNames)
				if meta != "" {
					ui.Text(c, meta).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Shrink(1)
				}
			})
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}

		// Delay pill button (click tests this single node)
		delayBtn := ui.ButtonBase(c.Key("delay")).Padding(2, 7).Radius(999).Center().Shrink(0).
			Label(i18n.Tf("测试 %s 延迟", n)).Tooltip(i18n.T("测试该节点延迟")).Disabled(pr.Testing).Cursor(ui.CursorPointer)
		if pr.Testing {
			delayBtn.Background(t.TextMuted.Alpha(0.10))
			delayBtn.Children(func() { ui.Spinner(c).Size(11, 11).Label(i18n.T("测速中")) })
		} else {
			kind := env.DelayKind(pr.Delay)
			col := statusColor(t, kind)
			bgAlpha := float32(0.13)
			if delayBtn.Hovered() {
				bgAlpha = 0.22
			}
			if pr.Delay == 0 {
				delayBtn.Background(t.TextMuted.Alpha(0.10))
				if delayBtn.Hovered() {
					delayBtn.Background(t.SurfaceHover)
				}
				delayBtn.Children(func() {
					ui.Text(c, "—").FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				})
			} else {
				delayBtn.Background(col.Alpha(bgAlpha))
				delayBtn.Children(func() {
					ui.Text(c, env.FmtDelay(pr.Delay, false)).FontSize(11).TextColor(col).FontWeight(500).FontFeatures("tnum").SingleLine()
				})
			}
		}
		if delayBtn.Clicked() {
			nodeName := n
			p.h.runJob(func() error { return api.TestProxyDelay(nodeName) }, "")
		}
	})

	if !tint && !cur && selHovered {
		row.Background(t.SurfaceHover)
	}
	if selClicked {
		groupName, nodeName := g.Name, n
		p.mu.Lock()
		p.pendingGroup, p.pendingNode = groupName, nodeName
		p.mu.Unlock()
		p.runWithClear(func() error {
			return api.SelectProxy(groupName, nodeName)
		}, i18n.Tf("已切换到 %s", nodeName), func() {
			p.mu.Lock()
			if p.pendingGroup == groupName && p.pendingNode == nodeName {
				p.pendingGroup, p.pendingNode = "", ""
			}
			p.mu.Unlock()
		})
	}
	_ = k
}

func (p *trayPanel) subscriptionCard(c *ui.Context, t *ui.Theme, bg, border ui.Color, subs []model.Subscription) {
	api := p.h.hostAPI()
	k := kit{}
	curName := i18n.T("无")
	for _, s := range subs {
		if s.Current {
			curName = s.Name
			break
		}
	}

	ui.Row(c).Radius(10).Background(bg).Border(1, border).Padding(6, 10).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).TextColor(t.TextMuted).Shrink(0).Children(func() { k.Icon(c, "subs", 13) })
		ui.Text(c, i18n.T("订阅")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		ui.Spacer(c)

		btn := ui.ButtonBase(c.Key("tray-sub")).Padding(3, 6).Gap(5).Radius(6).AlignItems(ui.Center).Shrink(1).
			Label(i18n.T("切换订阅")).Disabled(len(subs) == 0).Cursor(ui.CursorPointer)
		if btn.Hovered() && len(subs) > 0 {
			btn.Background(t.SurfaceHover)
		}
		btn.Children(func() {
			col := t.Text
			if len(subs) == 0 {
				col = t.TextMuted
			}
			ui.Text(c, curName).FontSize(12).FontWeight(500).TextColor(col).SingleLine().Shrink(1).Tooltip(curName)
			if len(subs) > 0 {
				ui.Box(c).TextColor(t.TextMuted).Shrink(0).Rotate(90).Children(func() { k.Icon(c, "chevron", 11) })
			}
		})
		if len(subs) > 0 {
			btn.Menu(func(m *ui.Menu) {
				for _, sub := range subs {
					id, name := sub.ID, sub.Name
					if m.Item(name).Radio(sub.Current).Chosen() {
						p.h.runJob(func() error { return api.UseSubscription(id) }, i18n.Tf("已切换到 %s", name))
					}
				}
			})
		}
	})
}

func (p *trayPanel) footer(c *ui.Context, t *ui.Theme, st model.Status) {
	k := kit{}
	copied := false
	if !p.copiedUntil.IsZero() {
		if c.Now().Before(p.copiedUntil) {
			c.After(p.copiedUntil.Sub(c.Now()))
			copied = true
		} else {
			p.copiedUntil = time.Time{}
		}
	}

	ui.Row(c).Gap(4).Padding(2, 0, 0, 0).AlignItems(ui.Center).Shrink(0).Children(func() {
		cmdBtn := ui.ButtonBase(c.Key("tray-copy-cmd")).Padding(5, 8).Gap(5).Radius(7).AlignItems(ui.Center).
			Label(i18n.T("复制终端代理命令")).Tooltip(i18n.T("复制终端代理命令")).Cursor(ui.CursorPointer)
		if copied {
			cmdBtn.Background(t.Success.Alpha(0.14)).TextColor(t.Success)
		} else if cmdBtn.Hovered() {
			cmdBtn.Background(t.SurfaceHover).TextColor(t.Text)
		} else {
			cmdBtn.TextColor(t.TextMuted)
		}
		cmdBtn.Children(func() {
			if copied {
				k.Icon(c, "check", 12)
				ui.Text(c, i18n.T("已复制")).FontSize(11.5).FontWeight(500).SingleLine()
			} else {
				k.Icon(c, "copy", 12)
				ui.Text(c, i18n.T("终端命令")).FontSize(11.5).SingleLine()
			}
		})
		cmdBtn.Menu(func(m *ui.Menu) {
			for _, sc := range shellCommands(st.MixedPort) {
				cmd := sc.Cmd
				if m.Item(sc.Label).Tooltip(cmd).Chosen() {
					if err := mygo.Clipboard.Write(transfer.TextData(cmd)); err == nil {
						p.copiedUntil = c.Now().Add(trayCopiedTime)
						p.h.note(i18n.T("已复制"))
					}
				}
			}
		})

		ui.Spacer(c)

		fbBtn := ui.ButtonBase(c.Key("tray-feedback")).Padding(5, 8).Radius(7).Center().
			Label(i18n.T("反馈问题")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
		if fbBtn.Hovered() {
			fbBtn.Background(t.SurfaceHover).TextColor(t.Text)
		}
		fbBtn.Children(func() { ui.Text(c, i18n.T("反馈")).FontSize(11.5).SingleLine() })
		if fbBtn.Clicked() {
			p.openWindow(OpenFeedback)
		}

		openBtn := ui.ButtonBase(c.Key("tray-open")).Padding(5, 8).Radius(7).Center().
			Label(i18n.T("打开澜流")).Cursor(ui.CursorPointer).TextColor(t.Text)
		if openBtn.Hovered() {
			openBtn.Background(t.SurfaceHover)
		}
		openBtn.Children(func() { ui.Text(c, i18n.T("打开")).FontSize(11.5).FontWeight(500).SingleLine() })
		if openBtn.Clicked() {
			p.openWindow("")
		}

		quitBtn := ui.ButtonBase(c.Key("tray-quit")).Padding(5, 8).Radius(7).Center().
			Label(i18n.T("退出澜流")).Cursor(ui.CursorPointer).TextColor(t.Danger)
		if quitBtn.Hovered() {
			quitBtn.Background(t.Danger.Alpha(0.12))
		}
		quitBtn.Children(func() { ui.Text(c, i18n.T("退出")).FontSize(11.5).FontWeight(500).SingleLine() })
		if quitBtn.Clicked() {
			if p.close != nil {
				p.close()
			}
			p.h.quit()
		}
	})
}

func (p *trayPanel) openWindow(arg string) {
	if p.close != nil {
		p.close()
	}
	p.h.showWindow(arg)
}

func (p *trayPanel) runWithClear(job func() error, okMsg string, clear func()) {
	p.h.runJob(func() error {
		err := job()
		if clear != nil {
			clear()
		}
		if p.redraw != nil {
			p.redraw()
		}
		return err
	}, okMsg)
}

func (p *trayPanel) activeGroup(groups []model.ProxyGroup, px model.ProxySnapshot, st model.Status) (model.ProxyGroup, bool) {
	if p.lastMode != st.Mode {
		if p.lastMode == model.ModeGlobal || st.Mode == model.ModeGlobal {
			p.group = ""
			p.revealGroup = true
		}
		p.lastMode = st.Mode
	}
	if p.group != "" {
		for _, g := range groups {
			if g.Name == p.group {
				return g, true
			}
		}
	}
	g, ok := mainGroup(px, st)
	if ok {
		p.group = g.Name
		return g, true
	}
	if len(groups) > 0 {
		p.group = groups[0].Name
		return groups[0], true
	}
	return model.ProxyGroup{}, false
}

func visibleTrayGroups(px model.ProxySnapshot, st model.Status) []model.ProxyGroup {
	var out []model.ProxyGroup
	for _, g := range px.Groups {
		if g.Name == "GLOBAL" {
			if st.Mode == model.ModeGlobal {
				out = append([]model.ProxyGroup{g}, out...)
			}
			continue
		}
		if g.Hidden {
			continue
		}
		out = append(out, g)
	}
	return out
}

func filterTrayNodes(g model.ProxyGroup, query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	seen := make(map[string]struct{}, len(g.All))
	out := make([]string, 0, len(g.All))
	for _, n := range g.All {
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		if profile.IsChainClone(n) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(n), q) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func trayNodeMeta(name string, pr model.Proxy, groupNames map[string]bool) string {
	var parts []string
	switch {
	case groupNames[name]:
		parts = append(parts, i18n.T("代理组"))
	case name == "DIRECT" || name == "REJECT":
		parts = append(parts, i18n.T("内置"))
	case pr.Type != "":
		parts = append(parts, pr.Type)
	}
	if pr.Provider != "" {
		parts = append(parts, pr.Provider)
	}
	if pr.UDP && !groupNames[name] && name != "DIRECT" && name != "REJECT" {
		parts = append(parts, "UDP")
	}
	return strings.Join(parts, " · ")
}

func trayStatusTitle(st model.Status) string {
	switch st.Core {
	case model.CoreRunning:
		return i18n.T("运行中")
	case model.CoreStarting:
		return i18n.T("启动中…")
	case model.CoreError:
		return i18n.T("内核异常")
	case model.CoreMissing:
		return i18n.T("未找到内核")
	default:
		return i18n.T("未启动")
	}
}

func trayModeIndex(m model.Mode) int {
	for i, x := range trayModes {
		if x == m {
			return i
		}
	}
	return 0
}

func (p *trayPanel) groupIcon(c *ui.Context, ref string) {
	ref = strings.TrimSpace(ref)
	if ref == "" || p.iconFail[ref] {
		return
	}
	src, ok := p.icons[ref]
	if !ok {
		src = p.loadIcon(ref)
		if src == nil {
			return
		}
	}
	ui.Image(c, src).Size(trayGroupIconSz, trayGroupIconSz).Shrink(0).Radius(3)
}

func (p *trayPanel) loadIcon(ref string) ui.ImageSource {
	p.mu.Lock()
	img, decoded := p.iconDone[ref]
	delete(p.iconDone, ref)
	busy := p.iconBusy[ref]
	p.mu.Unlock()
	if decoded {
		if img == nil {
			p.iconFail[ref] = true
			return nil
		}
		src := ui.NewBitmap(img)
		p.icons[ref] = src
		return src
	}
	if busy {
		return nil
	}
	data, have := p.h.hostAPI().IconData(ref)
	if !have {
		return nil
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.HasPrefix(trimmed, []byte("<svg")) || bytes.HasPrefix(trimmed, []byte("<?xml")) {
		if s, err := ui.ParseSVG(trimmed); err == nil {
			p.icons[ref] = s
			return s
		}
		p.iconFail[ref] = true
		return nil
	}
	p.mu.Lock()
	p.iconBusy[ref] = true
	p.mu.Unlock()
	redraw := p.redraw
	go func() {
		decodedImg, _ := procicon.DecodeImage(data, trayGroupIconPx)
		p.mu.Lock()
		delete(p.iconBusy, ref)
		p.iconDone[ref] = decodedImg
		p.mu.Unlock()
		if redraw != nil {
			redraw()
		}
	}()
	return nil
}
