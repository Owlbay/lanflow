// Package logs is the 日志 page (docs/design.md §5.5): the core's log, or
// Lanflow's own run log, in a virtualized monospace list with level filter,
// search, pause, clear (with 撤销) and follow-bottom; its ⋯ menu also exports the
// diagnostics bundle.
package logs

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

var (
	levels     = []string{"debug", "info", "warning", "error"}
	levelNames = map[string]string{"debug": "调试", "info": "信息", "warning": "警告", "error": "错误"}
	levelRank  = map[string]int{"debug": 0, "info": 1, "warning": 2, "error": 3}
	levelKinds = map[string]string{"debug": "gray", "warning": "orange", "error": "red"}
)

// typeMax is the longest type a line's "[TCP] " may name to get the column
// of its own, and widestType what that column is measured by.
const (
	typeMax    = 8
	widestType = "Provider"
)

// lineGap is between the columns of a line.
const lineGap = 12

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	query  string
	search ui.Handle // the search field, focused by ⌘F
	// searching shows a phone's search field, and focus has it take the
	// keyboard once it is there.
	searching, focus bool
	// toEnd has a phone's list, left while it showed its end, show it again:
	// the scroll position the shell keeps is that of an older end.
	toEnd            bool
	level            int  // index into levels of the lowest level shown
	debug            bool // 显示调试日志: 全部 takes the debug lines in
	clears           [2]clearing
	cleared          int // how many 清空 there were, to name each
	paused           bool
	pausedAtom       atomic.Bool  // mirrors paused for Wants (any goroutine)
	pausedAtSeq      uint64       // sequence number (base+len) when paused
	pausedLastCursor uint64       // last API log cursor checked while paused
	pausedUnread     int          // unread new log entries since paused
	pausedTicks      atomic.Int64 // TopicLogs ticks dropped while paused
	logsWatch        *env.Stale   // tracks TopicLogs arrivals without polling API.Logs while paused
	frozen           []model.LogEntry
	list             ui.ListState
	// track numbers the entries of each source (0 core, 1 app), so a line
	// keeps its identity as older ones leave the full buffer; endSeq is
	// the number after the last entry there was when the list last
	// showed its end.
	// showed its end, per source.
	track  [2]tracker
	endSeq [2]uint64
	// vis caches which entries the level filter and the search show.
	vis    visCache
	source int  // 0 = the core's log, 1 = Lanflow's own
	loaded bool // level/source restored from API.UIState
	// wrap breaks long lines over several rows instead of cutting them
	// at the window's edge (⋯ 自动换行).
	wrap bool
	// colMetrics caches timeW and levelW keyed by (lang, locale, theme.Font, theme.FontSize)
	// so steady-state frames avoid locking colwidth.measureMu or allocating slices.
	colMetrics struct {
		ok     bool
		lang   string
		locale string
		font   string
		size   float32
		mono   float32
		timeW  float32
		levelW float32
		typeW  float32
	}
}

// isApp reports whether Lanflow's own log is shown.
func (p *Page) isApp() bool { return p.source == 1 }

// Hidden releases cached filtered indices and non-paused snapshots when hidden.
func (p *Page) Hidden() {
	p.toEnd = p.list.AtEnd()
	if !p.paused {
		p.frozen = nil
	}
	p.vis = visCache{}
	p.track[0].prev = nil
	p.track[1].prev = nil
}

// tracker numbers the entries of a log that only gives its newest ones
// (API.Logs: at most 1000, oldest first, no sequence numbers): base is the
// number of all[0], so all[i] is entry base+i for as long as it is held.
// It finds how many entries left the front by lining the previous
// snapshot up with the new one.
type tracker struct {
	prev []model.LogEntry
	base uint64
}

func sameEntry(a, b model.LogEntry) bool {
	return a.Time.Equal(b.Time) && a.Level == b.Level && a.Payload == b.Payload
}

// follow takes the log as it is now and returns the number of all[0].
// When no part of the previous snapshot is found at the start of all (the
// log was cleared, or everything held was replaced), the numbers go on
// after the previous ones, so that none is used twice.
func (k *tracker) follow(all []model.LogEntry) uint64 {
	prev := k.prev
	k.prev = all
	if len(prev) == 0 {
		return k.base
	}
	// Most builds find the log as it was (a scroll, the pointer): the same
	// length between the same two ends is taken as that, without going
	// through every entry.
	if n := len(all); n == len(prev) && sameEntry(prev[0], all[0]) && sameEntry(prev[n-1], all[n-1]) {
		return k.base
	}
	// The smallest shift d for which prev[d:] is the start of all.
	for d := 0; d < len(prev); d++ {
		rest := prev[d:]
		if len(rest) > len(all) || !sameEntry(rest[0], all[0]) || !sameEntry(rest[len(rest)-1], all[len(rest)-1]) {
			continue
		}
		same := true
		for i := range rest {
			if !sameEntry(rest[i], all[i]) {
				same = false
				break
			}
		}
		if same {
			k.base += uint64(d)
			return k.base
		}
	}
	k.base += uint64(len(prev))
	return k.base
}

// visCache is the entries shown, as indexes into the log, for the log,
// level and search it was made for.
type visCache struct {
	ok          bool
	source      int
	base        uint64
	n           int
	level       int
	query       string
	first, last model.LogEntry
	idx         []int
	counts      [4]int // per-level counts of what the search finds (debug/info/warning/error)
	longest     string
	// Cached direct measurement of longest in the list's monospace 12pt font,
	// avoiding the global colwidth.measureCache for dynamic log payloads.
	msgOK      bool
	msgW       float32
	msgLongest string
	msgFont    string
	msgSize    float32
	msgLang    string
	msgLocale  string
}

// New returns the page.
func New(e *env.Env) *Page {
	p := &Page{
		e:         e,
		level:     levelRank["info"], // 级别：信息 by default (docs/design.md §5.5)
		logsWatch: env.Watch(e.API, app.TopicLogs),
	}
	p.list.FollowEnd = true
	return p
}

// minLevel returns the lowest level shown.
func (p *Page) minLevel() int { return p.level }

// restore loads the remembered level filter, source and line wrapping
// once (model.UIState.LogLevel / LogSource / LogWrap).
func (p *Page) restore() {
	if p.loaded {
		return
	}
	p.loaded = true
	u := p.e.API.UIState()
	if r, ok := levelRank[u.LogLevel]; ok {
		p.level = r
		p.debug = r == 0
	}
	if u.LogSource == "app" {
		p.source = 1
	}
	p.wrap = u.LogWrap
}

// persist remembers the level filter, source and line wrapping off the
// UI thread, keeping what other pages store in the UI state.
func (p *Page) persist() {
	level, source := levels[min(p.level, len(levels)-1)], "core"
	if p.isApp() {
		source = "app"
	}
	wrap := p.wrap
	p.e.SaveUIState("logs", func(u *model.UIState) {
		u.LogLevel, u.LogSource, u.LogWrap = level, source, wrap
	})
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e := p.e
	phone := env.PhoneUI && e.Phone
	p.restore()
	if q, ok := env.TakeQuery(e.Arg(env.Logs)); ok { // the global search
		p.query = q
	}
	// Paused, the log is neither read nor numbered again: the frozen copy
	// and its numbers stand.
	p.pausedAtom.Store(p.paused)
	var all []model.LogEntry
	if p.paused && p.frozen != nil {
		all = p.frozen
		p.refreshPausedUnread()
	} else {
		all = p.entries()
		p.track[p.source].follow(all)
		p.frozen = nil
		if p.logsWatch != nil {
			p.logsWatch.Take()
		}
		if p.paused {
			p.frozen = all
			if p.frozen == nil {
				p.frozen = []model.LogEntry{}
			}
			p.pausedAtSeq = p.track[p.source].base + uint64(len(all))
			cur := p.since(p.source, 0, 0).Cursor
			p.pausedLastCursor = cur
			p.pausedUnread = 0
			p.pausedTicks.Store(0)
		} else {
			p.pausedAtSeq = 0
			p.pausedLastCursor = 0
			p.pausedUnread = 0
			p.pausedTicks.Store(0)
		}
	}
	base := p.track[p.source].base
	vis := p.visible(all, base)

	ui.Column(c).Fill().Children(func() {
		if phone {
			p.phoneTools(c)
		} else {
			e.Kit.Header(c, i18n.T("日志"), "", func() { env.HeaderTools(c, p.headerTools(c, all, vis)) })
		}
		if p.paused {
			p.pausedBanner(c, p.pausedUnread)
		}
		ui.Column(c).Grow(1).Basis(0).MinHeight(0).Children(func() {
			if len(vis) == 0 {
				p.noLines(c)
				return
			}
			// The list runs on under a phone's floating bar of tabs, its
			// last row clear of it.
			room, below := float32(0), env.Sizes(c).PagePad
			if phone {
				if room = env.BarRoom(c); room > 0 {
					below = 0
				}
			}
			side := env.Sizes(c).PagePad
			env.Card(c).Grow(1).Basis(0).MinHeight(0).Margin(0, side, below, side).Clip().Children(func() {
				p.lines(c, all, vis, base, room)
			})
			atEnd := p.list.AtEnd()
			end := base + uint64(len(all))
			if atEnd {
				p.endSeq[p.source] = end
				return
			}
			label := i18n.T("回到底部")
			if end > p.endSeq[p.source] {
				label = i18n.T("回到底部（有新日志）")
			}
			b := env.Button(c, env.Btn{Kind: env.Secondary, Icon: "down", Label: label,
				OnClick: func() { p.list.ScrollToEnd() }})
			env.KeepClear(c, b)
			env.Elevate(c, b, env.ElevPopup).Attach(ui.AnchorBottom, ui.AnchorBottom).Bottom(room + below + 14)
		})
	})
}

// noLines says why there is no line to show.
func (p *Page) noLines(c *ui.Context) {
	e := p.e
	if q := strings.TrimSpace(p.query); q != "" {
		e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的日志", q), "", nil)
		return
	}
	why := ""
	if !p.paused && !p.isApp() {
		if core := e.API.Status().Core; core != model.CoreRunning && core != model.CoreStarting {
			why = i18n.T("内核未启动")
		}
	}
	e.Kit.Empty(c, "logs", i18n.T("暂无日志"), why, nil)
}

// lines draws the list, room free after its last row.
func (p *Page) lines(c *ui.Context, all []model.LogEntry, vis []int, base uint64, room float32) {
	phone := env.PhoneUI && p.e.Phone
	size := monoSize(c)
	// A line is its entry, not its row: when the buffer is full every new
	// entry drops the oldest, and the list stays on the lines being read
	// instead of sliding under them.
	p.list.Key = func(i int) any { return base + uint64(vis[i]) }
	p.list.Label = func(i int) string { return all[vis[i]].Payload }
	list := func(row func(i int)) ui.Element {
		return ui.List(c.Key("list"), &p.list, len(vis), row).
			Font("monospace").FontSize(size).Selectable().Label(i18n.T("日志"))
	}
	if phone {
		// Two lines an entry, wrapped: no sideways scrolling.
		l := list(func(i int) { p.phoneLine(c, all[vis[i]]) }).Grow(1).FillWidth().Padding(0, 0, room, 0)
		if p.e.PhoneScroll != nil {
			st := p.e.PhoneScroll(env.Logs)
			if p.toEnd {
				st.Y, p.toEnd = math.MaxFloat32, false
			}
			l.TrackScroll(st)
		}
		return
	}
	m := p.metrics(c)
	line := func(i int) { p.line(c, all[vis[i]], m) }
	if p.wrap {
		list(line).Grow(1).FillWidth().KeepScrollbars(true)
		return
	}
	hs := ui.ScrollHorizontal(c.Key("hscroll")).Grow(1).FillWidth().KeepScrollbars(true)
	listW := max(hs.Bounds().W, p.contentWidth(c, all, vis, m))
	hs.Children(func() {
		// The bottom padding keeps the last line clear of the sideways bar.
		list(line).Width(listW).FillHeight().Padding(0, 0, 12, 0).KeepScrollbars(true)
	})
}

func (p *Page) setPaused(paused bool) {
	p.paused = paused
	p.pausedAtom.Store(paused)
	p.pausedTicks.Store(0)
	if !paused {
		p.frozen = nil
		p.pausedAtSeq = 0
		p.pausedLastCursor = 0
		p.pausedUnread = 0
	}
}

// refreshPausedUnread updates pausedUnread only when TopicLogs has fired while
// paused, keeping steady-state paused frames completely free of log reads.
// It counts the lines, not the ticks: a tick may be of the other source, or
// of the log being emptied.
func (p *Page) refreshPausedUnread() {
	ticks := p.pausedTicks.Swap(0)
	watched := p.logsWatch != nil && p.logsWatch.Take()
	if ticks == 0 && !watched {
		return
	}
	pg := p.since(p.source, p.pausedLastCursor, 0)
	if pg.Cursor <= p.pausedLastCursor {
		return
	}
	n := int(pg.Cursor - p.pausedLastCursor)
	// Emptied, the log burns a number; the page that starts over has the
	// lines. One that is full instead has dropped some, which count too.
	if pg.Reset && len(pg.Entries) < logCap {
		n = len(pg.Entries)
	}
	p.pausedUnread += n
	p.pausedLastCursor = pg.Cursor
}

// headerTools are the header's controls on a computer and a tablet.
func (p *Page) headerTools(c *ui.Context, all []model.LogEntry, vis []int) env.Tools {
	label, icon := p.pauseButton()
	return env.Tools{
		Search:  &env.HeaderSearch{Query: &p.query, Placeholder: i18n.T("搜索日志")},
		Buttons: []env.Btn{{Icon: icon, Label: label, OnClick: p.togglePause}},
		More:    func(m *ui.Menu) { p.menu(c, m, all, vis) },
		Left:    func() { p.sources(c) },
		Right:   func() { p.levelSegment(c) },
	}
}

func (p *Page) pauseButton() (label, icon string) {
	if p.paused {
		return i18n.T("继续"), "play"
	}
	return i18n.T("暂停"), "pause"
}

func (p *Page) togglePause() {
	p.setPaused(!p.paused)
	if !p.paused {
		p.list.ScrollToEnd()
	}
}

// sources switches between the core's log and Lanflow's own.
func (p *Page) sources(c *ui.Context) {
	seg := env.Segment(c.Key("source"), []string{i18n.T("内核"), "Lanflow"}, p.source, func(i int) {
		p.source = i
		p.setPaused(false)
		p.list.ScrollToEnd()
		p.persist()
		c.Invalidate()
	}).Label(i18n.T("日志来源"))
	if env.FormOf(c) == env.FormDesktop {
		seg.Tooltip(i18n.T("内核：连接、DNS 和节点；Lanflow：应用自身的操作和错误"))
	}
}

// levelSegment filters by level: all, warnings and above, errors, each of
// the last two with how many lines it shows.
func (p *Page) levelSegment(c *ui.Context) {
	counted := func(name string, n int) string {
		if n == 0 {
			return name
		}
		return fmt.Sprintf("%s %d", name, n)
	}
	errs := p.vis.counts[levelRank["error"]]
	items := []string{
		i18n.T("全部"),
		counted(i18n.T("警告"), p.vis.counts[levelRank["warning"]]+errs),
		counted(i18n.T("错误"), errs),
	}
	sel := max(0, p.level-levelRank["info"])
	env.Segment(c.Key("level"), items, sel, func(i int) {
		switch {
		case i > 0:
			p.level = levelRank["info"] + i
		case p.debug:
			p.level = levelRank["debug"]
		default:
			p.level = levelRank["info"]
		}
		p.persist()
		c.Invalidate()
	}).Label(i18n.T("级别"))
}

// menu fills ⋯. A phone has no file manager to show the log in and no
// choice about wrapping: its lines always wrap.
func (p *Page) menu(c *ui.Context, m *ui.Menu, all []model.LogEntry, vis []int) {
	e := p.e
	// 复制全部 copies every line held, whatever the level filter and the
	// search show (docs/design.md §5.5 ⋯ 菜单).
	if env.Item(m, i18n.T("复制全部")).Disabled(len(all) == 0).Chosen() {
		c.WriteClipboard(text(all))
		e.Toast(i18n.T("已复制"), false)
	}
	if env.Item(m, i18n.T("复制筛选结果")).Disabled(len(vis) == 0).Chosen() {
		c.WriteClipboard(textIndices(all, vis))
		e.Toast(i18n.Tn(len(vis), "已复制 %d 条日志", len(vis)), false)
	}
	if env.Item(m, i18n.T("导出筛选结果（.log）")).Disabled(len(vis) == 0).Chosen() {
		content := textIndices(all, vis)
		source := p.source
		go exportFilteredLogs(e, content, source)
	}
	m.Separator()
	if !(env.PhoneUI && e.Phone) && env.Item(m, i18n.T("自动换行")).Checked(p.wrap).Chosen() {
		p.wrap = !p.wrap
		p.persist()
	}
	if env.Item(m, i18n.T("显示调试日志")).Checked(p.debug).Chosen() {
		p.debug = !p.debug
		switch {
		case p.debug:
			p.level = levelRank["debug"]
		case p.level == levelRank["debug"]:
			p.level = levelRank["info"]
		}
		p.persist()
	}
	reveal := i18n.T("在资源管理器中显示日志文件")
	switch {
	case e.Mac:
		reveal = i18n.T("在访达中显示日志文件")
	case e.Linux:
		reveal = i18n.T("在文件管理器中显示日志文件")
	}
	if !e.Mobile && env.Item(m, reveal).Chosen() { // no file manager to show it in
		name := logFileName
		if p.isApp() {
			name = appLogFileName
		}
		revealLogFile(e.API.LogDir(), name)
	}
	m.Separator()
	if env.Item(m, i18n.T("导出诊断信息…")).Chosen() {
		go ExportDiagnostics(e)
	}
	if env.DeleteItem(m, i18n.T("清空")).Disabled(len(all) == 0).Chosen() {
		p.clear()
	}
}

// pausedBanner highlights the paused state with the count of unread new logs;
// 继续, in the header or the top bar, resumes.
func (p *Page) pausedBanner(c *ui.Context, unread int) {
	k, s := env.Tokens(c), env.Sizes(c)
	ui.Row(c).Gap(8).Margin(0, s.PagePad, 12, s.PagePad).Padding(6, 12).Radius(s.FieldRadius).
		Background(k.WarnSoft).AlignItems(ui.Center).Shrink(0).Role(ui.RoleStatus).Children(func() {
		p.e.Kit.Tag(c, i18n.T("已暂停"), "orange")
		if unread > 0 {
			env.Num(c, env.TextCaption, i18n.Tn(unread, "+%d 条新日志", unread)).TextColor(k.WarnText)
		}
	})
}

// logFileName is the core's log file under LogDir (internal/app/service.go),
// appLogFileName Lanflow's own (internal/applog).
const (
	logFileName    = "mihomo.log"
	appLogFileName = "lanflow.log"
)

// ExportDiagnostics asks where to save the diagnostics zip and writes it.
// The system dialog blocks, so call it on its own goroutine.
func ExportDiagnostics(e *env.Env) {
	path, err := e.SaveToShow(mygo.SaveDialogOptions{
		Title:       i18n.T("导出诊断信息"),
		Message:     i18n.T("包含日志、运行时配置和网络状态；节点地址、密码和订阅令牌已去除。"),
		DefaultPath: "lanflow-diagnostics-" + time.Now().Format("20060102-1504") + ".zip",
		Filters:     []mygo.FileFilter{{Name: i18n.T("ZIP 压缩包"), Extensions: []string{"zip"}}},
	})
	if err != nil || path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".zip"
	}
	e.Run(func() error {
		if err := e.API.ExportDiagnostics(path); err != nil {
			e.DropTemp(path)
			return err
		}
		e.ShowSaved(path)
		return nil
	}, i18n.Tf("已导出到 %s", filepath.Base(path)))
}

// exportFilteredLogs asks where to save the filtered log lines and writes them
// off the UI thread. Call it on its own goroutine because the dialog blocks.
func exportFilteredLogs(e *env.Env, content string, source int) {
	prefix := "lanflow-core-logs-"
	if source == 1 {
		prefix = "lanflow-app-logs-"
	}
	path, err := e.SaveToShow(mygo.SaveDialogOptions{
		Title:       i18n.T("导出筛选结果"),
		DefaultPath: prefix + time.Now().Format("20060102-1504") + ".log",
		Filters:     []mygo.FileFilter{{Name: i18n.T("日志文件"), Extensions: []string{"log"}}},
	})
	if err != nil || path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".log"
	}
	e.Run(func() error {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			e.DropTemp(path)
			return err
		}
		e.ShowSaved(path)
		return nil
	}, i18n.Tf("已导出到 %s", filepath.Base(path)))
}

// revealLogFile selects the log file in the file manager; before it has
// ever been written, it opens the log folder instead.
func revealLogFile(dir, name string) {
	env.RevealInFolder(filepath.Join(dir, name))
}

func levelIndex(l string) int {
	switch l {
	case "debug":
		return 0
	case "info":
		return 1
	case "warning":
		return 2
	case "error":
		return 3
	default:
		return 0
	}
}

func levelCountIndex(l string) int {
	switch l {
	case "debug":
		return 0
	case "info":
		return 1
	case "warning":
		return 2
	case "error":
		return 3
	default:
		return -1
	}
}

// visible returns the indexes in all of the entries the level filter and
// the search show. base numbers all[0] (tracker): while the log, the level
// and the search are the same, the answer of the last build is returned.
func (p *Page) visible(all []model.LogEntry, base uint64) []int {
	min := p.minLevel()
	q := strings.ToLower(strings.TrimSpace(p.query))
	vc := &p.vis
	if vc.ok && vc.source == p.source && vc.base == base && vc.n == len(all) && vc.level == min && vc.query == q &&
		(len(all) == 0 || (sameEntry(vc.first, all[0]) && sameEntry(vc.last, all[len(all)-1]))) {
		return vc.idx
	}
	out := make([]int, 0, len(all))
	var counts [4]int
	var longest string
	for i, l := range all {
		if q != "" && !strings.Contains(strings.ToLower(l.Payload), q) {
			continue
		}
		// Before the level filter: each level counts what choosing it shows.
		if ci := levelCountIndex(l.Level); ci >= 0 {
			counts[ci]++
		}
		if levelIndex(l.Level) < min {
			continue
		}
		if len(l.Payload) > len(longest) {
			longest = l.Payload
		}
		out = append(out, i)
	}
	prevMsgOK, prevMsgW, prevMsgLongest, prevMsgFont, prevMsgSize, prevMsgLang, prevMsgLocale :=
		vc.msgOK, vc.msgW, vc.msgLongest, vc.msgFont, vc.msgSize, vc.msgLang, vc.msgLocale
	*vc = visCache{
		ok:         true,
		source:     p.source,
		base:       base,
		n:          len(all),
		level:      min,
		query:      q,
		idx:        out,
		counts:     counts,
		longest:    longest,
		msgOK:      prevMsgOK,
		msgW:       prevMsgW,
		msgLongest: prevMsgLongest,
		msgFont:    prevMsgFont,
		msgSize:    prevMsgSize,
		msgLang:    prevMsgLang,
		msgLocale:  prevMsgLocale,
	}
	if len(all) > 0 {
		vc.first, vc.last = all[0], all[len(all)-1]
	}
	return out
}

// text renders lines as the list shows them, one per line.
func text(lines []model.LogEntry) string {
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s %s %s\n", l.Time.Format("15:04:05"), levelName(l.Level), l.Payload)
	}
	return b.String()
}

// textIndices renders only the entries at idx from all, one per line.
func textIndices(all []model.LogEntry, idx []int) string {
	var b strings.Builder
	for _, i := range idx {
		l := all[i]
		fmt.Fprintf(&b, "%s %s %s\n", l.Time.Format("15:04:05"), levelName(l.Level), l.Payload)
	}
	return b.String()
}

func levelName(l string) string {
	if n, ok := levelNames[l]; ok {
		return i18n.T(n)
	}
	return l
}

// splitType takes the "[TCP] " a core line starts with off, for the column
// of its own.
func splitType(s string) (typ, rest string) {
	if !strings.HasPrefix(s, "[") {
		return "", s
	}
	typ, rest, ok := strings.Cut(s[1:], "] ")
	if !ok || typ == "" || len(typ) > typeMax || strings.ContainsFunc(typ, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) {
		return "", s
	}
	return typ, rest
}

// divider draws the hair line under a row.
func divider(c *ui.Context, row ui.Element) {
	hair := env.Tokens(c).Hair
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, hair, 0)
	})
}

// levelTag marks a line that is not of the usual level, info.
func levelTag(c *ui.Context, level string) {
	if kind, ok := levelKinds[level]; ok {
		env.Tag(c, levelName(level), kind).Unselectable()
	}
}

// line is one entry on a computer or a tablet: time, level, type, message.
func (p *Page) line(c *ui.Context, l model.LogEntry, m metrics) {
	k, s := env.Tokens(c), env.Sizes(c)
	q := strings.TrimSpace(p.query)
	typ, msg := splitType(l.Payload)
	row := ui.Row(c).FillWidth().MinHeight(s.LogRow).Gap(lineGap).PaddingX(16)
	if p.wrap {
		row.AlignItems(ui.Start).PaddingY(6)
	} else {
		row.AlignItems(ui.Center)
	}
	divider(c, row)
	row.Children(func() {
		ui.Text(c, l.Time.Format("15:04:05")).TextColor(k.Muted).FontFeatures("tnum").Unselectable().Shrink(0)
		ui.Row(c).Width(m.levelW).Shrink(0).Children(func() { levelTag(c, l.Level) })
		ui.Box(c).Width(m.typeW).Shrink(0).Children(func() {
			env.Highlight(c, typ, q, k.Muted).SingleLine().Unselectable()
		})
		tx := env.Highlight(c, msg, q, k.Text)
		if p.wrap {
			tx.Grow(1).Shrink(1).MinWidth(0)
		} else {
			tx.SingleLine().Shrink(0)
		}
	})
}

// contentWidth returns the DIP width needed so the widest visible log line
// renders without truncation inside the horizontal scroll container.
func (p *Page) contentWidth(c *ui.Context, all []model.LogEntry, vis []int, m metrics) float32 {
	longest := p.vis.longest
	if !p.vis.ok {
		for _, idx := range vis {
			if s := all[idx].Payload; len(s) > len(longest) {
				longest = s
			}
		}
	}
	msgW := p.measureLongest(c, longest)
	// The row's padding (16 on each side), its gaps and the scroll bar.
	return m.timeW + m.levelW + m.typeW + msgW + 32 + 3*lineGap + 16
}

// measureLongest measures the widest visible log payload directly via
// c.MeasureText without touching the global colwidth.measureCache, and
// caches the result on p.vis until the payload, theme font/size, language,
// or locale changes.
func (p *Page) measureLongest(c *ui.Context, longest string) float32 {
	t := c.Theme()
	lang := i18n.Lang()
	locale := c.Locale()
	vc := &p.vis
	if vc.msgOK && vc.msgLongest == longest && vc.msgFont == t.Font && vc.msgSize == t.FontSize && vc.msgLang == lang && vc.msgLocale == locale {
		return vc.msgW
	}
	w, _ := c.MeasureText(0, ui.Span{Text: longest, Font: "monospace", Size: monoSize(c)})
	msgW := float32(math.Ceil(float64(w)))
	vc.msgOK = true
	vc.msgW = msgW
	vc.msgLongest = longest
	vc.msgFont = t.Font
	vc.msgSize = t.FontSize
	vc.msgLang = lang
	vc.msgLocale = locale
	return msgW
}

// monoSize is the size of the lines.
func monoSize(c *ui.Context) float32 {
	size, _ := env.TextStyle(c, env.TextCaption)
	return size
}

// metrics are the widths of the columns before the message.
type metrics struct{ timeW, levelW, typeW float32 }

// metrics returns the cached column widths for the current language,
// locale, and theme font/size.
func (p *Page) metrics(c *ui.Context) metrics {
	t := c.Theme()
	lang := i18n.Lang()
	locale := c.Locale()
	size := monoSize(c)
	m := &p.colMetrics
	if !m.ok || m.lang != lang || m.locale != locale || m.font != t.Font || m.size != t.FontSize || m.mono != size {
		m.timeW = colwidth.Text(c, "monospace", size, 0, "00:00:00")
		m.levelW = levelWidth(c)
		m.typeW = colwidth.Text(c, "monospace", size, 0, widestType)
		m.lang, m.locale, m.font, m.size, m.mono, m.ok = lang, locale, t.Font, t.FontSize, size, true
	}
	return metrics{m.timeW, m.levelW, m.typeW}
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicLogs, app.TopicStatus} // the latter for 内核未启动
}

// Wants drops live log ticks while the view is paused.
func (p *Page) Wants(t app.Topic) bool {
	if t == app.TopicLogs && p.pausedAtom.Load() {
		p.pausedTicks.Add(1)
		return false
	}
	return true
}

// levelWidth is the width of the level column: that of the widest tag in
// the language shown, its padding (8 on each side) included.
func levelWidth(c *ui.Context) float32 {
	size, weight := env.TextStyle(c, env.TextMini)
	var widest float32
	for level := range levelKinds {
		// In the list's font, which the tags are drawn in.
		w, _ := c.MeasureText(0, ui.Span{Text: levelName(level), Font: "monospace", Size: size, Weight: weight})
		widest = max(widest, w)
	}
	return float32(math.Ceil(float64(widest))) + 16
}
