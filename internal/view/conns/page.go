// Package conns is the 连接 page (docs/design.md §5.4): a sortable table of
// the connections going through the core, a detail panel, and the entry
// points for adding a custom rule from a connection.
package conns

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
	"lanflow/internal/view/rules/ruleform"
)

// columnsChosen is an entry of Settings.ConnHiddenColumns that names no
// column: the user chose the columns, and none is hidden.
const columnsChosen = "-"

// autoHidden are the columns a narrow page leaves out, in this order, while
// the user has chosen none.
var autoHidden = []string{"rule", "process", "dur"}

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
		active, closed []model.Connection
		ok             bool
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
	// detailW is the detail panel's width, which the user drags its edge
	// to change (env.DetailEdge), remembered in the UI state; 0 = default.
	detailW float32
	form    ruleform.Form
	icons   *procicon.Cache // application icons of the 进程 column
	// plist is the phone's list of connections (phone.go); searching shows
	// its search field, which focusSearch then focuses.
	plist       ui.ListState
	searching   bool
	focusSearch bool

	// hidden holds the IDs of the columns not shown: those the user hid
	// through the header's context menu (Settings.ConnHiddenColumns), or,
	// having chosen none, those a narrow page leaves out.
	hidden map[string]bool
	// cols are the columns shown, in the order of allColumns; rebuilt
	// when the settings, language, or theme change (colsStale, colsCache).
	cols      []ui.TableColumn
	colsStale *env.Stale
	colsCache colwidth.FittedCols
	colsRoom  float32 // the table's width cols were chosen for
	colsSize  float32 // the text size they were measured at
	// least are the columns shown, as narrow as they go: what decides
	// whether the detail fits beside them (columnsBeside).
	least []ui.TableColumn
	// exitWant is 出口 with room for a node and its group (exitWidth), where
	// it comes before what 主机 wants; 0 elsewhere.
	exitWant float32

	// exits and nodes are what gives each node its color, read with the
	// lists; colors is of this build.
	exits   []model.ExitRoute
	proxies model.ProxySnapshot
	nodes   []string
	colors  map[string]ui.Color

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
	p := &Page{e: e, selected: -1, sort: ui.SortOrder{Column: "down", Descending: true}, icons: icons,
		colsStale: env.Watch(e.API, app.TopicSettings), data: env.Watch(e.API, app.TopicConns, app.TopicStatus)}
	p.topo.icons = p.icons
	p.list.Sort = &p.sort
	p.list.Selected = &p.selected
	p.list.KeepOffset = true
	p.list.HeaderMenu = p.headerMenu
	return p
}

// Hidden drops transient snapshots, topology state and decoded icons when the
// page or window is hidden so idle memory stays low.
func (p *Page) Hidden() {
	if !p.paused {
		p.frozen.active, p.frozen.closed = nil, nil
		p.frozen.ok = false
		// Read with the lists, so held with them.
		p.exits, p.nodes = nil, nil
	}
	p.sorted.ok, p.sorted.rows = false, nil
	p.hay = nil
	p.colors = nil
	p.topo.graph, p.topo.graphOK = nil, false
	p.topo.shown = nil
	p.topo.elide = nil
	p.topo.nodeBuf, p.topo.linkBuf = nil, nil
	p.topo.lay.g, p.topo.lay.nodeW, p.topo.lay.linkW = nil, nil, nil
	if p.icons != p.e.ProcIcons {
		p.icons.Clear()
	}
}

// allColumns are the table's columns (docs/design.md §5.4), as wide as they
// want to be; the user chooses which show by right-clicking the header.
// 主机 always shows, and takes what the others leave.
var allColumns = []ui.TableColumn{
	{Title: "主机", ID: "host", MinWidth: 130, Sortable: true},
	{Title: "进程", ID: "process", Width: 132, Sortable: true},
	{Title: "规则", ID: "rule", Width: 132, Sortable: true},
	{Title: "出口", ID: "chain", Width: 184, Sortable: true},
	{Title: "↓ 速度", ID: "down", Width: 100, Align: ui.End, Sortable: true},
	{Title: "↑ 速度", ID: "up", Width: 100, Align: ui.End, Sortable: true},
	{Title: "↓ 总计", ID: "total", Width: 88, Align: ui.End, Sortable: true},
	{Title: "时长", ID: "dur", Width: 78, Align: ui.End, Sortable: true},
	{Title: "", ID: "close", Width: 30, Fixed: true},
}

// compactWidths are the least widths of the columns of texts and figures,
// their texts cut (the cells have tooltips) and the figures not. What a page
// has beyond them goes to widened, in this order.
var compactWidths = map[string]float32{
	"host": 130, "process": 84, "rule": 112, "chain": 118, "down": 96, "up": 96, "total": 86,
}

var widened = []string{"host", "process", "chain", "rule"}

// hostWidth is what 主机, which has no width of its own, wants before the
// other columns get more than their least.
const hostWidth = 176

// hostLeast is what 主机 keeps on a computer before other columns go, and on a
// tablet before 出口 shows the groups.
const hostLeast = 154

// widestFigures are the widest texts of the figures' columns.
var widestFigures = map[string]string{"down": "1011.3 KB/s", "up": "1011.3 KB/s", "total": "1011.3 KB", "dur": "11:59:59"}

// visibleColumns returns the columns to show in a table room wide, each wide
// enough for its title in the language shown (colwidth.Fit) and for its
// figures, the texts as wide as there is room for, and, while the user has
// chosen none, without the first of autoHidden that do not fit at their
// narrowest, or leave 主机 too little (hostWidth, hostLeast). It is read again
// only after a change of the settings, language, theme, text size or room.
func (p *Page) visibleColumns(c *ui.Context, room float32) []ui.TableColumn {
	t := c.Theme()
	// Measured at the size the cells are drawn at, which a tablet's is not
	// the theme's.
	size, _ := env.TextStyle(c, env.TextBody)
	saved := t.FontSize
	t.FontSize = size
	defer func() { t.FontSize = saved }()
	if p.colsStale.Take() || room != p.colsRoom || size != p.colsSize {
		p.colsRoom, p.colsSize = room, size
		p.colsCache.Invalidate()
	}
	return p.colsCache.Get(c, func() []ui.TableColumn {
		set := p.e.API.Settings().ConnHiddenColumns
		p.hidden = make(map[string]bool, len(set))
		for _, id := range set {
			if id != columnsChosen {
				p.hidden[id] = true
			}
		}
		menu := env.Sizes(c).Control + 2*t.Space(2.5)
		for drop := 0; ; drop++ {
			cols := make([]ui.TableColumn, 0, len(allColumns))
			for _, col := range allColumns {
				col.Title = i18n.T(col.Title)
				if col.ID == "close" {
					col.Width = menu
				}
				if !p.hidden[col.ID] || col.ID == "host" || col.Fixed {
					cols = append(cols, col)
				}
			}
			for i := range cols {
				if w, ok := compactWidths[cols[i].ID]; !ok {
					continue
				} else if cols[i].Width > 0 {
					cols[i].Width = w
				} else {
					cols[i].MinWidth = w
				}
			}
			colwidth.Figures(c, colwidth.Fit(c, cols), widestFigures)
			if i := slices.IndexFunc(cols, isExit); i >= 0 && env.FormOf(c) == env.FormDesktop {
				cols[i].Width = max(cols[i].Width, nodeWidth(c)) // the text is enlarged
			}
			p.least = slices.Clone(cols)
			p.exitWant = 0
			if env.FormOf(c) == env.FormTablet {
				p.exitWant = exitWidth(c)
			}
			chosen := len(set) > 0
			// On a tablet, which has no tooltips, 进程 has room for its name:
			// 时长 goes after 规则 where that is enough, else 进程 is cut.
			if i := slices.IndexFunc(cols, isProcess); i >= 0 && env.FormOf(c) == env.FormTablet {
				least := cols[i].Width
				cols[i].Width = max(least, processWidth(c))
				if over := colsWidth(cols) - room; over > 0 && (chosen || drop > 0) {
					if j := slices.IndexFunc(cols, isDuration); !chosen && drop == 1 && j >= 0 && cols[j].Width >= over {
						p.hidden[cols[j].ID] = true
						continue
					}
					cols[i].Width = least
				}
			}
			spare := room - colsWidth(cols)
			// 规则 goes as soon as 主机 cannot have what it wants beside it.
			// On a computer 进程 and 时长 go too where 主机 has not hostLeast.
			tight := !chosen && drop == 0 && spare < hostWidth-compactWidths["host"] ||
				!chosen && drop < len(autoHidden) && env.FormOf(c) == env.FormDesktop && spare < hostLeast-compactWidths["host"]
			// On a tablet 时长 goes, the last of them, where 出口 then has room
			// for the groups and has none beside it.
			if i := slices.IndexFunc(cols, isDuration); i >= 0 && !chosen && drop == len(autoHidden)-1 && p.exitWant > 0 {
				none := func(spare float32) bool { return exitFirst(slices.Clone(cols), spare, p.exitWant) == spare }
				tight = tight || none(spare) && !none(spare+cols[i].Width)
			}
			if spare >= 0 && !tight {
				widen(cols, exitFirst(cols, spare, p.exitWant))
				return cols
			}
			if chosen || drop == len(autoHidden) {
				colwidth.Shrink(c, cols, room, "host", "process", "rule", "chain")
				return cols
			}
			p.hidden[autoHidden[drop]] = true
		}
	})
}

func isProcess(col ui.TableColumn) bool  { return col.ID == "process" }
func isDuration(col ui.TableColumn) bool { return col.ID == "dur" }
func isExit(col ui.TableColumn) bool     { return col.ID == "chain" }

// processWidth is 进程 with room for a name of 8 letters after its tile.
func processWidth(c *ui.Context) float32 {
	size, weight := env.TextStyle(c, env.TextBody)
	return colwidth.Weighted(c, "", size, weight, tileSize+tileGap+2*c.Theme().Space(2.5), "Telegram")
}

// columnsBeside returns the columns shown (visibleColumns) for a table room
// wide, the detail panel beside it: narrower, but none left out. ok is false
// where they do not fit even at their narrowest, or as the user dragged them.
func (p *Page) columnsBeside(room float32) (cols []ui.TableColumn, ok bool) {
	spare := room
	for _, col := range p.least {
		w := max(col.Width, col.MinWidth)
		if own, dragged := p.list.Columns.Widths[col.ID]; dragged && !col.Fixed {
			w = max(own, col.MinWidth)
		}
		spare -= w
	}
	if spare < 0 {
		return nil, false
	}
	cols = slices.Clone(p.least)
	widen(cols, exitFirst(cols, spare, p.exitWant))
	return cols, true
}

// nodeWidth is 出口 with room for a node of two Chinese characters and a
// number, as 东京 03; a character is as wide as its size.
func nodeWidth(c *ui.Context) float32 {
	node, _ := env.TextStyle(c, env.TextBodyStrong)
	return dotSize + exitGap + 2*node + textWidth(c, env.TextBodyStrong, " 03") + 2*c.Theme().Space(2.5) + 1
}

// exitWidth is nodeWidth with a group of four after it, as 节点选择. It does
// not follow the names listed: the columns would move as they change.
func exitWidth(c *ui.Context) float32 {
	group, _ := env.TextStyle(c, env.TextCaption)
	return nodeWidth(c) + exitGap + 4*group
}

// exitFirst widens 出口 to want where spare has room for that and for 主机 at
// hostLeast, and returns what is left; part of it would show no group.
func exitFirst(cols []ui.TableColumn, spare, want float32) float32 {
	host := slices.IndexFunc(cols, func(col ui.TableColumn) bool { return col.ID == "host" })
	exit := slices.IndexFunc(cols, isExit)
	if host < 0 || exit < 0 || want <= 0 {
		return spare
	}
	hostW, exitW := max(cols[host].MinWidth, hostLeast), max(cols[exit].Width, want)
	left := spare - (hostW - cols[host].MinWidth) - (exitW - cols[exit].Width)
	if left < 0 {
		return spare
	}
	cols[host].MinWidth, cols[exit].Width = hostW, exitW
	return left
}

// widen gives the columns of widened, in turn, what they want of spare.
func widen(cols []ui.TableColumn, spare float32) {
	for _, id := range widened {
		for i := range cols {
			if cols[i].ID != id {
				continue
			}
			width := &cols[i].Width
			want := allColumns[slices.IndexFunc(allColumns, func(c ui.TableColumn) bool { return c.ID == id })].Width
			if id == "host" {
				// It takes what the others leave: its least is what grows.
				width, want = &cols[i].MinWidth, hostWidth
			}
			more := max(0, min(spare, want-*width))
			*width += more
			spare -= more
		}
	}
}

// The size of a process's tile, of the icon in it and the space after it.
const (
	tileSize = 28
	iconSize = 20
	tileGap  = 8
)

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
		item := env.Item(m, i18n.T(col.Title)).Checked(!p.hidden[col.ID]).Disabled(col.ID == "host")
		if item.Chosen() {
			p.toggleColumn(col.ID)
		}
	}
	m.Separator()
	if env.Item(m, i18n.T("显示全部列")).Disabled(len(p.hidden) == 0).Chosen() {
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

// saveHidden persists the hidden columns in the settings: from then on they
// are the user's choice, whatever the page's width.
func (p *Page) saveHidden(hidden []string) {
	e := p.e
	if len(hidden) == 0 {
		hidden = []string{columnsChosen}
	}
	// Only this option is saved (app.EditSettings): the settings page, the
	// tray or an agent may be saving others at the same moment.
	e.Try(i18n.T("列设置没有保存"), func() error {
		return app.EditSettings(e.API, func(set *model.Settings) { set.ConnHiddenColumns = hidden })
	}, nil)
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e := p.e
	if a := e.Arg(env.Conns); a != "" {
		if q, ok := env.TakeQuery(a); ok { // the global search
			a = q
		}
		// The exit map opens the page filtered to one route (docs/exit-map.md §4).
		p.query, p.tab, p.paused, p.view = a, 0, false, 0
		p.sel = ""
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
	p.proxies = e.API.Proxies()
	p.colors = env.RouteColorsFor(c.Theme(), p.exits, p.nodes...)

	if env.PhoneUI && e.Phone {
		ui.Column(c).Fill().Children(func() {
			p.phoneView(c, running, active, closed)
		})
		p.form.View(c, e)
		return
	}
	nClosed := len(p.frozen.closed)
	ui.Column(c).Fill().Children(func() {
		e.Kit.Header(c, i18n.T("连接"), "", func() { p.tools(c, running, nActive, nClosed) })
		switch {
		case !running:
			p.stopped(c, st)
		case p.view == 1:
			p.topology(c, active, closed)
		default:
			p.body(c, active, closed)
		}
	})
	p.form.View(c, e)
}

// stopped is the page while the core does not run, with the way on: 启动内核,
// which turns while the core starts, or 导入订阅 where there is nothing to
// start it with, as in 代理.
func (p *Page) stopped(c *ui.Context, st model.Status) {
	e := p.e
	if !st.HasSubscriptions {
		e.Kit.Empty(c, "conns", i18n.T("还没有订阅"), "", func() {
			env.Button(c, env.Btn{Label: i18n.T("导入订阅"), OnClick: func() { e.Navigate(env.Subs, "import-url") }})
		})
		return
	}
	e.Kit.Empty(c, "conns", i18n.T("内核未启动"), "", func() {
		b := env.Btn{Kind: env.Primary, Label: i18n.T("启动内核"), OnClick: func() { e.Try(i18n.T("内核没有启动"), func() error { return e.StartCore(nil) }, nil) }}
		if st.Core == model.CoreStarting {
			b.Label, b.Busy, b.OnClick = i18n.T("启动中"), true, nil
		}
		env.Button(c, b)
	})
}

// lists returns the connection lists, frozen while paused, and how many are
// active. Both are read, the header counting each.
func (p *Page) lists(st model.Status) (active, closed []model.Connection, nActive int) {
	e := p.e
	p.pausedFlag.Store(p.paused)
	// The lists change with TopicConns only: a build for anything else
	// (typing, the pointer, a scroll) shows the ones held.
	if !p.paused && p.data.Take() {
		p.frozen.ok = false
	}
	if !p.frozen.ok {
		chains := e.API.ProxyChains()
		p.frozen.active = displayChains(foldCaptureConns(e.API.Connections()), chains)
		p.frozen.closed = displayChains(foldCaptureConns(e.API.ClosedConnections()), chains)
		p.frozen.ok = true
		p.exits, p.nodes = e.API.ExitRoutes(), exitNodes(p.frozen.active, p.frozen.closed)
		p.gen++
	}
	return p.frozen.active, p.frozen.closed, len(p.frozen.active)
}

// tools are the header's: the search, 暂停 and ⋯, then 活动 / 已关闭 (the
// topology's 速度 / 流量) and 列表 / 拓扑.
func (p *Page) tools(c *ui.Context, running bool, nActive, nClosed int) {
	pauseLabel, icon := i18n.T("暂停"), "pause"
	if p.paused {
		pauseLabel, icon = i18n.T("继续"), "play"
	}
	env.HeaderTools(c, env.Tools{
		Search:  &env.HeaderSearch{Query: &p.query, Placeholder: i18n.T("搜索连接")},
		Buttons: []env.Btn{{Icon: icon, Label: pauseLabel, Disabled: !running, OnClick: func() { p.paused = !p.paused }}},
		More:    func(m *ui.Menu) { p.moreMenu(m, running, nActive) },
		Left: func() {
			if p.view == 1 {
				// The topology weighs its bands by speed or by total bytes.
				env.Segment(c.Key("weight"), []string{i18n.T("速度"), i18n.T("流量")}, p.topo.byTotal, func(i int) {
					p.topo.byTotal = i
					c.Invalidate()
				}).Label(i18n.T("线宽依据"))
				return
			}
			env.Segment(c.Key("tab"), []string{i18n.Tf("活动 %d", nActive), i18n.Tf("已关闭 %d", nClosed)}, p.tab, func(i int) {
				p.tab = i
				c.Invalidate()
			}).Label(i18n.T("连接列表"))
		},
		Right: func() {
			if p.view == 0 {
				p.protoChip(c)
			}
			env.Segment(c.Key("view"), []string{i18n.T("列表"), i18n.T("拓扑")}, p.view, func(i int) {
				p.view = i
				c.Invalidate()
			}).Label(i18n.T("连接视图"))
		},
	})
}

// protoChip says which protocol alone is listed, and lists all again when
// clicked.
func (p *Page) protoChip(c *ui.Context) {
	if p.proto == 0 {
		return
	}
	label := i18n.T("仅 TCP")
	if p.proto == 2 {
		label = i18n.T("仅 UDP")
	}
	env.Button(c.Key("proto"), env.Btn{Kind: env.Secondary, Icon: "close", Label: label, OnClick: func() {
		p.proto = 0
		c.Invalidate()
	}})
}

// moreMenu is the header's ⋯: the filters and the export of the list, or
// what the topology shows, and 全部断开.
func (p *Page) moreMenu(m *ui.Menu, running bool, n int) {
	e := p.e
	if p.view == 1 {
		if env.Item(m, i18n.T("含已关闭")).Checked(p.topo.withClosed).Chosen() {
			p.topo.withClosed = !p.topo.withClosed
		}
		if env.Item(m, i18n.T("分端口")).Checked(p.topo.byPort).Chosen() {
			p.topo.byPort = !p.topo.byPort
		}
	} else {
		for i, label := range []string{i18n.T("全部协议"), i18n.T("仅 TCP"), i18n.T("仅 UDP")} {
			if env.Item(m, label).Checked(p.proto == i).Chosen() {
				p.proto = i
			}
		}
		m.Separator()
		filtered := strings.TrimSpace(p.query) != "" || p.proto != 0
		canCloseFiltered := running && p.tab == 0 && filtered && len(p.sorted.rows) > 0
		if env.Item(m, i18n.T("断开筛选结果")).Disabled(!canCloseFiltered).Chosen() {
			ids := make([]string, len(p.sorted.rows))
			for i, r := range p.sorted.rows {
				ids[i] = r.ID
			}
			e.Confirm(i18n.Tn(len(ids), "断开筛选出的 %d 个连接？", len(ids)), i18n.T("应用会按需自动重连。"), i18n.T("断开"), false, func() {
				p.sel = ""
				p.closeConns(ids)
			})
		}
		if env.Item(m, i18n.T("导出 CSV…")).Disabled(len(p.sorted.rows) == 0).Chosen() {
			p.exportCSV(append([]model.Connection(nil), p.sorted.rows...))
		}
	}
	m.Separator()
	if env.Item(m, i18n.T("全部断开")).Disabled(!running || n == 0).Chosen() {
		p.closeAll(n)
	}
}

// closeAll asks, then closes every connection.
func (p *Page) closeAll(n int) {
	e := p.e
	e.Confirm(i18n.Tn(n, "断开全部 %d 个连接？", n), i18n.T("应用会按需自动重连。"), i18n.T("断开"), false, func() {
		p.sel = ""
		e.Then(e.API.CloseAllConnections, func(err error) {
			if err != nil {
				e.Failed(i18n.T("连接没有断开"), err)
				return
			}
			p.dropPaused(func(string) bool { return true })
		})
	})
}

func (p *Page) body(c *ui.Context, active, closed []model.Connection) {
	src := active
	if p.tab == 1 {
		src = closed
	}
	rows := p.rows(src)
	if len(rows) == 0 {
		p.sel = ""
		p.empty(c)
		return
	}
	// The detail panel follows the connection's ID, not its row.
	p.selected = -1
	for i, r := range rows {
		if r.ID == p.sel {
			p.selected = i
		}
	}
	k, s := env.Tokens(c), env.Sizes(c)
	p.list.RowHeight = s.TableRow
	p.list.SelectionColor, p.list.SelectionTextColor = k.AccentSoft, k.Text
	p.list.Key = func(i int) any { return rows[i].ID }
	p.list.Label = func(i int) string { return rows[i].Host }
	p.list.CellMenu = func(m *ui.Menu, row, col int) { p.rowMenu(c, m, rows[row], p.tab == 0) }
	w, _ := c.Size()
	room := float32(w) - env.NavWidth(c) - 2*s.PagePad
	p.e.PaneSize(env.SizeConnsDetail, &p.detailW)
	panel := p.panelWidth(c)
	// The detail panel takes none of the columns away: it is beside the
	// table where they all fit there, else over the end of the table, which
	// stays as it is.
	p.cols = p.visibleColumns(c, room)
	narrow, beside := p.columnsBeside(room - panel - s.CardGap)
	open := p.selected >= 0
	if open && beside {
		p.cols = narrow
	}
	ui.Row(c).Grow(1).MinHeight(0).Gap(s.CardGap).AlignItems(ui.Stretch).Padding(0, s.PagePad, s.PagePad, s.PagePad).Children(func() {
		env.Card(c.Key("table-card")).Grow(1).MinWidth(0).Clip().Children(func() {
			env.TableHead(c, &p.list, nil)
			ui.Table(c.Key("table"), &p.list, p.cols, len(rows), func(row, col int) {
				p.cell(c, rows[row], p.cols[col])
			}).Grow(1).FillHeight().Label(i18n.T("连接"))
		})
		// The table has taken a click on another row by now.
		if p.selected < 0 || p.selected >= len(rows) {
			p.sel = ""
			return
		}
		p.sel = rows[p.selected].ID
		if p.detail(c, rows[p.selected], p.tab == 0, !beside); p.panelWidth(c) != panel || beside && !open {
			c.Invalidate() // the table was laid out for another width
		}
	})
}

// empty says why the list has no rows.
func (p *Page) empty(c *ui.Context) {
	switch {
	case strings.TrimSpace(p.query) != "":
		p.e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的连接", strings.TrimSpace(p.query)), "", nil)
	case p.proto != 0:
		p.e.Kit.Empty(c, "search", i18n.T("没有符合协议筛选的连接"), "", nil)
	case p.tab == 1:
		p.e.Kit.Empty(c, "conns", i18n.T("暂无已关闭连接"), i18n.T("只保留最近 500 条，退出 Lanflow 后清空。"), nil)
	default:
		p.e.Kit.Empty(c, "conns", i18n.T("暂无活动连接"), "", nil)
	}
}

// cell builds one cell for column col.
func (p *Page) cell(c *ui.Context, cn model.Connection, col ui.TableColumn) {
	q := strings.TrimSpace(p.query)
	k := env.Tokens(c)
	box := ui.Row(c).FillWidth().FillHeight().AlignItems(ui.Center)
	if col.Align == ui.End {
		box.Justify(ui.End)
	}
	// The line under the row: each cell draws its part, out to its edges.
	pad := c.Theme().Space(2.5)
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(ui.Rect{X: r.X - pad, Y: r.Y + r.H - 1, W: r.W + 2*pad, H: 1}, k.Hair, 0)
	})
	if cn.ID == p.sel {
		env.ChosenCell(c, box, pad, col.ID == p.cols[0].ID, col.ID == p.cols[len(p.cols)-1].ID)
	}
	box.Children(func() {
		switch col.ID {
		case "host":
			highlight(c, env.TextBodyStrong, cn.Host, q, k.Text).SingleLine().Shrink(1).Tooltip(cn.Host)
		case "process":
			ui.Row(c).Gap(tileGap).AlignItems(ui.Center).FillWidth().Children(func() {
				p.processTile(c, cn)
				highlight(c, env.TextBody, processDisplayName(cn), q, k.Text).SingleLine().Shrink(1).Tooltip(processTip(cn))
			})
		case "rule":
			highlight(c, env.TextCaption, ruleName(cn), q, k.Muted).SingleLine().Shrink(1).Tooltip(ruleTip(cn))
		case "chain":
			p.exit(c, cn, q)
		case "down":
			speed(c, cn.DownSpeed)
		case "up":
			speed(c, cn.UpSpeed)
		case "total":
			env.Num(c, env.TextBody, env.FmtBytes(cn.Download)).TextColor(k.Muted).SingleLine()
		case "dur":
			env.Num(c, env.TextBody, env.FmtDuration(duration(cn))).TextColor(k.Muted).SingleLine()
		case "close":
			p.rowButton(c, cn, p.tab == 0)
		}
	})
}

// highlight is env.Highlight at a text level.
func highlight(c *ui.Context, level env.TextLevel, text, q string, color ui.Color) ui.Element {
	size, weight := env.TextStyle(c, level)
	return env.Highlight(c, text, q, color).FontSize(size).FontWeight(weight)
}

// processTile is the application's icon, or a tile with its first letter.
func (p *Page) processTile(c *ui.Context, cn model.Connection) {
	if s := p.icons.Source(cn.ProcessPath); s != nil && cn.Process != "" {
		ui.Box(c).Size(tileSize, tileSize).Center().Shrink(0).Children(func() {
			ui.Image(c, s).Size(iconSize, iconSize).Shrink(0).Radius(4) // design-ok: 20 的应用图标，没有对应的圆角令牌
		})
		return
	}
	code := "?"
	for _, r := range cn.Process {
		code = strings.ToUpper(string(r))
		break
	}
	env.Tile(c, code)
}

// The size of a route's dot, and the space between it, the node and the groups.
const (
	dotSize = 8
	exitGap = 6
)

// exit is where a connection leaves: a dot in its route's color, the node,
// then the groups that chose it, where they fit whole. Groups that do not fit
// show in the node's place when they alone are what the search q found. A node
// too long keeps the number at its end.
func (p *Page) exit(c *ui.Context, cn model.Connection, q string) {
	k := env.Tokens(c)
	node, via := exitParts(cn)
	name := nodeName(node, cn)
	ui.Row(c).Gap(exitGap).AlignItems(ui.Center).FillWidth().Tooltip(env.Shown(chain(cn))).Children(func() {
		room := p.exitRoom(c)
		if node != "" {
			p.dot(c, node)
			room -= dotSize + exitGap
		}
		fits := via != "" && textWidth(c, env.TextBodyStrong, name)+exitGap+textWidth(c, env.TextCaption, via) <= room
		if !fits && contains(via, q) && !p.showsMatch(cn, name, q) {
			highlight(c, env.TextCaption, foundGroup(c, via, q, room), q, k.Muted).SingleLine().Shrink(1).MinWidth(0)
			return
		}
		shown := env.NodeName(c, highlight(c, env.TextBodyStrong, name, q, k.Text).SingleLine()).Shrink(1).MinWidth(0)
		if fits {
			shown.Shrink(0)
			highlight(c, env.TextCaption, via, q, k.Muted).SingleLine().Shrink(0)
		}
	})
}

// exitRoom is the width of the content of a cell of 出口.
func (p *Page) exitRoom(c *ui.Context) float32 {
	i := slices.IndexFunc(p.cols, isExit)
	if i < 0 {
		return 0
	}
	w := p.cols[i].Width
	if own, dragged := p.list.Columns.Widths[p.cols[i].ID]; dragged {
		w = own
	}
	return w - 2*c.Theme().Space(2.5)
}

// showsMatch reports whether q is in what the row of cn shows beside the
// groups of its exit, named name.
func (p *Page) showsMatch(cn model.Connection, name, q string) bool {
	return contains(name, q) || slices.ContainsFunc(p.cols, func(col ui.TableColumn) bool {
		switch col.ID {
		case "host":
			return contains(cn.Host, q)
		case "process":
			return contains(processDisplayName(cn), q)
		case "rule":
			return contains(ruleName(cn), q)
		}
		return false
	})
}

// foundGroup is the one of the groups via in which q is, from q on where the
// whole name is wider than room.
func foundGroup(c *ui.Context, via, q string, room float32) string {
	for _, g := range strings.Split(via, viaSep) {
		if contains(g, q) {
			via = g
			break
		}
	}
	lower := strings.ToLower(via)
	if textWidth(c, env.TextCaption, via) <= room || len(lower) != len(via) {
		return via
	}
	if i := strings.Index(lower, strings.ToLower(q)); i > 0 {
		return "…" + via[i:]
	}
	return via
}

// contains reports whether q, a search, is in s.
func contains(s, q string) bool {
	return q != "" && strings.Contains(strings.ToLower(s), strings.ToLower(q))
}

// textWidth is the width of s at a text level.
func textWidth(c *ui.Context, level env.TextLevel, s string) float32 {
	size, weight := env.TextStyle(c, level)
	return colwidth.Weighted(c, "", size, weight, 0, env.Shown(s))
}

// connCountry resolves the ISO country code of a connection's exit node:
// ProxySnapshot.ExitCountry first, then node-name guess.
func (p *Page) connCountry(cn model.Connection) string {
	node, _ := exitParts(cn)
	if node == "" || node == "DIRECT" || node == "REJECT" || node == "REJECT-DROP" {
		return ""
	}
	if cc := p.proxies.Proxies[node].ExitCountry; cc != "" {
		return cc
	}
	if at, ok := geo.FromName(node); ok && at.Country != "" {
		return at.Country
	}
	return ""
}

// dot marks a node's route, in the color the overview and the statistics
// give it.
func (p *Page) dot(c *ui.Context, node string) {
	key, _, _ := env.CanonicalRoute(node)
	ui.Box(c).Size(dotSize, dotSize).Shrink(0).Radius(env.RadiusFull).Background(p.colors[key]).AccessHidden(true)
}

// exitParts splits a connection's chain into the node it leaves through, ""
// when unknown, and the groups (and front hops) before it.
func exitParts(cn model.Connection) (node, via string) {
	chains := cn.Chains
	if cn.CaptureLeg && !cn.CaptureReturn {
		chains = cn.CaptureReturnChains
	}
	if len(chains) == 0 {
		return "", ""
	}
	return chains[len(chains)-1], strings.Join(chains[:len(chains)-1], viaSep)
}

// viaSep is between the groups of a chain.
const viaSep = " › "

// nodeName is what the exit of a connection reads.
func nodeName(node string, cn model.Connection) string {
	switch {
	case cn.CaptureLeg && !cn.CaptureReturn && node == "":
		return i18n.T("已解密")
	case node == "":
		return "—"
	case node == "DIRECT":
		return i18n.T("直连")
	case node == "REJECT" || node == "REJECT-DROP":
		return i18n.T("拒绝")
	}
	return node
}

// exitNodes are the nodes the lists leave through, sorted, so that each
// keeps its color as the rows move.
func exitNodes(lists ...[]model.Connection) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, cn := range l {
			if node, _ := exitParts(cn); node != "" && !seen[node] {
				seen[node] = true
				out = append(out, node)
			}
		}
	}
	slices.Sort(out)
	return out
}

func speed(c *ui.Context, v int64) {
	s := "—" // idle connections read as a dash, not a unit-less zero
	if v > 0 {
		s = env.FmtSpeed(v)
	}
	env.Num(c, env.TextBody, s).TextColor(env.Tokens(c).Muted).SingleLine()
}

// rowButton is a row's ⋯, with the row's menu.
func (p *Page) rowButton(c *ui.Context, cn model.Connection, active bool) {
	b := env.Button(c.Key("row-more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多操作")})
	env.Menu(c, b, func(m *ui.Menu) { p.rowMenu(c, m, cn, active) }, env.MenuOptions{End: true})
}

// rowMenu is the context menu of a row; it runs while the view builds, so
// c is the window's context.
func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, cn model.Connection, active bool) {
	if active {
		if env.Item(m, i18n.T("断开")).Chosen() {
			p.closeConn(cn.ID)
		}
		m.Separator()
	}
	if env.Item(m, i18n.T("此域名始终走…")).Chosen() {
		p.addRuleForHost(cn)
	}
	if env.Item(m, i18n.T("此程序始终走…")).Disabled(cn.Process == "").Chosen() {
		p.addRuleForProcess(cn)
	}
	// HTTPS 选择性解密 (docs/capture.md §7.2): the 抓包 page confirms;
	// only offered while 抓包 is enabled in the settings.
	if p.e.API.Settings().CaptureEnabled {
		if h := hostOnly(cn.Host); env.Item(m, i18n.T("解密此主机…")).Disabled(isIP(h)).Chosen() {
			p.e.Navigate(env.Capture, "add-host:"+h)
		}
		if env.Item(m, i18n.T("解密此程序…")).Disabled(cn.Process == "").Chosen() {
			p.e.Navigate(env.Capture, "add-app:"+cn.ProcessPath+"\n"+cn.Process)
		}
	}
	m.Separator()
	if env.Item(m, i18n.T("复制主机")).Chosen() {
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
