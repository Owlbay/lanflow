// The small cards of the page: the speeds, the mode, the switches beside the
// big one, the subscription, the connections, the memory and the nodes.

package overview

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/procmem"
	"lanflow/internal/view/env"
)

// tile is a small card, as high as those beside it.
func tile(c *ui.Context, key string) ui.Element {
	return env.Card(c.Key(key)).Grow(1).MinWidth(0)
}

// headFits reports whether a card's title fits in one line of a card so wide,
// beside its arrow.
func headFits(c *ui.Context, title string, arrow, card float32) bool {
	size, weight := env.TextStyle(c, env.TextCaption)
	w, _ := c.MeasureText(0, ui.Span{Text: title, Size: size, Weight: weight})
	return w+0.5+headGap+arrow <= card-2*env.Sizes(c).CardPad
}

// countHeight is the least height of the cards of the subscription, the
// connections, the memory and the nodes, whose upper and lower part have some
// room between them.
const countHeight = 116

// tileHead is a small card's title; link gives it the arrow of what opens a
// page. end, if not nil, draws what is at its other end.
func tileHead(c *ui.Context, title string, link bool, end func()) ui.Element {
	k := env.Tokens(c)
	return ui.Row(c).Gap(headGap).AlignItems(ui.Center).TextColor(k.Muted).Children(func() {
		env.OneLine(c, env.Text(c, env.TextCaption, title)).Shrink(1)
		if link {
			ui.Icon(c, env.Icon("chevron")).Size(linkSize, linkSize).Shrink(0)
		}
		if end != nil {
			ui.Spacer(c)
			end()
		}
	})
}

// figure is a card's key number, its unit after it.
func figure(c *ui.Context, l env.TextLevel, number, unit string) {
	ui.Row(c).Gap(4).GapY(0).Wrap().AlignItems(ui.Baseline).Children(func() {
		env.Num(c, l, number).SingleLine().Shrink(0)
		env.Num(c, env.TextCaption, unit).TextColor(env.Tokens(c).Muted).SingleLine().Shrink(0)
	})
}

// splitUnit splits "1020.0 KB/s" into its number and its unit. From 100 on
// the number goes without its decimal, which a small card has no room for.
func splitUnit(s string) (number, unit string) {
	number, unit, _ = strings.Cut(s, " ")
	if f, err := strconv.ParseFloat(number, 64); err == nil && f >= 100 {
		number = fmt.Sprintf("%.0f", f)
	}
	return number, unit
}

// ---- speeds ----

// arrowSize is the arrow of a speed's card, linkSize that of what opens a page,
// headGap what is between a card's title and either.
const (
	arrowSize = 14
	linkSize  = 10
	headGap   = 4
)

// curve is a speed's last minute, as drawn. UI thread only.
type curve struct {
	samples    []int64
	drawn      []float32 // the samples, smoothed: the way of the last minute, not every jolt
	run        bool
	off        time.Time // when the core stopped: the curve goes flat
	line, area ui.Path
}

// update takes the samples in; without a core those on show stay, to go flat.
func (v *curve) update(c *ui.Context, samples []int64, run bool) {
	if run {
		v.samples = samples
		switch len(samples) {
		case 0:
			// Show a baseline immediately after connecting instead of leaving the card blank.
			v.drawn = append(v.drawn[:0], 0, 0)
		case 1:
			s := float32(samples[0])
			v.drawn = append(v.drawn[:0], s, s)
		default:
			v.drawn = smooth(v.drawn[:0], samples)
		}
	} else if v.run {
		v.off = c.Now()
		if c.Instant() {
			v.off = time.Time{}
		}
	}
	v.run = run
}

// smooth appends to dst each sample's average with the two on either side,
// the nearer ones counting more.
func smooth(dst []float32, samples []int64) []float32 {
	weights := [...]float32{1, 2, 3, 2, 1}
	for i := range samples {
		var sum, of float32
		for j, w := range weights {
			if at := i + j - len(weights)/2; at >= 0 && at < len(samples) {
				sum += w * float32(samples[at])
				of += w
			}
		}
		dst = append(dst, sum/of)
	}
	return dst
}

// height is how much of its height the curve has in pt's frame.
func (v *curve) height(pt *ui.Painter) float32 {
	if v.run {
		return 1
	}
	d := pt.Now().Sub(v.off)
	if v.off.IsZero() || d >= env.MotionFlatten.Duration || pt.Preferences().ReduceMotion {
		return 0
	}
	pt.AnimationFrame()
	return 1 - ui.EaseOut(max(0, float32(d)/float32(env.MotionFlatten.Duration)))
}

// draw draws the curve over r down to its edges, with a dot on sample mark
// (-1 for none).
func (v *curve) draw(pt *ui.Painter, r ui.Rect, col, ground ui.Color, mark int) {
	n := len(v.drawn)
	if n < 2 {
		return
	}
	top := float32(1024) // what is next to nothing does not look like a peak
	for _, s := range v.drawn {
		top = max(top, s)
	}
	const width = 2
	h := v.height(pt)
	at := func(i int) (x, y float32) {
		return r.X + r.W*float32(i)/float32(n-1), r.Y + r.H - width/2 - (r.H-2*width)*h*v.drawn[i]/top
	}
	line, area := v.line.Reset(), v.area.Reset()
	x0, y0 := at(0)
	line.MoveTo(x0, y0)
	area.MoveTo(x0, r.Y+r.H).LineTo(x0, y0)
	for i := 1; i < n; i++ {
		x, y := at(i)
		mid := (x0 + x) / 2
		line.CubeTo(mid, y0, mid, y, x, y)
		area.CubeTo(mid, y0, mid, y, x, y)
		x0, y0 = x, y
	}
	area.LineTo(r.X+r.W, r.Y+r.H).Close()
	if h > 0 {
		pt.FillPath(area, col.Alpha(env.FadeArea))
	} else {
		col = col.Alpha(env.FadeIdle)
	}
	pt.StrokePath(line, width, col)
	if mark >= 0 && mark < n {
		x, y := at(mark)
		pt.Fill(circle(x, y, 5), ground, 5)
		pt.Fill(circle(x, y, 3.5), col, 3.5)
	}
}

// speedCard shows how fast traffic goes one way, how much it was since the
// core started, and the last minute. Pointing at the card, or a finger on it,
// reads the sample there instead.
func (p *Page) speedCard(c *ui.Context, st model.Status, up bool, samples []int64) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	run := st.Core == model.CoreRunning
	key, title, icon, col, v := "down", i18n.T("下载"), "down", k.Main, &p.downCurve
	now, total := st.Down, st.TotalDown
	if up {
		key, title, icon, col, v = "up", i18n.T("上传"), "up", k.Up, &p.upCurve
		now, total = st.Up, st.TotalUp
	}
	if !run {
		now = 0
	}
	v.update(c, samples, run)
	note := ""
	if run && total > 0 {
		note = i18n.Tf("本次 %s", env.FmtBytes(total))
	}
	cd := tile(c, key).Clip()
	mark := -1
	if x, _, over := cd.PointerPosition(); run && (over || cd.Pressed()) {
		if s, ok := speedHoverSample(x, cd.Bounds().W, nil, v.samples); ok {
			mark, now, note = s.Index, s.Down, i18n.T("现在")
			if s.AgoSec > 0 {
				note = i18n.Tf("%d 秒前", s.AgoSec)
			}
		}
	}
	cd.Children(func() {
		ui.Column(c).Padding(14, z.CardPad, 0, z.CardPad).Gap(2).Shrink(0).Children(func() {
			tileHead(c, title, false, func() {
				ui.Icon(c, env.Icon(icon)).Size(arrowSize, arrowSize).TextColor(col).Shrink(0)
			})
			number, unit := splitUnit(env.FmtSpeed(now))
			figure(c, env.TextNumberLarge, number, unit)
			// Its line stays when there is nothing to say.
			size, _ := env.TextStyle(c, env.TextCaption)
			ui.Row(c).MinHeight(size * 1.4).Children(func() {
				if note != "" {
					env.Num(c, env.TextCaption, note).TextColor(k.Muted).Shrink(1)
				}
			})
		})
		ui.Box(c).Grow(1).MinHeight(52).Margin(8, 0, 0, 0).Label(i18n.Tf("%s，最近 60 秒", title)).Draw(func(pt *ui.Painter, r ui.Rect) {
			v.draw(pt, r, col, k.Card, mark)
		})
	})
	return cd
}

// ---- mode and switches ----

// modePad is the room around the mode's control in its card.
const modePad = 14

func modeNames() []string { return []string{i18n.T("规则"), i18n.T("全局"), i18n.T("直连")} }

// modeCard switches the mode, also with the core stopped.
func (p *Page) modeCard(c *ui.Context, st model.Status) ui.Element {
	p.mu.Lock()
	pending := p.pendingMode
	p.mu.Unlock()
	mode := st.Mode
	if pending != nil {
		mode = *pending
	}
	card := tile(c, "mode").Justify(ui.Center)
	if env.PhoneUI && p.e.Phone {
		card.Padding(10)
	} else {
		card.Padding(modePad)
	}
	return card.Children(func() {
		env.Segment(c, modeNames(), modeIndex(mode), func(i int) { p.setMode(modes[i]) }).
			FillWidth().Label(i18n.T("模式"))
	})
}

// switchTile is a card with a switch that takes a while. state is where it is
// on its way to, SwitchOff for nowhere; label is its accessible name.
type switchTile struct {
	key, title, label, note string
	state                   env.SwitchState
	on, disabled            bool
	set                     func(on bool)
	// helper is note, where that is about TUN's helper.
	helper *env.PermissionNote
}

func (p *Page) switchCard(c *ui.Context, s switchTile) ui.Element {
	state := s.state
	turning := state != env.SwitchOff
	switch state {
	case env.SwitchTurningOn:
		s.note = i18n.T("正在开启…")
	case env.SwitchTurningOff:
		s.note = i18n.T("正在关闭…")
	default:
		state = env.SwitchOf(s.on)
	}
	return tile(c, s.key).Padding(10, 12, 10, 16).Justify(ui.Center).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(1).Grow(1).Basis(0).MinWidth(0).Children(func() {
				env.Text(c, env.TextBodyStrong, s.title)
				if s.helper != nil && s.note == s.helper.Text {
					env.PermissionLine(c, *s.helper)
				} else if s.note != "" {
					env.Text(c, env.TextCaption, s.note).TextColor(env.Tokens(c).Muted)
				}
			})
			if s.helper != nil && s.helper.Waiting {
				env.PermissionSwitch(c, env.SwitchRow, false, s.label, *s.helper, nil).Shrink(0)
				return
			}
			sw := env.Switch(c, env.SwitchRow, state, s.label, func() {
				if p.turning[s.key] == env.SwitchOff { // it cannot be called off
					s.set(!s.on)
				}
			}).Shrink(0).Disabled(s.disabled && !turning)
			if turning {
				sw.Value(s.note)
			}
		})
	})
}

// turn marks key's switch as on its way until the function returned runs, on
// the UI thread.
func (p *Page) turn(key string, on bool) (settle func()) {
	if p.turning == nil {
		p.turning = map[string]env.SwitchState{}
	}
	p.turning[key] = env.SwitchTurningOff
	if on {
		p.turning[key] = env.SwitchTurningOn
	}
	return func() { delete(p.turning, key) }
}

// switchWithKey has do turn the tile key on or off, which may need the keychain
// for the core to be reloaded.
func (p *Page) switchWithKey(key string, on bool, do func() error) {
	settle := func() {}
	p.e.WithKey(env.KeyWork{Name: "tile:" + key, Do: do, Busy: func(busy bool) {
		settle()
		if busy {
			settle = p.turn(key, on)
		}
	}, Done: p.failed})
}

// setProxy turns the system proxy on or off. On starts the core first.
func (p *Page) setProxy(on bool) {
	settle := p.turn("proxy", on)
	p.background(func() error { return p.e.SetSystemProxy(on) }, func(err error) {
		settle()
		p.failed(err)
	})
}

// busyCore reports whether the core is in no state to switch what it serves.
func busyCore(st model.Status) bool {
	return st.Core == model.CoreStarting || st.Core == model.CoreMissing
}

func (p *Page) proxyCard(c *ui.Context, st model.Status) ui.Element {
	return p.switchCard(c, switchTile{
		key: "proxy", title: i18n.T("系统代理"), label: i18n.T("系统代理开关"), note: i18n.Tf("端口 %d", st.MixedPort), state: p.turning["proxy"],
		on: st.Core == model.CoreRunning && st.SystemProxy, disabled: busyCore(st), set: p.setProxy,
	})
}

// tunCard is the switch of TUN, which guides through the installation of its
// helper.
func (p *Page) tunCard(c *ui.Context, st model.Status) ui.Element {
	note := p.e.TUNNote(i18n.T("接管全部流量"), p.failed)
	on := st.TUN
	if st.Core != model.CoreRunning { // it comes up with the core
		on = st.TUNAvailable && p.e.API.Settings().TUN
	}
	way, busy := p.e.TUNTurning()
	if note.Waiting {
		way = env.SwitchOff // the note says more
	}
	return p.switchCard(c, switchTile{
		key: "tun", title: i18n.T("TUN 模式"), label: i18n.T("TUN 模式开关"), note: note.Text, helper: &note, state: way,
		on: on, disabled: busy || busyCore(st) || note.Restricted, set: func(on bool) { env.SetTUN(p.e, on, p.failed) },
	})
}

func (p *Page) snifferCard(c *ui.Context) ui.Element {
	return p.switchCard(c, switchTile{
		key: "sniffer", title: i18n.T("嗅探"), label: i18n.T("嗅探"), note: i18n.T("读出域名"), state: p.turning["sniffer"],
		on: p.e.API.Settings().Sniffer.Enable, set: func(on bool) {
			p.switchWithKey("sniffer", on, func() error {
				return app.EditSettings(p.e.API, func(s *model.Settings) { s.Sniffer.Enable = on })
			})
		},
	})
}

// captureCard switches the decryption of 抓包. What it needs first, the
// explanation read, something to decrypt and a trusted root certificate, is
// set up on the page of that name, which a tap opens until then.
func (p *Page) captureCard(c *ui.Context) ui.Element {
	st := p.e.API.CaptureStatus()
	ready := p.e.API.Settings().CaptureEnabled && st.Settings.Acknowledged && st.CA == model.CATrusted && st.Domains+st.Apps > 0
	return p.switchCard(c, switchTile{
		key: "capture", title: i18n.T("抓包"), label: i18n.T("抓包"), note: i18n.T("解密 HTTPS"), state: p.turning["capture"],
		on: st.Enabled, set: func(on bool) {
			if on && !ready {
				p.e.Navigate(env.Capture, "")
				return
			}
			p.e.FlushUndo() // it starts or drops the records
			p.switchWithKey("capture", on, func() error { return p.e.API.SetCapture(on) })
		},
	})
}

// ---- subscription and connections ----

// From these shares of the traffic on, the bar warns, as in 订阅.
const (
	usageHigh = 0.80
	usageFull = 0.95
)

// subscriptionCard is the subscription in use. All of it opens 订阅.
func (p *Page) subscriptionCard(c *ui.Context) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	cur := p.currentSub()
	cd := env.Clickable(tile(c, "subscription"), i18n.T("当前订阅，打开订阅页")).MinHeight(countHeight).Padding(14, z.CardPad).Gap(8).Justify(ui.SpaceBetween)
	hoverCard(c, cd)
	cd.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			tileHead(c, i18n.T("订阅"), true, nil)
			if cur == nil {
				env.Text(c, env.TextBody, i18n.T("尚未选择订阅"))
				return
			}
			used := cur.Upload + cur.Download
			switch {
			case cur.Total > 0:
				figure(c, env.TextNumber, env.FmtGB(used), "/ "+strings.TrimSuffix(env.FmtGB(cur.Total), ".0")+" GB")
			case cur.Source == "file":
				env.Text(c, env.TextBody, i18n.T("本地文件"))
			case used > 0:
				number, unit := splitUnit(env.FmtBytes(used))
				figure(c, env.TextNumber, number, unit)
			}
		})
		if cur == nil {
			return
		}
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(6).GapY(2).Wrap().AlignItems(ui.Center).Children(func() {
				name := env.Text(c, env.TextBodyStrong, cur.Name).SingleLine().Shrink(1).MinWidth(0)
				if name.Truncated() {
					name.Tooltip(env.Shown(cur.Name))
				}
				if cur.LastError != "" {
					env.Tag(c, i18n.T("更新失败"), "orange").Tooltip(cur.LastError)
				}
				// Also beside 更新失败: an ended subscription is often why.
				if !cur.Expire.IsZero() && time.Until(cur.Expire) < 7*24*time.Hour {
					text, col := expiryText(cur.Expire, time.Now(), k)
					env.Num(c, env.TextCaption, text).TextColor(col)
				}
			})
			if cur.Total > 0 {
				frac := min(1, float64(cur.Upload+cur.Download)/float64(cur.Total))
				col := k.Main
				switch {
				case frac >= usageFull:
					col = k.Bad
				case frac >= usageHigh:
					col = k.Warn
				}
				env.Progress(c, frac, i18n.T("已用流量")).FillWidth().TextColor(col)
			}
		})
	})
	if cd.Clicked() && !p.clickSuppressed(c, cardSub) {
		p.e.Navigate(env.Subs, "")
	}
	return cd
}

// barHeight is that of the bars at the foot of the small cards.
const barHeight = 6

// hoverCard tints a card that opens a page while the pointer is on it.
func hoverCard(c *ui.Context, cd ui.Element) {
	k, z := env.Tokens(c), env.Sizes(c)
	cd.Draw(func(pt *ui.Painter, r ui.Rect) {
		if cd.Valid() && (cd.Hovered() || cd.Pressed()) {
			pt.Fill(r, k.Hover, z.CardRadius)
		}
	})
}

// share is a part of a shareBar.
type share struct {
	n   int
	col ui.Color
}

// shareBar is a bar at the foot of a small card, divided as the shares are.
// Even a small one can be seen; what is 0 takes no room.
func shareBar(c *ui.Context, shares ...share) {
	shares = slices.DeleteFunc(shares, func(s share) bool { return s.n <= 0 })
	total, most := 0, 0
	for i, s := range shares {
		total += s.n
		if s.n > shares[most].n {
			most = i
		}
	}
	ui.Box(c).Height(barHeight).Draw(func(pt *ui.Painter, r ui.Rect) {
		if total == 0 {
			return
		}
		const gap = 3
		room := r.W - gap*float32(len(shares)-1)
		width := func(i int) float32 { return max(r.H, room*float32(shares[i].n)/float32(total)) }
		rest := room // what the others leave to the largest
		for i := range shares {
			if i != most {
				rest -= width(i)
			}
		}
		x := r.X
		for i, s := range shares {
			w := width(i)
			if i == most {
				w = max(r.H, rest)
			}
			pt.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, s.col, r.H/2)
			x += w + gap
		}
	})
}

// connectionsCard counts the connections, and those through a node and
// direct. All of it opens 连接.
func (p *Page) connectionsCard(c *ui.Context) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	conns := p.e.API.Connections()
	proxied, direct := 0, 0
	for _, cn := range conns {
		if len(cn.Chains) == 0 {
			continue
		}
		switch key, _, _ := env.CanonicalRoute(cn.Chains[len(cn.Chains)-1]); {
		case key == "DIRECT":
			direct++
		case !slices.Contains(cn.Chains, "REJECT") && key != "REJECT":
			proxied++
		}
	}
	cd := env.Clickable(tile(c, "connections"), i18n.Tn(len(conns), "%d 个连接，打开连接页", len(conns))).MinHeight(countHeight).Padding(14, z.CardPad).Gap(8).Justify(ui.SpaceBetween)
	hoverCard(c, cd)
	cd.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			tileHead(c, i18n.T("连接"), true, nil)
			figure(c, env.TextNumber, env.FmtInt(int64(len(conns))), i18n.T("个|连接"))
		})
		if proxied+direct == 0 {
			return
		}
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(12).GapY(2).Wrap().Justify(ui.SpaceBetween).Children(func() {
				if proxied > 0 {
					legend(c, k.Main, i18n.Tf("走代理 %d", proxied), "")
				}
				if direct > 0 {
					legend(c, k.Direct, i18n.Tf("直连 %d", direct), "")
				}
			})
			shareBar(c, share{proxied, k.Main}, share{direct, k.Direct})
		})
	})
	if cd.Clicked() && !p.clickSuppressed(c, cardConns) {
		p.e.Navigate(env.Conns, "")
	}
	return cd
}

// ---- memory and nodes ----

// ownMemory is what the window's process takes, where the service runs in
// another one; read once a second.
func (p *Page) ownMemory(st model.Status) int64 {
	if st.AppPID == 0 || st.AppPID == os.Getpid() {
		return 0
	}
	if now := p.clock(); now.Sub(p.memoryAt).Abs() >= time.Second {
		p.memory, p.memoryAt = procmem.Self(), now
	}
	return p.memory
}

// wholeMB is b without decimals: two of them share a small card's line.
func wholeMB(b int64) string { return fmt.Sprintf("%.0f MB", float64(b)/(1<<20)) }

// memoryCard is the memory Lanflow takes, window and service together, and
// the core.
func (p *Page) memoryCard(c *ui.Context, st model.Status) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	own, core := st.AppMemory+p.ownMemory(st), st.Memory
	return tile(c, "memory").MinHeight(countHeight).Padding(14, z.CardPad).Gap(8).Justify(ui.SpaceBetween).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			tileHead(c, i18n.T("内存"), false, nil)
			number, unit := "—", ""
			if own+core > 0 {
				number, unit = splitUnit(env.FmtBytes(own + core))
			}
			figure(c, env.TextNumber, number, unit)
		})
		if own == 0 || core == 0 {
			return // one part is all of it
		}
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(12).GapY(2).Wrap().Justify(ui.SpaceBetween).Children(func() {
				legend(c, k.Main, i18n.T("应用|内存"), wholeMB(own))
				legend(c, k.Direct, i18n.T("内核"), wholeMB(core))
			})
			shareBar(c, share{int(own >> 10), k.Main}, share{int(core >> 10), k.Direct})
		})
	})
}

// builtinTypes are the types of the outbounds that are no nodes.
var builtinTypes = []string{"Direct", "Reject", "RejectDrop", "Compatible", "Pass", "Dns"}

// countNodes counts the nodes there are to choose, by their last test.
func countNodes(px model.ProxySnapshot) (ok, timeout, untested int) {
	seen := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, g := range px.Groups {
		seen[g.Name] = true
	}
	for _, g := range px.Groups {
		for _, name := range g.All {
			n := px.Proxies[name]
			if seen[name] || slices.Contains(builtinTypes, n.Type) {
				continue
			}
			seen[name] = true
			switch {
			case n.Delay > 0:
				ok++
			case n.Delay < 0:
				timeout++
			default:
				untested++
			}
		}
	}
	return ok, timeout, untested
}

// nodesCard counts the nodes, and how many of them answered their last test.
// All of it opens 代理.
func (p *Page) nodesCard(c *ui.Context) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	px := p.e.API.Proxies()
	ok, timeout, untested := countNodes(px)
	n := ok + timeout + untested
	label, number, unit := i18n.Tn(n, "%d 个节点，打开代理页", n), env.FmtInt(int64(n)), i18n.T("个|节点")
	if len(px.Groups) == 0 { // the core, which tells of them, has not run yet
		label, number, unit = i18n.T("节点，打开代理页"), "—", ""
	}
	cd := env.Clickable(tile(c, "nodes"), label).MinHeight(countHeight).Padding(14, z.CardPad).Gap(8).Justify(ui.SpaceBetween)
	hoverCard(c, cd)
	cd.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			tileHead(c, i18n.T("节点|概览"), true, nil)
			figure(c, env.TextNumber, number, unit)
		})
		if n == 0 {
			return
		}
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(12).GapY(2).Wrap().Children(func() {
				if ok > 0 {
					legend(c, k.Ok, i18n.Tf("可用 %d", ok), "")
				}
				if timeout > 0 {
					legend(c, k.Bad, i18n.Tf("超时 %d", timeout), "")
				}
				if untested > 0 {
					legend(c, k.Off, i18n.Tf("未测 %d", untested), "")
				}
			})
			shareBar(c, share{ok, k.Ok}, share{timeout, k.Bad}, share{untested, k.Off})
		})
	})
	if cd.Clicked() && !p.clickSuppressed(c, cardNodes) {
		p.e.Navigate(env.Proxies, "")
	}
	return cd
}

// legend is a dot in a color, what it stands for, as a node, and, if there is one, its
// value.
func legend(c *ui.Context, col ui.Color, label, value string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
		ui.Box(c).Size(6, 6).Shrink(0).Radius(env.RadiusFull).Background(col)
		env.NodeName(c, env.Num(c, env.TextCaption, label).TextColor(env.Tokens(c).Muted).SingleLine()).Shrink(1).MinWidth(0)
		if value != "" {
			env.Num(c, env.TextCaption, value).SingleLine().Shrink(0)
		}
	})
}
