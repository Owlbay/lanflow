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
	"lanflow/internal/view/procicon"
)

const (
	trayPanelWidth   = 352
	trayPanelMinH    = 260
	trayPanelMaxH    = 580
	trayNodeRowH     = 38
	trayGroupRowH    = 42
	trayButtonH      = 28 // the footer's and the subscription's buttons, lower than a page's
	trayMaxNodeRows  = 5
	trayGroupIconSz  = 14
	trayGroupIconRad = 4
	trayGroupIconPx  = 3 * trayGroupIconSz
	trayLocateTime   = 1500 * time.Millisecond
	trayCopiedTime   = 1800 * time.Millisecond
	trayPanelRadius  = 12 // the flyout window's corners, and the panel's where it draws them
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
	iconInk  map[string][2]procicon.Ink

	mu              sync.Mutex
	pendingCore     *bool // where the last click leads, while coreCalls > 0
	coreCalls       int
	pendingCapture  bool // HTTPS 解密 is being turned off
	pendingProxy    *bool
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
	var iconInk map[string][2]procicon.Ink
	if tr != nil {
		if tr.panelIcons == nil {
			tr.panelIcons = map[string]ui.ImageSource{}
		}
		if tr.panelIconFail == nil {
			tr.panelIconFail = map[string]bool{}
		}
		if tr.panelIconInk == nil {
			tr.panelIconInk = map[string][2]procicon.Ink{}
		}
		icons = tr.panelIcons
		iconInk = tr.panelIconInk
		iconFail = tr.panelIconFail
	} else {
		icons = map[string]ui.ImageSource{}
		iconFail = map[string]bool{}
		iconInk = map[string][2]procicon.Ink{}
	}
	p := &trayPanel{
		tr:          tr,
		h:           h,
		revealGroup: true,
		icons:       icons,
		iconFail:    iconFail,
		iconInk:     iconInk,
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
		CornerRadius: trayPanelRadius,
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
	// A window of its own: it asks for the menus drawn in it, as the shell does.
	c.SetMenuPresentation(ui.PopoverMenus)
	tk := env.Tokens(c)
	api := p.h.hostAPI()
	st := api.Status()
	px := api.Proxies()
	subs := api.Subscriptions()
	set := api.Settings()
	capSt := api.CaptureStatus()
	extra := p.h.extraItems()

	p.mu.Lock()
	pc, pp, pm := p.pendingCore, p.pendingProxy, p.pendingMode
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
		box.Background(tk.Bg)
	default:
		box.Background(tk.Bg).Radius(trayPanelRadius).Border(1, tk.Line)
	}

	box.Children(func() {
		conn, _, cancel := p.coreState(st, pc)
		p.header(c, st, capSt, conn, cancel)
		if len(extra) > 0 {
			p.consentBanner(c, extra)
		}
		p.controlsCard(c, st, set, capSt, pc, pp, pm)
		p.nodesCard(c, st, conn, px, set.CaptureEnabled || capSt.Enabled, len(extra) > 0, pGroup, pNode, pFixGroup, pFix)
		p.subscriptionCard(c, subs)
		p.footer(c, st)
	})
}

// card is env.Card, seen through where the window's material shows.
func (p *trayPanel) card(c *ui.Context) ui.Element {
	el := env.Card(c)
	if c.Vibrancy() {
		el.Background(env.Tokens(c).Card.Alpha(env.FadeMaterial))
	}
	return el
}

func (p *trayPanel) header(c *ui.Context, st model.Status, capSt model.CaptureStatus, conn env.ConnState, cancel bool) {
	tk := env.Tokens(c)
	run := st.Core == model.CoreRunning
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(2, 2, 0, 2).Shrink(0).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				env.StatusDot(c, env.ToneOf(c, conn.Kind()).Dot, conn == env.ConnStarting)
				// Cut short beside the tags, it is still there to be read.
				title := env.Text(c, env.TextBodyStrong, conn.Label()).SingleLine().Shrink(1).Tooltip(conn.Label())
				switch conn {
				case env.ConnError:
					title.TextColor(tk.BadText)
				case env.ConnOff:
					title.TextColor(tk.Muted)
				}
				if run && st.TUN {
					env.Tag(c, "TUN", "green")
				}
				if capSt.Enabled {
					env.Tag(c, i18n.T("解密中"), "orange")
				}
			})
			sub := "Lanflow"
			tip := ""
			switch {
			case run:
				port := st.MixedPort
				if port == 0 {
					port = 7890
				}
				sub = fmt.Sprintf("127.0.0.1:%d", port)
				if st.CoreVersion != "" {
					sub += " · " + st.CoreVersion
				}
			case conn == env.ConnError:
				sub, tip = env.ConnReason(st), st.CoreError
			case cancel:
				sub = i18n.T("再点一次可取消")
			}
			if tip == "" {
				tip = sub
			}
			env.Num(c, env.TextMini, sub).TextColor(tk.Muted).SingleLine().Tooltip(tip)
		})

		if run {
			ui.Column(c).AlignItems(ui.End).Gap(1).Shrink(0).Children(func() {
				env.Num(c, env.TextMini, "↑ "+env.FmtSpeed(st.Up)).TextColor(tk.Muted).SingleLine()
				env.Num(c, env.TextMini, "↓ "+env.FmtSpeed(st.Down)).SingleLine()
			})
		}

		open := env.Button(c.Key("tray-open-top"), env.Btn{Kind: env.Plain, Icon: "expand", IconOnly: true, Label: i18n.T("打开 Lanflow")})
		if open.Clicked() {
			p.openWindow("")
		}
	})
}

func (p *trayPanel) consentBanner(c *ui.Context, extra []*mygo.MenuItem) {
	tk, s := env.Tokens(c), env.Sizes(c)
	k := kit{}
	ui.Column(c).Gap(4).Padding(8, 10).Radius(s.FieldRadius).Background(tk.WarnSoft).Shrink(0).Children(func() {
		for i, it := range extra {
			it := it
			row := ui.ButtonBase(c.Key(fmt.Sprintf("consent:%d", i))).FillWidth().Padding(4, 4).Gap(6).Radius(s.FieldRadius).AlignItems(ui.Center).
				Label(it.Label).Tooltip(it.ToolTip).Cursor(ui.CursorPointer)
			if row.Hovered() {
				row.Background(tk.Hover)
			}
			row.Children(func() {
				ui.Box(c).TextColor(tk.WarnText).Shrink(0).Children(func() { k.Icon(c, "warn", s.IconInline) })
				env.Text(c, env.TextBodyStrong, it.Label).Grow(1).Shrink(1).SingleLine()
				env.Text(c, env.TextMini, i18n.T("处理")).TextColor(tk.WarnText).Shrink(0)
			})
			if row.Clicked() && it.Click != nil {
				it.Click(it, nil)
			}
		}
	})
}

// footerButton is one of the footer's four, padded less than a page's button
// so that the English ones fit the panel.
func footerButton(c *ui.Context, icon, text string) ui.Element {
	return env.Button(c, env.Btn{Kind: env.Plain, Icon: icon, Label: text}).MinHeight(trayButtonH).Padding(4, 10)
}

func (p *trayPanel) footer(c *ui.Context, st model.Status) {
	tk := env.Tokens(c)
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
		icon, text := "copy", i18n.T("终端命令")
		if copied {
			icon, text = "check", i18n.T("已复制")
		}
		cmd := footerButton(c.Key("tray-copy-cmd"), icon, text).
			Label(i18n.T("复制终端代理命令")).Tooltip(i18n.T("复制终端代理命令"))
		if copied {
			cmd.TextColor(tk.OkText).Background(tk.OkSoft)
		}
		env.Menu(c, cmd, func(m *ui.Menu) {
			for _, sc := range shellCommands(st.MixedPort) {
				line := sc.Cmd
				if env.Item(m, sc.Label).Tooltip(line).Chosen() {
					if err := mygo.Clipboard.Write(transfer.TextData(line)); err == nil {
						p.copiedUntil = c.Now().Add(trayCopiedTime)
						p.h.note(i18n.T("已复制"))
					}
				}
			}
		})

		ui.Spacer(c)

		if footerButton(c.Key("tray-feedback"), "", i18n.T("反馈")).Label(i18n.T("反馈问题")).Clicked() {
			p.openWindow(OpenFeedback)
		}
		if footerButton(c.Key("tray-open"), "", i18n.T("打开")).Label(i18n.T("打开 Lanflow")).Clicked() {
			p.openWindow("")
		}
		if footerButton(c.Key("tray-quit"), "", i18n.T("退出")).Label(i18n.T("退出 Lanflow")).TextColor(tk.BadText).Clicked() {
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

// runWithClear runs job and then clear. It reports no success: the panel
// shows the outcome itself (specs/ui-redesign §7).
func (p *trayPanel) runWithClear(job func() error, clear func()) {
	p.h.runJob(func() error {
		err := job()
		if clear != nil {
			clear()
		}
		if p.redraw != nil {
			p.redraw()
		}
		return err
	}, "")
}
