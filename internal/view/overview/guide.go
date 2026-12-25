// The guide for new users (docs/design.md §5.1): after the first import, two
// more steps in 概览's place have the user send their traffic through Lanflow
// and show where to choose a node. Its first step is the first-run screen
// (welcome.go); 设置 › 常规 shows all of them again.

package overview

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// guideStep is a step of the guide.
type guideStep uint8

const (
	guideOff     guideStep = iota
	guideImport            // import a subscription
	guideConnect           // the system proxy, on a phone or a tablet the VPN
	guideNode              // choose a node
)

// guideSteps is how many steps the guide has.
const guideSteps = int(guideNode)

// guide is where the user is in the guide; UI thread only.
type guide struct {
	step  guideStep // guideOff: 概览 shows
	asked bool      // opened from 设置, not by the first import
	held  bool      // the connection failed: 概览 shows until it works
	done  bool      // gone through or skipped since the window opened
}

// beginGuide goes on from the first import, unless the user knows the guide.
func (p *Page) beginGuide() {
	if !p.guide.done && !p.e.API.UIState().GuideDone {
		p.guide = guide{step: guideConnect}
		p.e.SaveUIState("guide", func(u *model.UIState) { u.GuideStarted = true })
	}
}

// resumeGuide goes on with a guide that the last window left unfinished.
func (p *Page) resumeGuide() {
	if u := p.e.API.UIState(); u.GuideStarted && !u.GuideDone {
		p.guide = guide{step: guideConnect}
	}
}

// openGuide shows the guide from its start.
func (p *Page) openGuide() {
	p.guide.step, p.guide.asked, p.guide.held = guideImport, true, false
	if p.e.Redraw != nil {
		p.e.Redraw() // a phone's top bar was drawn before
	}
}

// endGuide leaves the guide for 概览, for good.
func (p *Page) endGuide() {
	p.guide = guide{done: true}
	p.e.SaveUIState("guide", func(u *model.UIState) { u.GuideDone = true })
}

// guiding reports whether a step of the guide shows in place of 概览. While
// the connection does not work, the connection card has the reason and what to
// do about it; the guide goes on from the same step once the core runs, not
// while it only tries to.
func (p *Page) guiding(st model.Status) bool {
	g := &p.guide
	if g.step == guideOff {
		return false
	}
	vpn, state := p.vpn(st)
	switch s := env.ConnStateOf(st, p.e.Mobile); {
	case s == env.ConnError, state == perm.Denied && !vpn.Waiting, vpn.Restricted:
		g.held = !g.asked
	case s == env.ConnOn, s == env.ConnIdle:
		g.held = false
	}
	return !g.held
}

// takenOver reports whether a screen of its own, the first-run one or a step
// of the guide, shows in place of 概览.
func (p *Page) takenOver(st model.Status) bool { return p.welcoming(st) || p.guiding(st) }

// guideView draws the step of the guide the user is at.
func (p *Page) guideView(c *ui.Context, st model.Status) {
	step := p.guide.step
	next := env.Btn{Kind: env.Primary, Label: i18n.T("下一步"), OnClick: func() { p.guide.step++ }}
	leave := env.Btn{Kind: env.Plain, Label: i18n.T("跳过|引导"), OnClick: p.endGuide}
	var title, text string
	var state func()
	switch step {
	case guideImport:
		title, text = i18n.T("导入订阅"), i18n.T("先复制机场提供的订阅链接")
	case guideConnect:
		title, text = i18n.T("打开系统代理"), i18n.T("打开后，浏览器等应用才会走代理")
		if p.e.Mobile {
			title, text = i18n.T("连接 VPN"), i18n.T("系统询问时点「允许」")
			if env.Material() {
				text = i18n.T("系统询问时点「确定」")
			}
		}
		next = p.connectButton(st, next)
		state = func() { p.guideState(c, st) }
	case guideNode:
		title, text = i18n.T("选择节点"), i18n.T("在「代理」里点一下就换，延迟越低越快")
		down := p.checkNode(st) == nodeDown
		if down {
			text = i18n.T("当前节点没有响应，请换一个")
		}
		next = env.Btn{Kind: env.Primary, Label: i18n.T("选择节点"), OnClick: func() {
			p.endGuide()
			p.e.Navigate(env.Proxies, p.mainGroup(st))
			if down { // the latencies tell which ones work
				p.testGroup(p.mainGroup(st))
			}
		}}
		leave.Label = i18n.T("完成")
	}
	p.stepScreen(c, "guide", func(wide float32) {
		p.stepHead(c, step, title, wide)
		stepText(c, text).TextColor(env.Tokens(c).Muted)
		if state != nil {
			state()
		}
		p.stepButtons(c, func() {
			env.Button(c, next)
			env.Button(c, leave)
		})
	})
}

// connectButton is the button of guideConnect: it connects, and is next once
// that is done. Where the connection failed, which 概览 tells, it is next too.
func (p *Page) connectButton(st model.Status, next env.Btn) env.Btn {
	b := env.Btn{Kind: env.Primary}
	state, sw := p.conn(st)
	vpn, _ := p.vpn(st)
	switch {
	case state == env.ConnOn && sw == env.SwitchOn, state == env.ConnError, vpn.Restricted:
		return next
	case vpn.Waiting && sw == env.SwitchTurningOn: // a click calls it off
		b.Label, b.Busy, b.OnClick = i18n.T("等待你允许 VPN|按钮"), true, p.tapConnect
	case state == env.ConnStarting || sw == env.SwitchTurningOff || p.turning["proxy"] != env.SwitchOff:
		b.Label, b.Busy, b.Disabled = i18n.T("正在连接…"), true, true
	case p.e.Mobile:
		b.Label, b.OnClick = i18n.T("连接 VPN"), p.tapConnect
	default: // starts the core too
		b.Label, b.OnClick = i18n.T("打开系统代理"), func() { p.setProxy(true) }
	}
	return b
}

// guideState is how the connection is, as the connection card says it.
func (p *Page) guideState(c *ui.Context, st model.Status) {
	state, _ := p.conn(st)
	health := p.checkNode(st)
	label, kind := connText(state, health)
	vpn, _ := p.vpn(st)
	switch {
	case vpn.Waiting && state == env.ConnStarting: // the button says what for
		label, kind = i18n.T("再点一次可取消"), "orange"
	case vpn.Missing || vpn.Restricted:
		label = vpn.Text
	case health == nodeTesting:
		label = i18n.T("已连接，正在检查节点…")
	}
	ui.Row(c).Gap(8).Margin(12, 0, 0, 0).AlignItems(ui.Center).Role(ui.RoleStatus).Children(func() {
		env.StatusDot(c, env.ToneOf(c, kind).Dot, state == env.ConnStarting)
		env.Text(c, env.TextBody, label).TextColor(env.Tokens(c).Nav).Shrink(1)
	})
}

// ---- what the first-run screen and the steps share ----

const (
	stepButtonsMin = 220 // the least width of the buttons, but on a phone
	stepTextMax    = 420 // the widest a line of text gets
	stepPad        = 24
	stepDot        = 6
	stepDotNow     = 18 // the width of the dot of the step shown
)

// stepScreen lays body out in the middle of the page, or scrolled where there
// is no room for it; wide is the width it has.
func (p *Page) stepScreen(c *ui.Context, key string, body func(wide float32)) {
	phone := env.PhoneUI && p.e.Phone
	var sc ui.Element
	if phone {
		sc = p.e.Scroll(c, env.Overview)
	} else {
		sc = ui.Scroll(c.Key(key))
	}
	sc.Grow(1).Shrink(1).MinHeight(0)
	room, wide := sc.Bounds().H, sc.Bounds().W-2*stepPad
	if room == 0 { // the first frame
		c.Invalidate()
	}
	if phone {
		room -= env.BarRoom(c)
	} else { // a tablet's page runs on under the home indicator
		_, _, bottom, _ := c.SafeArea()
		room -= bottom
	}
	sc.Children(func() {
		page := ui.Column(c).MinHeight(max(0, room)).Shrink(0).Center().Padding(stepPad)
		if sc.Bounds().H == 0 {
			page.Opacity(0) // its place is not known yet: it would show at the top and jump
		}
		page.Children(func() { body(wide) })
	})
	if env.FormOf(c) == env.FormDesktop {
		// There is no header to drag the window by.
		z := env.Sizes(c)
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Height(z.Control + z.PagePad).DragWindow()
	}
}

// stepHead is the animation of step, which step it is, and its title.
func (p *Page) stepHead(c *ui.Context, step guideStep, title string, wide float32) {
	if env.TextScale(c) < 1.5 { // enlarged text needs the room, and says the same
		p.guideScene(c, step, wide)
	}
	k := env.Tokens(c)
	ui.Row(c).Gap(6).Margin(20, 0, 0, 0).Role(ui.RoleImage).Label(i18n.Tf("第 %d 步，共 %d 步", int(step), guideSteps)).Children(func() {
		for i := range guideSteps {
			w, col := float32(stepDot), k.Off
			if i+1 == int(step) {
				w, col = stepDotNow, k.Accent
			}
			ui.Box(c).Size(w, stepDot).Radius(env.RadiusFull).Background(col)
		}
	})
	size, weight := env.TextStyle(c, env.TextTitle)
	env.Text(c, env.TextTitle, title).FontSize(env.FitText(c, size, weight, wide, strings.Fields(title)...)).TextAlign(ui.Center).
		Margin(16, 0, 0, 0).Role(ui.RoleHeading).Level(2)
}

// stepText is a line under the title.
func stepText(c *ui.Context, s string) ui.Element {
	return env.Text(c, env.TextBody, s).TextAlign(ui.Center).MaxWidth(stepTextMax).Margin(8, 0, 0, 0)
}

// stepButtons holds the buttons, one under the other.
func (p *Page) stepButtons(c *ui.Context, fn func()) {
	col := ui.Column(c).Gap(10).Margin(24, 0, 0, 0).MaxWidthPercent(100)
	if env.PhoneUI && p.e.Phone {
		col.FillWidth()
	} else {
		col.MinWidth(stepButtonsMin)
	}
	col.Children(fn)
}
