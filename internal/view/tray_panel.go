package view

import (
	"fmt"
	"image"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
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

	mu              sync.Mutex
	pendingCore     *bool
	pendingProxy    *bool
	pendingTUN      *bool
	pendingMode     *model.Mode
	pendingGroup    string
	pendingNode     string
	pendingFixGroup string
	pendingFix      *string // 非 nil 表示托盘正在乐观固定（非空）或取消固定（空串）
	iconBusy        map[string]bool
	iconDone        map[string]image.Image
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
	env.ApplyTheme(c, env.FormDesktop)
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
	pFixGroup, pFix := p.pendingFixGroup, p.pendingFix
	p.mu.Unlock()

	c.Root().Background(ui.Transparent)
	// Never taller than the window: when the fonts run taller than the row
	// budget of trayMaxVisibleRows assumes (Noto CJK on Linux), the node list
	// gives up the difference so the footer stays on screen.
	box := ui.Column(c).FillWidth().MaxHeightPercent(100).Padding(10, 12, 10, 12).Gap(8)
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
		p.nodesCard(c, t, cardBg, cardBorder, st, px, set.CaptureEnabled || capSt.Enabled, len(extra) > 0, pGroup, pNode, pFixGroup, pFix)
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
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(titleCol).SingleLine().Shrink(1)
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
				ui.Text(c, "↑ "+env.FmtSpeed(st.Up)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				ui.Text(c, "↓ "+env.FmtSpeed(st.Down)).FontSize(11).TextColor(t.Text).FontWeight(500).FontFeatures("tnum").SingleLine()
			})
		}

		openBtn := ui.ButtonBase(c.Key("tray-open-top")).Size(28, 28).Radius(8).Center().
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
	ui.Column(c).Gap(4).Padding(8, 10).Radius(8).Background(t.Warning.Alpha(0.12)).Border(1, t.Warning.Alpha(0.35)).Shrink(0).Children(func() {
		for i, it := range extra {
			it := it
			row := ui.ButtonBase(c.Key(fmt.Sprintf("consent:%d", i))).FillWidth().Padding(4, 4).Gap(6).Radius(6).AlignItems(ui.Center).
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
		cmdBtn := ui.ButtonBase(c.Key("tray-copy-cmd")).Padding(6, 8).Gap(6).Radius(8).AlignItems(ui.Center).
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
				ui.Text(c, i18n.T("已复制")).FontSize(12).FontWeight(500).SingleLine()
			} else {
				k.Icon(c, "copy", 12)
				ui.Text(c, i18n.T("终端命令")).FontSize(12).SingleLine()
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

		fbBtn := ui.ButtonBase(c.Key("tray-feedback")).Padding(6, 8).Radius(8).Center().
			Label(i18n.T("反馈问题")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
		if fbBtn.Hovered() {
			fbBtn.Background(t.SurfaceHover).TextColor(t.Text)
		}
		fbBtn.Children(func() { ui.Text(c, i18n.T("反馈")).FontSize(12).SingleLine() })
		if fbBtn.Clicked() {
			p.openWindow(OpenFeedback)
		}

		openBtn := ui.ButtonBase(c.Key("tray-open")).Padding(6, 8).Radius(8).Center().
			Label(i18n.T("打开澜流")).Cursor(ui.CursorPointer).TextColor(t.Text)
		if openBtn.Hovered() {
			openBtn.Background(t.SurfaceHover)
		}
		openBtn.Children(func() { ui.Text(c, i18n.T("打开")).FontSize(12).FontWeight(500).SingleLine() })
		if openBtn.Clicked() {
			p.openWindow("")
		}

		quitBtn := ui.ButtonBase(c.Key("tray-quit")).Padding(6, 8).Radius(8).Center().
			Label(i18n.T("退出澜流")).Cursor(ui.CursorPointer).TextColor(t.Danger)
		if quitBtn.Hovered() {
			quitBtn.Background(t.Danger.Alpha(0.12))
		}
		quitBtn.Children(func() { ui.Text(c, i18n.T("退出")).FontSize(12).FontWeight(500).SingleLine() })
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
