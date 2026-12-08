package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

var trayModes = []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect}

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

func trayModeIndex(m model.Mode) int {
	for i, x := range trayModes {
		if x == m {
			return i
		}
	}
	return 0
}
