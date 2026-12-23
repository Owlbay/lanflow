// Package capture is the 抓包 page (docs/capture.md §7.2): the switch with
// its timer, the root certificate, the selection, the list of requests and
// a read-only detail (headers, bodies, TLS, timing), masked by default.
//
// Like Surge's 最近请求, the list shows every connection the core sees,
// decryption on or off; HTTPS content is only visible for the hosts and
// programs chosen for decryption, which is done from a row (解密此主机 /
// 解密此程序). Decrypted requests replace their connection in the list.
package capture

import (
	"fmt"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/capture/redact"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// defaultDetailWidth is the detail panel's width until the user drags it:
// about 40% of the room beside the sidebar, so that the list keeps its
// 主机 and 路径 at the minimum window size and the panel grows on a large
// one.
func defaultDetailWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	return min(max((w-200)*0.4, 360), 640)
}

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	query    string
	onlyDec  bool
	sort     ui.SortOrder
	list     ui.ListState
	selected int
	sel      int64 // selected row: a record ID, or a connection's negative ID
	tab      int   // detail tab
	reveal   bool  // show masked values (never remembered)
	// detailW is the detail panel's width, which the user drags its edge
	// to change (env.DetailEdge), remembered in the UI state, 0 = default;
	// wide shows the detail in the whole page, the list hidden.
	detailW float32
	wide    bool
	panelW  float32 // the panel's width this frame, 0 with wide
	icons   *procicon.Cache

	// connections shown as rows get stable negative IDs
	connIDs  map[string]int64
	nextConn int64
	conns    map[int64]model.Connection

	// data is set when the records or the connections changed; shown are
	// the rows, filtered and in order, for the data, search, filter and
	// order they were made for, so a build for anything else (typing in
	// a dialog, the pointer, a scroll) makes none of it again.
	data  *env.Stale
	shown struct {
		ok      bool
		query   string
		onlyDec bool
		paused  bool
		sort    ui.SortOrder
		bsGen   uint64
		all     []model.CaptureFlow // records, then connections
		rows    []model.CaptureFlow
	}

	// background body search
	bodySearch struct {
		sync.Mutex
		gen     uint64
		query   string
		running bool
		active  bool
		ids     map[int64]bool
		count   int
		err     string
	}

	det struct {
		sync.Mutex
		id      int64
		d       model.CaptureFlowDetail
		err     string
		loading bool
	}
	// bodies are the body previews of the detail held (body.go).
	bodies previewCache

	rp replayState // 重新发送 (replay.go)

	// async, when set, runs what spawn would start a goroutine for (tests).
	async func(fn func())

	// paused mirrors CaptureSettings.NoRecord for Wants (any goroutine)
	paused atomic.Bool

	// the selection editor
	editing bool
	domains string
	bypass  string
	autoOff string
	ports   string
	apps    []model.CaptureApp
	off     []string // built-in entries turned off
	ack     bool
	lanOK   string // AllowPrivate, one per line

	// the target check
	chk struct {
		sync.Mutex
		target  string
		running bool
		res     *model.CaptureCheck
	}

	cols colwidth.FittedCols
	fit  env.SearchFit
}

// New returns the page.
func New(e *env.Env) *Page {
	icons := e.ProcIcons
	if icons == nil {
		icons = procicon.New(e.API)
	}
	p := &Page{e: e, selected: -1, sort: ui.SortOrder{Column: "time", Descending: true}, icons: icons,
		data: env.Watch(e.API, app.TopicCapture, app.TopicConns, app.TopicStatus)}
	p.list.Sort = &p.sort
	p.list.Selected = &p.selected
	p.list.KeepOffset = true
	return p
}

// Topics are the service topics the view reads.
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicCapture, app.TopicConns, app.TopicProcIcons}
}

// Wants drops the connection stream while recording is paused, so the
// page does not redraw for it (the shell's topic gate).
func (p *Page) Wants(t app.Topic) bool {
	return t != app.TopicConns || !p.paused.Load()
}

// Hidden releases cached flow snapshots, decoded body previews/bitmaps and
// process icons when leaving the page or hiding the window.
func (p *Page) Hidden() {
	p.shown.ok, p.shown.all, p.shown.rows = false, nil, nil
	p.conns, p.connIDs = nil, nil
	p.bodies.reset(nil)
	p.det.Lock()
	p.det.id = 0
	p.det.d = model.CaptureFlowDetail{}
	p.det.err = ""
	p.det.Unlock()
	p.bodySearch.Lock()
	if !p.bodySearch.running {
		p.bodySearch.ids = nil
	}
	p.bodySearch.Unlock()
	if !p.rp.open {
		p.rp = replayState{}
	}
	if p.icons != p.e.ProcIcons {
		p.icons.Clear()
	}
}

var columns = []ui.TableColumn{
	{Title: "时间", ID: "time", Width: 80, Sortable: true},
	{Title: "程序", ID: "process", Width: 96, Sortable: true},
	{Title: "方法", ID: "method", Width: 70, Sortable: true},
	{Title: "状态", ID: "status", Width: 62, Align: ui.End, Sortable: true},
	{Title: "主机", ID: "host", MinWidth: 110, Sortable: true},
	{Title: "路径", ID: "path", MinWidth: 90, Sortable: true},
	{Title: "大小", ID: "size", Width: 86, Align: ui.End, Sortable: true},
	{Title: "耗时", ID: "dur", Width: 68, Align: ui.End, Sortable: true},
	{Title: "标记", ID: "flags", Width: 130},
}

// fitColumns returns the columns wide enough for their figures and, for the
// minimum window (1000 less the sidebar), narrow enough together.
func fitColumns(c *ui.Context) []ui.TableColumn {
	cols := colwidth.Fit(c, env.I18nColumns(columns))
	colwidth.Figures(c, cols, map[string]string{"time": "20:08:58", "method": "DELETE", "size": "1011.3 KB", "dur": "850 ms"})
	return colwidth.Shrink(c, cols, 1000-env.SidebarWidth, "process", "host", "path")
}

// Remaining formats the time left before the automatic turn-off.
func Remaining(until time.Time) string {
	if until.IsZero() {
		return ""
	}
	d := time.Until(until)
	if d < 0 {
		d = 0
	}
	// Count whole seconds up, so a fresh 30-minute window reads 30:00
	// whether or not the clock has ticked since it was set (Windows' clock
	// is coarse).
	d = (d + time.Second - 1).Truncate(time.Second)
	return fmt.Sprintf("%02d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

// StatusText is the one-line state used by the page, the sidebar and the
// tray: "解密中 · 2 个主机 · 1 个程序 · 剩余 12:34".
func StatusText(st model.CaptureStatus) string {
	if !st.Enabled {
		return i18n.T("解密已关闭")
	}
	parts := []string{i18n.T("解密中")}
	if st.Paused {
		parts[0] = i18n.Tf("已暂停（%s）", st.PauseReason)
	}
	if st.Domains > 0 {
		parts = append(parts, i18n.Tn(st.Domains, "%d 个主机", st.Domains))
	}
	if st.Apps > 0 {
		parts = append(parts, i18n.Tn(st.Apps, "%d 个程序", st.Apps))
	}
	if r := Remaining(st.Until); r != "" {
		parts = append(parts, i18n.Tf("剩余 %s", r))
	}
	return strings.Join(parts, " · ")
}

// View draws the page.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	st := e.API.CaptureStatus()
	if !st.Enabled && !e.API.Settings().CaptureEnabled {
		ui.Column(c).Fill().Children(func() {
			e.Kit.Header(c, i18n.T("抓包"), "", nil)
			e.Kit.Empty(c, "conns", i18n.T("抓包未启用"), i18n.T("开启后可按域名或程序解密 HTTPS 请求，查看请求与响应的完整内容。"), func() {
				ui.PrimaryButton(c, i18n.T("启用抓包")).OnClick(func() {
					e.Run(func() error {
						return app.EditSettings(e.API, func(set *model.Settings) { set.CaptureEnabled = true })
					}, i18n.T("已启用抓包"))
				})
			})
		})
		return
	}
	if a := e.Arg(env.Capture); a != "" {
		if q, ok := env.TakeQuery(a); ok { // the global search
			p.query = q
		} else {
			p.handleArg(a, st)
		}
		st = e.API.CaptureStatus()
	}
	padX := float32(24)
	p.list.RowHeight = 28 // DESIGN.md §4.3
	if e.Phone {
		padX, p.list.RowHeight = env.PhoneGap, 0
	}
	page := ui.Column(c).Fill()
	page.Children(func() {
		e.Kit.Header(c, i18n.T("抓包"), StatusText(st), func() { p.tools(c, page, st) })
		ui.Column(c).Padding(0, padX).Gap(8).Shrink(0).Children(func() { p.banners(c, st) })
		if p.editing {
			ui.Scroll(c).Grow(1).Padding(8, padX, 24, padX).Gap(24).Children(func() {
				if !st.Settings.Acknowledged {
					p.intro(c, t, st)
				}
				p.editor(c, t, st)
			})
			return
		}
		p.body(c, t, st)
	})
	p.replayModal(c, t)
}

func (p *Page) clearBodySearch() {
	p.bodySearch.Lock()
	changed := p.bodySearch.running || p.bodySearch.active || p.bodySearch.err != "" || p.bodySearch.query != ""
	p.bodySearch.query = ""
	p.bodySearch.running = false
	p.bodySearch.active = false
	p.bodySearch.ids = nil
	p.bodySearch.count = 0
	p.bodySearch.err = ""
	if changed {
		p.bodySearch.gen++
	}
	p.bodySearch.Unlock()
}

func (p *Page) startBodySearch(query string) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return
	}
	p.bodySearch.Lock()
	p.bodySearch.gen++
	p.bodySearch.query = q
	p.bodySearch.running = true
	p.bodySearch.active = false
	p.bodySearch.ids = nil
	p.bodySearch.count = 0
	p.bodySearch.err = ""
	p.bodySearch.Unlock()

	api, redraw := p.e.API, p.e.Redraw
	p.spawn(func() {
		ids, err := api.SearchCaptureBodies(q)
		p.bodySearch.Lock()
		if p.bodySearch.query == q {
			p.bodySearch.running = false
			p.bodySearch.gen++
			if err != nil {
				p.bodySearch.err = err.Error()
			} else {
				m := make(map[int64]bool, len(ids))
				for _, id := range ids {
					m[id] = true
				}
				p.bodySearch.ids = m
				p.bodySearch.count = len(ids)
				p.bodySearch.active = true
			}
		}
		p.bodySearch.Unlock()
		if redraw != nil {
			redraw()
		}
	})
}

func (p *Page) tools(c *ui.Context, page ui.Element, st model.CaptureStatus) {
	e := p.e
	search := ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索")).Label(i18n.T("搜索请求")).MinWidth(env.SearchMinWidth).Shrink(0)
	qNorm := strings.ToLower(strings.TrimSpace(p.query))
	p.bodySearch.Lock()
	bsRunning, bsActive, bsErr, bsQuery := p.bodySearch.running, p.bodySearch.active, p.bodySearch.err, p.bodySearch.query
	p.bodySearch.Unlock()
	if (bsActive || bsErr != "") && !bsRunning && qNorm != bsQuery {
		p.clearBodySearch()
	}
	bsLabel := i18n.T("搜正文")
	if bsRunning {
		bsLabel = i18n.T("搜索中…")
	}
	canSearchBody := st.Enabled && qNorm != "" && !bsRunning
	// A narrow window keeps 搜正文 in 更多, so that the header's status
	// text shows whole (docs/design.md §4).
	wide := env.TwoColumns(c)
	if wide {
		ui.Button(c, bsLabel).Disabled(!canSearchBody).
			Tooltip(i18n.T("在后台扫描请求/响应头、已解码正文和 WebSocket 文本消息")).
			OnClick(func() { p.startBodySearch(p.query) })
	}
	rec := !st.Settings.NoRecord
	recLabel, recTip := i18n.T("暂停记录"), i18n.T("暂停后不再跟踪连接、不再解密和保存请求，节省资源")
	if !rec {
		recLabel, recTip = i18n.T("继续记录"), i18n.T("恢复记录请求")
	}
	ui.Button(c, recLabel).Tooltip(recTip).OnClick(func() {
		e.Run(func() error { return e.API.SetCaptureRecording(!rec) }, "")
	})
	if st.Enabled {
		if !st.Until.IsZero() {
			ui.Button(c, i18n.T("延长 30 分钟")).OnClick(func() { e.Run(e.API.ExtendCapture, "") })
		}
		ui.Button(c, i18n.T("关闭解密")).OnClick(func() { e.Run(func() error { return e.API.SetCapture(false) }, i18n.T("已关闭解密")) })
	} else {
		// While editing 完成 is the primary button.
		enable := ui.Button
		if !p.editing {
			enable = ui.PrimaryButton
		}
		enable(c, i18n.T("开启解密")).Disabled(st.CA != model.CATrusted || (st.Domains == 0 && st.Apps == 0) || !st.Settings.Acknowledged).
			OnClick(func() { e.Run(func() error { return e.API.SetCapture(true) }, "") })
	}
	label, button := i18n.T("选择…"), ui.Button
	if p.editing {
		label = i18n.T("完成")
		if st.Settings.Acknowledged {
			// It saves; before that the explanation's 继续 is the primary.
			button = ui.PrimaryButton
		}
	}
	button(c, label).OnClick(func() {
		switch {
		case !p.editing:
			p.loadEditor(st.Settings)
			p.editing = true
		case !st.Settings.Acknowledged:
			// Only the first-run explanation shows: nothing to save.
			p.editing = false
		default:
			// 完成 saves what was edited; an invalid value keeps the
			// editor open with its message (save).
			p.save(st.Settings)
		}
	})
	more := ui.Button(c, "").Label(i18n.T("更多")).Tooltip(i18n.T("更多")).Children(func() { e.Kit.Icon(c, "more", 14) })
	p.fit.Fit(c, page, i18n.T("抓包"), StatusText(st), p.query, search, more, 150, 0)
	more.Menu(func(m *ui.Menu) {
		if !wide && m.Item(bsLabel).Disabled(!canSearchBody).Chosen() {
			p.startBodySearch(p.query)
		}
		if m.Item(i18n.T("只看已解密")).Checked(p.onlyDec).Chosen() {
			p.onlyDec = !p.onlyDec
		}
		m.Separator()
		if m.Item(i18n.T("导出 HAR（不含正文）")).Disabled(!st.Enabled).Chosen() {
			p.exportHAR(false)
		}
		if m.Item(i18n.T("导出 HAR（含正文）…")).Disabled(!st.Enabled).Chosen() {
			e.Confirm(i18n.T("导出含正文的 HAR？"), i18n.T("正文中的凭据只对 JSON 与表单的常见字段打码，网页内容、GraphQL 变量、路径中的令牌不会打码；文件为明文。导出前请确认接收方可信。"),
				i18n.T("导出"), true, func() { p.exportHAR(true) })
		}
		m.Separator()
		if m.Item(i18n.T("清空记录")).Disabled(st.Flows == 0).Chosen() {
			p.sel = 0
			p.clearBodySearch()
			e.Run(e.API.ClearCaptureFlows, "")
		}
		m.Separator()
		if m.Item(i18n.T("导出根证书…")).Disabled(st.CA == model.CANone).Chosen() {
			p.exportCA()
		}
		if m.Item(i18n.T("重新生成根证书…")).Disabled(st.CA == model.CANone).Chosen() {
			e.Confirm(i18n.T("重新生成根证书？"), i18n.T("会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。"), i18n.T("重新生成"), false,
				func() { e.Run(e.API.RegenerateCA, i18n.T("已重新生成根证书")) })
		}
		if m.Item(i18n.T("移除根证书并删除私钥…")).Disabled(st.CA == model.CANone).Chosen() {
			e.Confirm(i18n.T("移除根证书？"), i18n.T("会关闭解密，从系统信任中移除澜流根证书并删除私钥。下次开启解密需要重新安装。"), i18n.T("移除"), true,
				func() { e.Run(e.API.RemoveCACert, i18n.T("已移除根证书")) })
		}
	})
}

func (p *Page) banners(c *ui.Context, st model.CaptureStatus) {
	e := p.e
	switch st.CA {
	case model.CANone, model.CAUntrusted:
		msg := i18n.T("还没有安装澜流根证书：解密需要系统信任它（只装在当前用户下，有效期 90 天，不能为银行、登录等域名和任何 IP 签发证书）。")
		if st.CA == model.CAUntrusted {
			msg = i18n.T("系统尚未信任澜流根证书（可能取消了授权，或被设备管理策略禁止）。")
		}
		e.Kit.Banner(c, "warn", msg, func() {
			ui.Button(c, i18n.T("安装根证书")).OnClick(func() { e.Run(e.API.InstallCACert, i18n.T("根证书已安装并受信任")) })
		})
	case model.CAExpiring:
		e.Kit.Banner(c, "warn", i18n.T("根证书 7 天内过期，请重新生成。"), func() {
			ui.Button(c, i18n.T("重新生成")).OnClick(func() { e.Run(e.API.RegenerateCA, i18n.T("已重新生成根证书")) })
		})
	}
	if st.Enabled && st.Paused {
		e.Kit.Banner(c, "info", i18n.Tf("解密已暂停：%s。切回规则模式并运行内核后自动恢复。", st.PauseReason), nil)
	}
	if !st.FindProcess {
		msg := i18n.T("高级设置中 find-process-mode 为 off，请求不显示所属程序。")
		if st.Apps > 0 {
			msg = i18n.T("按程序解密需要识别进程：高级设置中 find-process-mode 为 off，抓包期间已临时改为 strict。")
		}
		e.Kit.Banner(c, "info", msg, nil)
	}
	if st.Error != "" {
		e.Kit.Banner(c, "error", st.Error, nil)
	}
	if len(st.LeftoverRoots) > 0 {
		n := len(st.LeftoverRoots)
		e.Kit.Banner(c, "warn", i18n.Tn(n, "检测到 %d 个旧版澜流根证书仍留在系统信任库中（之前安装的残留）。", n), func() {
			ui.Button(c, i18n.T("清理旧证书")).OnClick(func() {
				e.Confirm(i18n.T("清理旧版根证书？"),
					i18n.T("会从当前用户的系统信任库中移除不再使用的旧版澜流根证书（系统可能弹窗要求确认）。"),
					i18n.T("清理"), true, func() {
						e.Run(e.API.RemoveCaptureLeftoverRoots, i18n.T("已清理旧根证书"))
					})
			})
		})
	}
	if !p.editing {
		if !st.Enabled {
			p.bodySearch.Lock()
			hasBS := !p.bodySearch.running && (p.bodySearch.active || p.bodySearch.err != "")
			p.bodySearch.Unlock()
			if hasBS {
				p.clearBodySearch()
			}
		}
		p.bodySearch.Lock()
		bsRunning, bsActive, bsCount, bsErr, bsQ := p.bodySearch.running, p.bodySearch.active, p.bodySearch.count, p.bodySearch.err, p.bodySearch.query
		p.bodySearch.Unlock()
		switch {
		case bsRunning:
			e.Kit.Banner(c, "info", i18n.Tf("正在后台搜索正文“%s”…", bsQ), nil)
		case bsErr != "":
			e.Kit.Banner(c, "error", i18n.Tf("正文搜索失败：%s", bsErr), func() {
				ui.Button(c, i18n.T("清除正文搜索")).OnClick(func() { p.clearBodySearch() })
			})
		case bsActive:
			e.Kit.Banner(c, "info", i18n.Tf("正文搜索“%s”：命中 %d 条记录（同时保留地址匹配项）。", bsQ, bsCount), func() {
				ui.Button(c, i18n.T("清除正文搜索")).OnClick(func() { p.clearBodySearch() })
			})
		}
	}
}

// ---- list ----

// rows returns the records and, unless only decrypted ones are asked for
// or recording is paused, the connections, filtered by the search and in
// the table's order.
func (p *Page) rows(paused bool) []model.CaptureFlow {
	sh := &p.shown
	q := strings.ToLower(strings.TrimSpace(p.query))
	p.bodySearch.Lock()
	bsActive := p.bodySearch.active && !p.bodySearch.running && p.bodySearch.query == q
	bsIDs := p.bodySearch.ids
	bsGen := p.bodySearch.gen
	p.bodySearch.Unlock()

	withConns := !p.onlyDec && !paused
	fresh := p.data.Take()
	if fresh || !sh.ok || withConns != (!sh.onlyDec && !sh.paused) {
		sh.all = p.e.API.CaptureFlows()
		if withConns {
			sh.all = append(sh.all, p.connRows()...)
		}
		fresh = true
	}
	if !fresh && sh.query == q && sh.onlyDec == p.onlyDec && sh.paused == paused && sh.sort == p.sort && sh.bsGen == bsGen {
		return sh.rows
	}
	sh.ok, sh.query, sh.onlyDec, sh.paused, sh.sort, sh.bsGen = true, q, p.onlyDec, paused, p.sort, bsGen
	out := make([]model.CaptureFlow, 0, len(sh.all))
	for _, f := range sh.all {
		if p.onlyDec && !f.Has(model.FlowDecrypted) {
			continue
		}
		if q != "" {
			sumHit := strings.Contains(strings.ToLower(f.Host+" "+f.Path+" "+f.Method+" "+f.Process+" "+strconv.Itoa(f.Status)+" "+f.Error), q)
			bodyHit := bsActive && f.ID > 0 && bsIDs[f.ID]
			if !sumHit && !bodyHit {
				continue
			}
		}
		out = append(out, f)
	}
	less := func(a, b model.CaptureFlow) bool {
		switch p.sort.Column {
		case "process":
			return a.Process < b.Process
		case "method":
			return a.Method < b.Method
		case "status":
			return a.Status < b.Status
		case "host":
			return a.Host < b.Host
		case "path":
			return a.Path < b.Path
		case "size":
			return a.RespSize < b.RespSize
		case "dur":
			return a.DurationMs < b.DurationMs
		}
		// time: records and connections (negative IDs) interleave by start
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		return a.ID < b.ID
	}
	sort.SliceStable(out, func(i, j int) bool {
		if p.sort.Descending {
			return less(out[j], out[i])
		}
		return less(out[i], out[j])
	})
	sh.rows = out
	return out
}

func (p *Page) body(c *ui.Context, t *ui.Theme, st model.CaptureStatus) {
	e := p.e
	p.paused.Store(st.Settings.NoRecord)
	rows := p.rows(st.Settings.NoRecord)
	if len(rows) == 0 {
		switch {
		case st.Settings.NoRecord:
			e.Kit.Empty(c, "conns", i18n.T("记录已暂停"), i18n.T("不跟踪连接，解密进程原样转发、不保存请求。点「继续记录」恢复。"), nil)
		case strings.TrimSpace(p.query) != "":
			e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的请求", strings.TrimSpace(p.query)), "", nil)
		case p.onlyDec:
			e.Kit.Empty(c, "conns", i18n.T("还没有解密的请求"), i18n.T("在列表中右键一个请求选择「解密此主机」或「解密此程序」，之后的请求会显示完整内容。"), nil)
		default:
			e.Kit.Empty(c, "conns", i18n.T("等待请求"), i18n.T("本机发出的请求会出现在这里。选中一个可以解密它的主机或程序，查看 HTTPS 内容。"), nil)
		}
		return
	}
	p.selected = -1
	for i, r := range rows {
		if r.ID == p.sel {
			p.selected = i
		}
	}
	p.list.Key = func(i int) any { return rows[i].ID }
	p.list.Label = func(i int) string { return rows[i].Host + redact.Path(rows[i].Path) }
	p.list.CellMenu = func(m *ui.Menu, row, col int) { p.rowMenu(c, m, rows[row], st) }
	cols := p.cols.Get(c, func() []ui.TableColumn { return fitColumns(c) })
	if p.wide && p.selected < 0 {
		p.wide = false
	}
	ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
		if !p.wide {
			ui.Table(c.Key("table"), &p.list, cols, len(rows), func(row, col int) {
				p.cell(c, t, rows[row], cols[col].ID)
			}).Grow(1).FillHeight().Label(i18n.T("请求"))
		}
		if p.selected >= 0 && p.selected < len(rows) {
			p.sel = rows[p.selected].ID
		} else {
			p.sel, p.wide = 0, false
		}
		switch {
		case p.sel < 0:
			p.connDetail(c, t, rows[p.selected], st)
		case p.sel > 0:
			p.detail(c, t, rows[p.selected])
		}
	})
}

func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, f model.CaptureFlow, st model.CaptureStatus) {
	if f.ID < 0 {
		p.decryptItems(m, f, st)
		m.Separator()
	}
	if f.ID > 0 && f.Method != "" {
		if m.Item(i18n.T("重新发送")).Chosen() {
			p.openReplay(f.ID, true)
		}
		if m.Item(i18n.T("编辑并重新发送…")).Chosen() {
			p.openReplay(f.ID, false)
		}
		m.Separator()
	}
	if m.Item(i18n.T("复制 URL")).Disabled(f.Method == "").Chosen() {
		c.WriteClipboard(flowURL(f, true))
		p.e.Toast(i18n.T("已复制（查询参数中的凭据已打码）"), false)
	}
	if m.Item(i18n.T("复制主机")).Chosen() {
		c.WriteClipboard(f.Host)
		p.e.Toast(i18n.T("已复制"), false)
	}
}

func flowURL(f model.CaptureFlow, masked bool) string {
	scheme := f.Scheme
	if scheme == "" {
		scheme = "https"
	}
	host := f.Host
	if f.Port > 0 && !(scheme == "https" && f.Port == 443) && !(scheme == "http" && f.Port == 80) {
		host += ":" + strconv.Itoa(f.Port)
	}
	path := f.Path
	if masked {
		path = redact.Path(path)
	}
	return scheme + "://" + host + path
}

func (p *Page) cell(c *ui.Context, t *ui.Theme, f model.CaptureFlow, col string) {
	muted := t.TextMuted
	on := f.ID == p.sel && p.list.Emphasized(c)
	if on {
		// Muted grey is unreadable on the chosen row's accent. Without the
		// focus the row is gray and the text keeps its own color.
		muted = t.AccentText
	}
	switch col {
	case "time":
		ui.Text(c, f.Start.Format("15:04:05")).FontFeatures("tnum").TextColor(muted).SingleLine()
	case "process":
		ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
			if f.Process != "" {
				p.icons.Draw(c, t, f.ProcessPath, procicon.Size)
			}
			name := f.Process
			if name == "" {
				name = "—"
			}
			ui.Text(c, name).TextColor(muted).SingleLine().Shrink(1)
		})
	case "method":
		m := ui.Text(c, env.Dash(f.Method)).SingleLine()
		if f.Method != "" {
			m.Tooltip(f.Method) // OPTIONS and CONNECT are cut
		}
	case "status":
		s := "—"
		col := muted
		if f.Status > 0 {
			s = strconv.Itoa(f.Status)
			switch {
			case on: // red and dark text are unreadable on the accent
			case f.Status >= 400:
				col = env.StatusText(t, t.Danger)
			default:
				col = t.Text
			}
		}
		ui.Text(c, s).FontFeatures("tnum").TextColor(col)
	case "host":
		ui.Text(c, f.Host).SingleLine()
	case "path":
		ui.Text(c, env.Dash(redact.Path(f.Path))).TextColor(muted).SingleLine()
	case "size":
		ui.Text(c, env.FmtBytes(f.RespSize)).FontFeatures("tnum").SingleLine()
	case "dur":
		if !f.Done {
			ui.Spinner(c).Size(10, 10).Label(i18n.T("进行中"))
			return
		}
		ui.Text(c, fmtDur(f.DurationMs)).FontFeatures("tnum").TextColor(muted).SingleLine()
	case "flags":
		var tips []string
		for _, fl := range f.Flags {
			if txt, _ := flagText(fl); txt != "" {
				tips = append(tips, txt)
			}
		}
		row := ui.Row(c).Gap(4).AlignItems(ui.Center)
		if len(tips) > 0 {
			row.Tooltip(strings.Join(tips, " · "))
		}
		row.Children(func() {
			if on {
				// The tags' own colors are unreadable on the accent.
				ui.Text(c, strings.Join(tips, " · ")).FontSize(12).TextColor(muted).SingleLine()
				return
			}
			for _, fl := range f.Flags {
				if txt, kind := flagText(fl); txt != "" {
					p.e.Kit.Tag(c, txt, kind)
				}
			}
		})
	}
}

func flagText(fl string) (string, string) {
	switch fl {
	case model.FlowPassthrough:
		return i18n.T("透传"), "gray"
	case model.FlowPinned:
		return i18n.T("证书固定"), "orange"
	case model.FlowECH:
		return "ECH", "gray"
	case model.FlowUpstreamBad:
		return i18n.T("上游证书无效"), "orange"
	case model.FlowClientCert:
		return i18n.T("客户端证书"), "orange"
	case model.FlowWebSocket:
		return "WS", "accent"
	case model.FlowTruncated:
		return i18n.T("已截断"), "gray"
	case model.FlowLoop:
		return i18n.T("回环"), "red"
	case model.FlowNotLocal:
		return i18n.T("非本机"), "red"
	case model.FlowUnknown:
		return i18n.T("未知协议"), "gray"
	case flowConn:
		return i18n.T("未解密"), "gray"
	}
	return "", ""
}
