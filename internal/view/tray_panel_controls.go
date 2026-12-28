package view

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

var trayModes = []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect}

// controlsCard is how the traffic goes: the system proxy and TUN, HTTPS
// decryption while it is on, and the mode.
func (p *trayPanel) controlsCard(c *ui.Context, st model.Status, set model.Settings, capSt model.CaptureStatus, conn env.ConnState, pp *bool, pm *model.Mode, closingCapture bool) {
	api := p.h.hostAPI()
	tk := env.Tokens(c)
	busy := conn == env.ConnStarting || st.Core == model.CoreMissing
	mode := st.Mode
	if pm != nil {
		mode = *pm
	}
	decrypting := capSt.Enabled || closingCapture
	hair := func() { ui.Box(c).Height(1).Background(tk.Hair).Shrink(0) }
	p.card(c.Key("controls")).Shrink(0).Children(func() {
		var note env.PermissionNote
		tun := !env.NoTUNHelper(p.work.e)
		ui.Row(c).Dividers(1, tk.Hair).AlignItems(ui.Stretch).Shrink(0).Children(func() {
			name := i18n.T("系统代理")
			if tun { // half as wide
				name = i18n.T("系统代理|面板")
			}
			p.proxyCell(c, name, st, set, busy, pp)
			if tun {
				note = p.tunCell(c, st, busy)
			}
		})
		if tun {
			p.tunBelow(c, st, note)
		}
		if decrypting {
			hair()
			p.captureRow(c, closingCapture)
		}
		hair()
		ui.Box(c).Padding(8).Shrink(0).Children(func() {
			modes := []string{i18n.T("规则"), i18n.T("全局"), i18n.T("直连")}
			seg := env.Segment(c.Key("tray-mode"), modes, trayModeIndex(mode), func(i int) {
				target := trayModes[i]
				p.mu.Lock()
				p.pendingMode = &target
				p.mu.Unlock()
				p.runWithClear(modeFailed(), func() error {
					return api.SetMode(target)
				}, i18n.Tf("已切换到%s模式", env.ModeName(target)), func() {
					p.mu.Lock()
					p.pendingMode = nil
					p.mu.Unlock()
				})
			}).FillWidth().Label(i18n.T("模式"))
			if p.captureFocus && !decrypting { // its row is gone, with the focus
				p.captureFocus = false
				env.FocusSegment(c, seg)
			}
		})
	})
}

// switchCell is a switch with its name, and note under it, as wide as the one
// beside it.
func switchCell(c *ui.Context, key, name, note string, dim bool, sw func(c *ui.Context) ui.Element) {
	tk := env.Tokens(c)
	ui.Row(c.Key(key)).Grow(1).Basis(0).MinWidth(0).MinHeight(44).Padding(4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		names := ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		if dim {
			names.Opacity(env.FadeDisabled)
		}
		names.Children(func() {
			env.Text(c, env.TextBodyStrong, name)
			if note != "" {
				env.Text(c, env.TextMini, note).TextColor(tk.WarnText)
			}
		})
		sw(c).Shrink(0)
	})
}

func (p *trayPanel) proxyCell(c *ui.Context, name string, st model.Status, set model.Settings, busy bool, pp *bool) {
	on := st.Core == model.CoreRunning && st.SystemProxy
	sw := env.SwitchOf(on)
	if pp != nil {
		sw = turningTo(*pp)
	}
	// While a switch is on its way, a click does nothing: there is no
	// cancelling it (specs/ui-redesign §8.1). Its tooltip says so in place of
	// its own, and it is not dimmed: it may have the core started first.
	note, dim := turningNote(sw), busy && pp == nil
	switchCell(c, "sysproxy", name, "", dim, func(c *ui.Context) ui.Element {
		el := env.Switch(c, env.SwitchRow, sw, i18n.T("系统代理"), func() {
			if pp != nil {
				return
			}
			next := !on
			p.mu.Lock()
			p.pendingProxy = &next
			p.mu.Unlock()
			p.runWithClear(systemProxyFailed(next), turnSystemProxy(p.h.hostAPI(), next, p.askWindow), systemProxyDone(next), func() {
				p.mu.Lock()
				p.pendingProxy = nil
				p.mu.Unlock()
			})
		}).Disabled(dim)
		if note != "" {
			el.Value(note)
		}
		if tip := cmp.Or(note, set.GlobalShortcut); tip != "" {
			el.Tooltip(tip)
		}
		return el
	})
}

// tunCell is the switch of TUN, on as 概览 has it: while the core is stopped
// what is set counts. Turning it on without a helper that fits opens the
// question about it, and another click closes that. It returns how the
// permission of the helper stands.
func (p *trayPanel) tunCell(c *ui.Context, st model.Status, busy bool) env.PermissionNote {
	on := st.TUN
	if st.Core != model.CoreRunning {
		on = st.TUNAvailable && p.h.hostAPI().Settings().TUN
	}
	way, turning := p.work.e.TUNTurning()
	if on || turning { // it was turned on elsewhere meanwhile
		p.tunAsk = nil
	}
	tap := func() {
		if p.tunAsk != nil {
			p.closeTUNAsk()
			return
		}
		p.work.turnTUN(!on)
	}
	n := p.work.e.TUNNote("", p.work.tunDone(true))
	held := turning && way == env.SwitchOff // its helper is being changed elsewhere
	under := ""
	if st.HelperReinstall && p.tunAsk == nil && !turning {
		under = i18n.T("需重装组件")
	}
	dim := busy && !turning && !n.Waiting
	switchCell(c, "tun", i18n.T("TUN 模式"), under, dim || held || n.Restricted, func(c *ui.Context) ui.Element {
		tip, said := i18n.T("接管系统全部流量"), "" // said is what el has for its description already
		var el ui.Element
		switch {
		case turning && !held && !n.Waiting:
			note := turningNote(way)
			el = env.Switch(c, env.SwitchRow, way, i18n.T("TUN 模式"), func() {}).Value(note)
			tip = cmp.Or(note, tip)
		default:
			el = env.PermissionSwitch(c, env.SwitchRow, on, i18n.T("TUN 模式"), n, tap).Disabled(dim || held || n.Restricted)
			tip = cmp.Or(n.Text, tip)
			if !n.Waiting {
				said = n.Text
			}
		}
		focus := p.focusTUN
		if focus {
			p.focusTUN = false
			el.Focus()
		}
		// Escape is the question's, not a tooltip's: none shows while it is
		// open, nor after it until the pointer and the focus have left.
		if p.tunQuiet = p.tunAsk != nil || focus || p.tunQuiet && (el.Hovered() || el.FocusVisible()); p.tunQuiet {
			if said == "" {
				el.Description(tip)
			}
			return el
		}
		return el.Tooltip(tip)
	})
	return n
}

// tunBelow is what there is to say of TUN's helper, under its switch: what it
// is before it is installed, or how the permission stands.
func (p *trayPanel) tunBelow(c *ui.Context, st model.Status, n env.PermissionNote) {
	ask := p.tunAsk
	said := n.Waiting || n.Restricted || n.Tone == env.PermissionBad || n.Missing && !st.HelperReinstall
	if ask == nil && !said {
		return
	}
	tk := env.Tokens(c)
	key := "tun-note"
	if ask != nil {
		key = "tun-ask"
	}
	ui.Column(c.Key(key)).Shrink(0).Transition(trayFadeIn(-4)).Children(func() {
		ui.Box(c).Height(1).Background(tk.Hair).Shrink(0)
		if ask == nil {
			ui.Row(c).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() { env.PermissionLine(c, n) })
				env.PermissionButton(c, n)
			})
			return
		}
		text := i18n.T("它随系统运行，为 TUN 模式创建虚拟网卡。需要管理员密码，Lanflow 更新后可能要再输一次。")
		if ask.reinstall {
			text = i18n.T("Lanflow 或内核更换版本后，要重装组件才能用 TUN 模式。需要管理员密码。")
		}
		if ask.built++; ask.built == 1 {
			c.Announce(text)
		}
		ui.Column(c).Padding(10, 12, 0, 12).Gap(10).Role(ui.RoleGroup).Label(i18n.T("TUN 模式")).Children(func() {
			env.Text(c, env.TextBody, text).LineHeight(trayBodyLine)
			buttons := ui.Row(c).PaddingBottom(12).Gap(8).Wrap().Justify(ui.End)
			if ask.built <= 2 { // the card may end below what shows; the rows shrink a frame later
				buttons.ScrollIntoView()
				c.Invalidate()
			}
			buttons.Children(func() {
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("取消"), OnClick: p.closeTUNAsk})
				env.Button(c, env.Btn{Kind: env.Primary, Label: ask.ok, OnClick: func() {
					p.closeTUNAsk()
					ask.onOK()
				}})
			})
		})
	})
}

// closeTUNAsk ends the question about TUN's helper: its switch, which opened
// it, has the focus again.
func (p *trayPanel) closeTUNAsk() {
	p.tunAsk, p.focusTUN = nil, true
	p.work.redraw()
}

// captureRow warns that HTTPS is being decrypted, and ends it.
func (p *trayPanel) captureRow(c *ui.Context, closing bool) {
	tk := env.Tokens(c)
	ui.Row(c.Key("capture")).MinHeight(40).Padding(4, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		s := env.Sizes(c)
		if env.TextScale(c) < trayLarge {
			ui.Row(c).Center().Size(22, 22).Radius(s.FieldRadius).Background(tk.WarnSoft).TextColor(tk.WarnText).Shrink(0).AccessHidden(true).
				Children(func() { ui.Icon(c, env.Icon("capture")).Size(s.IconInline, s.IconInline) })
		} else {
			ui.Box(c).TextColor(tk.Warn).Shrink(0).AccessHidden(true).
				Children(func() { kit{}.Icon(c, "capture", s.IconInline) })
		}
		env.Text(c, env.TextBodyStrong, i18n.T("HTTPS 解密")).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		state := env.SwitchOn
		if closing {
			state = env.SwitchTurningOff
			env.Text(c, env.TextCaption, i18n.T("正在关闭…")).TextColor(tk.Muted).Shrink(0)
		}
		sw := env.Switch(c.Key("tray-capture"), env.SwitchRow, state, i18n.T("HTTPS 解密"), func() {
			if closing { // it cannot be called off
				return
			}
			p.mu.Lock()
			p.pendingCapture = true
			p.mu.Unlock()
			p.runWithClear(captureOffFailed(), endCapture(p.h.hostAPI(), p.askWindow), i18n.T("已关闭解密"), func() {
				p.mu.Lock()
				p.pendingCapture = false
				p.mu.Unlock()
			})
		}).Shrink(0)
		if closing {
			sw.Value(i18n.T("正在关闭…"))
		}
		p.captureFocus = sw.Focused()
	})
}

// coreState is what the head and the switch of the core show: the core's state,
// or where the last click leads while pc, what it asked for, is not done.
// cancel is set when a click now calls off the start.
func (p *trayPanel) coreState(st model.Status, pc *bool) (conn env.ConnState, sw env.SwitchState, cancel bool) {
	conn = env.ConnStateOf(st, false)
	switch {
	case pc != nil && !*pc:
		if conn == env.ConnStarting { // called off
			conn = env.ConnOff
		}
		return conn, env.SwitchTurningOff, false
	case pc != nil && st.Core != model.CoreRunning:
		conn = env.ConnStarting // a start just asked for counts
	}
	if conn == env.ConnStarting {
		st.Core = model.CoreStarting
		return conn, env.SwitchTurningOn, env.CanCancelStart(st, p.h.hostAPI().CoreDownload())
	}
	return conn, env.SwitchOf(st.Core == model.CoreRunning), false
}

// coreCall runs job, StartCore or StopCore, and shows goal until every call
// under way is done.
func (p *trayPanel) coreCall(goal bool, job func() error) {
	failed, okMsg := stopFailed(), i18n.T("内核已停止")
	if goal {
		job, failed, okMsg = startsCore(p.h.hostAPI(), job), i18n.T("内核没有启动"), i18n.T("内核已启动")
	}
	p.runWithClear(failed, job, okMsg, p.askCore(goal))
}

// cancelStart calls the start off at once: the host's runJob may first wait
// for a deletion to be carried out (specs/ui-redesign §12).
func (p *trayPanel) cancelStart() {
	done, cancel := p.askCore(false), p.h.hostAPI().CancelStart
	go func() {
		err := cancel()
		done()
		if err != nil {
			p.h.failed(env.Failure(i18n.T("启动没有取消"), err))
		}
		if p.redraw != nil {
			p.redraw()
		}
	}()
}

// askCore notes a call that takes the core to goal; settled ends it.
func (p *trayPanel) askCore(goal bool) (settled func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pendingCore = &goal
	p.coreCalls++
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.coreCalls--; p.coreCalls == 0 {
			p.pendingCore = nil
		}
	}
}

// coreWanted reports whether the last click asked for a core that runs.
func (p *trayPanel) coreWanted() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pendingCore != nil && *p.pendingCore
}

func turningTo(on bool) env.SwitchState {
	if on {
		return env.SwitchTurningOn
	}
	return env.SwitchTurningOff
}

// turningNote says where the system proxy or TUN is on its way to.
func turningNote(sw env.SwitchState) string {
	switch sw {
	case env.SwitchTurningOn:
		return i18n.T("正在开启…")
	case env.SwitchTurningOff:
		return i18n.T("正在关闭…")
	}
	return ""
}

// subscriptionButton names the subscription in use, and changes it.
func (p *trayPanel) subscriptionButton(c *ui.Context, subs []model.Subscription, height *float32) {
	name := i18n.T("无")
	for _, s := range subs {
		if s.Current {
			name = s.Name
			break
		}
	}
	btn := env.Button(c.Key("tray-sub"), env.Btn{Kind: env.Plain, Icon: "subs", Label: name, Chevron: true, Cut: true}).
		Label(i18n.T("切换订阅")).Value(name).Tooltip(env.Shown(name)).Shrink(1).MinWidth(0).MaxWidth(170)
	env.Menu(c, btn, func(m *ui.Menu) {
		for _, sub := range subs {
			id, name := sub.ID, sub.Name
			if env.Item(m, sub.Name).Checked(sub.Current).Chosen() {
				p.h.runJob(switchFailed(), useSubscription(p.h.hostAPI(), id, p.askWindow), i18n.Tf("已切换到 %s", name))
			}
		}
	}, env.MenuOptions{Height: height})
}

func trayModeIndex(m model.Mode) int {
	for i, x := range trayModes {
		if x == m {
			return i
		}
	}
	return 0
}
