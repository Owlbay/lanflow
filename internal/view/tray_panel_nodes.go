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

func (p *trayPanel) nodesCard(c *ui.Context, st model.Status, conn env.ConnState, px model.ProxySnapshot, capRow, consentRow bool, pendingGroup, pendingNode, pendingFixGroup string, pendingFix *string) {
	api := p.h.hostAPI()
	run := st.Core == model.CoreRunning
	tk, s := env.Tokens(c), env.Sizes(c)
	k := kit{}

	p.card(c).Clip().Shrink(1).MinHeight(0).Children(func() {
		if !st.HasSubscriptions {
			ui.Column(c).Padding(16, 12).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Box(c).TextColor(tk.Muted).Children(func() { k.Icon(c, "subs", 22) })
				env.Text(c, env.TextBodyStrong, i18n.T("还没有订阅"))
				if env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("打开 Lanflow 导入")}).Clicked() {
					p.openWindow("")
				}
			})
			return
		}
		if !run {
			ui.Column(c).Padding(16, 12).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Box(c).TextColor(tk.Muted).Children(func() { k.Icon(c, "power", 22) })
				if conn == env.ConnStarting {
					env.Text(c, env.TextBodyStrong, conn.Label())
					env.Spinner(c, s.Icon, conn.Label())
					return
				}
				env.Text(c, env.TextBodyStrong, i18n.T("内核未启动"))
				if env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("启动内核"), Disabled: st.Core == model.CoreMissing}).Clicked() {
					p.coreCall(true, api.StartCore)
				}
			})
			return
		}

		groups := visibleTrayGroups(px, st)
		g, ok := p.activeGroup(groups, px, st)
		if !ok {
			ui.Column(c).Padding(16, 12).Gap(4).AlignItems(ui.Center).FillWidth().Children(func() {
				env.Text(c, env.TextBody, i18n.T("暂无可用代理组")).TextColor(tk.Muted)
			})
			return
		}
		if len(groups) <= 1 {
			p.groupView = false
		}

		if len(groups) > 1 {
			p.groupStrip(c, groups, g.Name, px.MainGroup)
		}

		maxRows := trayMaxVisibleRows(len(groups) > 1, capRow, consentRow, st.Mode == model.ModeDirect)
		if p.groupView {
			p.allGroupsBrowser(c, groups, g.Name, px, maxRows, pendingGroup, pendingNode)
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
					p.groupIcon(c, g.Icon, tk.Card)
					env.Text(c, env.TextBodyStrong, g.Name).SingleLine().Shrink(1).MinWidth(0).Tooltip(g.Name)
					env.Tag(c, env.GroupTypeName(g.Type), "gray")
					if g.Name == px.MainGroup {
						env.Tag(c, i18n.T("主"), "accent")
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
						tag.Children(func() { env.Tag(c, tagText, tagKind) })
						if tag.Clicked() {
							p.unfixGroup(g.Name)
						}
					}
				})
				if now == "" {
					summary := i18n.Tn(len(g.All), "%d 个节点", len(g.All))
					env.Text(c, env.TextMini, summary).TextColor(tk.Muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(summary)
					return
				}
				// The node gives way, not the count after it.
				const cut = "\x00"
				summary := i18n.Tn(len(g.All), "当前：%s · %d 个节点", now+cut, len(g.All))
				node, count, _ := strings.Cut(summary, cut)
				ui.Row(c).MinWidth(0).Tooltip(node + count).Children(func() {
					env.NodeName(c, env.Text(c, env.TextMini, node).TextColor(tk.Muted).SingleLine()).Shrink(1).MinWidth(0)
					env.Text(c, env.TextMini, count).TextColor(tk.Muted).SingleLine().Shrink(0).PreserveSpaces()
				})
			})

			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				if now != "" {
					loc := env.Button(c.Key("tray-locate"), env.Btn{Kind: env.Plain, Icon: "locate", IconOnly: true, Label: i18n.T("定位当前节点")})
					if loc.Clicked() {
						p.locateUntil = c.Now().Add(trayLocateTime)
						p.locateShown = false
					}
				}

				test := env.Button(c.Key("tray-test-group"), env.Btn{Kind: env.Plain, Icon: "bolt", IconOnly: true, Label: i18n.T("测试当前组延迟"), Busy: groupTesting})
				if test.Clicked() && !groupTesting {
					name := g.Name
					p.h.runJob(func() error { return api.TestGroupDelay(name) }, "")
				}
			})
		})

		// Search field + optional direct mode notice
		ui.Column(c).Padding(0, 10, 6, 10).Gap(4).Shrink(0).Children(func() {
			trayPanelSearch(c.Key("tray-node-search"), &p.query, i18n.T("搜索节点…"), i18n.T("搜索节点"))
			if st.Mode == model.ModeDirect {
				env.Text(c, env.TextMini, i18n.T("当前为直连模式，节点选择不生效")).TextColor(tk.WarnText).SingleLine()
			}
		})

		ui.Box(c).Height(1).Background(tk.Hair).Shrink(0)

		if len(nodes) == 0 {
			ui.Column(c).Height(68).Center().FillWidth().Children(func() {
				msg := i18n.T("该代理组暂无节点")
				if strings.TrimSpace(p.query) != "" {
					msg = i18n.Tf("没有匹配“%s”的节点", p.query)
				}
				env.Text(c, env.TextCaption, msg).TextColor(tk.Muted)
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
			p.nodeRow(c, g, nodes[i], now, fixed, selectable, px, groupNames)
		}).Height(listH).Shrink(1).MinHeight(min(listH, 2*trayNodeRowH)).FillWidth().Label(g.Name)
	})
}

// trayPanelSearch is a search field on one of the panel's cards.
func trayPanelSearch(c *ui.Context, value *string, placeholder, label string) {
	env.SearchBox(c, value, placeholder).Label(label).Background(env.Tokens(c).Track).NoShadow().FillWidth()
}

func (p *trayPanel) groupStrip(c *ui.Context, groups []model.ProxyGroup, active, mainName string) {
	tk := env.Tokens(c)
	k := kit{}
	ui.Column(c).Shrink(0).Children(func() {
		ui.Row(c).Padding(6, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				sc := env.HorizontalWheel(ui.ScrollHorizontal(c.Key("tray-group-strip")).Scrollbars(false).FillWidth(), &p.groupScroll)
				sc.Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						for _, gr := range groups {
							cur := gr.Name == active && !p.groupView
							pill := ui.ButtonBase(c.Key("tg:"+gr.Name)).Height(25).Padding(0, 8).Gap(6).Radius(env.RadiusFull).
								AlignItems(ui.Center).Shrink(0).Label(gr.Name).Cursor(ui.CursorPointer)
							tip := gr.Name + " · " + env.GroupTypeName(gr.Type)
							if gr.Now != "" {
								tip += " · " + gr.Now
							}
							pill.Tooltip(tip)
							under := tk.Track
							switch {
							case cur:
								under = tk.AccentSoft.Over(tk.Card)
								pill.Background(tk.AccentSoft)
								if tk.OutlineWidth > 0 {
									pill.Border(tk.OutlineWidth, tk.Outline)
								}
							case pill.Hovered():
								under = tk.Hover.Over(tk.Track)
								pill.Background(under)
							default:
								pill.Background(under)
							}
							pill.Children(func() {
								p.groupIcon(c, gr.Icon, under)
								lbl := env.Text(c, env.TextCaption, gr.Name).SingleLine().MaxWidth(112)
								if cur {
									lbl.TextColor(tk.AccentText)
								}
								if gr.Name == mainName && !cur {
									ui.Box(c).Size(5, 5).Radius(env.RadiusFull).Background(tk.Accent).Shrink(0)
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
			allBtn := ui.ButtonBase(c.Key("tray-groups-toggle")).Height(25).Padding(0, 8).Gap(4).Radius(env.RadiusFull).
				AlignItems(ui.Center).Shrink(0).Label(btnLabel).Tooltip(btnLabel).Cursor(ui.CursorPointer)
			switch {
			case p.groupView:
				allBtn.Background(tk.AccentSoft).TextColor(tk.AccentText)
			case allBtn.Hovered():
				allBtn.Background(tk.Hover.Over(tk.Track)).TextColor(tk.Text)
			default:
				allBtn.Background(tk.Track).TextColor(tk.Muted)
			}
			allBtn.Children(func() {
				k.Icon(c, "layers", env.Sizes(c).IconInline)
				env.Num(c, env.TextMini, fmt.Sprintf("%d", len(groups))).SingleLine()
			})
			if allBtn.Clicked() {
				p.groupView = !p.groupView
			}
		})
		ui.Box(c).Height(1).Background(tk.Hair).Shrink(0)
	})
}

func (p *trayPanel) allGroupsBrowser(c *ui.Context, groups []model.ProxyGroup, active string, px model.ProxySnapshot, maxRows int, pendingGroup, pendingNode string) {
	tk := env.Tokens(c)
	k := kit{}
	ui.Row(c).Padding(8, 10, 6, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).TextColor(tk.AccentText).Shrink(0).Children(func() { k.Icon(c, "layers", env.Sizes(c).IconInline) })
		env.Text(c, env.TextBodyStrong, i18n.T("全部代理组")).SingleLine()
		env.Tag(c, fmt.Sprintf("%d", len(groups)), "gray")
		ui.Spacer(c)
		back := env.Button(c.Key("tray-groups-back"), env.Btn{Kind: env.Plain, Label: i18n.T("返回")}).Tooltip(i18n.T("返回节点列表"))
		if back.Clicked() {
			p.groupView = false
		}
	})

	ui.Column(c).Padding(0, 10, 6, 10).Shrink(0).Children(func() {
		trayPanelSearch(c.Key("tray-group-search"), &p.groupQuery, i18n.T("搜索代理组…"), i18n.T("搜索代理组"))
	})
	ui.Box(c).Height(1).Background(tk.Hair).Shrink(0)

	filtered := filterTrayGroups(groups, p.groupQuery)
	if len(filtered) == 0 {
		ui.Column(c).Height(68).Center().FillWidth().Children(func() {
			env.Text(c, env.TextCaption, i18n.Tf("没有匹配“%s”的代理组", p.groupQuery)).TextColor(tk.Muted)
		})
		return
	}

	budgetH := float32(maxRows)*trayNodeRowH + 6
	shown := min(len(filtered), max(2, int(budgetH/trayGroupRowH)))
	listH := float32(shown) * trayGroupRowH

	p.groupList.Key = func(i int) any { return filtered[i].Name }
	ui.List(c.Key("tray-groups-list"), &p.groupList, len(filtered), func(i int) {
		p.groupBrowserRow(c, filtered[i], filtered[i].Name == active, px, pendingGroup, pendingNode)
	}).Height(listH).Shrink(1).MinHeight(min(listH, 2*trayGroupRowH)).FillWidth().Label(i18n.T("全部代理组"))
}

func (p *trayPanel) groupBrowserRow(c *ui.Context, gr model.ProxyGroup, cur bool, px model.ProxySnapshot, pendingGroup, pendingNode string) {
	tk := env.Tokens(c)
	k := kit{}
	now := gr.Now
	if pendingGroup == gr.Name && pendingNode != "" {
		now = pendingNode
	}

	row := ui.ButtonBase(c.Key("tgr:"+gr.Name)).Row().Height(trayGroupRowH).Padding(4, 10).Gap(8).
		AlignItems(ui.Center).FillWidth().Label(gr.Name).Cursor(ui.CursorPointer)
	under := tk.Card
	if cur {
		under = tk.AccentSoft.Over(tk.Card)
		row.Background(tk.AccentSoft)
		if tk.OutlineWidth > 0 {
			row.Border(tk.OutlineWidth, tk.Outline)
		}
	} else if row.Hovered() {
		under = tk.Hover.Over(tk.Card)
		row.Background(tk.Hover)
	}
	row.Children(func() {
		if gr.Icon != "" && !p.iconFail[strings.TrimSpace(gr.Icon)] {
			p.groupIcon(c, gr.Icon, under)
		} else {
			ui.Box(c).Size(trayGroupIconSz, trayGroupIconSz).Center().TextColor(tk.Muted).Shrink(0).Children(func() {
				k.Icon(c, "proxies", env.Sizes(c).IconInline)
			})
		}

		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				name := env.Text(c, env.TextCaption, gr.Name).SingleLine().Shrink(1).MinWidth(0).Tooltip(gr.Name)
				if cur {
					name.TextColor(tk.AccentText)
				}
				if gr.Name == px.MainGroup {
					env.Tag(c, i18n.T("主"), "accent")
				}
			})
			meta := i18n.Tn(len(gr.All), "%s · %d 个节点", env.GroupTypeName(gr.Type), len(gr.All))
			env.Text(c, env.TextMini, meta).TextColor(tk.Muted).SingleLine().Shrink(1).MinWidth(0)
		})

		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if now == "" {
				env.Text(c, env.TextMini, "—").TextColor(tk.Muted).SingleLine()
			} else {
				nowCol := tk.Muted
				if cur {
					nowCol = tk.AccentText
				}
				env.NodeName(c, env.Text(c, env.TextMini, now).TextColor(nowCol).SingleLine()).MaxWidth(104).Tooltip(now)
				if pr, ok := px.Proxies[now]; ok && pr.Delay != 0 {
					kind := env.DelayKind(pr.Delay)
					env.Tag(c, env.FmtDelay(pr.Delay, false), kind).FontFeatures("tnum")
				}
			}
			ui.Box(c).TextColor(tk.Muted).Shrink(0).Children(func() { k.Icon(c, "chevron", env.Sizes(c).IconInline) })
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

func (p *trayPanel) nodeRow(c *ui.Context, g model.ProxyGroup, n, now, fixed string, selectable bool, px model.ProxySnapshot, groupNames map[string]bool) {
	api := p.h.hostAPI()
	pr := px.Proxies[n]
	cur := n == now
	isFixed := g.CanFix() && fixed != "" && n == fixed
	tk := env.Tokens(c)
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
		row.Background(tk.Accent.Alpha(env.FadeLocated))
	case cur:
		row.Background(tk.AccentSoft)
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
				radio := ui.Box(c).Size(10, 10).Radius(env.RadiusFull).Shrink(0)
				if cur {
					radio.Border(3, tk.Accent).Background(tk.Card)
				} else {
					radio.Border(1.5, tk.Off)
				}
			} else {
				dotCol := tk.Off
				if cur {
					dotCol = tk.Accent
				}
				ui.Box(c).Size(6, 6).Radius(env.RadiusFull).Background(dotCol).Shrink(0)
			}

			ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
				name := env.NodeName(c, env.Text(c, env.TextCaption, n).SingleLine()).Shrink(1).Tooltip(n)
				if cur {
					name.TextColor(tk.AccentText)
				}
				meta := trayNodeMeta(n, pr, groupNames)
				if meta != "" {
					env.Text(c, env.TextMini, meta).TextColor(tk.Muted).SingleLine().Shrink(1)
				}
			})
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}

		// Delay pill button (click tests this single node)
		delayBtn := ui.ButtonBase(c.Key("delay")).Padding(2, 8).Radius(env.RadiusFull).Center().Shrink(0).
			Label(i18n.Tf("测试 %s 延迟", n)).Tooltip(i18n.T("测试该节点延迟")).Disabled(pr.Testing).Cursor(ui.CursorPointer)
		face := tk.Track
		if pr.Delay != 0 && !pr.Testing {
			face = env.ToneOf(c, env.DelayKind(pr.Delay)).Soft
		}
		if delayBtn.Hovered() && !pr.Testing {
			face = tk.Hover.Over(face)
		}
		delayBtn.Background(face)
		delayBtn.Children(func() { env.Delay(c, pr.Delay, pr.Testing) })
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
			fixBtn := ui.ButtonBase(c.Key("fix")).Size(24, 24).Radius(env.RadiusFull).Center().Shrink(0).
				Label(fixLabel).Tooltip(fixTip).Cursor(ui.CursorPointer)
			switch {
			case isFixed:
				fixBtn.Background(tk.AccentSoft).TextColor(tk.AccentText)
			case fixBtn.Hovered():
				fixBtn.Background(tk.Hover).TextColor(tk.Text)
			default:
				fixBtn.TextColor(tk.Muted)
			}
			fixBtn.Children(func() { k.Icon(c, "pin", env.Sizes(c).IconInline) })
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
		row.Background(tk.Hover)
	}
	if selClicked {
		groupName, nodeName := g.Name, n
		p.mu.Lock()
		p.pendingGroup, p.pendingNode = groupName, nodeName
		p.mu.Unlock()
		p.runWithClear(func() error {
			return api.SelectProxy(groupName, nodeName)
		}, func() {
			p.mu.Lock()
			if p.pendingGroup == groupName && p.pendingNode == nodeName {
				p.pendingGroup, p.pendingNode = "", ""
			}
			p.mu.Unlock()
		})
	}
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
	}, func() {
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
	}, func() {
		p.mu.Lock()
		if p.pendingFixGroup == groupName && p.pendingFix == &empty {
			p.pendingFixGroup, p.pendingFix = "", nil
		}
		p.mu.Unlock()
	})
}
