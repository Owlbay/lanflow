// Package overview is the 概览 page (specs/ui-redesign §9.2): cards with the
// connection (hero.go), the speeds, the mode, the switches, the subscription
// and the connections (tiles.go), the exit map with its routes (exitmap.go)
// and the traffic of the day (traffic.go).
package overview

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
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
	pendingCore   *bool // the phone's connect button while its action runs
	pendingMode   *model.Mode
	probing       bool
	testingAll    bool   // 全部测速 was started here and goes on
	testsStopped  bool   // and was stopped here
	updatingSub   bool   // header 更新订阅 (all) running
	updatingSubID string // subscription ID the header updates
	restarting    bool   // 重启内核 running

	link    connecting                 // hero.go
	turning map[string]env.SwitchState // the slow switches on their way, by switchTile.key; UI thread only

	stats      model.TrafficStats // today's, read again when statsStale or on another day
	statsStale *env.Stale
	statsDay   int
	exits      []model.ExitRoute // the last ones in use, for the colors of stats
	clock      func() time.Time  // time.Now but in tests

	flows     map[string]*flow // exit map animation state by route group
	land      landCache
	ground    ground       // the graticule and the land, drawn once per view (globe_ground.go)
	view      viewState    // projection glide
	dests     destState    // destination countries by route
	desc      mapDescCache // cached map accessibility description
	hits      []hitArc     // arcs of the last frame, for click testing
	hitOrigin [2]float32   // map box origin of the last frame
	downCurve curve        // the cards of the speeds
	upCurve   curve
	chartLine ui.Path // reused paths for speedChart
	chartArea ui.Path
	chartUp   ui.Path
}

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{e: e, flows: map[string]*flow{}, statsStale: env.Watch(e.API, app.TopicStats), clock: time.Now}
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
	phone := env.PhoneUI && p.e.Phone
	var tools func()
	if st.HasSubscriptions && !phone {
		tools = func() { env.HeaderTools(c, p.tools(c, st)) }
	}
	k.Header(c, i18n.T("概览"), "", tools)
	switch {
	case !st.HasSubscriptions:
		p.emptyState(c, st)
	case phone:
		p.phoneView(c, st)
	default:
		p.cards(c, st)
	}
}

// The width of the page, its margins included, from which the cards go in
// four columns with the exits on the left; a finger's sizes need more. Below,
// the exits go across. Below roomyWidth a column is too narrow for a card: the
// small ones go in pairs.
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
	hero := func() { p.heroCard(c, st, rs).Grow(1) }
	exits := func() ui.Element { return p.exitsCard(c, st, rs) }
	speeds := []func(){
		func() { p.speedCard(c, st, false, down) },
		func() { p.speedCard(c, st, true, up) },
	}
	mode := func() { p.modeCard(c, st) }
	switches := []func(){
		func() { p.proxyCard(c, st) },
		func() { p.tunCard(c, st) },
	}
	switch {
	case p.e.Mobile && env.Material(): // no 抓包 there
		switches = []func(){func() { p.snifferCard(c) }}
	case p.e.Mobile:
		switches = []func(){func() { p.snifferCard(c) }, func() { p.captureCard(c) }}
	}
	counts := []func(){
		func() { p.subscriptionCard(c) },
		func() { p.connectionsCard(c) },
	}

	sc.Children(func() {
		page := ui.Column(c).MinHeight(room.H).Padding(4, z.PagePad, z.PagePad, z.PagePad).Gap(z.CardGap)
		page.Children(func() {
			p.coreBanners(c, st)
			if env.TextScale(c) >= 1.5 { // enlarged text: no small cards side by side
				p.heroCard(c, st, rs)
				for _, card := range slices.Concat([]func(){mode}, switches, speeds, counts) {
					card()
				}
				exits().MinHeight(exitsAcross)
				p.trafficCard(c)
				return
			}
			modeSpan := columns - len(switches)
			if wide {
				row(c, []int{2, 1, 1}, slices.Concat([]func(){hero}, speeds)...)
				row(c, []int{modeSpan, 1, 1}, slices.Concat([]func(){mode}, switches)...)
				ui.Row(c).Gap(z.CardGap).Grow(1).AlignItems(ui.Stretch).Children(func() {
					exits().Grow(1).Basis(0).MinWidth(0).MinHeight(exitsMinHeight)
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(z.CardGap).Children(func() {
						row(c, []int{2, 2}, counts...)
						p.trafficCard(c).Grow(1)
					})
				})
				return
			}
			p.heroCard(c, st, rs)
			roomy := room.W >= roomyWidth
			if roomy {
				row(c, []int{modeSpan, 1, 1}, slices.Concat([]func(){mode}, switches)...)
			} else {
				ui.Row(c).Gap(z.CardGap).AlignItems(ui.Stretch).Children(func() {
					ui.Column(c).Grow(3).Basis(0).MinWidth(0).Children(mode)
					for _, s := range switches {
						ui.Column(c).Grow(2).Basis(0).MinWidth(0).Children(s)
					}
				})
			}
			exits().Grow(1).MinHeight(exitsAcross)
			if roomy {
				row(c, []int{1, 1, 1, 1}, slices.Concat(speeds, counts)...)
			} else {
				row(c, []int{2, 2}, speeds...)
				row(c, []int{2, 2}, counts...)
			}
			p.trafficCard(c)
		})
	})
}

// columns is how many equal columns the cards are laid out in.
const columns = 4

// row lays cards out side by side, each spanning so many of the columns.
func row(c *ui.Context, spans []int, cards ...func()) {
	ui.Grid(c).Columns(columns).Gap(env.Sizes(c).CardGap).Children(func() {
		for i, card := range cards {
			ui.Column(c).ColumnSpan(spans[i]).MinWidth(0).Children(card)
		}
	})
}

// tools are the header's: 全部测速, 更新订阅 and, under ⋯, 重启内核 and 复制终端代理命令.
func (p *Page) tools(c *ui.Context, st model.Status) env.Tools {
	p.mu.Lock()
	updatingSub, updatingSubID, restarting := p.updatingSub, p.updatingSubID, p.restarting
	p.mu.Unlock()
	running := st.Core == model.CoreRunning
	cur := p.currentSub()
	subBusy := updatingSub || st.SubsUpdatingTotal > 0 || (cur != nil && (cur.Updating || updatingSubID == cur.ID))
	t := env.Tools{Buttons: []env.Btn{
		p.testAllButton(running),
		{Icon: "refresh", Label: i18n.T("更新订阅"), Busy: subBusy, Disabled: subBusy, OnClick: func() {
			if cur != nil {
				p.updateSub(*cur)
			} else {
				p.updateAllSubs()
			}
		}},
	}}
	if p.e.Mobile && env.Material() {
		return t // Android starts and stops the core with the VPN switch only
	}
	t.More = func(m *ui.Menu) {
		if m.Item(i18n.T("重启内核")).Disabled(!running || restarting).Chosen() {
			p.restartCore()
		}
		if !p.e.Mobile && m.Item(i18n.T("复制终端代理命令")).Chosen() { // no terminal there
			goos := runtime.GOOS
			if p.e.Mac {
				goos = "darwin"
			}
			c.WriteClipboard(ProxyCommand(st.MixedPort, goos))
			p.e.Toast(i18n.T("已复制"), false)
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

// testAllDelays tests all nodes and, as this page shows no node, notifies how
// many answered.
func (p *Page) testAllDelays() {
	p.mu.Lock()
	if p.testingAll {
		p.mu.Unlock()
		return
	}
	p.testingAll, p.testsStopped = true, false
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.TestAllDelays()
		p.mu.Lock()
		p.testingAll = false
		stopped := p.testsStopped
		p.mu.Unlock()
		if err != nil || stopped {
			return err
		}
		if ok, timeout := tally(p.e.API.Proxies()); ok+timeout > 0 {
			p.e.Toast(i18n.Tf("%d 个可用，%d 个超时", ok, timeout), false)
		}
		return nil
	}, "")
}

// cancelTests ends the tests under way. The results that came stay.
func (p *Page) cancelTests() {
	p.mu.Lock()
	p.testsStopped = true
	p.mu.Unlock()
	p.e.Run(p.e.API.CancelDelayTests, "")
}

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
	p.updatingSubID = s.ID
	p.mu.Unlock()
	ok := i18n.Tf("已更新「%s」", s.Name)
	if s.Source == "file" {
		ok = i18n.Tf("已重新读取「%s」", s.Name)
	}
	p.e.Run(func() error {
		err := p.e.API.UpdateSubscription(s.ID)
		p.mu.Lock()
		if p.updatingSubID == s.ID {
			p.updatingSubID = ""
		}
		p.mu.Unlock()
		switch {
		case err == nil:
			p.e.Toast(ok, false)
		case errors.Is(err, app.ErrInvalidConfig):
			return nil
		}
		return err
	}, "")
}

func (p *Page) updateAllSubs() {
	p.mu.Lock()
	if p.updatingSub {
		p.mu.Unlock()
		return
	}
	p.updatingSub = true
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.UpdateAllSubscriptions()
		p.mu.Lock()
		p.updatingSub = false
		p.mu.Unlock()
		return err
	}, i18n.T("订阅已更新"))
}

func (p *Page) restartCore() {
	p.mu.Lock()
	if p.restarting {
		p.mu.Unlock()
		return
	}
	p.restarting = true
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.RestartCore()
		p.mu.Lock()
		p.restarting = false
		p.mu.Unlock()
		return err
	}, i18n.T("内核已重启"))
}

// emptyState is the first-run guide (no subscriptions yet).
func (p *Page) emptyState(c *ui.Context, st model.Status) {
	k := p.e.Kit
	ui.Column(c).Grow(1).Center().Gap(20).Children(func() {
		k.Empty(c, "subs", i18n.T("还没有订阅"), "", func() {
			env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("导入订阅"), OnClick: func() { p.e.Navigate(env.Subs, "import-url") }})
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("从文件导入"), OnClick: func() { p.e.Navigate(env.Subs, "import-file") }})
		})
		if st.Core == model.CoreMissing {
			ui.Box(c).MaxWidth(520).Children(func() { p.missingBanner(c, st) })
		}
	})
}

// coreBanners is the banner about the config sync, when it needs the user
// (docs/config-sync.md): a refused change, conflict copies, or sealed links
// waiting for the passphrase. The details are in 设置 › 同步. What is wrong
// with the core the connection card says, and missingBanner on a phone.
func (p *Page) coreBanners(c *ui.Context, _ model.Status) {
	cs := p.e.API.ConfigSyncStatus()
	msg, kind := "", "warn"
	switch {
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
	default:
		return
	}
	p.e.Kit.Banner(c, kind, msg, func() {
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("查看"), OnClick: func() { p.e.Navigate(env.Settings, "sync") }})
	})
}

// setMode switches the mode, showing it at once (pendingMode) while the
// service applies it.
func (p *Page) setMode(m model.Mode) {
	p.mu.Lock()
	p.pendingMode = &m
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.SetMode(m)
		p.mu.Lock()
		p.pendingMode = nil
		p.mu.Unlock()
		return err
	}, "")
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

// setPending shows a switch as v until run is done with its job.
func (p *Page) setPending(field **bool, v bool) {
	p.mu.Lock()
	b := v
	*field = &b
	p.mu.Unlock()
}

// run runs job through Env.Run and clears the optimistic switch state
// once it is done.
func (p *Page) run(job func() error, ok string, field **bool) {
	p.e.Run(func() error {
		err := job()
		if field != nil {
			p.mu.Lock()
			*field = nil
			p.mu.Unlock()
		}
		return err
	}, ok)
}

// missingBanner tells that the core binary was not found.
func (p *Page) missingBanner(c *ui.Context, st model.Status) {
	dl := p.e.API.CoreDownload()
	if dl.Active {
		p.e.Kit.Banner(c, "info", env.CoreDownloadText(dl), func() {
			env.Spinner(c, env.Sizes(c).IconInline, i18n.T("正在下载内核"))
		})
		return
	}
	p.e.Kit.Banner(c, "error", missingReason(st, dl), func() { p.coreButtons(c) })
}

// coreButtons get a core where there is none.
func (p *Page) coreButtons(c *ui.Context) {
	env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("选择内核文件"), OnClick: func() { go p.pickCore() }})
	env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("下载内核"), OnClick: func() {
		p.e.Run(func() error { return p.e.API.DownloadCore("") }, i18n.T("Mihomo 内核已下载完成"))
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
	p.e.Run(func() error {
		return app.EditSettings(p.e.API, func(s *model.Settings) {
			s.CorePath = paths[0]
			s.CoreVersion = "" // a hand-picked file is not one of the installed versions
		})
	}, i18n.T("已选择内核文件"))
}

// expiryText is the subscription's expiry label and colour: red once
// expired, orange within a week, muted otherwise.
func expiryText(expire, now time.Time, t *ui.Theme) (string, ui.Color) {
	switch {
	case expire.Before(now):
		return i18n.T("已过期"), t.Danger
	case expire.Sub(now) < 7*24*time.Hour:
		return i18n.Tf("到期 %s", env.FmtDate(expire)), t.Warning
	default:
		return i18n.Tf("到期 %s", env.FmtDate(expire)), t.TextMuted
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

// speedChartBounds returns the max download/upload rates and the Y-axis scale
// denominators (sd for download, su for upload).
func speedChartBounds(up, down []int64) (maxD, maxU int64, sd, su float32) {
	maxD, maxU = 1, 1
	for _, v := range down {
		maxD = max(maxD, v)
	}
	for _, v := range up {
		maxU = max(maxU, v)
	}
	return maxD, maxU, float32(maxD) * 1.15, float32(maxU) * 1.6
}

// peakSpeedScale returns the Y-axis top speed (matching sd = maxD*1.15) in
// bytes/sec, or 0 when all download samples are zero.
func peakSpeedScale(down []int64) int64 {
	var rawMax int64
	for _, v := range down {
		rawMax = max(rawMax, v)
	}
	if rawMax <= 0 {
		return 0
	}
	return max(rawMax, int64(math.Round(float64(rawMax)*1.15)))
}

// formatPeakScale formats the speed chart's Y-axis top label (e.g. "4.6 MB/s").
func formatPeakScale(down []int64) string {
	return env.FmtSpeed(peakSpeedScale(down))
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

// formatHoverReadout formats a hovered speed chart sample for the inline readout.
func formatHoverReadout(s chartSample) string {
	when := i18n.T("现在")
	if s.AgoSec > 0 {
		when = i18n.Tf("%d 秒前", s.AgoSec)
	}
	return fmt.Sprintf("%s · ↓ %s · ↑ %s", when, env.FmtSpeed(s.Down), env.FmtSpeed(s.Up))
}

// speedChart draws the last 60 seconds: down as an area + line, up as a
// dashed line scaled to half the height, with a subtle peak Y-axis scale label
// and pointer hover crosshair + inline readout.
func (pg *Page) speedChart(c *ui.Context, up, down []int64, run bool) {
	t := c.Theme()
	box := ui.Box(c.Key("speed-chart")).Height(48).FillWidth().Label(i18n.T("实时速度"))
	px, _, over := box.PointerPosition()
	hovering := run && len(down) >= 2 && (box.Hovered() || over)
	var hovered chartSample
	var hasHover bool
	if hovering {
		if w := box.Bounds().W; w > 0 {
			hovered, hasHover = speedHoverSample(px, w, up, down)
		}
	}
	peakLabel := ""
	if run && len(down) >= 2 {
		peakLabel = formatPeakScale(down)
	}
	box.Draw(func(p *ui.Painter, full ui.Rect) {
		// The scale's label has a strip of its own over the plot, whose top
		// line is the speed it names.
		r := ui.Rect{X: full.X, Y: full.Y + 12, W: full.W, H: full.H - 12}
		p.Line(r.X, r.Y, r.X+r.W, r.Y, 1, t.Border)
		for _, f := range []float32{.25, .5, .75} {
			p.Line(r.X, r.Y+r.H*f, r.X+r.W, r.Y+r.H*f, 1, t.Border)
		}
		if !run || len(down) < 2 {
			return
		}
		_, _, sd, su := speedChartBounds(up, down)
		line := pg.chartLine.Reset()
		area := pg.chartArea.Reset()
		n := len(down)
		for i, v := range down {
			x := r.X + r.W*float32(i)/float32(n-1)
			y := r.Y + r.H - r.H*float32(v)/sd
			if i == 0 {
				line.MoveTo(x, y)
				area.MoveTo(x, r.Y+r.H).LineTo(x, y)
			} else {
				line.LineTo(x, y)
				area.LineTo(x, y)
			}
		}
		area.LineTo(r.X+r.W, r.Y+r.H).Close()
		p.FillPath(area, t.Accent.Alpha(0.12))
		p.StrokePath(line, 1.6, t.Accent)
		if len(up) >= 2 {
			ul := pg.chartUp.Reset()
			m := len(up)
			for i, v := range up {
				x := r.X + r.W*float32(i)/float32(m-1)
				y := r.Y + r.H - r.H*0.5*float32(v)/su
				if i == 0 {
					ul.MoveTo(x, y)
				} else {
					ul.LineTo(x, y)
				}
			}
			p.StrokePath(ul.Dash(0, 3, 3), 1.2, t.TextMuted)
		}
		if peakLabel != "" {
			p.Text(full.X, full.Y, peakLabel, 10, t.TextMuted)
		}
		if hovering {
			if s, ok := speedHoverSample(px, r.W, up, down); ok {
				hx := r.X + r.W*s.X
				p.Line(hx, r.Y, hx, r.Y+r.H, 1, t.TextMuted.Alpha(0.45))
				if len(up) >= 2 {
					hyU := r.Y + r.H - r.H*0.5*float32(s.Up)/su
					p.Fill(ui.Rect{X: hx - 2.5, Y: hyU - 2.5, W: 5, H: 5}, t.TextMuted, 2.5)
				}
				hyD := r.Y + r.H - r.H*float32(s.Down)/sd
				p.Fill(ui.Rect{X: hx - 4.5, Y: hyD - 4.5, W: 9, H: 9}, t.Surface, 4.5)
				p.Fill(ui.Rect{X: hx - 3, Y: hyD - 3, W: 6, H: 6}, t.Accent, 3)
			}
		}
	})
	ui.Row(c).Children(func() {
		if hasHover {
			env.Num(c, env.TextMini, formatHoverReadout(hovered)).SingleLine()
			return
		}
		env.Text(c, env.TextMini, i18n.T("60 秒前")).TextColor(t.TextMuted)
		ui.Spacer(c)
		env.Text(c, env.TextMini, i18n.T("现在")).TextColor(t.TextMuted)
	})
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicTraffic, app.TopicMetrics, app.TopicProxies, app.TopicSubs, app.TopicConns, app.TopicExits, app.TopicSettings, app.TopicCoreDownload, app.TopicStats}
}
