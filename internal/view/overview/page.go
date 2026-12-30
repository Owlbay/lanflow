// Package overview is the 概览 page (specs/ui-redesign §9.2): cards with the
// connection (hero.go), the speeds, the mode, the switches, the subscription,
// the connections, the memory and the nodes (tiles.go), the exit map with its routes (exitmap.go)
// and the traffic of the day (traffic.go).
package overview

import (
	"errors"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	mu            sync.Mutex
	pendingMode   *model.Mode
	probing       bool
	testingAll    bool   // 全部测速 was started here and goes on
	updatingSub   bool   // header 更新订阅 (all) running
	updatingSubID string // subscription ID the header updates
	restarting    bool   // 重启内核 running

	welcome welcome                    // welcome.go
	guide   guide                      // guide.go
	link    connecting                 // hero.go
	checked nodeCheck                  // nodecheck.go
	offer   notifyOffer                // notify.go
	turning map[string]env.SwitchState // the slow switches on their way, by switchTile.key; UI thread only

	stats      model.TrafficStats // today's, read again when statsStale or on another day
	statsStale *env.Stale
	statsDay   int
	memory     int64 // the window's own, as of memoryAt (ownMemory)
	memoryAt   time.Time
	exits      []model.ExitRoute // the last ones in use, for the colors of stats
	clock      func() time.Time  // time.Now but in tests

	flows     map[string]*flow // exit map animation state by route group
	land      landCache
	ground    ground       // the graticule and the land, drawn once per view (globe_ground.go)
	view      viewState    // projection glide
	desc      mapDescCache // cached map accessibility description
	hits      []hitArc     // arcs of the last frame, for click testing
	hitOrigin [2]float32   // map box origin of the last frame
	downCurve curve        // the cards of the speeds
	upCurve   curve

	// Card drag-and-drop ordering state (drag.go, UI thread only).
	restored     bool
	order        []string
	baseOrder    []string
	dragging     string
	dragMoved    bool
	dragCaptured bool
	dragDX       float32
	dragDY       float32
	dragStartBox ui.Rect
	dragTarget   string
	holdID       string
	holdAt       time.Time
	holdBox      ui.Rect
	holdScrollY  float32
	settleID        string
	settleAt        time.Time
	settleDX        float32
	settleDY        float32
	suppressClickID string
	suppressClickAt time.Time
	lastTextScale   float32
	lastWide        bool
	skipOrderAnim   bool
	cardBoxes       map[string]ui.Rect
}

// New returns the page.
func New(e *env.Env) *Page {
	p := &Page{e: e, flows: map[string]*flow{}, statsStale: env.Watch(e.API, app.TopicStats), clock: time.Now}
	p.resumeGuide()
	return p
}

// ProxyCommand is the shell command that points a terminal at the proxy,
// for the usual shell of the system goos names (a runtime.GOOS value):
// PowerShell on Windows, bash/zsh on macOS and Linux. It is one of the
// variants the tray's submenu offers (env.ShellCommands).
func ProxyCommand(port int, goos string) string { return env.ShellCommandFor(port, goos).Cmd }

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	k := p.e.Kit
	st := p.e.API.Status()
	p.markSeen(c)
	back := p.e.Arg(env.Overview)
	if back == env.OpenGuide {
		p.openGuide()
	}
	switch {
	case p.welcoming(st):
		p.welcomeView(c, st, back)
		return
	case p.guiding(st):
		p.guideView(c, st)
		return
	}
	phone := env.PhoneUI && p.e.Phone
	var tools func()
	if !phone {
		tools = func() { env.HeaderTools(c, p.tools(c, st)) }
	}
	k.Header(c, i18n.T("概览"), "", tools)
	if phone {
		p.phoneView(c, st)
	} else {
		p.cards(c, st)
	}
}

// The width of the page, its margins included, from which the cards go in
// four columns with the exits on the left; a finger's sizes need more. Below,
// the exits go across. Below roomyWidth a column is too narrow for a card: the
// small ones go in pairs. So they do where a translated title needs more than a
// column, and the mode has a row of its own where its names need more.
const (
	wideDesktop = 760
	wideTouch   = 860
	roomyWidth  = 730
)

// The least heights of the 出口 card, across the page and beside the others,
// with two routes; the page scrolls where there is no room for them.
const (
	exitsMinHeight = 340
	exitsAcross    = 360
)

// tallPage is the height of the page from which the traffic of the day, under
// the small cards, has room for its number in a line of its own.
const tallPage = 800

// cards lays the page out. What does not fit the window scrolls; what room
// is left goes to the exits and the traffic of the day.
func (p *Page) cards(c *ui.Context, st model.Status) {
	z := env.Sizes(c)
	// The routes are read, and their speeds eased, once per build for both
	// the map and the list.
	rs := p.routes(time.Now())
	up, down := p.e.API.TrafficHistory()

	sc := ui.Scroll(c.Key("cards")).Grow(1).Shrink(1).MinHeight(0)
	room := sc.Bounds()
	if room.W == 0 { // the first frame
		room.W, _ = c.Size()
		c.Invalidate()
	}
	wide := room.W >= wideDesktop
	if p.e.Touch {
		wide = room.W >= wideTouch
	}
	exits := func() ui.Element { return p.exitsCard(c, st, rs) }

	sc.Children(func() {
		page := ui.Column(c).MinHeight(room.H).Padding(0, z.PagePad, z.PagePad, z.PagePad).Gap(z.CardGap)
		page.Children(func() {
			p.coreBanners(c, st)
			p.notifyCard(c, st)
			p.restoreOrder()
			specs := []cardSpec{
				{id: cardConnection, title: i18n.T("连接状态"), span: 2, build: func() ui.Element { return p.heroCard(c, st, rs) }},
				{id: cardDown, title: i18n.T("下载"), span: 1, build: func() ui.Element { return p.speedCard(c, st, false, down) }},
				{id: cardUp, title: i18n.T("上传"), span: 1, build: func() ui.Element { return p.speedCard(c, st, true, up) }},
				{id: cardMode, title: i18n.T("模式"), span: 2, build: func() ui.Element { return p.modeCard(c, st) }},
			}
			switch {
			case p.e.Mobile && env.Material(): // no 抓包 there
				specs = append(specs, cardSpec{id: cardSniffer, title: i18n.T("嗅探"), span: 1, build: func() ui.Element { return p.snifferCard(c) }})
			case p.e.Mobile:
				specs = append(specs,
					cardSpec{id: cardSniffer, title: i18n.T("嗅探"), span: 1, build: func() ui.Element { return p.snifferCard(c) }},
					cardSpec{id: cardCapture, title: i18n.T("抓包"), span: 1, build: func() ui.Element { return p.captureCard(c) }},
				)
			default:
				specs = append(specs,
					cardSpec{id: cardProxy, title: i18n.T("系统代理"), span: 1, build: func() ui.Element { return p.proxyCard(c, st) }},
					cardSpec{id: cardTUN, title: i18n.T("TUN 模式"), span: 1, build: func() ui.Element { return p.tunCard(c, st) }},
				)
			}
			specs = append(specs,
				cardSpec{id: cardExits, title: i18n.T("出口"), span: 2, build: exits},
				cardSpec{id: cardSub, title: i18n.T("订阅"), span: 1, build: func() ui.Element { return p.subscriptionCard(c) }},
				cardSpec{id: cardConns, title: i18n.T("连接"), span: 1, build: func() ui.Element { return p.connectionsCard(c) }},
				cardSpec{id: cardMemory, title: i18n.T("内存"), span: 1, build: func() ui.Element { return p.memoryCard(c, st) }},
				cardSpec{id: cardNodes, title: i18n.T("节点|概览"), span: 1, build: func() ui.Element { return p.nodesCard(c) }},
				cardSpec{id: cardToday, title: i18n.T("今天的流量"), span: 2, build: func() ui.Element { return p.trafficCard(c, wide && room.H < tallPage) }},
			)
			base := defaultOrderDesktop
			if !wide {
				base = defaultOrderNarrowDesktop
			}
			p.baseOrder = base
			p.syncOrderTransition(c, wide)
			order := base
			if len(p.order) > 0 {
				order = effectiveOrder(p.order, base)
			}
			ordered := orderCards(specs, order)
			if env.TextScale(c) >= 1.5 { // enlarged text: no small cards side by side
				visible := p.cardIDs(ordered)
				for _, sp := range ordered {
					var adj func(ui.Element)
					if sp.id == cardExits {
						adj = func(el ui.Element) { el.MinHeight(exitsAcross) }
					}
					p.cardSlot(c, sp, visible, false, adj)
				}
				return
			}
			if wide {
				p.layoutWide(c, ordered, room.H)
				return
			}
			p.layoutNarrow(c, ordered, room.W)
		})
	})
}

// columns is how many equal columns the cards are laid out in.
const columns = 4

// tools are the header's: 全部测速, 更新订阅 and, under ⋯, 重启内核 and 复制终端代理命令.
func (p *Page) tools(c *ui.Context, st model.Status) env.Tools {
	p.mu.Lock()
	updatingSub, updatingSubID, restarting := p.updatingSub, p.updatingSubID, p.restarting
	p.mu.Unlock()
	running := st.Core == model.CoreRunning
	cur := p.currentSub()
	subBusy := updatingSub || st.SubsUpdatingTotal > 0 || (cur != nil && (cur.Updating || updatingSubID == cur.ID))
	t := env.Tools{Buttons: []env.Btn{p.testAllButton(running)}}
	if cur == nil || p.e.CanUpdate(*cur) {
		t.Buttons = append(t.Buttons, env.Btn{Icon: "refresh", Label: i18n.T("更新订阅"), Busy: subBusy, Disabled: subBusy, OnClick: func() {
			if cur != nil {
				p.updateSub(*cur)
			} else {
				p.updateAllSubs()
			}
		}})
	}
	if p.e.Mobile && env.Material() {
		// Android starts and stops the core with the VPN switch only; ⋯ keeps
		// layout reset available on Android tablets.
		t.More = func(m *ui.Menu) {
			if env.Item(m, i18n.T("恢复默认排列")).Disabled(!p.hasCustomOrder(false)).Chosen() {
				p.resetOrder()
			}
		}
		return t
	}
	t.More = func(m *ui.Menu) {
		if env.Item(m, i18n.T("重启内核")).Disabled(!running || restarting).Chosen() {
			p.restartCore()
		}
		if !p.e.Mobile && env.Item(m, i18n.T("复制终端代理命令")).Chosen() { // no terminal there
			goos := runtime.GOOS
			if p.e.Mac {
				goos = "darwin"
			}
			c.WriteClipboard(ProxyCommand(st.MixedPort, goos))
			p.e.Toast(i18n.T("已复制"), false)
		}
		m.Separator()
		if env.Item(m, i18n.T("恢复默认排列")).Disabled(!p.hasCustomOrder(false)).Chosen() {
			p.resetOrder()
		}
	}
	return t
}

// testAllButton tests all nodes, and stops the tests under way, wherever they
// were started.
func (p *Page) testAllButton(running bool) env.Btn {
	p.mu.Lock()
	testing := p.testingAll
	p.mu.Unlock()
	px := p.e.API.Proxies()
	if !testing && px.TestTotal == 0 {
		return env.Btn{Icon: "bolt", Label: i18n.T("全部测速"), Disabled: !running, OnClick: p.testAllDelays}
	}
	b := env.Btn{Icon: "bolt", Busy: true, Label: i18n.T("停止"), OnClick: p.cancelTests}
	if px.TestTotal > 0 {
		b.Label = i18n.Tf("停止 %d/%d", px.TestDone, px.TestTotal)
	}
	return b
}

// currentSub returns a copy of the active subscription, or nil if none is selected.
func (p *Page) currentSub() *model.Subscription {
	for _, s := range p.e.API.Subscriptions() {
		if s.Current {
			cp := s
			return &cp
		}
	}
	return nil
}

// testAllDelays tests all nodes and, where no node shows, as on this page,
// notifies how many answered, unless the test was stopped.
func (p *Page) testAllDelays() {
	p.mu.Lock()
	if p.testingAll {
		p.mu.Unlock()
		return
	}
	p.testingAll = true
	p.mu.Unlock()
	p.e.Try(i18n.T("测速没有完成"), func() error {
		err := p.e.API.TestAllDelays()
		p.mu.Lock()
		p.testingAll = false
		p.mu.Unlock()
		return err // none to tell where it was stopped, here or on another page
	}, func() {
		if ok, timeout := tally(p.e.API.Proxies()); ok+timeout > 0 && p.e.Unseen(env.Proxies) {
			p.e.Toast(i18n.Tf("%d 个可用，%d 个超时", ok, timeout), false)
		}
	})
}

// cancelTests ends the tests under way. The results that came stay.
func (p *Page) cancelTests() { p.e.Try(i18n.T("测速没有停止"), p.e.API.CancelDelayTests, nil) }

// tally counts the nodes that answered their last test, and those that did
// not.
func tally(px model.ProxySnapshot) (ok, timeout int) {
	groups := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, g := range px.Groups {
		groups[g.Name] = true
	}
	for name, n := range px.Proxies {
		switch {
		case groups[name]:
		case n.Delay > 0:
			ok++
		case n.Delay < 0:
			timeout++
		}
	}
	return ok, timeout
}

func (p *Page) updateSub(s model.Subscription) {
	p.mu.Lock()
	if p.updatingSubID == s.ID {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	ok := i18n.Tf("已更新「%s」", s.Name)
	if s.Source == "file" {
		ok = i18n.Tf("已重新读取「%s」", s.Name)
	}
	p.e.WithKey(env.KeyWork{Name: "update:" + s.ID, Do: func() error { return p.e.API.UpdateSubscription(s.ID) }, Done: func(err error) {
		if !errors.Is(err, app.ErrInvalidConfig) { // which is told elsewhere
			p.e.Ended(i18n.Tf("「%s」没有更新", s.Name), p.e.SayElsewhere(ok, env.Subs))(err)
		}
	}, Busy: func(on bool) {
		p.mu.Lock()
		if on {
			p.updatingSubID = s.ID
		} else if p.updatingSubID == s.ID {
			p.updatingSubID = ""
		}
		p.mu.Unlock()
	}})
}

func (p *Page) updateAllSubs() {
	p.mu.Lock()
	if p.updatingSub {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.e.WithKey(env.KeyWork{Name: "update-all", Do: p.e.API.UpdateAllSubscriptions, Done: p.e.Ended(i18n.T("有订阅没有更新"), p.e.SayElsewhere(i18n.T("订阅已更新"), env.Subs)), Busy: func(on bool) {
		p.mu.Lock()
		p.updatingSub = on
		p.mu.Unlock()
	}})
}

func (p *Page) restartCore() {
	p.mu.Lock()
	if p.restarting {
		p.mu.Unlock()
		return
	}
	p.restarting = true
	p.mu.Unlock()
	p.e.Try(i18n.T("内核没有重启"), func() error {
		err := p.e.RestartCore()
		p.mu.Lock()
		p.restarting = false
		p.mu.Unlock()
		return err
	}, func() { p.e.Toast(i18n.T("内核已重启"), false) })
}

// coreBanners are the banners about what needs the user: TUN that is off until
// its helper is installed anew, and the config sync (docs/config-sync.md): a
// refused change, conflict copies, or sealed links waiting for the passphrase,
// with the details in 设置 › 同步. What is wrong with the core the connection
// card says.
func (p *Page) coreBanners(c *ui.Context, _ model.Status) {
	place := env.BannerPlace{Gap: env.Sizes(c).CardGap}
	env.BannerSlot(c.Key("tun-banner"), p.e.TUNMissing(), place, "warn", i18n.T("TUN 模式没有开启：Lanflow 或内核更换版本后，要重新安装权限组件。"), func() {
		env.PermissionButton(c, p.e.TUNNote("", p.failed))
	})
	cs := p.e.API.ConfigSyncStatus()
	msg, kind := "", "warn"
	switch {
	case cs.Paused && cs.NewKeyBackups > 0: // which nothing else here says
		msg = cs.Error
	case cs.Paused: // for the key: 订阅 says that, and 设置 › 同步
	case cs.Denied:
		msg = cs.Error
	case cs.WriteFailed:
		msg, kind = cs.Error, "error"
	case cs.Error != "":
		msg, kind = i18n.Tf("同步文件的修改没有加载，配置保持不变：%s", cs.Error), "error"
	case cs.Pending != nil && cs.Pending.Reason == model.SyncUnverifiedLocked:
		msg = i18n.T("同步文件有待确认的改动，输入同步口令后可验证")
	case cs.Pending != nil:
		msg = i18n.T("同步文件有待确认的改动")
	case len(cs.Conflicts) > 0:
		msg = i18n.Tf("同步文件有冲突副本（%s），请选择保留哪一个。", strings.Join(cs.Conflicts, i18n.T("、")))
	case cs.Locked:
		msg, kind = i18n.T("输入同步口令以解锁订阅链接。"), "info"
	}
	env.BannerSlot(c.Key("sync-banner"), msg != "", place, kind, msg, func() {
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("查看"), OnClick: func() { p.e.Navigate(env.Settings, "sync") }})
	})
}

// setMode switches the mode, showing it at once (pendingMode) while the
// service applies it.
func (p *Page) setMode(m model.Mode) {
	p.mu.Lock()
	p.pendingMode = &m
	p.mu.Unlock()
	p.e.Try(i18n.T("模式切换没有完成"), func() error {
		err := p.e.API.SetMode(m)
		p.mu.Lock()
		p.pendingMode = nil
		p.mu.Unlock()
		return err
	}, nil)
}

var modes = []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect}

func modeIndex(m model.Mode) int {
	for i, x := range modes {
		if x == m {
			return i
		}
	}
	return 0
}

// coreButtons get a core where there is none.
func (p *Page) coreButtons(c *ui.Context) {
	env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("选择内核文件"), OnClick: func() { go p.pickCore() }})
	env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("下载内核"), OnClick: func() {
		p.e.Try(i18n.T("内核安装没有完成"), func() error { return p.e.API.DownloadCore("") }, p.e.SayElsewhere(i18n.T("Mihomo 内核已下载完成"), env.Overview))
	}})
}

// pickCore lets the user choose a core binary and saves it in settings.
func (p *Page) pickCore() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: i18n.T("选择 Mihomo 内核文件")})
	if err != nil || len(paths) == 0 {
		return
	}
	// Only the two options are saved (app.EditSettings): the dialog stays
	// open as long as the user likes while other settings change.
	p.e.OnUI(func() { p.useCoreFile(paths[0]) })
}

// useCoreFile saves path as the core. That may restart one that runs, and is
// taken back where it does not start.
func (p *Page) useCoreFile(path string) {
	p.e.WithKey(env.KeyWork{Do: func() error {
		return app.EditSettings(p.e.API, func(s *model.Settings) {
			s.CorePath = path
			s.CoreVersion = "" // a hand-picked file is not one of the installed versions
		})
	}, Done: p.e.Ended(i18n.T("内核文件没有启用"), p.e.SayElsewhere(i18n.T("已选择内核文件"), env.Overview))})
}

// expiryText is the subscription's expiry label and colour: red once
// expired, orange within a week, muted otherwise.
func expiryText(expire, now time.Time, k *env.TokenSet) (string, ui.Color) {
	switch {
	case expire.Before(now):
		return i18n.T("已过期"), k.BadText
	case expire.Sub(now) < 7*24*time.Hour:
		return i18n.Tf("到期 %s", env.FmtDate(expire)), k.WarnText
	default:
		return i18n.Tf("到期 %s", env.FmtDate(expire)), k.Muted
	}
}

// ---- the speeds of the last minute ----

// chartSample describes a single hovered sample on the live speed chart.
type chartSample struct {
	Index  int
	AgoSec int
	Down   int64
	Up     int64
	X      float32 // normalized horizontal position in [0, 1]
}

// speedHoverSample maps a pointer X position px within a chart of width w to
// the nearest sample in down (and the corresponding sample in up, right-aligned).
func speedHoverSample(px, w float32, up, down []int64) (chartSample, bool) {
	n := len(down)
	if n < 2 || w <= 0 || px < 0 || px > w {
		return chartSample{}, false
	}
	idx := int(math.Round(float64(px/w) * float64(n-1)))
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	var u int64
	if m := len(up); m > 0 {
		if uiIdx := m - 1 - (n - 1 - idx); uiIdx >= 0 && uiIdx < m {
			u = up[uiIdx]
		}
	}
	return chartSample{
		Index:  idx,
		AgoSec: n - 1 - idx,
		Down:   down[idx],
		Up:     u,
		X:      float32(idx) / float32(n-1),
	}, true
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicTraffic, app.TopicMetrics, app.TopicProxies, app.TopicSubs, app.TopicConns, app.TopicExits, app.TopicProbe, app.TopicSettings, app.TopicCoreDownload, app.TopicStats, app.TopicPerms}
}
