package capture

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/capture/redact"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// rows returns the records but for those 清空记录 leaves out and, unless only
// decrypted ones are asked for or recording is paused, the connections,
// filtered by the search and in the table's order.
func (p *Page) rows(paused bool) []model.CaptureFlow {
	sh := &p.shown
	q := strings.ToLower(strings.TrimSpace(p.query))
	p.bodySearch.Lock()
	bsActive := p.bodySearch.active && !p.bodySearch.running && p.bodySearch.query == q
	bsIDs := p.bodySearch.ids
	bsGen := p.bodySearch.gen
	p.bodySearch.Unlock()

	withConns, cut := !p.onlyDec && !paused, p.cut()
	fresh := p.data.Take()
	if fresh || !sh.ok || withConns != (!sh.onlyDec && !sh.paused) {
		sh.all = p.e.API.CaptureFlows()
		if withConns {
			sh.all = append(sh.all, p.connRows()...)
		}
		fresh = true
	}
	if !fresh && sh.query == q && sh.onlyDec == p.onlyDec && sh.paused == paused && sh.sort == p.sort && sh.bsGen == bsGen && sh.cut == cut {
		return sh.rows
	}
	sh.ok, sh.query, sh.onlyDec, sh.paused, sh.sort, sh.bsGen, sh.cut = true, q, p.onlyDec, paused, p.sort, bsGen, cut
	out := make([]model.CaptureFlow, 0, len(sh.all))
	for _, f := range sh.all {
		if f.ID > 0 && f.ID <= cut {
			continue
		}
		if p.onlyDec && !f.Has(model.FlowDecrypted) {
			continue
		}
		if q != "" {
			sumHit := strings.Contains(strings.ToLower(f.Host+" "+f.Path+" "+f.Method+" "+f.Process+" "+strconv.Itoa(f.Status)+" "+i18n.Message(f.Error)), q)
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
		case "result":
			if a.Status != b.Status {
				return a.Status < b.Status
			}
			return a.Method < b.Method
		case "host":
			if a.Host != b.Host {
				return a.Host < b.Host
			}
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

// find returns the row chosen (p.sel), -1 when it is no longer listed.
func (p *Page) find(rows []model.CaptureFlow) int {
	if p.sel != 0 {
		for i, r := range rows {
			if r.ID == p.sel {
				return i
			}
		}
	}
	return -1
}

// body is the table and, beside it, the detail of the row chosen.
func (p *Page) body(c *ui.Context, st model.CaptureStatus) {
	z := env.Sizes(c)
	p.paused.Store(st.Settings.NoRecord)
	rows := p.rows(st.Settings.NoRecord)
	if len(rows) == 0 {
		p.sel, p.wide = 0, false
		p.empty(c, st)
		return
	}
	p.selected = p.find(rows)
	if p.selected < 0 {
		p.sel, p.wide = 0, false
	}
	if p.sel < 0 {
		p.wide = false // a connection has nothing that needs the room
	}
	room := p.contentWidth(c)
	panel := float32(0)
	if p.sel != 0 && !p.wide {
		p.e.PaneSize(env.SizeCaptureDetail, &p.detailW)
		panel = p.detailWidth(c)
		room -= panel + z.CardGap
	}
	ui.Row(c).Grow(1).Basis(0).MinHeight(0).Gap(z.CardGap).AlignItems(ui.Stretch).Children(func() {
		if !p.wide {
			p.table(c, rows, st, room)
		}
		// The table has taken a click on another row by now.
		if i := p.selected; i >= 0 && i < len(rows) {
			p.sel = rows[i].ID
			if panel == 0 && !p.wide {
				p.e.PaneSize(env.SizeCaptureDetail, &p.detailW)
				c.Invalidate() // the table was laid out without the panel
			}
			p.panel(c, func() { p.detailOf(c, rows[i], st) })
		} else {
			p.sel, p.wide = 0, false
		}
	})
}

// detailOf draws the detail of a record, or of a connection.
func (p *Page) detailOf(c *ui.Context, f model.CaptureFlow, st model.CaptureStatus) {
	if f.ID < 0 {
		p.connDetail(c, f, st)
	} else {
		p.detail(c, f)
	}
}

// empty says why there is nothing to list.
func (p *Page) empty(c *ui.Context, st model.CaptureStatus) {
	e := p.e
	q := strings.TrimSpace(p.query)
	switch {
	case q != "":
		var search func()
		if can, _ := p.bodySearchable(st); can {
			search = func() {
				env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("搜正文"), OnClick: func() { p.startBodySearch(p.query) }})
			}
		}
		e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的请求", q), "", search)
	case st.Settings.NoRecord:
		// The switch's card says what that means.
		e.Kit.Empty(c, "pause", i18n.T("记录已暂停"), "", nil)
	case p.onlyDec:
		how := i18n.T("右键一个请求，选择解密它的主机或程序。")
		if e.Touch {
			how = i18n.T("长按一个请求，选择解密它的主机或程序。")
		}
		e.Kit.Empty(c, "capture", i18n.T("还没有解密的请求"), how, nil)
	default:
		e.Kit.Empty(c, "conns", i18n.T("等待请求"), "", nil)
	}
}

// tableInset is between the table and the edges of its card, clear of the
// card's corners.
const tableInset = 8

// contentWidth is the room between the page's margins.
func (p *Page) contentWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	return w - env.NavWidth(c) - 2*env.Sizes(c).PagePad
}

// table is the list on a card room wide.
func (p *Page) table(c *ui.Context, rows []model.CaptureFlow, st model.CaptureStatus, room float32) {
	k := env.Tokens(c)
	l := &p.list
	l.RowHeight, l.RoundRows = env.Sizes(c).TableRow, true
	l.SelectionColor = k.AccentSoft
	l.Key = func(i int) any { return rows[i].ID }
	l.Label = func(i int) string { return rowLabel(rows[i]) }
	cols := p.narrowResult(c, p.fitColumns(c, room-2*tableInset), rows, room-2*tableInset)
	p.hostRoom = p.hostWidth(cols, room-2*tableInset) - 2*c.Theme().Space(2.5)
	env.Card(c.Key("table-card")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).PaddingX(tableInset).PaddingY(4).Clip().Children(func() {
		env.TableHead(c, l, nil)
		ui.Table(c.Key("table"), l, cols, len(rows), func(row, col int) {
			p.cell(c, rows[row], cols[col], row < len(rows)-1, row == p.selected, col == 0, col == len(cols)-1, st)
		}).Grow(1).FillHeight().Label(i18n.T("请求"))
	})
}

// rowLabel names a row for screen readers, and is the tip of its address.
func rowLabel(f model.CaptureFlow) string { return f.Host + redact.Path(f.Path) }

// widestFigures are the widest texts of the columns of figures.
var widestFigures = map[string]string{"time": "20:08:58", "size": "1011.3 KB", "dur": "850 ms"}

// fitColumns returns the columns there is room for, wide enough for their
// titles and figures.
func (p *Page) fitColumns(c *ui.Context, room float32) []ui.TableColumn {
	cols := colwidth.Fit(c, env.I18nColumns(columns))
	size, _ := env.TextStyle(c, env.TextBody) // larger than the theme's for a finger
	for i := range cols {
		switch col := &cols[i]; col.ID {
		case "more":
			col.Width = env.Sizes(c).Control + 4
		default:
			if s := widestFigures[col.ID]; s != "" {
				w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Features: "tnum"})
				col.Width = max(col.Width, w+2*c.Theme().Space(2.5)+1)
			}
		}
	}
	need := func() (w float32) {
		for _, col := range cols {
			own, ok := p.list.Columns.Widths[col.ID]
			if !ok || col.Fixed {
				own = max(col.Width, col.MinWidth)
			}
			w += own
		}
		return w
	}
	for _, id := range hiddenColumns {
		if need() <= room {
			break
		}
		cols = slices.DeleteFunc(cols, func(col ui.TableColumn) bool { return col.ID == id })
	}
	return colwidth.Shrink(c, cols, room, "process", "result", "host")
}

// roomForPath is how wide 请求 is where 结果 keeps its usual width beside it,
// and 大小 its place.
const roomForPath = 300

// processForPath is 程序 where 请求 has less than that, but beside the detail,
// which has the path.
const processForPath = 130

// hostWidth is how wide 请求 is beside the others of cols, which leave it the
// rest of room.
func (p *Page) hostWidth(cols []ui.TableColumn, room float32) float32 {
	for _, col := range cols {
		if col.ID == "host" {
			continue
		}
		own, dragged := p.list.Columns.Widths[col.ID]
		if !dragged || col.Fixed {
			own = col.Width
		}
		room -= own
	}
	return room
}

// narrowResult gives 请求, on a tablet where its paths are cut, what 结果 does
// not use for the rows listed. A column narrowed stays wide enough for all it
// had to show since the page opened, so that it does not move back and forth.
// Where that is not enough, 耗时 and 大小 leave, in the order of hiddenColumns.
func (p *Page) narrowResult(c *ui.Context, cols []ui.TableColumn, rows []model.CaptureFlow, room float32) []ui.TableColumn {
	at := slices.IndexFunc(cols, func(col ui.TableColumn) bool { return col.ID == "result" })
	if at < 0 || env.FormOf(c) != env.FormTablet || p.hostWidth(cols, room) >= roomForPath {
		return cols
	}
	size, _ := env.TextStyle(c, env.TextControl)
	if size != p.resultSize {
		p.resultSize, p.resultRoom, p.resultFor = size, 0, nil
	}
	if first := &rows[0]; first != p.resultFor {
		p.resultFor = first
		for _, f := range rows {
			p.resultRoom = max(p.resultRoom, resultWidth(c, f))
		}
	}
	title := colwidth.Fit(c, []ui.TableColumn{{Title: cols[at].Title, Width: 1}})[0].Width
	cols[at].Width = max(title, p.resultRoom+2*c.Theme().Space(2.5)+1)
	for _, id := range hiddenColumns[:2] {
		if p.hostWidth(cols, room) >= roomForPath {
			break
		}
		cols = slices.DeleteFunc(cols, func(col ui.TableColumn) bool { return col.ID == id })
	}
	if i := slices.IndexFunc(cols, func(col ui.TableColumn) bool { return col.ID == "process" }); i >= 0 && p.selected < 0 && p.hostWidth(cols, room) < roomForPath {
		cols[i].Width = min(cols[i].Width, processForPath)
	}
	return cols
}

// pathFits reports whether enough of path to tell it by, cut in the middle,
// fits beside host in 请求: the slash and two letters at each end.
func (p *Page) pathFits(c *ui.Context, host, path string) bool {
	if r := []rune(path); len(r) > 6 {
		path = string(r[:3]) + "…" + string(r[len(r)-2:])
	}
	width := func(level env.TextLevel, s string) float32 {
		size, weight := env.TextStyle(c, level)
		return colwidth.Weighted(c, "", size, weight, 0, s)
	}
	return width(env.TextBodyStrong, host)+8+width(env.TextCaption, path) <= p.hostRoom // 8: the cell's gap
}

// resultWidth is how wide a row's method and tag are together (result).
func resultWidth(c *ui.Context, f model.CaptureFlow) float32 {
	width := func(level env.TextLevel, s string) float32 {
		size, weight := env.TextStyle(c, level)
		return colwidth.Weighted(c, "", size, weight, 0, s)
	}
	w := float32(0)
	if f.Method != "" {
		w = width(env.TextControl, f.Method)
	}
	if text, _ := outcome(f, true); text != "" {
		if w > 0 {
			w += 8 // the cell's gap
		}
		w += width(env.TextMini, text) + 2*8 // env.Tag's padding
	}
	return w
}

// rowMenu is a row's, from its ⋯ as from a secondary click or a long press.
func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, f model.CaptureFlow, st model.CaptureStatus) {
	if f.ID < 0 {
		p.decryptItems(m, f, st)
		m.Separator()
	}
	if f.ID > 0 && f.Method != "" {
		if env.Item(m, i18n.T("重新发送")).Chosen() {
			p.openReplay(f.ID, true)
		}
		if env.Item(m, i18n.T("编辑并重新发送…")).Chosen() {
			p.openReplay(f.ID, false)
		}
		m.Separator()
	}
	if env.Item(m, i18n.T("复制 URL")).Disabled(f.Method == "").Chosen() {
		c.WriteClipboard(flowURL(f, true))
		p.e.Toast(i18n.T("已复制（查询参数中的凭据已打码）"), false)
	}
	if env.Item(m, i18n.T("复制主机")).Chosen() {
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

// cell draws a cell of the table; line is whether another row follows,
// chosen whether this one is the row chosen.
func (p *Page) cell(c *ui.Context, f model.CaptureFlow, col ui.TableColumn, line, chosen, first, last bool, st model.CaptureStatus) {
	k, pad := env.Tokens(c), c.Theme().Space(2.5) // MyGo's own padding, which this covers
	box := ui.Row(c).Grow(1).MinWidth(0).AlignSelf(ui.Stretch).Margin(0, -pad).Padding(0, pad).Gap(8).AlignItems(ui.Center)
	switch {
	case col.ID == "more":
		box.Padding(0).Justify(ui.Center)
	case col.Align == ui.End:
		box.Justify(ui.End)
	}
	if line {
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, k.Hair, 0)
		})
	}
	if chosen {
		env.ChosenCell(c, box, 0, first, last)
	}
	env.ContextMenu(c, box, func(m *ui.Menu) { p.rowMenu(c, m, f, st) })
	box.Children(func() {
		switch col.ID {
		case "time":
			env.Num(c, env.TextBody, f.Start.Format("15:04:05")).TextColor(k.Muted).SingleLine()
		case "process":
			p.appIcon(c, f)
			if f.Process != "" {
				env.Text(c, env.TextBody, f.Process).SingleLine().Shrink(1).MinWidth(0)
			}
		case "result":
			p.result(c, f, st)
		case "host":
			whole := rowLabel(f)
			env.Text(c, env.TextBodyStrong, f.Host).SingleLine().Shrink(0).MaxWidthPercent(100).Tooltip(whole)
			if path := redact.Path(f.Path); path != "" && (!p.e.Touch || p.pathFits(c, f.Host, path)) {
				path := env.Text(c, env.TextCaption, path).TextColor(k.Muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(whole)
				if p.e.Touch { // no pointer shows the rest: its end tells more than its middle
					path.TruncateMiddle()
				}
			}
		case "size":
			env.Num(c, env.TextBody, env.FmtBytes(f.RespSize)).TextColor(k.Muted).SingleLine()
		case "dur":
			switch {
			case f.Method == "" && f.DurationMs == 0: // never got as far as a request
			case f.Done:
				env.Num(c, env.TextBody, fmtDur(f.DurationMs)).TextColor(k.Muted).SingleLine()
			case f.ID > 0:
				env.Spinner(c, env.Sizes(c).IconInline, i18n.T("进行中"))
			}
		case "more":
			p.rowButton(c, f, st)
		}
	})
}

// rowButton is a row's ⋯.
func (p *Page) rowButton(c *ui.Context, f model.CaptureFlow, st model.CaptureStatus) {
	b := env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多操作")})
	env.Menu(c, b, func(m *ui.Menu) { p.rowMenu(c, m, f, st) }, env.MenuOptions{End: true})
}

// appIcon is the program's own icon, or a tile with its first letter.
func (p *Page) appIcon(c *ui.Context, f model.CaptureFlow) {
	if f.Process == "" {
		env.Tile(c, "?")
		return
	}
	src := p.icons.Source(f.ProcessPath)
	if src == nil {
		r, _ := utf8.DecodeRuneInString(f.Process)
		env.Tile(c, strings.ToUpper(string(r)))
		return
	}
	ui.Row(c).Size(appIconBox, appIconBox).Shrink(0).Center().AccessHidden(true).Children(func() {
		ui.Image(c, src).Size(appIconSize, appIconSize)
	})
}

// The room a program's icon takes, that of env.Tile, and its own size.
const (
	appIconBox  = 28
	appIconSize = 24
)

// result says how a request came out: its method and its status, or in words
// what went wrong with it. An undecrypted one has none, which it says while
// others are decrypted.
func (p *Page) result(c *ui.Context, f model.CaptureFlow, st model.CaptureStatus) {
	if f.Method != "" {
		m := env.Text(c, env.TextControl, f.Method).SingleLine().Shrink(1).MinWidth(0)
		if p.phone() { // on the small second line
			size, _ := env.TextStyle(c, env.TextCaption)
			m.FontSize(size)
		}
	}
	text, kind := outcome(f, st.Enabled)
	if text == "" {
		return
	}
	tag := env.Tag(c, text, kind)
	all := flagTexts(f)
	if failed(f) {
		all = append(all, i18n.Message(f.Error))
	}
	if len(all) > 0 && (len(all) > 1 || all[0] != text) {
		tag.Tooltip(strings.Join(all, " · "))
	}
}

// failed reports whether a request ended without a response. What was passed
// through undecrypted says in Error why it was, which is no failure.
func failed(f model.CaptureFlow) bool {
	return f.Done && f.Status == 0 && f.Error != "" && !f.Has(model.FlowPassthrough)
}

// outcome is the one tag of a row: what went wrong, the status, or what else
// there is to know.
func outcome(f model.CaptureFlow, decrypting bool) (text, kind string) {
	for _, fl := range f.Flags {
		if t, k := flagText(fl); k == "orange" || k == "red" {
			return t, k
		}
	}
	switch {
	case f.Status >= 400:
		return strconv.Itoa(f.Status), "red"
	case f.Status >= 300:
		return strconv.Itoa(f.Status), "gray"
	case f.Status > 0:
		return strconv.Itoa(f.Status), "green"
	case failed(f):
		return i18n.T("失败"), "red"
	}
	for _, fl := range f.Flags {
		if fl == flowConn && !decrypting {
			continue
		}
		if t, k := flagText(fl); t != "" {
			return t, k
		}
	}
	return "", ""
}

// flagTexts are a record's marks in words, all of them.
func flagTexts(f model.CaptureFlow) []string {
	var out []string
	for _, fl := range f.Flags {
		if t, _ := flagText(fl); t != "" && fl != flowConn {
			out = append(out, t)
		}
	}
	return out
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
