package view

import (
	"image"
	"math"
	"os"
	"sync"
	"sync/atomic"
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
	trayPanelMinH    = 120
	trayPanelMaxH    = 600
	trayGroupIconSz  = 14
	trayGroupIconRad = 4
	trayGroupIconPx  = 3 * trayGroupIconSz
	trayCopiedTime   = 1800 * time.Millisecond
	trayPanelPad     = 12                                                   // around what the panel holds
	trayCardPad      = 12                                                   // horizontal padding inside panel cards
	trayGap          = 10                                                   // between its parts
	trayFootOver     = 6                                                    // how much of its height the footer's margins over and under it take back
	trayUnderFoot    = 8                                                    // what shows of the window under the footer
	trayMenuGaps     = 16                                                   // between a menu and its button, and the window's edge
	trayNameRoom     = trayPanelWidth - 2*trayPanelPad - 2*trayCardPad - 90 // the switch, its gap and the card's padding
	trayPanelRadius  = 12                                                   // the flyout window's corners, and the panel's where it draws them
)

// trayPanel renders the scrollable popover/flyout panel anchored to the
// system tray icon.
type trayPanel struct {
	tr   *tray
	h    host
	work *trayWork
	os   string // whose panel this is, as runtime.GOOS says it (trayOS)
	// centered is whether the window stays centered on the screen as its
	// height changes: on X11 alone.
	centered bool
	// hangs is whether the window stands on its upper edge on Windows too: it
	// opened under the icon (trayHangs).
	hangs bool

	redraw func()
	close  func()

	tunAsk   *trayAsk // TUN's helper is asked about
	focusTUN bool     // the question is over: its switch has the focus again
	tunQuiet bool     // and shows no tooltip for now
	moreOpen bool     // the menu of ⋯
	moreCmds bool     // it lists the terminal commands
	moreSwap bool     // open it anew, with the other list

	menuH    float32   // how high the menu is that shows, with room for all of it; 0 for none
	menuGone time.Time // when one that closed is out of sight

	rows      ui.Handle // the list on the card of the nodes
	rowH      float32   // the height of its rows
	rowsWant  int       // how many it would show
	rowsShown int       // how many it shows, whole
	rowsTight trayTight // what closes up for them
	rowsRoom  float32   // the height the panel leaves for them; 0 before it is known
	maxH      float32   // how high the panel is at most

	captureFocus bool // the switch of HTTPS 解密 has the focus
	published    bool // the work knows that this panel shows

	group       string
	lastMode    model.Mode
	groupView   bool // the list is of the groups
	groupList   ui.ListState
	nodeList    ui.ListState
	locate      bool // scroll the list to what is in use, as soon as it is laid out
	focusList   bool // it has the focus, in place of the field that is gone
	copiedUntil time.Time

	following bool      // the nodes are still to come: the list goes to the one in use (follow)
	followTo  time.Time // for how long, unless they change; zero before it began
	// What the nodes were of in the last frame, which they were, and which was in use.
	listSub, listGroup, listNow string
	listAll                     []string

	canSearch   bool // the card of the nodes shows a list
	searching   bool
	query       string
	field       ui.Handle // the search field
	focusField  bool
	focusSearch bool // the search is over: its button has the focus
	searchEsc   bool // Escape was pressed in it

	keyed    bool   // the keys are at a row
	keyAt    string // which (trayRow.id)
	keyRow   int    // and where that was
	keysIn   bool   // the keyboard is in the list
	keysShow bool   // or in the field over it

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
		tr:       tr,
		h:        h,
		locate:   true,
		maxH:     trayPanelMaxH,
		icons:    icons,
		iconFail: iconFail,
		iconInk:  iconInk,
		iconBusy: map[string]bool{},
		iconDone: map[string]image.Image{},
	}
	if tr == nil {
		p.work = newTrayWork(h)
	} else {
		if tr.work == nil {
			tr.work = newTrayWork(h)
		}
		p.work = tr.work
	}
	p.setOS(trayOS(h))
	if trayWayland(os.Getenv) {
		p.centered = false
	}
	return p
}

func (p *trayPanel) selectGroup(name string) {
	if p.group != name {
		p.group = name
		p.nodeList = ui.ListState{}
	}
	p.searching, p.query = false, ""
	p.showGroups(false)
}

// trayHangs reports whether a flyout of an icon at icon, on a screen with the
// work area work, is placed under it, as MyGo places one where it fits: with
// the taskbar at the top of the screen.
func trayHangs(icon, work mygo.Rectangle) bool {
	if icon.Height == 0 || work.Height == 0 { // not known
		return false
	}
	return work.Y+work.Height-icon.Y-icon.Height > icon.Y-work.Y
}

// trayMaxH is how high a panel is at most on a screen with the work area work,
// which is less than trayPanelMaxH with everything scaled up.
func trayMaxH(work mygo.Rectangle) int {
	if work.Height == 0 { // not known
		return trayPanelMaxH
	}
	return min(trayPanelMaxH, work.Height)
}

// newPanel is a panel about to open: how the permissions stand is asked of the
// system anew.
func (tr *tray) newPanel() *trayPanel {
	p := newTrayPanel(tr, tr.h)
	p.work.e.RecheckPermissions()
	return p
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

	p := tr.newPanel()
	if p.os == "windows" {
		icon := tr.t.Bounds()
		work := mygo.Screen.DisplayMatching(icon).WorkArea
		p.hangs, p.maxH = trayHangs(icon, work), float32(trayMaxH(work))
	}
	var shown atomic.Pointer[mygo.Window]
	p.redraw = func() { // before anything else knows of p
		if win := shown.Load(); win != nil {
			win.Invalidate()
		}
	}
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
		MaxHeight:    int(p.maxH),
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
	shown.Store(win)
	p.close = win.Close

	tr.mu.Lock()
	if tr.closed {
		tr.mu.Unlock()
		p.work.gone(p)
		win.Close()
		return
	}
	tr.panel = win
	tr.panelUI = p
	tr.mu.Unlock()

	win.OnClosed(func() {
		p.work.gone(p)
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
	p := tr.panelUI
	tr.mu.Unlock()
	if p != nil && p.redraw != nil {
		p.redraw()
	}
}

// View builds the tray popover panel UI: how the connection stands, how the
// traffic goes, through which node (specs/tray-panel §1).
func (p *trayPanel) View(c *ui.Context) {
	if !p.published {
		p.published = true
		p.work.shows(p)
	}
	p.work.drain()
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
	closingCapture := p.pendingCapture
	p.mu.Unlock()
	px.Groups = trayChosen(px.Groups, pGroup, pNode, pFixGroup, pFix)

	c.Root().Background(ui.Transparent)
	// Never taller than the window: the node list gives up what is too much
	// (fitRows), then what is over its card scrolls. The least rows, whole, and
	// the footer stay on screen, however high the lines of a font are.
	// Nor shorter, the frame before the window follows it (menuRoom).
	box := ui.Column(c).FillWidth().MinHeightPercent(100).MaxHeightPercent(100).PaddingBottom(trayPanelPad)
	switch {
	case trayMaterial(c):
	case c.Vibrancy() || p.os == "windows": // the system draws the corners
		box.Background(tk.Bg)
	default:
		box.Background(tk.Bg).Radius(trayPanelRadius).Border(1, tk.Line)
	}

	run := st.Core == model.CoreRunning
	conn, _, _ := p.coreState(st, pc)
	bare := !st.HasSubscriptions && !run && conn != env.ConnStarting
	p.canSearch = false
	gaps := 3 // under the head and the two cards
	if len(extra) > 0 {
		gaps++
	}
	if !run {
		p.rowsTight = trayTight{}
		p.searching, p.query, p.locate = false, "", true
		p.following, p.followTo = true, time.Time{}
		p.showGroups(false)
	}
	gap := trayGap - p.rowsTight.gap
	box.Children(func() {
		var over ui.Element // the room (menuRoom)
		if p.centered {
			over = ui.Box(c.Key("over"))
		}
		// It is as wide as the window: it would cut off the cards' shadows.
		var top, nodes ui.Element
		ui.Scroll(c.Key("scroll")).Shrink(1).MinHeight(0).Children(func() {
			top = ui.Column(c.Key("body")).Padding(trayPanelPad, trayPanelPad, gap, trayPanelPad).Gap(gap)
			top.Children(func() {
				if bare {
					p.noSubscription(c)
				} else {
					p.hero(c, st, px, pc)
				}
				if len(extra) > 0 {
					p.consentStrip(c, extra)
				}
				if !bare {
					p.controlsCard(c, st, set, capSt, conn, pp, pm, closingCapture)
				}
			})
		})
		if run {
			nodes = p.nodesCard(c, st, px).Margin(0, trayPanelPad, gap)
		}
		if p.os == "windows" && !p.hangs {
			over = ui.Box(c.Key("over"))
		}
		foot := p.footer(c, st, set, capSt, subs)
		p.fitRows(c, box, top, nodes, foot, gaps)
		p.menuRoom(over, foot, ui.Box(c.Key("under")))
	})
	p.shortcuts(c)
}

// menuRoom makes the panel high enough for the menu that shows, which opens
// from foot: it is drawn in the panel's window, which takes the panel's height,
// a frame later. The room goes where the window grows, so that the button stays
// where it is on the screen: under foot; on Windows, where the window stands on
// its lower edge unless it hangs, over it; in a centered window half of it to either side.
//
// over and under are the boxes for it. They share what the window has too much
// until it is as low again, and have none until it is as high.
func (p *trayPanel) menuRoom(over, foot, under ui.Element) {
	b := foot.LayoutBounds()
	y := b.Y // without the room
	if over.Valid() {
		over.Grow(1)
		y -= over.LayoutBounds().H
	}
	if !over.Valid() || p.centered {
		under.Grow(1)
	}
	need := p.menuH + trayMenuGaps
	if p.menuH == 0 || b.H == 0 || y >= need { // it fits over foot
		return
	}
	if over.Valid() {
		room := float32(math.Ceil(float64(need - y)))
		over.Height(room)
		if p.centered {
			under.Height(room)
		}
		return
	}
	// It opens to the larger side.
	if p.maxH-(y+b.H) > y {
		under.Height(need - trayUnderFoot)
	}
}

// menuShown is told how high the menu is that shows, 0 for none. Its room stays
// until it is out of sight, and for another that takes its place.
func (p *trayPanel) menuShown(c *ui.Context, h float32) {
	switch {
	case h > 0:
		p.menuH, p.menuGone = max(p.menuH, h), time.Time{}
	case p.menuH == 0:
	case p.menuGone.IsZero():
		p.menuGone = c.Now().Add(env.MotionMenu.Duration)
		c.After(env.MotionMenu.Duration)
	case c.Now().Before(p.menuGone):
		c.After(p.menuGone.Sub(c.Now()))
	default:
		p.menuH, p.menuGone = 0, time.Time{}
	}
}

// shortcuts are the panel's keys, but for the list's. Escape closes a menu by
// itself, then what TUN's helper is, the search, the groups; with none of them
// open it closes the window.
func (p *trayPanel) shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyO) {
		p.openWindow("")
	}
	if c.Shortcut(ui.Cmd, ui.KeyQ) {
		p.quit()
	}
	if p.canSearch && c.Shortcut(ui.Cmd, ui.KeyF) {
		p.openSearch()
		c.Invalidate()
	}
	if p.tunAsk == nil && !p.searching && !p.groupView {
		p.searchEsc = false
		return
	}
	esc := c.Shortcut(0, ui.KeyEscape)
	esc, p.searchEsc = esc || p.searchEsc, false
	switch {
	case !esc:
		return
	case p.tunAsk != nil:
		p.closeTUNAsk()
	case p.searching:
		p.closeSearch()
	default:
		p.showGroups(false)
	}
	c.Invalidate()
}

// trayMaterial reports whether the window's material shows: not where the user
// asks for more contrast, or for no transparency.
func trayMaterial(c *ui.Context) bool {
	prefs := c.Preferences()
	return c.Vibrancy() && !prefs.HighContrast && !prefs.ReduceTransparency
}

// trayFadeIn has an element fade in where it appears, coming from y DIPs lower
// down. Its colors alone follow later changes, not its place.
func trayFadeIn(y float32) ui.ElementTransition {
	return ui.ElementTransition{Duration: env.MotionMenu.Duration, Colors: true, Enter: &ui.Motion{Y: y}}
}

// card is env.Card with the corners of a node card, seen through where the
// window's material shows.
func (p *trayPanel) card(c *ui.Context) ui.Element {
	el := env.Card(c).Radius(env.Sizes(c).NodeRadius)
	if trayMaterial(c) {
		el.Background(env.Tokens(c).Card.Alpha(env.FadeMaterial))
	}
	return el
}

// consentStrip says what an agent waits for: the first request, and how many
// more there are.
func (p *trayPanel) consentStrip(c *ui.Context, extra []*mygo.MenuItem) {
	tk, s := env.Tokens(c), env.Sizes(c)
	it := extra[0]
	title, more := it.ToolTip, ""
	if title == "" {
		title = it.Label
	}
	if n := len(extra) - 1; n > 0 {
		more = i18n.Tn(n, "还有 %d 个请求", n)
	}
	el := ui.ButtonBase(c.Key("consent")).FillWidth().MinHeight(44).Padding(8, trayCardPad).Gap(10).Radius(s.NodeRadius).
		AlignItems(ui.Center).Justify(ui.Start).Shrink(0).Background(tk.WarnSoft).Label(title).Description(more).Cursor(ui.CursorPointer)
	if tk.OutlineWidth > 0 {
		el.Border(tk.OutlineWidth, tk.Outline)
	}
	if el.Hovered() {
		el.Background(tk.Hover.Over(tk.WarnSoft))
	}
	el.Children(func() {
		if env.TextScale(c) < trayLarge {
			ui.Box(c).TextColor(tk.WarnText).Shrink(0).AccessHidden(true).Children(func() {
				ui.Icon(c, env.LevelSVG("todo", s.Icon, true)).Size(s.Icon, s.Icon)
			})
		}
		ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			env.Text(c, env.TextBodyStrong, title)
			if more != "" {
				env.Text(c, env.TextCaption, more).TextColor(tk.WarnText)
			}
		})
		pill := ui.Row(c).Shrink(0).Padding(4, 10).Radius(env.RadiusFull).Background(tk.BannerTrack).AlignItems(ui.Center)
		if tk.OutlineWidth > 0 {
			pill.Border(tk.OutlineWidth, tk.Outline)
		}
		pill.Children(func() {
			env.Text(c, env.TextControl, i18n.T("处理…"))
		})
	})
	if el.Clicked() && it.Click != nil {
		it.Click(it, nil)
	}
}

// footer has what is rarely used: the subscription, a menu, the window, and the way out.
func (p *trayPanel) footer(c *ui.Context, st model.Status, set model.Settings, capSt model.CaptureStatus, subs []model.Subscription) ui.Element {
	copied := false
	if !p.copiedUntil.IsZero() {
		if c.Now().Before(p.copiedUntil) {
			c.After(p.copiedUntil.Sub(c.Now()))
			copied = true
		} else {
			p.copiedUntil = time.Time{}
		}
	}
	// Buttons without a ground: their labels line up with the cards.
	var subMenu, moreMenu float32
	foot := ui.Row(c.Key("footer")).Margin(-2, trayPanelPad-2, -4, trayPanelPad-2).AlignItems(ui.Center).Shrink(0).Children(func() {
		sub := ui.Row(c.Key("sub")).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		if len(subs) > 0 && !copied && env.TextScale(c) >= trayLarge {
			sub.MinWidth(84)
		}
		sub.Children(func() {
			if len(subs) > 0 {
				p.subscriptionButton(c, subs, &subMenu)
			}
		})
		if copied {
			env.Text(c, env.TextCaption, i18n.T("已复制")).SingleLine().Shrink(0).Margin(0, 6)
		}
		p.moreMenu(c, st, set, capSt, &moreMenu)
		tk := env.Tokens(c)
		open := env.Button(c.Key("open"), env.Btn{Kind: env.Secondary, Label: i18n.T("打开 Lanflow"), Tip: p.work.e.KeyTip("O"),
			OnClick: func() { p.openWindow("") }}).Padding(4, 10).MarginEnd(6)
		if len(subs) > 0 && env.TextScale(c) > 1 {
			open.Shrink(1).MinWidth(0)
		} else {
			open.Shrink(0)
		}
		if trayMaterial(c) {
			open.Background(tk.Card.Alpha(env.FadeMaterial))
		}
		if tk.OutlineWidth > 0 {
			open.Border(tk.OutlineWidth, tk.Outline)
		}
		env.Button(c.Key("quit"), env.Btn{Kind: env.Danger, Label: i18n.T("退出"), Tip: p.work.e.KeyTip("Q"),
			OnClick: p.quit}).Padding(4, 10).MarginEnd(2).Shrink(0)
	})
	p.menuShown(c, max(subMenu, moreMenu))
	return foot
}

// moreMenu is ⋯. The terminal commands take the place of its items.
func (p *trayPanel) moreMenu(c *ui.Context, st model.Status, set model.Settings, capSt model.CaptureStatus, height *float32) {
	switch {
	case p.moreSwap: // an item closes the menu it is chosen in
		p.moreSwap, p.moreCmds, p.moreOpen = false, true, true
	case !p.moreOpen:
		p.moreCmds = false
	}
	more := env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多")}).Shrink(0)
	env.Menu(c, more, func(m *ui.Menu) {
		if p.moreCmds {
			p.commandItems(c, m, st)
			return
		}
		if env.Item(m, i18n.T("复制终端代理命令")).Trailing("›").Chosen() {
			p.moreSwap = true
			c.Invalidate()
		}
		if set.CaptureEnabled && !capSt.Enabled && env.Item(m, i18n.T("打开抓包")).Chosen() {
			p.openWindow(OpenCapture)
		}
		if env.Item(m, i18n.T("反馈问题…")).Chosen() {
			p.openWindow(OpenFeedback)
		}
	}, env.MenuOptions{End: true, Open: &p.moreOpen, Height: height})
}

func (p *trayPanel) commandItems(c *ui.Context, m *ui.Menu, st model.Status) {
	for _, sc := range shellCommands(st.MixedPort) {
		line := sc.Cmd
		if env.Item(m, sc.Label).Tooltip(line).Chosen() {
			if err := mygo.Clipboard.Write(transfer.TextData(line)); err == nil {
				p.copiedUntil = c.Now().Add(trayCopiedTime)
				p.h.note(i18n.T("已复制"))
				c.Announce(i18n.T("已复制"))
				c.Invalidate()
			}
		}
	}
}

func (p *trayPanel) quit() {
	if p.close != nil {
		p.close()
	}
	p.h.quit()
}

func (p *trayPanel) openWindow(arg string) {
	if p.close != nil {
		p.close()
	}
	p.h.showWindow(arg)
}

// runWithClear runs job and then clear. The panel shows the outcome itself
// (specs/ui-redesign §7), but for a failure, which is titled failed; okMsg is for
// once it is closed (tray.Flash).
func (p *trayPanel) runWithClear(failed string, job func() error, okMsg string, clear func()) {
	p.h.runJob(failed, func() error {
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
