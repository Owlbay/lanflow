// Package conns is the 连接 page (docs/design.md §5.4): a sortable table of
// the connections going through the core, a detail panel, and the entry
// points for adding a custom rule from a connection.
package conns

import (
	"math"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
	"lanflow/internal/view/rules/ruleform"
)

// sidebarWidth is the shell's sidebar (view.SidebarWidth), beside the page.
const sidebarWidth = 200

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	query  string
	search ui.Handle // the search field, focused by ⌘F
	paused bool
	// pausedFlag mirrors paused for Wants (any goroutine).
	pausedFlag atomic.Bool
	// frozen are the lists held: each is read when first needed after the
	// connections changed (data), and kept as it is while paused. gen
	// counts the reads, for what is derived from them (sorted).
	frozen struct {
		active, closed       []model.Connection
		hasActive, hasClosed bool
	}
	data *env.Stale
	gen  uint64
	// sorted are the rows of the list view, filtered and in order, for
	// the lists, tab, query and order they were made for.
	sorted struct {
		ok    bool
		gen   uint64
		tab   int
		proto int
		query string
		sort  ui.SortOrder
		rows  []model.Connection
	}
	tab      int // 0 活动, 1 已关闭
	proto    int // 0 全部, 1 TCP, 2 UDP
	view     int // 0 列表, 1 拓扑 (topology.go)
	topo     topology
	sort     ui.SortOrder
	list     ui.ListState
	selected int    // row index the table chooses
	sel      string // ID of the connection shown in the detail panel
	selHost  string // its host, the phone's title of the detail (PhoneSub)
	hoverRow int
	// detailW is the detail panel's width, which the user drags its edge
	// to change (env.DetailEdge), remembered in the UI state; 0 = default.
	detailW float32
	form    ruleform.Form
	icons   *procicon.Cache // application icons of the 进程 column
	// plist is the phone's list of connections (phone.go).
	plist ui.ListState

	// hidden holds the IDs of the columns the user hid through the header's
	// context menu; it mirrors Settings.ConnHiddenColumns.
	hidden map[string]bool
	// cols are the columns shown, in the order of allColumns; rebuilt
	// when the settings, language, or theme change (colsStale, colsCache).
	cols      []ui.TableColumn
	colsStale *env.Stale
	colsCache colwidth.FittedCols
	colsRoom  float32 // the page's width cols were chosen for
	searchW   float32 // the header search field's width (fitSearch)

	// hay caches each connection's search text, lowercased, by ID
	// (haystack); kept only while a query is typed.
	hay map[string]hayText
}

// New returns the page.
func New(e *env.Env) *Page {
	icons := e.ProcIcons
	if icons == nil {
		icons = procicon.New(e.API)
	}
	p := &Page{e: e, selected: -1, hoverRow: -1, sort: ui.SortOrder{Column: "down", Descending: true}, icons: icons,
		colsStale: env.Watch(e.API, app.TopicSettings), data: env.Watch(e.API, app.TopicConns, app.TopicStatus)}
	p.topo.icons = p.icons
	p.list.Sort = &p.sort
	p.list.Selected = &p.selected
	p.list.KeepOffset = true
	p.list.RowHeight = 28 // DESIGN.md §4.3
	p.list.HeaderMenu = p.headerMenu
	return p
}

// Hidden drops transient snapshots, topology state and decoded icons when the
// page or window is hidden so idle memory stays low.
func (p *Page) Hidden() {
	if !p.paused {
		p.frozen.active, p.frozen.closed = nil, nil
		p.frozen.hasActive, p.frozen.hasClosed = false, false
	}
	p.sorted.ok, p.sorted.rows = false, nil
	p.hay = nil
	p.topo.graph, p.topo.graphOK = nil, false
	p.topo.shown = nil
	p.topo.elide = nil
	p.topo.nodeBuf, p.topo.linkBuf = nil, nil
	p.topo.lay.g, p.topo.lay.nodeW, p.topo.lay.linkW = nil, nil, nil
	if p.icons != p.e.ProcIcons {
		p.icons.Clear()
	}
}

// allColumns are the table's columns (docs/design.md §5.4); the user
// chooses which show by right-clicking the header. 主机 always shows.
var allColumns = []ui.TableColumn{
	{Title: "主机", ID: "host", MinWidth: 150, Sortable: true},
	{Title: "进程", ID: "process", Width: 112, Sortable: true},
	{Title: "规则", ID: "rule", Width: 132, Sortable: true},
	{Title: "链路", ID: "chain", Width: 138, Sortable: true},
	{Title: "↓ 速度", ID: "down", Width: 100, Align: ui.End, Sortable: true},
	{Title: "↑ 速度", ID: "up", Width: 100, Align: ui.End, Sortable: true},
	{Title: "↓ 总计", ID: "total", Width: 88, Align: ui.End, Sortable: true},
	{Title: "时长", ID: "dur", Width: 78, Align: ui.End, Sortable: true},
	{Title: "", ID: "close", Width: 30, Fixed: true},
}

// compactWidths are the columns' widths where allColumns' do not fit, as
// at the minimum window size: every column then shows without scrolling
// sideways, the texts cut (their cells have tooltips) and the figures not.
var compactWidths = map[string]float32{
	"host": 130, "process": 84, "rule": 82, "chain": 118, "down": 96, "up": 96, "total": 86,
}

// visibleColumns returns allColumns without the hidden ones, each wide
// enough for its title in the language shown (colwidth.Fit), narrower
// where they do not fit the page (compactWidths); read again only after a
// change of the settings, language, theme, or window width.
func (p *Page) visibleColumns(c *ui.Context) []ui.TableColumn {
	w, _ := c.Size()
	room := float32(w) - sidebarWidth
	if p.colsStale.Take() || room != p.colsRoom {
		p.colsRoom = room
		p.colsCache.Invalidate()
	}
	return p.colsCache.Get(c, func() []ui.TableColumn {
		hidden := p.e.API.Settings().ConnHiddenColumns
		p.hidden = make(map[string]bool, len(hidden))
		for _, id := range hidden {
			p.hidden[id] = true
		}
		cols := make([]ui.TableColumn, 0, len(allColumns))
		for _, col := range allColumns {
			col.Title = i18n.T(col.Title)
			if !p.hidden[col.ID] || col.ID == "host" || col.Fixed {
				cols = append(cols, col)
			}
		}
		if colsWidth(colwidth.Fit(c, cols)) > room {
			for i := range cols {
				if w, ok := compactWidths[cols[i].ID]; !ok {
					continue
				} else if cols[i].Width > 0 {
					cols[i].Width = w
				} else {
					cols[i].MinWidth = w
				}
			}
		}
		return cols
	})
}

// colsWidth is the least width of a table of cols.
func colsWidth(cols []ui.TableColumn) float32 {
	var sum float32
	for _, col := range cols {
		sum += max(col.Width, col.MinWidth)
	}
	return sum
}

// headerMenu is the header's context menu: a check item per column.
func (p *Page) headerMenu(m *ui.Menu, _ int) {
	for _, col := range allColumns {
		if col.Fixed {
			continue
		}
		item := m.Item(i18n.T(col.Title)).Checked(!p.hidden[col.ID]).Disabled(col.ID == "host")
		if item.Chosen() {
			p.toggleColumn(col.ID)
		}
	}
	m.Separator()
	if m.Item(i18n.T("显示全部列")).Disabled(len(p.hidden) == 0).Chosen() {
		p.saveHidden(nil)
	}
}

// toggleColumn hides a shown column or shows a hidden one.
func (p *Page) toggleColumn(id string) {
	var hidden []string
	for _, col := range allColumns {
		if (p.hidden[col.ID]) != (col.ID == id) {
			hidden = append(hidden, col.ID)
		}
	}
	p.saveHidden(hidden)
}

// saveHidden persists the hidden columns in the settings.
func (p *Page) saveHidden(hidden []string) {
	e := p.e
	// Only this option is saved (app.EditSettings): the settings page, the
	// tray or an agent may be saving others at the same moment.
	e.Run(func() error {
		return app.EditSettings(e.API, func(set *model.Settings) { set.ConnHiddenColumns = hidden })
	}, "")
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	if a := e.Arg(env.Conns); a != "" {
		if q, ok := env.TakeQuery(a); ok { // the global search
			a = q
		}
		// The exit map opens the page filtered to one route (docs/exit-map.md §4).
		p.query, p.tab, p.paused, p.view = a, 0, false, 0
	}
	if e.Phone {
		p.view = 0 // no topology on a phone
	}
	st := e.API.Status()
	running := st.Core == model.CoreRunning
	if !running {
		p.paused = false
	}
	active, closed, nActive := p.lists(st)

	subtitle := ""
	if running {
		subtitle = i18n.Tn(nActive, "%d 个活动连接", nActive)
	}
	if env.PhoneUI && e.Phone {
		ui.Column(c).Fill().Children(func() {
			p.phoneView(c, t, running, active, closed, nActive, subtitle)
		})
		p.form.View(c, e)
		return
	}
	page := ui.Column(c).Fill()
	page.Children(func() {
		e.Kit.Header(c, i18n.T("连接"), subtitle, func() { p.tools(c, page, subtitle, running, nActive) })
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			p.search.Focus(c)
		}
		switch {
		case !running:
			e.Kit.Empty(c, "conns", i18n.T("内核未启动"), i18n.T("启动内核后这里会实时显示经过澜流的连接。"), func() { p.startCore(c, st) })
		case p.view == 1:
			p.topology(c, t, active, closed)
		default:
			p.body(c, t, active, closed)
		}
	})
	p.form.View(c, e)
}

// startCore is the stopped state's way on: 启动内核, or a spinner while
// the core starts.
func (p *Page) startCore(c *ui.Context, st model.Status) {
	e := p.e
	if st.Core == model.CoreStarting {
		ui.Spinner(c).Label(i18n.T("启动中"))
		return
	}
	b := ui.PrimaryButton(c, i18n.T("启动内核")).OnClick(func() { e.Run(e.API.StartCore, i18n.T("内核已启动")) })
	if env.PhoneUI && e.Phone {
		b.MinHeight(env.TouchSize)
	}
}

// lists returns the connection lists this view shows, reading only those
// (the list view shows one tab, the topology the active ones and, if
// asked, the closed), frozen while paused; and how many are active.
func (p *Page) lists(st model.Status) (active, closed []model.Connection, nActive int) {
	e := p.e
	needActive := p.view == 1 || p.tab == 0
	needClosed := (p.view == 1 && p.topo.withClosed) || (p.view != 1 && p.tab == 1)
	p.pausedFlag.Store(p.paused)
	// The lists change with TopicConns only: a build for anything else
	// (typing, the pointer, a scroll) shows the ones held.
	if !p.paused && p.data.Take() {
		p.frozen.active, p.frozen.closed = nil, nil
		p.frozen.hasActive, p.frozen.hasClosed = false, false
	}
	if needActive {
		if !p.frozen.hasActive {
			p.frozen.active, p.frozen.hasActive = displayChains(foldCaptureConns(e.API.Connections()), e.API.ProxyChains()), true
			p.gen++
		}
		active = p.frozen.active
	}
	if needClosed {
		if !p.frozen.hasClosed {
			p.frozen.closed, p.frozen.hasClosed = displayChains(foldCaptureConns(e.API.ClosedConnections()), e.API.ProxyChains()), true
			p.gen++
		}
		closed = p.frozen.closed
	}
	nActive = st.Connections
	if p.frozen.hasActive {
		nActive = len(p.frozen.active)
	}
	return active, closed, nActive
}

func (p *Page) tools(c *ui.Context, page ui.Element, subtitle string, running bool, n int) {
	e := p.e
	// A narrow window keeps 全部断开 in the view's 「⋯」 menu, so that the
	// header's status text shows whole (docs/design.md §4).
	wide := env.TwoColumns(c)
	closeAll := func() {
		e.Confirm(i18n.Tn(n, "断开全部 %d 个连接？", n), i18n.T("应用会自动重新建立需要的连接。"), i18n.T("断开"), false, func() {
			p.sel = ""
			e.Run(e.API.CloseAllConnections, i18n.T("已断开全部连接"))
		})
	}
	closeAllItem := func(m *ui.Menu) {
		if wide {
			return
		}
		m.Separator()
		if m.Item(i18n.T("全部断开")).Disabled(!running || n == 0).Chosen() {
			closeAll()
		}
	}
	search := ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索")).Label(i18n.T("搜索连接")).MinWidth(searchMinWidth).Shrink(0).Bind(&p.search)
	pauseLabel, icon := i18n.T("暂停"), "pause"
	if p.paused {
		pauseLabel, icon = i18n.T("继续"), "play"
	}
	ui.Button(c, "").Label(pauseLabel).Disabled(!running).Children(func() {
		e.Kit.Icon(c, icon, 13)
		ui.Text(c, pauseLabel)
	}).OnClick(func() { p.paused = !p.paused })
	if p.view == 1 {
		// The topology weighs its bands by speed or by total bytes, and
		// may take the recently closed connections in (topology.go).
		ui.Segmented(c.Key("weight"), &p.topo.byTotal, i18n.T("速度"), i18n.T("流量")).Label(i18n.T("线宽依据"))
		ui.Button(c, "").Label(i18n.T("拓扑选项")).Tooltip(i18n.T("拓扑选项")).Children(func() {
			e.Kit.Icon(c, "more", 14)
		}).Menu(func(m *ui.Menu) {
			if m.Item(i18n.T("含已关闭")).Checked(p.topo.withClosed).Chosen() {
				p.topo.withClosed = !p.topo.withClosed
			}
			if m.Item(i18n.T("分端口")).Checked(p.topo.byPort).Chosen() {
				p.topo.byPort = !p.topo.byPort
			}
			closeAllItem(m)
		})
	} else {
		ui.Segmented(c.Key("tab"), &p.tab, i18n.T("活动"), i18n.T("已关闭")).Label(i18n.T("连接列表"))
		moreLabel := i18n.T("筛选与导出")
		ui.Button(c, "").Label(moreLabel).Tooltip(moreLabel).Children(func() {
			e.Kit.Icon(c, "more", 14)
			switch p.proto {
			case 1:
				ui.Text(c, "TCP").FontSize(11)
			case 2:
				ui.Text(c, "UDP").FontSize(11)
			}
		}).Menu(func(m *ui.Menu) {
			if m.Item(i18n.T("全部协议")).Checked(p.proto == 0).Chosen() {
				p.proto = 0
			}
			if m.Item(i18n.T("仅 TCP")).Checked(p.proto == 1).Chosen() {
				p.proto = 1
			}
			if m.Item(i18n.T("仅 UDP")).Checked(p.proto == 2).Chosen() {
				p.proto = 2
			}
			m.Separator()
			filtered := strings.TrimSpace(p.query) != "" || p.proto != 0
			canCloseFiltered := running && p.tab == 0 && filtered && len(p.sorted.rows) > 0
			if m.Item(i18n.T("断开筛选结果")).Disabled(!canCloseFiltered).Chosen() {
				ids := make([]string, len(p.sorted.rows))
				for i, r := range p.sorted.rows {
					ids[i] = r.ID
				}
				e.Confirm(i18n.Tn(len(ids), "断开筛选出的 %d 个连接？", len(ids)), i18n.T("应用会自动重新建立需要的连接。"), i18n.T("断开"), false, func() {
					p.sel = ""
					e.Run(func() error {
						for _, id := range ids {
							if err := e.API.CloseConnection(id); err != nil {
								return err
							}
						}
						return nil
					}, i18n.Tn(len(ids), "已断开 %d 个连接", len(ids)))
				})
			}
			if m.Item(i18n.T("导出 CSV…")).Disabled(len(p.sorted.rows) == 0).Chosen() {
				snapshot := append([]model.Connection(nil), p.sorted.rows...)
				p.exportCSV(snapshot)
			}
			closeAllItem(m)
		})
	}
	last := ui.Segmented(c.Key("view"), &p.view, i18n.T("列表"), i18n.T("拓扑")).Label(i18n.T("连接视图"))
	if wide {
		last = ui.Button(c, i18n.T("全部断开")).Disabled(!running || n == 0).OnClick(closeAll)
	}
	widest := float32(130)
	if wide {
		widest = 180
	}
	p.fitSearch(c, page, subtitle, search, last, widest)
}

// The narrowest the header's search field gets: searchMinWidth while it
// is empty, searchTypedWidth with a query, below which its input (never
// under 60 wide) pushes the clear button over the next control.
const (
	searchMinWidth   = 76
	searchTypedWidth = 121
)

// fitSearch makes the search field widest, or as much narrower as the
// header needs to show its status text whole, down to its minimum
// (docs/design.md §4): only then is the status cut. The toolbar does not
// shrink its controls (those that do not fit go to its menu), so the room
// is worked out here, from the texts and the controls of the last frame.
func (p *Page) fitSearch(c *ui.Context, page ui.Element, subtitle string, search, last ui.Element, widest float32) {
	// kit.Header: 24 of padding on each side, a gap of 8 after the title
	// and around the spacer, 4 before the status; and 1 for rounding.
	const chrome = 2*24 + 3*8 + 4 + 1
	width, narrowest := widest, float32(searchMinWidth)
	if p.query != "" {
		narrowest = searchTypedWidth
	}
	// What follows the field; unknown on the first frame.
	end, from := last.Bounds(), search.Bounds()
	if rest := end.X + end.W - (from.X + from.W); from.W > 0 && rest > 0 {
		title, _ := c.MeasureText(0, ui.Span{Text: i18n.T("连接"), Size: 20, Weight: 600})
		status, _ := c.MeasureText(0, ui.Span{Text: subtitle, Size: 13, Features: "tnum"})
		room := page.Bounds().W - chrome - title - status - rest
		width = min(widest, max(narrowest, float32(math.Floor(float64(room)))))
	}
	search.Width(width)
	if width != p.searchW {
		p.searchW = width
		c.Invalidate() // the controls move: fit again with their new places
	}
}

func (p *Page) body(c *ui.Context, t *ui.Theme, active, closed []model.Connection) {
	src := active
	if p.tab == 1 {
		src = closed
	}
	rows := p.rows(src)
	if len(rows) == 0 {
		switch {
		case strings.TrimSpace(p.query) != "":
			p.e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的连接", strings.TrimSpace(p.query)), "", nil)
		case p.proto != 0:
			p.e.Kit.Empty(c, "search", i18n.T("没有符合协议筛选的连接"), "", nil)
		case p.tab == 1:
			p.e.Kit.Empty(c, "conns", i18n.T("暂无已关闭连接"), i18n.T("断开的连接会在这里保留最近 500 条，仅保存在内存中。"), nil)
		default:
			p.e.Kit.Empty(c, "conns", i18n.T("暂无活动连接"), "", nil)
		}
		return
	}
	// The detail panel follows the connection's ID, not its row.
	p.selected = -1
	for i, r := range rows {
		if r.ID == p.sel {
			p.selected = i
		}
	}
	p.hoverRow = -1
	p.list.Key = func(i int) any { return rows[i].ID }
	p.list.Label = func(i int) string { return rows[i].Host }
	p.list.CellMenu = func(m *ui.Menu, row, col int) { p.rowMenu(c, m, rows[row], p.tab == 0) }
	p.cols = p.visibleColumns(c)
	ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
		ui.Table(c.Key("table"), &p.list, p.cols, len(rows), func(row, col int) {
			p.cell(c, t, rows[row], row, p.cols[col])
		}).Grow(1).FillHeight().Label(i18n.T("连接"))
		if p.selected >= 0 && p.selected < len(rows) {
			p.sel = rows[p.selected].ID
		} else if p.selected < 0 {
			p.sel = ""
		}
		if p.sel != "" {
			if conn, ok := find(rows, p.sel); ok {
				p.detail(c, t, conn, p.tab == 0)
			}
		}
	})
}

// cell builds one cell for column col.
func (p *Page) cell(c *ui.Context, t *ui.Theme, cn model.Connection, row int, col ui.TableColumn) {
	q := strings.TrimSpace(p.query)
	text, muted := t.Text, t.TextMuted
	if row == p.selected && p.list.Emphasized(c) {
		// Dark and muted text are unreadable on the chosen row's accent.
		// Without the focus the row is gray and the text keeps its color.
		text, muted = t.AccentText, t.AccentText
	}
	box := ui.Row(c).FillWidth()
	if col.Align == ui.End {
		box.Justify(ui.End)
	}
	if box.Hovered() {
		p.hoverRow = row
	}
	box.Children(func() {
		switch col.ID {
		case "host":
			env.Highlight(c, cn.Host, q, text).SingleLine().Tooltip(cn.Host)
		case "process":
			name := processDisplayName(cn)
			ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
				if cn.Process != "" {
					p.icons.Draw(c, t, cn.ProcessPath, procicon.Size)
				}
				env.Highlight(c, name, q, muted).SingleLine().Shrink(1).Tooltip(processTip(cn))
			})
		case "rule":
			env.Highlight(c, ruleName(cn), q, muted).SingleLine().Tooltip(ruleTip(cn))
		case "chain":
			ch := chain(cn)
			env.Highlight(c, ch, q, text).SingleLine().Tooltip(ch)
		case "down":
			speed(c, muted, cn.DownSpeed)
		case "up":
			speed(c, muted, cn.UpSpeed)
		case "total":
			ui.Text(c, env.FmtBytes(cn.Download)).FontFeatures("tnum").SingleLine()
		case "dur":
			ui.Text(c, env.FmtDuration(duration(cn))).FontFeatures("tnum").SingleLine()
		case "close":
			if p.tab != 0 {
				return
			}
			show := p.hoverRow == row || p.selected == row
			id := cn.ID
			b := ui.Button(c, "").Label(i18n.T("断开")).Tooltip(i18n.T("断开")).Padding(0, 4).Children(func() {
				ui.Text(c, "✕").FontSize(11)
			}).OnClick(func() { p.closeConn(id) })
			if !show {
				b.Invisible()
			}
		}
	})
}

func speed(c *ui.Context, muted ui.Color, v int64) {
	if v <= 0 {
		// Idle connections read as a dash, not a unit-less zero.
		ui.Text(c, "—").TextColor(muted).FontFeatures("tnum")
		return
	}
	ui.Text(c, env.FmtSpeed(v)).FontFeatures("tnum").SingleLine()
}

// rowMenu is the context menu of a row; it runs while the view builds, so
// c is the window's context.
func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, cn model.Connection, active bool) {
	if active {
		if m.Item(i18n.T("断开")).Chosen() {
			p.closeConn(cn.ID)
		}
		m.Separator()
	}
	if m.Item(i18n.T("此域名始终走…")).Chosen() {
		p.addRuleForHost(cn)
	}
	if m.Item(i18n.T("此程序始终走…")).Disabled(cn.Process == "").Chosen() {
		p.addRuleForProcess(cn)
	}
	// HTTPS 选择性解密 (docs/capture.md §7.2): the 抓包 page confirms;
	// only offered while 抓包 is enabled in the settings.
	if p.e.API.Settings().CaptureEnabled {
		if h := hostOnly(cn.Host); m.Item(i18n.T("解密此主机…")).Disabled(isIP(h)).Chosen() {
			p.e.Navigate(env.Capture, "add-host:"+h)
		}
		if m.Item(i18n.T("解密此程序…")).Disabled(cn.Process == "").Chosen() {
			p.e.Navigate(env.Capture, "add-app:"+cn.ProcessPath+"\n"+cn.Process)
		}
	}
	m.Separator()
	if m.Item(i18n.T("复制主机")).Chosen() {
		c.WriteClipboard(cn.Host)
		p.e.Toast(i18n.T("已复制"), false)
	}
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicConns, app.TopicProxies, app.TopicSettings, app.TopicProcIcons}
}

// Wants drops the connection stream while the page is paused: it shows
// the lists it holds, so there is nothing to redraw for (the shell's
// topic gate).
func (p *Page) Wants(t app.Topic) bool {
	return t != app.TopicConns || !p.pausedFlag.Load()
}
