package view

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

var trayModes = []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect}

func (p *trayPanel) controlsCard(c *ui.Context, st model.Status, set model.Settings, capSt model.CaptureStatus, pc, pp *bool, pm *model.Mode) {
	api := p.h.hostAPI()
	run := st.Core == model.CoreRunning
	busy := st.Core == model.CoreStarting || st.Core == model.CoreMissing
	// A start can be given up with a second click on the core's tile.
	_, coreSw, cancel := p.coreState(st, pc)
	coreTip := ""
	if cancel {
		coreTip = i18n.T("再点一次可取消")
	}
	coreDisabled := st.Core == model.CoreMissing || st.Core == model.CoreStarting && coreSw == env.SwitchTurningOn && !cancel

	proxyOn := run && st.SystemProxy
	proxySw := env.SwitchOf(proxyOn)
	if pp != nil {
		proxySw = turningTo(*pp)
	}
	tunOn := st.TUN
	tunSw := env.SwitchOf(tunOn)
	tunTurning := st.TUNChanging != ""
	if tunTurning {
		tunSw = turningTo(st.TUNChanging == "on")
	}
	mode := st.Mode
	if pm != nil {
		mode = *pm
	}
	p.mu.Lock()
	closingCapture := p.pendingCapture
	p.mu.Unlock()

	capShown := set.CaptureEnabled || capSt.Enabled || closingCapture

	tk := env.Tokens(c)
	p.card(c).Dividers(1, tk.Hair).Shrink(0).Children(func() {
		// Top row: 3 equal toggle tiles (内核 / 系统代理 / TUN 模式)
		ui.Row(c).Padding(8, 8).Gap(6).Shrink(0).Children(func() {
			coreNote := i18n.T("正在连接")
			if coreSw == env.SwitchTurningOff {
				coreNote = i18n.T("正在断开")
			}
			p.toggleTile(c, "core", "power", i18n.T("内核"), coreTip, coreNote, coreSw, coreDisabled, func() {
				switch coreSw {
				case env.SwitchTurningOn:
					if cancel {
						p.cancelStart()
					}
				case env.SwitchOn:
					p.coreCall(false, api.StopCore)
				default: // off, or on its way there: the last click counts
					p.coreCall(true, api.StartCore)
				}
			})

			// While a switch is on its way, a click does nothing: there is no
			// cancelling it (specs/ui-redesign §8.1). Its tooltip says so in
			// place of its own, and it is not dimmed: it may have the core
			// started first.
			note := turningNote(proxySw)
			p.toggleTile(c, "sysproxy", "net", i18n.T("系统代理"), cmp.Or(note, set.GlobalShortcut), note, proxySw, busy && pp == nil, func() {
				if pp != nil {
					return
				}
				next := !proxyOn
				p.mu.Lock()
				p.pendingProxy = &next
				p.mu.Unlock()
				p.runWithClear(func() error {
					return api.SetSystemProxy(next)
				}, func() {
					p.mu.Lock()
					p.pendingProxy = nil
					p.mu.Unlock()
				})
			})

			note = turningNote(tunSw)
			p.toggleTile(c, "tun", "tun", i18n.T("TUN 模式"), cmp.Or(note, i18n.T("接管系统全部流量")), note, tunSw, busy && !tunTurning, func() {
				if tunTurning {
					return
				}
				next := !tunOn
				if next && !api.TUNHelperInstalled() {
					p.openWindow(OpenTUN)
					return
				}
				p.runWithClear(func() error { return switchTUN(api, next) }, nil)
			})
		})

		// Optional capture row when HTTPS capture feature is enabled
		if capShown {
			k := kit{}
			ui.Row(c).Padding(6, 10).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				col := tk.Muted
				if capSt.Enabled {
					col = tk.WarnText
				}
				ui.Box(c).TextColor(col).Shrink(0).Children(func() { k.Icon(c, "capture", env.Sizes(c).IconInline) })
				env.Text(c, env.TextCaption, i18n.T("HTTPS 解密")).Grow(1).SingleLine()
				state := env.SwitchOf(capSt.Enabled)
				if closingCapture {
					state = env.SwitchTurningOff
					env.Text(c, env.TextCaption, i18n.T("正在关闭…")).TextColor(tk.Muted).Shrink(0)
				}
				sw := env.Switch(c.Key("tray-capture"), env.SwitchRow, state, i18n.T("HTTPS 解密"), func() {
					switch {
					case closingCapture: // it cannot be called off
					case capSt.Enabled:
						p.mu.Lock()
						p.pendingCapture = true
						p.mu.Unlock()
						p.runWithClear(func() error { return api.SetCapture(false) }, func() {
							p.mu.Lock()
							p.pendingCapture = false
							p.mu.Unlock()
						})
					default:
						p.openWindow(OpenCapture)
					}
				})
				if closingCapture {
					sw.Value(i18n.T("正在关闭…"))
				}
			})
		}

		// Bottom row: Mode segmented control
		ui.Box(c).Padding(8, 8).Shrink(0).Children(func() {
			modes := []string{i18n.T("规则"), i18n.T("全局"), i18n.T("直连")}
			env.Segment(c.Key("tray-mode"), modes, trayModeIndex(mode), func(i int) {
				target := trayModes[i]
				p.mu.Lock()
				p.pendingMode = &target
				p.mu.Unlock()
				p.runWithClear(func() error {
					return api.SetMode(target)
				}, func() {
					p.mu.Lock()
					p.pendingMode = nil
					p.mu.Unlock()
				})
			}).FillWidth().Label(i18n.T("模式"))
		})
	})
}

// coreState is what the header and the core's tile show: the core's state,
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
	p.runWithClear(job, p.askCore(goal))
}

// cancelStart calls the start off at once: the host's runJob may first wait
// for a deletion to be carried out (specs/ui-redesign §12).
func (p *trayPanel) cancelStart() {
	done, cancel := p.askCore(false), p.h.hostAPI().CancelStart
	go func() {
		err := cancel()
		done()
		if err != nil {
			p.h.failed(err.Error())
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

// toggleTile is a switch drawn as a tile. On its way (sw) it turns a spinner
// and reads note, which is also its tooltip where tip is empty.
func (p *trayPanel) toggleTile(c *ui.Context, key, icon, label, tip, note string, sw env.SwitchState, disabled bool, onClick func()) {
	tk, s := env.Tokens(c), env.Sizes(c)
	k := kit{}
	btn := ui.ButtonBase(c.Key("tile:"+key)).Column().Grow(1).Basis(0).Padding(8, 6).Gap(4).Radius(s.FieldRadius).
		AlignItems(ui.Center).Label(label).Role(ui.RoleSwitch).Disabled(disabled).Cursor(ui.CursorPointer)
	on, turning := sw == env.SwitchOn, sw == env.SwitchTurningOn || sw == env.SwitchTurningOff
	if turning {
		btn.Mixed().Value(note)
		if tip == "" {
			tip = note
		}
	} else {
		btn.Checked(on)
	}
	if tip != "" {
		btn.Tooltip(tip)
	}

	face, fg, labelCol, dotCol := tk.Track, tk.Muted, tk.Text, tk.Off
	if on {
		face, fg, labelCol, dotCol = tk.AccentSoft, tk.AccentText, tk.AccentText, tk.Accent
	}
	btn.Background(face)
	if tk.OutlineWidth > 0 {
		// Under increased contrast a switch that is on has a heavier edge
		// in the accent: the grounds alone are too alike.
		if on {
			btn.Border(2*tk.OutlineWidth, tk.AccentText)
		} else {
			btn.Border(tk.OutlineWidth, tk.Outline)
		}
	}
	if disabled {
		btn.Opacity(env.FadeDisabled)
	} else if btn.Hovered() {
		btn.Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(r, tk.Hover, s.FieldRadius) })
	}

	btn.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).TextColor(fg).Shrink(0).Children(func() { k.Icon(c, icon, s.IconInline) })
			if turning {
				env.Spinner(c, s.IconInline, note)
			} else {
				ui.Box(c).Size(6, 6).Radius(env.RadiusFull).Background(dotCol).Shrink(0)
			}
		})
		env.Text(c, env.TextCaption, label).TextColor(labelCol).SingleLine()
	})
	if btn.Clicked() {
		onClick()
	}
}

func (p *trayPanel) subscriptionCard(c *ui.Context, subs []model.Subscription) {
	api := p.h.hostAPI()
	tk := env.Tokens(c)
	k := kit{}
	curName := i18n.T("无")
	for _, s := range subs {
		if s.Current {
			curName = s.Name
			break
		}
	}

	p.card(c).Row().Padding(4, 10).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).TextColor(tk.Muted).Shrink(0).Children(func() { k.Icon(c, "subs", env.Sizes(c).IconInline) })
		env.Text(c, env.TextCaption, i18n.T("订阅")).TextColor(tk.Muted).Shrink(0)
		ui.Spacer(c)

		btn := env.Button(c.Key("tray-sub"), env.Btn{Kind: env.Plain, Label: curName, Chevron: len(subs) > 0, Disabled: len(subs) == 0}).
			Label(i18n.T("切换订阅")).Tooltip(curName).MinHeight(trayButtonH).Shrink(1).MinWidth(0)
		if len(subs) > 0 {
			env.Menu(c, btn, func(m *ui.Menu) {
				for _, sub := range subs {
					id := sub.ID
					if env.Item(m, sub.Name).Checked(sub.Current).Chosen() {
						p.h.runJob(func() error { return api.UseSubscription(id) }, "")
					}
				}
			}, env.MenuOptions{End: true})
		}
	})
}

func trayModeIndex(m model.Mode) int {
	for i, x := range trayModes {
		if x == m {
			return i
		}
	}
	return 0
}
