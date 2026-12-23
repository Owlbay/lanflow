// Package overview is the 概览 page (docs/design.md §5.1): the switches,
// the exit map with its route list, the subscription and live-speed
// cards and the terminal proxy command.
package overview

import (
	"errors"
	"fmt"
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
	pendingCore   *bool // optimistic switch states while an action runs
	pendingProxy  *bool
	pendingMode   *model.Mode
	probing       bool
	testingAll    bool   // header 全部测速 running
	updatingSub   bool   // header 更新订阅 (all) running
	updatingSubID string // subscription ID currently updating inline/header
	restarting    bool   // header 重启内核 running
	side          float32 // the side column's share in percent, 0 = sideDefault (divider.go), remembered in the UI state

	flows     map[string]*flow // exit map animation state by route group
	land      landCache
	ground    ground     // the graticule and land dots, drawn once per view (globe_ground.go)
	view      viewState  // projection glide
	dests     destState    // destination countries by route
	desc      mapDescCache // cached map accessibility description
	hits      []hitArc     // arcs of the last frame, for click testing
	hitOrigin [2]float32 // map box origin of the last frame
	chartLine ui.Path    // reused paths for speedChart
	chartArea ui.Path
	chartUp   ui.Path
}

// New returns the page.
func New(e *env.Env) *Page { return &Page{e: e, flows: map[string]*flow{}} }

// ProxyCommand is the shell command that points a terminal at the proxy,
// for the usual shell of the system goos names (a runtime.GOOS value):
// PowerShell on Windows, bash/zsh on macOS and Linux. It is one of the
// variants the tray's submenu offers (env.ShellCommands).
func ProxyCommand(port int, goos string) string { return env.ShellCommandFor(port, goos).Cmd }

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	k := p.e.Kit
	st := p.e.API.Status()
	var tools func()
	if st.HasSubscriptions && !(env.PhoneUI && p.e.Phone) {
		tools = func() { p.headerTools(c, st) }
	}
	k.Header(c, i18n.T("概览"), "", tools)
	if !st.HasSubscriptions {
		p.emptyState(c, st)
		return
	}
	if env.PhoneUI && p.e.Phone {
		p.phoneView(c, st)
		return
	}
	// The whole page fits the window without scrolling (docs/design.md
	// §4): under the switches, the exit globe takes the left two thirds
	// and all the height; the routes, the subscription, the speed and the
	// terminal command stack on the right, the routes taking what the
	// others leave.
	// The routes are read, and their speeds eased, once per build for
	// both the map and the list.
	rs := p.routes(time.Now())
	p.e.PaneSize(env.SizeOverviewSide, &p.side)
	side := p.sideShare()
	ui.Column(c).Grow(1).Padding(0, 24, 20, 24).Gap(16).Clip().Children(func() {
		p.switches(c, st)
		// The divider between the map and the side column drags (or,
		// focused, takes the arrows) to give either more room: long node
		// names and merged groups in the route list, or a bigger globe.
		main := ui.Row(c.Key("main")).Grow(1).Shrink(1).MinHeight(0).AlignItems(ui.Stretch)
		total := main.Bounds().W
		main.Children(func() {
			p.exitCard(c, st, rs, 100-side)
			p.sideDivider(c, total)
			ui.Column(c).Grow(side).Basis(0).MinWidth(sideMinWidth).MinHeight(0).Gap(8).Children(func() {
				// In a short window (or when a banner opens under the
				// switches) the cards above scroll rather than pushing
				// the terminal proxy row past the clipped page bottom.
				cards := ui.Scroll(c.Key("side-cards")).Grow(1).Shrink(1).MinHeight(0)
				cardsH := cards.Bounds().H
				cards.Children(func() {
					col := ui.Column(c).Gap(8)
					if cardsH > 0 {
						col.MinHeight(cardsH)
					}
					col.Children(func() {
						p.routeCard(c, st, rs)
						p.subscriptionCard(c, st)
						p.speedCard(c, st)
					})
				})
				if !p.e.Mobile { // no terminal there
					p.terminalRow(c, st)
				}
			})
		})
	})
}

// headerTools draws high-frequency quick actions in the desktop overview header:
// 全部测速, 更新订阅 and 重启内核.
func (p *Page) headerTools(c *ui.Context, st model.Status) {
	k := p.e.Kit
	p.mu.Lock()
	testingAll, updatingSub, updatingSubID, restarting := p.testingAll, p.updatingSub, p.updatingSubID, p.restarting
	p.mu.Unlock()
	running := st.Core == model.CoreRunning
	cur := p.currentSub()
	subBusy := updatingSub || st.SubsUpdatingTotal > 0 || (cur != nil && (cur.Updating || updatingSubID == cur.ID))

	testBtn := ui.Button(c.Key("quick-test"), "").Label(i18n.T("全部测速")).Tooltip(i18n.T("测试全部节点延迟")).Disabled(!running || testingAll)
	testBtn.Children(func() {
		if testingAll {
			ui.Spinner(c).Size(12, 12)
		} else {
			k.Icon(c, "bolt", 13)
		}
		ui.Text(c, i18n.T("全部测速")).SingleLine()
	})
	if testBtn.Clicked() {
		p.testAllDelays()
	}

	subTip := i18n.T("更新全部订阅")
	if cur != nil {
		if cur.Source == "file" {
			subTip = i18n.T("更新（重新读取文件）")
		} else {
			subTip = i18n.Tf("更新「%s」", cur.Name)
		}
	}
	subBtn := ui.Button(c.Key("quick-sub"), "").Label(i18n.T("更新订阅")).Tooltip(subTip).Disabled(!st.HasSubscriptions || subBusy)
	subBtn.Children(func() {
		if subBusy {
			ui.Spinner(c).Size(12, 12)
		} else {
			k.Icon(c, "refresh", 13)
		}
		ui.Text(c, i18n.T("更新订阅")).SingleLine()
	})
	if subBtn.Clicked() {
		if cur != nil {
			p.updateSub(*cur)
		} else {
			p.updateAllSubs()
		}
	}

	if p.e.Mobile && env.Material() {
		return // Android starts and stops the core with the VPN switch only
	}
	restartBtn := ui.Button(c.Key("quick-restart"), "").Label(i18n.T("重启内核")).Tooltip(i18n.T("重启内核")).Disabled(!running || restarting)
	restartBtn.Children(func() {
		if restarting {
			ui.Spinner(c).Size(12, 12)
		} else {
			k.Icon(c, "power", 13)
		}
		ui.Text(c, i18n.T("重启内核")).SingleLine()
	})
	if restartBtn.Clicked() {
		p.restartCore()
	}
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

func (p *Page) testAllDelays() {
	p.mu.Lock()
	if p.testingAll {
		p.mu.Unlock()
		return
	}
	p.testingAll = true
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.TestAllDelays()
		p.mu.Lock()
		p.testingAll = false
		p.mu.Unlock()
		return err
	}, i18n.T("测速完成"))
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
		k.Empty(c, "subs", i18n.T("还没有订阅"), i18n.T("导入机场提供的订阅链接或 YAML 配置文件后即可开始使用。"), func() {
			url, file := ui.PrimaryButton(c, i18n.T("导入订阅")), ui.Button(c, i18n.T("从文件导入"))
			if p.e.Touch { // a finger's size
				url.MinHeight(env.TouchSize)
				file.MinHeight(env.TouchSize)
			}
			if url.Clicked() {
				p.e.Navigate(env.Subs, "import-url")
			}
			if file.Clicked() {
				p.e.Navigate(env.Subs, "import-file")
			}
		})
		if st.Core == model.CoreMissing {
			ui.Box(c).MaxWidth(520).Children(func() { p.missingBanner(c, st) })
		}
	})
}

// ---- switches ----

func (p *Page) switches(c *ui.Context, st model.Status) {
	t := c.Theme()
	k := p.e.Kit
	p.mu.Lock()
	pc, pp, pm := p.pendingCore, p.pendingProxy, p.pendingMode
	p.mu.Unlock()
	busy := st.Core == model.CoreStarting || st.Core == model.CoreMissing

	// Two columns of two rows (内核 / 系统代理 beside TUN / 模式): the
	// group stays 80 pt high, leaving the room to the exit map.
	k.Section(c, "", "", func() {
		ui.Row(c).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).Basis(0).Dividers(1, t.Border).Children(func() { p.coreRows(c, st, pc, pp, busy) })
			ui.Box(c).Width(1).Background(t.Border).Shrink(0)
			ui.Column(c).Grow(1).Basis(0).Dividers(1, t.Border).Children(func() { p.modeRows(c, st, pm, busy) })
		})
	})
}

// coreRows are the 内核 and 系统代理 rows of the switch group.
func (p *Page) coreRows(c *ui.Context, st model.Status, pc, pp *bool, busy bool) {
	t := c.Theme()
	k := p.e.Kit
	{
		// 内核
		coreOn := st.Core == model.CoreRunning || st.Core == model.CoreStarting
		if pc != nil {
			coreOn = *pc
		}
		label, action := i18n.T("内核"), i18n.T("内核开关")
		if p.e.Mobile { // the core runs in the system VPN: its switch is the VPN's
			label, action = "VPN", i18n.T("连接 VPN")
			if coreOn {
				action = i18n.T("断开 VPN")
			}
		}
		row(c, label, func() {
			switch st.Core {
			case model.CoreRunning:
				k.Dot(c, "green")
				ui.Text(c, i18n.T("运行中")).FontSize(13).SingleLine().Shrink(0)
				// The time first: a narrow window cuts the end off, and the
				// version also shows at the foot of the sidebar.
				meta := ""
				if !st.StartedAt.IsZero() {
					meta = strings.TrimSpace(i18n.Tf(" · 已运行 %s", env.FmtUptime(time.Since(st.StartedAt))))
				}
				if st.CoreVersion != "" {
					if meta != "" {
						meta += " "
					}
					meta += "· " + st.CoreVersion
				}
				ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Tooltip(strings.TrimPrefix(meta, "· "))
			case model.CoreStarting:
				ui.Spinner(c).Size(12, 12).Label(i18n.T("启动中"))
				ui.Text(c, i18n.T("启动中…")).FontSize(13)
			case model.CoreError:
				k.Dot(c, "red")
				ui.Text(c, i18n.T("内核异常")).FontSize(13).TextColor(t.Danger)
			case model.CoreMissing:
				k.Dot(c, "red")
				ui.Text(c, i18n.T("未找到内核")).FontSize(13).TextColor(t.Danger)
			default:
				k.Dot(c, "gray")
				ui.Text(c, i18n.T("未启动")).FontSize(13).TextColor(t.TextMuted)
			}
		}, func() {
			on := coreOn
			ui.Switch(c, &on).Label(action).Disabled(busy).OnChange(func() {
				p.setPending(&p.pendingCore, on)
				if on {
					p.run(func() error { return p.e.API.StartCore() }, i18n.T("内核已启动"), &p.pendingCore)
				} else {
					p.run(func() error { return p.e.API.StopCore() }, i18n.T("内核已停止"), &p.pendingCore)
				}
			})
		})
		p.coreBanners(c, st)
		if p.e.Mobile {
			return // no system proxy on iOS and Android
		}

		// 系统代理
		proxyOn := st.Core == model.CoreRunning && st.SystemProxy
		if pp != nil {
			proxyOn = *pp
		}
		port := st.MixedPort
		if port == 0 {
			port = 7890
		}
		row(c, i18n.T("系统代理"), func() {
			ui.Text(c, fmt.Sprintf("127.0.0.1:%d", port)).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
		}, func() {
			on := proxyOn
			if st.ShowProxyHint && !on {
				// First-run bubble after the first import + start (docs/design.md §8.1).
				tip := env.ClickableRow(c, i18n.T("打开以让系统流量走代理，点击关闭提示")).Gap(6).AlignItems(ui.Center).Padding(4, 10).Radius(8).Background(t.Accent).Shrink(1)
				tip.Children(func() {
					// Shrinks and cuts the text in a narrow column rather
					// than running over the 模式 row beside it.
					hint := i18n.T("打开以让系统流量走代理")
					ui.Text(c, hint).FontSize(12).TextColor(t.AccentText).SingleLine().Shrink(1).Tooltip(hint)
					ui.Box(c).TextColor(t.AccentText.Alpha(0.8)).Children(func() { k.Icon(c, "close", 11) })
				})
				if tip.Clicked() {
					p.e.Run(p.e.API.DismissProxyHint, "")
				}
				ui.Box(c).Width(0).Height(0).Margin(0, -3, 0, 0).Children(func() {
					ui.Box(c).Width(6).Height(6).Background(t.Accent).Rotate(45).Margin(0, 0, 0, -3)
				})
			}
			ui.Switch(c, &on).Label(i18n.T("系统代理开关")).Disabled(busy).OnChange(func() {
				p.setPending(&p.pendingProxy, on)
				msg := i18n.T("系统代理已关闭")
				if on {
					msg = i18n.T("系统代理已开启")
				}
				p.run(func() error { return p.e.API.SetSystemProxy(on) }, msg, &p.pendingProxy)
			})
		})
	}
}

// modeRows are the TUN 模式 and 模式 rows of the switch group.
func (p *Page) modeRows(c *ui.Context, st model.Status, pm *model.Mode, busy bool) {
	t := c.Theme()
	{
		// TUN: next to the system proxy so it can be switched without a trip
		// to 设置 › 代理 (the first time it guides through the helper install).
		// On iOS and Android the system VPN is the TUN.
		if !p.e.Mobile {
			row(c, i18n.T("TUN 模式"), func() {
				desc := i18n.T("接管所有应用的流量")
				switch {
				case st.HelperReinstall:
					desc = i18n.T("需要重新安装权限组件")
				case !st.TUNAvailable && env.NoTUNHelper(p.e):
					desc = i18n.T("Linux 版暂不支持")
				case !st.TUNAvailable:
					desc = i18n.T("首次开启需安装权限组件")
				}
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(1).Tooltip(desc)
			}, func() {
				on := st.TUN
				ui.Switch(c, &on).Label(i18n.T("TUN 模式开关")).Disabled(busy || (!st.TUN && !st.TUNAvailable && env.NoTUNHelper(p.e))).OnChange(func() { env.SetTUN(p.e, on) })
			})
		}

		mode := st.Mode
		if pm != nil {
			mode = *pm
		}
		row(c, i18n.T("模式"), nil, func() { p.modeControl(c, mode) })
	}
}

// coreBanners are the banners under the core's switch that need the
// user: the core crashed, is missing, or the config sync waits.
func (p *Page) coreBanners(c *ui.Context, st model.Status) {
	k := p.e.Kit
	if st.Core == model.CoreError {
		ui.Box(c).Padding(0, 12, 10, 12).Children(func() {
			msg := i18n.T("Mihomo 内核意外退出，自动重启也失败了。系统代理已自动关闭，避免断网。")
			if st.CoreError != "" {
				msg = i18n.Tf("Mihomo 内核意外退出：%s。系统代理已自动关闭，避免断网。", st.CoreError)
			}
			if p.e.Mobile { // no system proxy: the VPN went down with the core
				msg = i18n.T("Mihomo 内核意外退出，自动重启也失败了，VPN 已断开。")
				if st.CoreError != "" {
					msg = i18n.Tf("Mihomo 内核意外退出：%s。VPN 已断开。", st.CoreError)
				}
			}
			k.Banner(c, "error", msg, func() {
				if ui.Button(c, i18n.T("查看日志")).Clicked() {
					p.e.Navigate(env.Logs, "")
				}
				if ui.PrimaryButton(c, i18n.T("重新启动")).Clicked() {
					p.run(func() error { return p.e.API.RestartCore() }, i18n.T("内核已重启"), nil)
				}
			})
		})
	}
	if st.Core == model.CoreMissing {
		ui.Box(c).Padding(0, 12, 10, 12).Children(func() { p.missingBanner(c, st) })
	}
	// 配置同步 (docs/config-sync.md): a refused change, conflict
	// copies or sealed links waiting for the passphrase need the user;
	// the details are in 设置 › 同步.
	if cs := p.e.API.ConfigSyncStatus(); cs.Error != "" || len(cs.Conflicts) > 0 || cs.Locked || cs.Pending != nil {
		ui.Box(c).Padding(0, 12, 10, 12).Children(func() {
			msg := i18n.Tf("同步文件有冲突副本（%s），请选择保留哪一个。", strings.Join(cs.Conflicts, i18n.T("、")))
			kind := "warn"
			if len(cs.Conflicts) == 0 {
				msg, kind = i18n.T("输入同步口令以解锁订阅链接。"), "info"
			}
			if cs.Pending != nil {
				msg, kind = i18n.T("同步文件有待确认的改动，请查看后加载或用本机配置覆盖。"), "warn"
				if cs.Pending.Reason == model.SyncUnverifiedLocked {
					msg = i18n.T("同步文件有待确认的改动；输入同步口令后可验证并加载，也可以查看后手动确认。")
				}
			}
			if cs.Error != "" {
				msg, kind = i18n.Tf("同步文件的修改没有加载，配置保持不变：%s", cs.Error), "error"
			}
			k.Banner(c, kind, msg, func() {
				if ui.Button(c, i18n.T("查看")).Clicked() {
					p.e.Navigate(env.Settings, "sync")
				}
			})
		})
	}
}

// modeControl is the 规则 / 全局 / 直连 segmented control.
func (p *Page) modeControl(c *ui.Context, mode model.Mode) ui.Element {
	idx := modeIndex(mode)
	return ui.Segmented(c, &idx, i18n.T("规则"), i18n.T("全局"), i18n.T("直连")).Label(i18n.T("模式")).OnChange(func() {
		p.setMode(modes[idx])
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
	}, i18n.Tf("已切换到%s模式", env.ModeName(m)))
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

// row is a settings row with a fixed-width label, middle content and a
// right-aligned control.
func row(c *ui.Context, label string, middle func(), control func()) {
	ui.Row(c).MinHeight(40).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(13).MinWidth(84).Shrink(0).SingleLine()
		if middle != nil {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).Children(middle)
		}
		ui.Spacer(c)
		if control != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(1).Children(control)
		}
	})
}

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
			ui.Spinner(c).Label(i18n.T("正在下载内核")).Size(14, 14)
		})
		return
	}
	msg := i18n.T("未找到 Mihomo 内核：内核文件不存在或无法执行。可下载官方内核，或选择本机已有的内核文件。")
	if st.CoreError != "" {
		msg = i18n.Tf("未找到 Mihomo 内核：%s", st.CoreError)
	}
	if dl.Error != "" {
		msg = dl.Error
	}
	p.e.Kit.Banner(c, "error", msg, func() {
		if ui.Button(c, i18n.T("选择内核文件")).Clicked() {
			go p.pickCore()
		}
		if ui.PrimaryButton(c, i18n.T("下载内核")).Clicked() {
			p.e.Run(func() error { return p.e.API.DownloadCore("") }, i18n.T("Mihomo 内核已下载完成"))
		}
	})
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

// ---- cards ----

// card is a rounded surface the overview's panels share.
func card(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Column(c).Radius(10).Background(t.Surface).Border(1, t.Border).Padding(12, 12).Gap(8)
}

func cardTitle(c *ui.Context, title string, right func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(24).Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine()
		ui.Spacer(c)
		if right != nil {
			right()
		}
	})
}

func (p *Page) subscriptionCard(c *ui.Context, st model.Status) {
	t := c.Theme()
	cur := p.currentSub()
	p.mu.Lock()
	updatingID := p.updatingSubID
	p.mu.Unlock()

	card(c).Shrink(0).Children(func() {
		// Title row with sibling inline refresh button and chevron link so no
		// interactive control is nested inside env.Clickable.
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinHeight(24).Children(func() {
			ui.Text(c, i18n.T("当前订阅")).FontSize(13).FontWeight(600).SingleLine()
			ui.Spacer(c)
			env.Actions(c, func() {
				if cur != nil {
					sub := *cur
					busy := sub.Updating || updatingID == sub.ID
					tip := i18n.Tf("更新「%s」", sub.Name)
					if sub.Source == "file" {
						tip = i18n.T("更新（重新读取文件）")
					}
					ref := ui.Button(c.Key("sub-refresh"), "").Label(i18n.T("更新当前订阅")).Tooltip(tip).Padding(4, 6).Disabled(busy).Shrink(0)
					ref.Children(func() {
						if busy {
							ui.Spinner(c).Size(12, 12).Label(i18n.T("更新中"))
						} else {
							p.e.Kit.Icon(c, "refresh", 13)
						}
					})
					if ref.Clicked() {
						p.updateSub(sub)
					}
				}
				chev := ui.Button(c.Key("sub-open"), "").Label(i18n.T("打开订阅页")).Tooltip(i18n.T("打开订阅页")).Padding(4, 6).Shrink(0)
				chev.Children(func() { p.e.Kit.Icon(c, "chevron", 13) })
				if chev.Clicked() {
					p.e.Navigate(env.Subs, "")
				}
			})
		})

		body := env.ClickableColumn(c, i18n.T("当前订阅，打开订阅页")).Gap(8)
		body.Children(func() {
			name := "—"
			if cur != nil {
				name = cur.Name
			}
			ui.Text(c, name).FontSize(17).FontWeight(600).SingleLine().Tooltip(name)
			if cur == nil {
				ui.Text(c, i18n.T("尚未选择订阅")).FontSize(12).TextColor(t.TextMuted)
				return
			}
			// Traffic on the left, the expiry on the right: the expiry shows
			// even when the total traffic is unknown (docs/design.md §5.1 当前订阅).
			used := cur.Upload + cur.Download
			// Wraps rather than truncates: in a narrow side column the expiry
			// goes under the traffic.
			ui.Row(c).Gap(8).Wrap().Justify(ui.SpaceBetween).Children(func() {
				traffic := i18n.T("无流量信息")
				switch {
				case cur.Total > 0:
					traffic = i18n.Tf("已用 %s / %s GB", env.FmtGB(used), env.FmtGB(cur.Total))
				case cur.Source == "file":
					traffic = i18n.T("本地文件 · 无流量信息")
				}
				ui.Text(c, traffic).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Tooltip(traffic)
				if !cur.Expire.IsZero() {
					txt, col := expiryText(cur.Expire, time.Now(), t)
					ui.Text(c, txt).FontSize(12).TextColor(col).FontFeatures("tnum").SingleLine()
				}
			})
			if cur.Total > 0 {
				frac := float64(used) / float64(cur.Total)
				bar := ui.Progress(c, min(1, frac)).Label(i18n.T("已用流量"))
				if frac > 0.85 {
					bar.TextColor(t.Warning)
				}
			}
		})
		if body.Clicked() {
			p.e.Navigate(env.Subs, "")
		}
	})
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

func (p *Page) speedCard(c *ui.Context, st model.Status) {
	t := c.Theme()
	run := st.Core == model.CoreRunning
	up, down := p.e.API.TrafficHistory()
	cd := card(c).Shrink(0).Gap(6)
	cd.Children(func() {
		cardTitle(c, i18n.T("实时速度"), func() {
			if !run {
				ui.Text(c, i18n.T("内核未启动")).FontSize(11).TextColor(t.TextMuted).Padding(1, 6).Radius(999).Background(t.TextMuted.Alpha(0.12))
				return
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				legend(c, i18n.T("下行"), t.Accent, false)
				legend(c, i18n.T("上行"), t.TextMuted, true)
			})
		})
		body := ui.Column(c).Gap(4)
		if !run {
			body.Opacity(0.5)
		}
		body.Children(func() {
			// In a narrow side column 下行 goes under 上行 rather than both
			// being cut off.
			ui.Row(c).Gap(16).GapY(0).Wrap().AlignItems(ui.Baseline).Children(func() {
				bigNumber(c, "↑", st.Up, run)
				bigNumber(c, "↓", st.Down, run)
			})
			p.speedChart(c, up, down, run)
			ui.Row(c).Gap(4).GapY(0).Wrap().Children(func() {
				foot := "—"
				if run {
					foot = i18n.Tf("本次 ↑ %s ↓ %s · 连接 %d · 内存 %s", env.FmtBytes(st.TotalUp), env.FmtBytes(st.TotalDown), st.Connections, env.FmtBytes(st.Memory))
				}
				// Wraps in a narrow side column instead of cutting off 内存,
				// at the dots only, never within a figure.
				for i, part := range strings.Split(foot, " · ") {
					if i > 0 {
						part = "· " + part
					}
					ui.Text(c, part).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(0)
				}
			})
		})
	})
}

func legend(c *ui.Context, label string, col ui.Color, dashed bool) {
	t := c.Theme()
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(12, 2).Draw(func(p *ui.Painter, r ui.Rect) {
			if dashed {
				p.Line(r.X, r.Y+1, r.X+4, r.Y+1, 1.5, col)
				p.Line(r.X+7, r.Y+1, r.X+11, r.Y+1, 1.5, col)
			} else {
				p.Line(r.X, r.Y+1, r.X+r.W, r.Y+1, 1.5, col)
			}
		})
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
	})
}

func bigNumber(c *ui.Context, arrow string, v int64, run bool) {
	t := c.Theme()
	ui.Row(c).Gap(4).AlignItems(ui.Baseline).Shrink(0).Children(func() {
		ui.Text(c, arrow).FontSize(13).TextColor(t.TextMuted)
		txt := "—"
		if run {
			txt = env.FmtSpeed(v)
		}
		ui.Text(c, txt).FontSize(22).FontFeatures("tnum").SingleLine()
	})
}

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
			ui.Text(c, formatHoverReadout(hovered)).FontSize(10).TextColor(t.Text).FontFeatures("tnum").SingleLine()
			return
		}
		ui.Text(c, i18n.T("60 秒前")).FontSize(10).TextColor(t.TextMuted)
		ui.Spacer(c)
		ui.Text(c, i18n.T("现在")).FontSize(10).TextColor(t.TextMuted)
	})
}

// terminalRow shows the shell command with a copy button.
func (p *Page) terminalRow(c *ui.Context, st model.Status) {
	t := c.Theme()
	goos := runtime.GOOS
	if p.e.Mac {
		goos = "darwin"
	}
	cmd := ProxyCommand(st.MixedPort, goos)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, i18n.T("终端代理")).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
		ui.Text(c, cmd).Font("monospace").FontSize(11).SingleLine().Grow(1).Shrink(1).Basis(0).Padding(6, 8).Radius(6).
			Background(t.Surface).Border(1, t.Border).Selectable().Tooltip(cmd)
		b := ui.Button(c, "").Label(i18n.T("复制终端代理命令")).Tooltip(i18n.T("复制到剪贴板")).Shrink(0).Children(func() {
			p.e.Kit.Icon(c, "copy", 13)
			ui.Text(c, i18n.T("复制")).SingleLine()
		})
		if b.Clicked() {
			c.WriteClipboard(cmd)
			p.e.Toast(i18n.T("已复制"), false)
		}
	})
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicTraffic, app.TopicMetrics, app.TopicProxies, app.TopicSubs, app.TopicConns, app.TopicExits, app.TopicSettings, app.TopicCoreDownload}
}
