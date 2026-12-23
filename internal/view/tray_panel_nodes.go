package view

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

func (p *trayPanel) nodesCard(c *ui.Context, t *ui.Theme, bg, border ui.Color, st model.Status, px model.ProxySnapshot, capRow, consentRow bool, pendingGroup, pendingNode, pendingFixGroup string, pendingFix *string) {
	api := p.h.hostAPI()
	run := st.Core == model.CoreRunning
	k := kit{}

	ui.Column(c).Radius(10).Background(bg).Border(1, border).Clip().Shrink(1).MinHeight(0).Children(func() {
		if !st.HasSubscriptions {
			ui.Column(c).Padding(16, 12).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "subs", 22) })
				ui.Text(c, i18n.T("还没有订阅")).FontSize(13).FontWeight(600)
				ui.Text(c, i18n.T("导入订阅或添加节点后，即可在此快速切换")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
				if ui.PrimaryButton(c, i18n.T("打开澜流导入")).Clicked() {
					p.openWindow("")
				}
			})
			return
		}
		if !run {
			ui.Column(c).Padding(16, 12).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "power", 22) })
				ui.Text(c, i18n.T("内核未启动")).FontSize(13).FontWeight(600)
				ui.Text(c, i18n.T("启动内核后可浏览与切换节点")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
				if st.Core == model.CoreStarting {
					ui.Spinner(c).Label(i18n.T("启动中…"))
				} else if ui.PrimaryButton(c, i18n.T("启动内核")).Disabled(st.Core == model.CoreMissing).Clicked() {
					p.h.runJob(api.StartCore, i18n.T("内核已启动"))
				}
			})
			return
		}

		groups := visibleTrayGroups(px, st)
		g, ok := p.activeGroup(groups, px, st)
		if !ok {
			ui.Column(c).Padding(16, 12).Gap(4).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Text(c, i18n.T("暂无可用代理组")).FontSize(13).TextColor(t.TextMuted)
			})
			return
		}
		if len(groups) <= 1 {
			p.groupView = false
		}

		if len(groups) > 1 {
			p.groupStrip(c, t, border, groups, g.Name, px.MainGroup)
		}

		maxRows := trayMaxVisibleRows(len(groups) > 1, capRow, consentRow, st.Mode == model.ModeDirect)
		if p.groupView {
			p.allGroupsBrowser(c, t, border, groups, g.Name, px, maxRows, pendingGroup, pendingNode)
			return
		}

		now := g.Now
		if pendingGroup == g.Name && pendingNode != "" {
			now = pendingNode
		}
		fixed := g.Fixed
		if pendingFixGroup == g.Name && pendingFix != nil {
			fixed = *pendingFix
		}
		nodes := filterTrayNodes(g, p.query)
		groupNames := make(map[string]bool, len(px.Groups))
		for _, gr := range px.Groups {
			groupNames[gr.Name] = true
		}
		groupTesting := false
		for _, n := range g.All {
			if px.Proxies[n].Testing {
				groupTesting = true
				break
			}
		}

		// Active group header row
		ui.Row(c).Padding(8, 10, 6, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					p.groupIcon(c, g.Icon)
					ui.Text(c, g.Name).FontSize(13).FontWeight(600).SingleLine().Shrink(1).MinWidth(0).Tooltip(g.Name)
					ui.Box(c).Shrink(0).Children(func() { k.Tag(c, env.GroupTypeName(g.Type), "gray") })
					if g.Name == px.MainGroup {
						ui.Box(c).Shrink(0).Children(func() { k.Tag(c, i18n.T("主"), "accent") })
					}
					if g.CanFix() && fixed != "" {
						// 标签本身可点：固定节点被删除或被搜索过滤时仍能取消固定。
						fallback := now != "" && fixed != now
						tagText, tagKind := i18n.T("已固定"), "accent"
						tagTip := i18n.Tf("已固定到 %s，点击取消固定", fixed)
						if fallback {
							tagText, tagKind = i18n.T("固定不可用"), "orange"
							tagTip = i18n.Tf("已固定节点「%s」不可用，点击取消固定", fixed)
						}
						tag := ui.ButtonBase(c.Key("tray-unfix")).Shrink(0).Label(i18n.Tf("取消固定（%s）", fixed)).
							Tooltip(tagTip).Cursor(ui.CursorPointer)
						tag.Children(func() { k.Tag(c, tagText, tagKind) })
						if tag.Clicked() {
							p.unfixGroup(g.Name)
						}
					}
				})
				summary := i18n.Tn(len(g.All), "%d 个节点", len(g.All))
				if now != "" {
					summary = i18n.Tn(len(g.All), "当前：%s · %d 个节点", now, len(g.All))
				}
				ui.Text(c, summary).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0).Tooltip(summary)
			})

			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				if now != "" {
					loc := ui.ButtonBase(c.Key("tray-locate")).Size(24, 24).Radius(6).Center().
						Label(i18n.T("定位当前节点")).Tooltip(i18n.T("定位当前节点")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
					if loc.Hovered() {
						loc.Background(t.SurfaceHover).TextColor(t.Text)
					}
					loc.Children(func() { k.Icon(c, "locate", 13) })
					if loc.Clicked() {
						p.locateUntil = c.Now().Add(trayLocateTime)
						p.locateShown = false
					}
				}

				test := ui.ButtonBase(c.Key("tray-test-group")).Size(24, 24).Radius(6).Center().
					Label(i18n.T("测试当前组延迟")).Tooltip(i18n.T("测试当前组延迟")).Disabled(groupTesting).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
				if test.Hovered() && !groupTesting {
					test.Background(t.SurfaceHover).TextColor(t.Text)
				}
				test.Children(func() {
					if groupTesting {
						ui.Spinner(c).Size(12, 12).Label(i18n.T("测速中"))
					} else {
						k.Icon(c, "bolt", 13)
					}
				})
				if test.Clicked() {
					name := g.Name
					p.h.runJob(func() error { return api.TestGroupDelay(name) }, i18n.Tf("「%s」测速完成", name))
				}
			})
		})

		// Search field + optional direct mode notice
		ui.Column(c).Padding(0, 10, 6, 10).Gap(4).Shrink(0).Children(func() {
			ui.SearchField(c.Key("tray-node-search"), &p.query).Placeholder(i18n.T("搜索节点…")).Label(i18n.T("搜索节点")).FillWidth()
			if st.Mode == model.ModeDirect {
				ui.Text(c, i18n.T("当前为直连模式，节点选择不生效")).FontSize(11).TextColor(t.Warning).SingleLine()
			}
		})

		ui.Box(c).Height(1).Background(border).Shrink(0)

		if len(nodes) == 0 {
			ui.Column(c).Height(68).Center().FillWidth().Children(func() {
				msg := i18n.T("该代理组暂无节点")
				if strings.TrimSpace(p.query) != "" {
					msg = i18n.Tf("没有匹配“%s”的节点", p.query)
				}
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}

		// Scrollable virtualized node list
		listH := float32(min(len(nodes), maxRows)) * trayNodeRowH
		selectable := g.Type == model.GroupSelect

		p.nodeList.Key = func(i int) any { return g.Name + "\x00" + nodes[i] }
		if !p.locateUntil.IsZero() && !p.locateShown {
			if idx := slices.Index(nodes, now); idx >= 0 {
				p.nodeList.ScrollTo(idx, ui.Center)
			}
			p.locateShown = true
		}

		ui.List(c.Key("tray-nodes"), &p.nodeList, len(nodes), func(i int) {
			p.nodeRow(c, t, g, nodes[i], now, fixed, selectable, px, groupNames)
		}).Height(listH).Shrink(1).MinHeight(min(listH, 2*trayNodeRowH)).FillWidth().Label(g.Name)
	})
}

func (p *trayPanel) groupStrip(c *ui.Context, t *ui.Theme, border ui.Color, groups []model.ProxyGroup, active, mainName string) {
	k := kit{}
	ui.Column(c).Shrink(0).Children(func() {
		ui.Row(c).Padding(6, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				sc := env.HorizontalWheel(ui.ScrollHorizontal(c.Key("tray-group-strip")).Scrollbars(false).FillWidth(), &p.groupScroll)
				sc.Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						for _, gr := range groups {
							cur := gr.Name == active && !p.groupView
							pill := ui.ButtonBase(c.Key("tg:"+gr.Name)).Height(25).Padding(0, 8).Gap(6).Radius(8).
								AlignItems(ui.Center).Shrink(0).Label(gr.Name).Cursor(ui.CursorPointer)
							tip := gr.Name + " · " + env.GroupTypeName(gr.Type)
							if gr.Now != "" {
								tip += " · " + gr.Now
							}
							pill.Tooltip(tip)
							if cur {
								pill.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.42))
							} else {
								pill.Background(t.Background.Alpha(0.5)).Border(1, t.Border.Alpha(0.65))
								if pill.Hovered() {
									pill.Background(t.SurfaceHover)
								}
							}
							pill.Children(func() {
								p.groupIcon(c, gr.Icon)
								lbl := ui.Text(c, gr.Name).FontSize(12).SingleLine().MaxWidth(112)
								if cur {
									lbl.FontWeight(600).TextColor(t.Accent)
								}
								if gr.Name == mainName && !cur {
									ui.Box(c).Size(5, 5).Radius(999).Background(t.Accent.Alpha(0.7)).Shrink(0)
								}
							})
							if cur && p.revealGroup {
								pill.ScrollIntoView(ui.ScrollIntoViewOptions{Inline: ui.ScrollCenter})
								p.revealGroup = false
							}
							if pill.Clicked() {
								p.selectGroup(gr.Name)
							}
						}
					})
				})
			})

			btnLabel := i18n.T("全部代理组")
			if p.groupView {
				btnLabel = i18n.T("返回节点列表")
			}
			allBtn := ui.ButtonBase(c.Key("tray-groups-toggle")).Height(25).Padding(0, 8).Gap(4).Radius(8).
				AlignItems(ui.Center).Shrink(0).Label(btnLabel).Tooltip(btnLabel).Cursor(ui.CursorPointer)
			if p.groupView {
				allBtn.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.42)).TextColor(t.Accent)
			} else {
				allBtn.Background(t.Background.Alpha(0.5)).Border(1, t.Border.Alpha(0.65)).TextColor(t.TextMuted)
				if allBtn.Hovered() {
					allBtn.Background(t.SurfaceHover).TextColor(t.Text)
				}
			}
			allBtn.Children(func() {
				k.Icon(c, "layers", 12)
				ui.Text(c, fmt.Sprintf("%d", len(groups))).FontSize(11).FontWeight(500).FontFeatures("tnum").SingleLine()
			})
			if allBtn.Clicked() {
				p.groupView = !p.groupView
			}
		})
		ui.Box(c).Height(1).Background(border).Shrink(0)
	})
}

func (p *trayPanel) allGroupsBrowser(c *ui.Context, t *ui.Theme, border ui.Color, groups []model.ProxyGroup, active string, px model.ProxySnapshot, maxRows int, pendingGroup, pendingNode string) {
	k := kit{}
	ui.Row(c).Padding(8, 10, 6, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).TextColor(t.Accent).Shrink(0).Children(func() { k.Icon(c, "layers", 13) })
		ui.Text(c, i18n.T("全部代理组")).FontSize(13).FontWeight(600).SingleLine()
		ui.Text(c, fmt.Sprintf("%d", len(groups))).FontSize(11).Padding(1, 6).Radius(999).
			Background(t.TextMuted.Alpha(0.14)).TextColor(t.TextMuted).FontFeatures("tnum").Shrink(0)
		ui.Spacer(c)
		backBtn := ui.ButtonBase(c.Key("tray-groups-back")).Padding(2, 8).Radius(6).Center().
			Label(i18n.T("返回")).Tooltip(i18n.T("返回节点列表")).Cursor(ui.CursorPointer).TextColor(t.TextMuted)
		if backBtn.Hovered() {
			backBtn.Background(t.SurfaceHover).TextColor(t.Text)
		}
		backBtn.Children(func() { ui.Text(c, i18n.T("返回")).FontSize(11).SingleLine() })
		if backBtn.Clicked() {
			p.groupView = false
		}
	})

	ui.Column(c).Padding(0, 10, 6, 10).Shrink(0).Children(func() {
		ui.SearchField(c.Key("tray-group-search"), &p.groupQuery).Placeholder(i18n.T("搜索代理组…")).Label(i18n.T("搜索代理组")).FillWidth()
	})
	ui.Box(c).Height(1).Background(border).Shrink(0)

	filtered := filterTrayGroups(groups, p.groupQuery)
	if len(filtered) == 0 {
		ui.Column(c).Height(68).Center().FillWidth().Children(func() {
			ui.Text(c, i18n.Tf("没有匹配“%s”的代理组", p.groupQuery)).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}

	budgetH := float32(maxRows)*trayNodeRowH + 6
	shown := min(len(filtered), max(2, int(budgetH/trayGroupRowH)))
	listH := float32(shown) * trayGroupRowH

	p.groupList.Key = func(i int) any { return filtered[i].Name }
	ui.List(c.Key("tray-groups-list"), &p.groupList, len(filtered), func(i int) {
		p.groupBrowserRow(c, t, filtered[i], filtered[i].Name == active, px, pendingGroup, pendingNode)
	}).Height(listH).Shrink(1).MinHeight(min(listH, 2*trayGroupRowH)).FillWidth().Label(i18n.T("全部代理组"))
}

func (p *trayPanel) groupBrowserRow(c *ui.Context, t *ui.Theme, gr model.ProxyGroup, cur bool, px model.ProxySnapshot, pendingGroup, pendingNode string) {
	k := kit{}
	now := gr.Now
	if pendingGroup == gr.Name && pendingNode != "" {
		now = pendingNode
	}

	row := ui.ButtonBase(c.Key("tgr:"+gr.Name)).Row().Height(trayGroupRowH).Padding(4, 10).Gap(8).
		AlignItems(ui.Center).FillWidth().Label(gr.Name).Cursor(ui.CursorPointer)
	if cur {
		row.Background(t.Accent.Alpha(0.10))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		if gr.Icon != "" && !p.iconFail[strings.TrimSpace(gr.Icon)] {
			p.groupIcon(c, gr.Icon)
		} else {
			ui.Box(c).Size(trayGroupIconSz, trayGroupIconSz).Center().TextColor(t.TextMuted).Shrink(0).Children(func() {
				k.Icon(c, "proxies", 12)
			})
		}

		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				nameEl := ui.Text(c, gr.Name).FontSize(12).SingleLine().Shrink(1).MinWidth(0).Tooltip(gr.Name)
				if cur {
					nameEl.FontWeight(600).TextColor(t.Accent)
				} else {
					nameEl.FontWeight(500)
				}
				if gr.Name == px.MainGroup {
					ui.Box(c).Shrink(0).Children(func() { k.Tag(c, i18n.T("主"), "accent") })
				}
			})
			meta := i18n.Tn(len(gr.All), "%s · %d 个节点", env.GroupTypeName(gr.Type), len(gr.All))
			ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
		})

		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if now == "" {
				ui.Text(c, "—").FontSize(11).TextColor(t.TextMuted).SingleLine()
			} else {
				nowCol := t.TextMuted
				if cur {
					nowCol = t.Accent
				}
				ui.Text(c, now).FontSize(11).TextColor(nowCol).SingleLine().MaxWidth(104).Tooltip(now)
				if pr, ok := px.Proxies[now]; ok && pr.Delay != 0 {
					col := statusColor(t, env.DelayKind(pr.Delay))
					ui.Text(c, env.FmtDelay(pr.Delay, false)).FontSize(10).FontWeight(500).TextColor(env.StatusText(t, col)).
						Padding(1, 5).Radius(999).Background(col.Alpha(0.13)).FontFeatures("tnum").SingleLine().Shrink(0)
				}
			}
			ui.Box(c).TextColor(t.TextMuted).Shrink(0).Children(func() { k.Icon(c, "chevron", 11) })
		})
	})
	if row.Clicked() {
		p.selectGroup(gr.Name)
	}
}

func trayMaxVisibleRows(multiGroup, capRow, consentRow, directMode bool) int {
	maxRows := trayMaxNodeRows
	if multiGroup || capRow || consentRow {
		maxRows = 4
	}
	if capRow && consentRow {
		maxRows = 3
	}
	if directMode && maxRows > 3 {
		maxRows--
	}
	return maxRows
}

func filterTrayGroups(groups []model.ProxyGroup, query string) []model.ProxyGroup {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return groups
	}
	out := make([]model.ProxyGroup, 0, len(groups))
	for _, g := range groups {
		if strings.Contains(strings.ToLower(g.Name+" "+g.Now+" "+env.GroupTypeName(g.Type)), q) {
			out = append(out, g)
		}
	}
	return out
}

func (p *trayPanel) nodeRow(c *ui.Context, t *ui.Theme, g model.ProxyGroup, n, now, fixed string, selectable bool, px model.ProxySnapshot, groupNames map[string]bool) {
	api := p.h.hostAPI()
	pr := px.Proxies[n]
	cur := n == now
	isFixed := g.CanFix() && fixed != "" && n == fixed
	k := kit{}

	tint := false
	if cur && !p.locateUntil.IsZero() {
		if c.Now().Before(p.locateUntil) {
			c.After(p.locateUntil.Sub(c.Now()))
			tint = true
		} else {
			p.locateUntil = time.Time{}
			p.locateShown = false
		}
	}

	row := ui.Row(c.Key("tn:"+n)).Height(trayNodeRowH).Padding(4, 10).Gap(8).AlignItems(ui.Center)
	switch {
	case tint:
		row.Background(t.Accent.Alpha(0.18))
	case cur:
		row.Background(t.Accent.Alpha(0.08))
	}

	selHovered := false
	selClicked := false
	row.Children(func() {
		var sel ui.Element
		if selectable {
			sel = ui.ButtonBase(c.Key("sel")).Label(n).Cursor(ui.CursorPointer)
			selHovered = sel.Hovered()
		} else {
			sel = ui.Row(c.Key("sel"))
		}
		sel.Row().Grow(1).Shrink(1).Gap(8).AlignItems(ui.Center).Children(func() {
			if selectable {
				radio := ui.Box(c).Size(10, 10).Radius(999).Shrink(0)
				if cur {
					radio.Border(3, t.Accent).Background(t.Background) // design-ok: 单选框的选中环
				} else {
					radio.Border(1.5, t.TextMuted.Alpha(0.55))
				}
			} else {
				dotCol := t.TextMuted.Alpha(0.35)
				if cur {
					dotCol = t.Accent
				}
				ui.Box(c).Size(6, 6).Radius(999).Background(dotCol).Shrink(0)
			}

			ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
				nameEl := ui.Text(c, n).FontSize(12).SingleLine().Shrink(1).Tooltip(n)
				if cur {
					nameEl.FontWeight(600).TextColor(t.Accent)
				}
				meta := trayNodeMeta(n, pr, groupNames)
				if meta != "" {
					ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
				}
			})
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}

		// Delay pill button (click tests this single node)
		delayBtn := ui.ButtonBase(c.Key("delay")).Padding(2, 8).Radius(999).Center().Shrink(0).
			Label(i18n.Tf("测试 %s 延迟", n)).Tooltip(i18n.T("测试该节点延迟")).Disabled(pr.Testing).Cursor(ui.CursorPointer)
		if pr.Testing {
			delayBtn.Background(t.TextMuted.Alpha(0.10))
			delayBtn.Children(func() { ui.Spinner(c).Size(11, 11).Label(i18n.T("测速中")) })
		} else {
			kind := env.DelayKind(pr.Delay)
			col := statusColor(t, kind)
			bgAlpha := float32(0.13)
			if delayBtn.Hovered() {
				bgAlpha = 0.22
			}
			if pr.Delay == 0 {
				delayBtn.Background(t.TextMuted.Alpha(0.10))
				if delayBtn.Hovered() {
					delayBtn.Background(t.SurfaceHover)
				}
				delayBtn.Children(func() {
					ui.Text(c, "—").FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
				})
			} else {
				delayBtn.Background(col.Alpha(bgAlpha))
				delayBtn.Children(func() {
					ui.Text(c, env.FmtDelay(pr.Delay, false)).FontSize(11).TextColor(env.StatusText(t, col)).FontWeight(500).FontFeatures("tnum").SingleLine()
				})
			}
		}
		if delayBtn.Clicked() {
			nodeName := n
			p.h.runJob(func() error { return api.TestProxyDelay(nodeName) }, "")
		}

		// 非 selector 分组（url-test/fallback）右侧固定图标按钮：点击固定，再次点击取消固定。
		if g.CanFix() {
			fixLabel := i18n.Tf("固定选择 %s", n)
			fixTip := i18n.T("固定选择此节点")
			if isFixed {
				fixLabel = i18n.Tf("取消固定 %s", n)
				fixTip = i18n.T("取消固定，恢复自动选择")
			}
			fixBtn := ui.ButtonBase(c.Key("fix")).Size(24, 24).Radius(6).Center().Shrink(0).
				Label(fixLabel).Tooltip(fixTip).Cursor(ui.CursorPointer)
			if isFixed {
				bgAlpha := float32(0.14)
				if fixBtn.Hovered() {
					bgAlpha = 0.22
				}
				fixBtn.Background(t.Accent.Alpha(bgAlpha)).TextColor(t.Accent)
			} else {
				fixBtn.TextColor(t.TextMuted)
				if fixBtn.Hovered() {
					fixBtn.Background(t.SurfaceHover).TextColor(t.Text)
				}
			}
			fixBtn.Children(func() { k.Icon(c, "pin", 12) })
			if fixBtn.Clicked() {
				if isFixed {
					p.unfixGroup(g.Name)
				} else {
					p.fixNode(g.Name, n)
				}
			}
		}
	})

	if !tint && !cur && selHovered {
		row.Background(t.SurfaceHover)
	}
	if selClicked {
		groupName, nodeName := g.Name, n
		p.mu.Lock()
		p.pendingGroup, p.pendingNode = groupName, nodeName
		p.mu.Unlock()
		p.runWithClear(func() error {
			return api.SelectProxy(groupName, nodeName)
		}, i18n.Tf("已切换到 %s", nodeName), func() {
			p.mu.Lock()
			if p.pendingGroup == groupName && p.pendingNode == nodeName {
				p.pendingGroup, p.pendingNode = "", ""
			}
			p.mu.Unlock()
		})
	}
	_ = k
}

func (p *trayPanel) activeGroup(groups []model.ProxyGroup, px model.ProxySnapshot, st model.Status) (model.ProxyGroup, bool) {
	if p.lastMode != st.Mode {
		if p.lastMode == model.ModeGlobal || st.Mode == model.ModeGlobal {
			p.group = ""
			p.revealGroup = true
		}
		p.lastMode = st.Mode
	}
	if p.group != "" {
		for _, g := range groups {
			if g.Name == p.group {
				return g, true
			}
		}
	}
	g, ok := mainGroup(px, st)
	if ok {
		p.group = g.Name
		return g, true
	}
	if len(groups) > 0 {
		p.group = groups[0].Name
		return groups[0], true
	}
	return model.ProxyGroup{}, false
}

func visibleTrayGroups(px model.ProxySnapshot, st model.Status) []model.ProxyGroup {
	var out []model.ProxyGroup
	for _, g := range px.Groups {
		if g.Name == "GLOBAL" {
			if st.Mode == model.ModeGlobal {
				out = append([]model.ProxyGroup{g}, out...)
			}
			continue
		}
		if g.Hidden {
			continue
		}
		out = append(out, g)
	}
	return out
}

func filterTrayNodes(g model.ProxyGroup, query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	seen := make(map[string]struct{}, len(g.All))
	out := make([]string, 0, len(g.All))
	for _, n := range g.All {
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		if profile.IsChainClone(n) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(n), q) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func trayNodeMeta(name string, pr model.Proxy, groupNames map[string]bool) string {
	var parts []string
	switch {
	case groupNames[name]:
		parts = append(parts, i18n.T("代理组|类型"))
	case name == "DIRECT" || name == "REJECT":
		parts = append(parts, i18n.T("内置"))
	case pr.Type != "":
		parts = append(parts, pr.Type)
	}
	if pr.Provider != "" {
		parts = append(parts, pr.Provider)
	}
	if pr.UDP && !groupNames[name] && name != "DIRECT" && name != "REJECT" {
		parts = append(parts, "UDP")
	}
	return strings.Join(parts, " · ")
}

// fixNode 乐观地把 url-test/fallback 分组固定到 nodeName。
func (p *trayPanel) fixNode(groupName, nodeName string) {
	api := p.h.hostAPI()
	fixedCopy := nodeName
	p.mu.Lock()
	p.pendingGroup, p.pendingNode = groupName, nodeName
	p.pendingFixGroup, p.pendingFix = groupName, &fixedCopy
	p.mu.Unlock()
	p.runWithClear(func() error {
		return api.SelectProxy(groupName, nodeName)
	}, i18n.Tf("已固定到 %s", nodeName), func() {
		p.mu.Lock()
		if p.pendingGroup == groupName && p.pendingNode == nodeName {
			p.pendingGroup, p.pendingNode = "", ""
		}
		if p.pendingFixGroup == groupName && p.pendingFix == &fixedCopy {
			p.pendingFixGroup, p.pendingFix = "", nil
		}
		p.mu.Unlock()
	})
}

// unfixGroup 乐观地取消分组的固定节点，恢复自动选择。
func (p *trayPanel) unfixGroup(groupName string) {
	api := p.h.hostAPI()
	empty := ""
	p.mu.Lock()
	// 同步清除该组尚未返回的乐观节点，避免取消固定时界面仍短暂显示旧的乐观目标。
	if p.pendingGroup == groupName {
		p.pendingGroup, p.pendingNode = "", ""
	}
	p.pendingFixGroup, p.pendingFix = groupName, &empty
	p.mu.Unlock()
	p.runWithClear(func() error {
		return api.UnfixProxy(groupName)
	}, i18n.T("已取消固定，恢复自动选择"), func() {
		p.mu.Lock()
		if p.pendingFixGroup == groupName && p.pendingFix == &empty {
			p.pendingFixGroup, p.pendingFix = "", nil
		}
		p.mu.Unlock()
	})
}
