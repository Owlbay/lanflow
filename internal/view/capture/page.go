// Package capture is the 抓包 page (docs/capture.md §7.2): the switch with
// its timer (decrypt.go), the root certificate, the selection (editor.go),
// the list of requests (list.go, on a phone phone.go) and a read-only detail
// (headers, bodies, TLS, timing), masked by default.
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
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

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
	panelW  float32 // the panel's width this frame, 0 when it is the whole page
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
		cut     int64               // hidden: the records up to it
		all     []model.CaptureFlow // records, then connections
		rows    []model.CaptureFlow
	}

	// resultRoom is the widest 结果 seen, its texts resultSize large, up to the
	// rows from resultFor on (narrowResult).
	resultRoom, resultSize float32
	resultFor              *model.CaptureFlow
	// hostRoom is the width of the content of a cell of 请求.
	hostRoom float32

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
	on      []string // those left on, as their list has them
	ack     bool
	lanOK   string // AllowPrivate, one per line

	// the target check
	chk struct {
		sync.Mutex
		target  string
		running bool
		res     *model.CaptureCheck
	}

	turn turning // HTTPS 解密 on its way on or off (decrypt.go)

	// 清空记录 that can still be taken back (clearRecords): its Undo's key,
	// and the newest record it leaves out.
	clears   int
	clearKey string
	clearTop int64

	// on a phone (phone.go)
	plist     ui.ListState
	selTitle  string // the title of the detail pushed
	search    ui.Handle
	searching bool // the search field shows
	focus     bool // it takes the focus as it is drawn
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
	p.resultRoom, p.resultFor = 0, nil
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

// columns are the table's; hiddenColumns are left out, in this order, where
// they do not all fit. The detail shows what they do.
var (
	columns = []ui.TableColumn{
		{Title: "时间", ID: "time", Width: 78, Sortable: true},
		{Title: "程序", ID: "process", Width: 140, Sortable: true},
		{Title: "结果", ID: "result", Width: 136, Sortable: true},
		{Title: "请求", ID: "host", MinWidth: 150, Sortable: true},
		{Title: "大小", ID: "size", Width: 86, Align: ui.End, Sortable: true},
		{Title: "耗时", ID: "dur", Width: 76, Align: ui.End, Sortable: true},
		{ID: "more", Fixed: true},
	}
	hiddenColumns = []string{"dur", "size", "time", "process"}
)

// StatusText is the one-line state used by the sidebar and the tray: "解密中 · 2 个主机 · 1 个程序 · 剩余 12:34".
func StatusText(st model.CaptureStatus) string {
	if !st.Enabled {
		return i18n.T("解密已关闭")
	}
	parts := []string{i18n.T("解密中")}
	if st.Paused {
		parts[0] = i18n.Tf("已暂停（%s）", st.PauseReason)
	}
	parts = append(parts, selection(st)...)
	if r := Remaining(st.Until); r != "" {
		parts = append(parts, i18n.Tf("剩余 %s", r))
	}
	return strings.Join(parts, " · ")
}

// phone reports whether the page is laid out for a phone.
func (p *Page) phone() bool { return env.PhoneUI && p.e.Phone }

// View draws the page.
func (p *Page) View(c *ui.Context) {
	e := p.e
	st := e.API.CaptureStatus()
	if p.disabled(st) {
		ui.Column(c).Fill().Children(func() {
			e.Kit.Header(c, i18n.T("抓包"), "", nil)
			e.Kit.Empty(c, "capture", i18n.T("抓包未启用"), i18n.T("按域名或程序解密 HTTPS，查看请求和响应内容。"), func() {
				env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("启用抓包"), OnClick: func() {
					e.Run(func() error {
						return app.EditSettings(e.API, func(set *model.Settings) { set.CaptureEnabled = true })
					}, "")
				}})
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
	p.settleBodySearch(st)
	p.turn.settle(st)
	if p.phone() {
		p.phoneView(c, st)
	} else {
		p.wideView(c, st)
	}
	p.replayModal(c)
}

// disabled reports whether 抓包 is not turned on in the settings.
func (p *Page) disabled(st model.CaptureStatus) bool {
	return !st.Enabled && !p.e.API.Settings().CaptureEnabled
}

// wideView is the page on a computer and a tablet.
func (p *Page) wideView(c *ui.Context, st model.CaptureStatus) {
	z := env.Sizes(c)
	ui.Column(c).Fill().Children(func() {
		p.e.Kit.Header(c, i18n.T("抓包"), "", func() { env.HeaderTools(c, p.tools(st)) })
		if p.editing {
			ui.Scroll(c.Key("editor")).Grow(1).Basis(0).MinHeight(0).Padding(0, z.PagePad, z.PagePad, z.PagePad).Gap(24).
				Children(func() { p.editorView(c, st) })
			return
		}
		ui.Column(c.Key("list")).Grow(1).Basis(0).MinHeight(0).Padding(0, z.PagePad, z.PagePad, z.PagePad).Gap(z.CardGap).Children(func() {
			p.decryptSwitch(c, st)
			p.banners(c, st)
			p.body(c, st)
		})
	})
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

// settleBodySearch drops the hits of a body search the search field has
// moved on from, or whose records went with the decryption.
func (p *Page) settleBodySearch(st model.CaptureStatus) {
	q := strings.ToLower(strings.TrimSpace(p.query))
	p.bodySearch.Lock()
	b := &p.bodySearch
	stale := !b.running && (b.active || b.err != "") && (!st.Enabled || b.query != q)
	p.bodySearch.Unlock()
	if stale {
		p.clearBodySearch()
	}
}

// bodySearchable reports whether 搜正文 has something to look for and in,
// and whether one is under way.
func (p *Page) bodySearchable(st model.CaptureStatus) (can, running bool) {
	p.bodySearch.Lock()
	running = p.bodySearch.running
	p.bodySearch.Unlock()
	return st.Enabled && strings.TrimSpace(p.query) != "" && !running, running
}

// tools are the header's controls.
func (p *Page) tools(st model.CaptureStatus) env.Tools {
	more := func(m *ui.Menu) { p.menu(m, st) }
	if p.editing {
		done := env.Btn{Label: i18n.T("完成"), OnClick: func() { p.doneEditing(st) }}
		if !st.Settings.Acknowledged {
			// Only the first-run explanation shows, whose 继续 is primary.
			return env.Tools{Buttons: []env.Btn{done}, More: more}
		}
		return env.Tools{Primary: &done, More: more}
	}
	return env.Tools{
		Search: &env.HeaderSearch{Query: &p.query, Placeholder: i18n.T("搜索")},
		Buttons: []env.Btn{
			{Icon: "filter", Label: i18n.T("选择范围…"), OnClick: func() { p.edit(st.Settings) }},
			p.pauseButton(st),
		},
		More: more,
	}
}

// pauseButton stops recording, or takes it up again.
func (p *Page) pauseButton(st model.CaptureStatus) env.Btn {
	b := env.Btn{Icon: "pause", Label: i18n.T("暂停")}
	if st.Settings.NoRecord {
		b = env.Btn{Icon: "play", Label: i18n.T("继续")}
	}
	b.OnClick = func() {
		p.e.Run(func() error { return p.e.API.SetCaptureRecording(st.Settings.NoRecord) }, "")
	}
	return b
}

// menu fills the ⋯ menu.
func (p *Page) menu(m *ui.Menu, st model.CaptureStatus) {
	e := p.e
	can, running := p.bodySearchable(st)
	label := i18n.T("搜正文")
	if running {
		label = i18n.T("搜索中…")
	}
	if !p.editing {
		if env.Explain(env.Item(m, label), label, i18n.T("搜索请求头、响应头、正文和 WebSocket 文本消息")).Disabled(!can).Chosen() {
			p.startBodySearch(p.query)
		}
		if env.Item(m, i18n.T("只看已解密")).Checked(p.onlyDec).Chosen() {
			p.onlyDec = !p.onlyDec
		}
		m.Separator()
	}
	// While 清空记录 can be taken back the service still has what the page
	// leaves out, which an export would write.
	clearing := p.cut() > 0
	if env.Item(m, i18n.T("导出 HAR（不含正文）")).Disabled(!st.Enabled || clearing).Chosen() {
		p.exportHAR(false)
	}
	if env.Item(m, i18n.T("导出 HAR（含正文）…")).Disabled(!st.Enabled || clearing).Chosen() {
		e.Confirm(i18n.T("导出含正文的 HAR？"), i18n.T("正文中的凭据只对 JSON 与表单的常见字段打码，网页内容、GraphQL 变量、路径中的令牌不会打码；文件为明文。导出前请确认接收方可信。"),
			i18n.T("导出"), true, func() { p.exportHAR(true) })
	}
	m.Separator()
	noCA := st.CA == model.CANone
	if env.Item(m, i18n.T("导出根证书…")).Disabled(noCA).Chosen() {
		p.exportCA()
	}
	if env.Item(m, i18n.T("重新生成根证书…")).Disabled(noCA).Chosen() {
		body := i18n.T("会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。")
		if e.Mac || e.Windows { // where the system asks before it trusts a root
			body = i18n.T("会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。系统会要求登录密码，可能询问两次。")
		}
		e.Confirm(i18n.T("重新生成根证书？"), body, i18n.T("重新生成"), false,
			func() { e.Run(e.API.RegenerateCA, i18n.T("已重新生成根证书")) })
	}
	if env.DeleteItem(m, i18n.T("移除根证书并删除私钥…")).Disabled(noCA).Chosen() {
		e.Confirm(i18n.T("移除根证书？"), i18n.T("关闭解密，从系统信任中移除根证书，并删除私钥。再次开启需要重新安装。"), i18n.T("移除"), true,
			func() { e.Run(e.API.RemoveCACert, i18n.T("已移除根证书")) })
	}
	if env.Item(m, i18n.T("清空记录")).Danger().Disabled(st.Flows == 0 || clearing).Chosen() {
		p.clearRecords()
	}
}

// clearRecords empties the records, with 撤销 (specs/ui-redesign §6): the page
// leaves out those there are now, and the service drops the same ones once
// the notification goes. What comes meanwhile stays, and so do the
// connections in the list, which are not records.
func (p *Page) clearRecords() {
	e := p.e
	e.FlushUndo()
	var top int64
	for _, f := range e.API.CaptureFlows() {
		top = max(top, f.ID)
	}
	if top == 0 {
		return
	}
	p.clears++
	p.clearKey, p.clearTop = fmt.Sprint("capture:records:", p.clears), top
	p.clearBodySearch()
	e.Undoable(env.Undo{Key: p.clearKey, Title: i18n.T("抓包记录已清空"), Commit: func() error { return e.API.ClearCaptureFlows(top) }})
}

// cut is the newest record 清空记录 leaves out while it can be taken back, 0
// when nothing is left out.
func (p *Page) cut() int64 {
	if p.clearKey == "" || !p.e.Undoing(p.clearKey) {
		return 0
	}
	return p.clearTop
}

func (p *Page) banners(c *ui.Context, st model.CaptureStatus) {
	e := p.e
	place := env.BannerPlace{Gap: env.Sizes(c).CardGap}
	if p.editing {
		place.Gap = 8 // the editor's column of banners
	}
	var caMsg string
	var caActions func()
	switch st.CA {
	case model.CANone, model.CAUntrusted:
		caMsg = i18n.T("还没有安装 Lanflow 根证书：解密需要系统信任它（只装在当前用户下，有效期 90 天，不能为银行、登录等域名和任何 IP 签发证书）。")
		if st.CA == model.CAUntrusted {
			caMsg = i18n.T("系统尚未信任 Lanflow 根证书（可能取消了授权，或被设备管理策略禁止）。")
		}
		caActions = func() {
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("安装根证书"), OnClick: func() { e.Run(e.API.InstallCACert, "") }})
		}
	case model.CAExpiring:
		caMsg = i18n.T("根证书 7 天内过期，请重新生成。")
		caActions = func() {
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("重新生成"), OnClick: func() { e.Run(e.API.RegenerateCA, "") }})
		}
	}
	env.BannerSlot(c.Key("ca"), caMsg != "", place, "warn", caMsg, caActions)
	env.BannerSlot(c.Key("paused"), st.Enabled && st.Paused, place, "info", i18n.Tf("解密已暂停：%s。切回规则模式并运行内核后自动恢复。", st.PauseReason), nil)
	findMsg := i18n.T("高级设置中 find-process-mode 为 off，请求不显示所属程序。")
	if st.Apps > 0 {
		findMsg = i18n.T("按程序解密需要识别进程：高级设置中 find-process-mode 为 off，抓包期间已临时改为 strict。")
	}
	env.BannerSlot(c.Key("find-process"), !st.FindProcess, place, "info", findMsg, nil)
	env.BannerSlot(c.Key("error"), st.Error != "" && st.Error != p.turn.err, place, "error", st.Error, nil)
	n := len(st.LeftoverRoots)
	env.BannerSlot(c.Key("leftover"), n > 0, place, "warn", i18n.Tn(n, "系统信任库中还有 %d 个旧版 Lanflow 根证书。", n), func() {
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("清理旧证书"), OnClick: func() {
			e.Confirm(i18n.T("清理旧版根证书？"), i18n.T("会从系统信任库中移除，系统可能弹窗要求确认。"),
				i18n.T("清理"), true, func() { e.Run(e.API.RemoveCaptureLeftoverRoots, "") })
		}})
	})
	if p.editing {
		return
	}
	p.bodySearch.Lock()
	running, active, count, errText, q := p.bodySearch.running, p.bodySearch.active, p.bodySearch.count, p.bodySearch.err, p.bodySearch.query
	p.bodySearch.Unlock()
	clearSearch := func() {
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("清除正文搜索"), OnClick: p.clearBodySearch})
	}
	kind, msg, actions := "info", "", clearSearch
	switch {
	case running:
		msg, actions = i18n.Tf("正在搜索正文“%s”…", q), nil
	case errText != "":
		kind, msg = "error", i18n.Tf("正文搜索失败：%s", errText)
	case active:
		msg = i18n.Tf("正文搜索“%s”：命中 %d 条记录（同时保留地址匹配项）。", q, count)
	}
	env.BannerSlot(c.Key("search"), msg != "", place, kind, msg, actions)
}
