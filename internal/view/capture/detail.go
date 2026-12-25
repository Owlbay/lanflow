package capture

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/capture/redact"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

func (p *Page) fetch(id int64) {
	p.det.Lock()
	if p.det.id == id && (p.det.loading || p.det.err != "" || p.det.d.Flow.ID == id) {
		p.det.Unlock()
		return
	}
	p.det.id, p.det.loading, p.det.err = id, true, ""
	p.det.d = model.CaptureFlowDetail{}
	p.det.Unlock()
	api, redraw, reveal := p.e.API, p.e.Redraw, p.reveal
	go func() {
		d, err := api.CaptureFlow(id)
		// The previews the body tabs show first are made here too, so a
		// tab opens on its content rather than on a spinner.
		bodies := map[bodyKey]*bodyPreview{}
		if err == nil {
			if len(d.ReqBody) > 0 {
				bodies[bodyKey{reveal: reveal}] = makePreview(d.ReqBody, d.ReqHeader, reveal)
			}
			if len(d.RespBody) > 0 {
				bodies[bodyKey{resp: true, reveal: reveal}] = makePreview(d.RespBody, d.RespHeader, reveal)
			}
		}
		p.det.Lock()
		if p.det.id == id {
			p.det.loading = false
			p.det.d = d
			p.bodies.reset(bodies)
			if err != nil {
				p.det.err = err.Error()
			}
		}
		p.det.Unlock()
		redraw()
	}()
}

// detail is a record's: its address, the tabs and what the one chosen shows.
// On a phone the bar above has the actions.
func (p *Page) detail(c *ui.Context, f model.CaptureFlow) {
	p.fetch(f.ID)
	p.det.Lock()
	d, loading, errText := p.det.d, p.det.loading, p.det.err
	p.det.Unlock()
	if d.Flow.ID == f.ID && d.Flow.Done != f.Done {
		// the request finished since: fetch the rest
		p.det.Lock()
		p.det.d.Flow.ID = 0
		p.det.id = 0
		p.det.Unlock()
	}
	title := f.Host
	if f.Method != "" {
		title = f.Method + " " + flowURL(f, !p.reveal)
	}
	meta := strings.ToUpper(f.Proto)
	if f.Status > 0 {
		meta += " · " + strconv.Itoa(f.Status)
	}
	if f.Error != "" {
		meta += " · " + i18n.Message(f.Error)
	}
	p.detailHead(c, title, meta, func() {
		if f.Method != "" {
			env.Button(c, env.Btn{Kind: env.Plain, Icon: "edit", IconOnly: true, Label: i18n.T("重新发送…"),
				OnClick: func() { p.openReplay(f.ID, false) }})
		}
		env.ExpandButton(c, &p.wide)
	})
	tabs := []string{i18n.T("概要"), i18n.T("请求头"), i18n.T("请求体"), i18n.T("响应头"), i18n.T("响应体")}
	if len(d.WSFrames) > 0 {
		tabs = append(tabs, "WebSocket")
	}
	if p.tab >= len(tabs) {
		p.tab = 0
	}
	side := p.detailPad(c)
	room := p.panelW
	if room == 0 {
		room = p.contentWidth(c)
	}
	ui.Row(c).Padding(0, side).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		p.tabs(c, tabs, room-2*side)
	})
	ui.Row(c).Padding(8, side, 4, side).Shrink(0).Children(func() {
		checkbox(c, "reveal", &p.reveal, i18n.T("显示打码的原值"))
	})
	p.detailScroll(c).Children(func() {
		switch {
		case errText != "":
			env.ErrorText(c, errText)
			return
		case loading || d.Flow.ID != f.ID:
			env.Spinner(c, env.Sizes(c).IconInline, i18n.T("加载中"))
			return
		}
		switch p.tab {
		case 0:
			p.summary(c, d)
		case 1:
			p.headers(c, d.ReqHeader)
		case 2:
			p.bodyView(c, d, false)
		case 3:
			p.headers(c, d.RespHeader)
		case 4:
			p.bodyView(c, d, true)
		case 5:
			p.frames(c, d.WSFrames)
		}
	})
}

// tabs choose what the detail shows: a segmented control in a room wide
// enough for its titles in the language shown, else a list to choose from.
func (p *Page) tabs(c *ui.Context, names []string, room float32) {
	size, weight := env.TextStyle(c, env.TextSegment)
	need := float32(6)
	for _, s := range names {
		need += colwidth.Weighted(c, "", size, weight, 28, s)
	}
	if need <= room {
		env.Segment(c.Key("dtab"), names, p.tab, func(i int) { p.tab = i }).Label(i18n.T("详情页签"))
		return
	}
	cur := names[p.tab]
	if env.Select(c.Key("dtab-select"), i18n.T("详情页签"), &cur, names).Changed() {
		p.tab = max(slices.Index(names, cur), 0)
	}
}

// detailHead is the top of a detail: title, if any, and meta, and beside the
// list the buttons actions draws and the one that closes it.
func (p *Page) detailHead(c *ui.Context, title, meta string, actions func()) {
	side, top := p.detailPad(c), float32(12)
	if p.phone() {
		top = 0 // the shell's bar leaves it
	}
	ui.Row(c).Padding(top, side, 12, side).Gap(8).AlignItems(ui.Start).Shrink(0).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			if title != "" {
				env.Text(c, env.TextBodyStrong, title).MaxLines(3).Selectable()
			}
			env.Num(c, env.TextCaption, meta).TextColor(env.Tokens(c).Muted).Selectable()
		})
		if p.phone() {
			return
		}
		env.Actions(c, func() {
			if actions != nil {
				actions()
			}
			env.Button(c, env.Btn{Kind: env.Plain, Icon: "close", IconOnly: true, Label: i18n.T("关闭详情"), OnClick: func() { p.sel = 0 }})
		})
	})
}

// detailPad is a detail's padding on the left and right.
func (p *Page) detailPad(c *ui.Context) float32 { return env.Sizes(c).CardPad }

// detailScroll is the part of a detail that scrolls, its texts selectable.
// On a phone it runs on under the bar of tabs.
func (p *Page) detailScroll(c *ui.Context) ui.Element {
	side, end := p.detailPad(c), float32(12)
	if p.phone() {
		end += env.BarRoom(c)
	}
	return ui.Scroll(c.Key("detail-scroll")).Grow(1).Basis(0).MinHeight(0).Padding(6, side, end, side).Gap(8).Selectable()
}

func kv(c *ui.Context, k, v string) {
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		env.Text(c, env.TextCaption, k).Width(84 * env.TextScale(c)).Shrink(0).TextColor(env.Tokens(c).Muted).Unselectable()
		env.Num(c, env.TextCaption, v).Grow(1).Basis(0).MinWidth(0)
	})
}

// mono is a text in the monospaced font, as headers and bodies are.
func mono(c *ui.Context, s string) ui.Element {
	return env.Text(c, env.TextCaption, s).Font("monospace")
}

// checkbox is a check box a finger can hit.
func checkbox(c *ui.Context, key string, on *bool, label string) ui.Element {
	size, _ := env.TextStyle(c, env.TextBody)
	return env.Checkbox(c.Key(key), on, label).FontSize(size).MinHeight(env.Sizes(c).Control)
}

// note is a line of explanation in a detail or a dialog.
func note(c *ui.Context, s string) ui.Element {
	return env.Text(c, env.TextCaption, s).TextColor(env.Tokens(c).Muted)
}

func (p *Page) summary(c *ui.Context, d model.CaptureFlowDetail) {
	f := d.Flow
	if f.Method != "" {
		kv(c, "URL", flowURL(f, !p.reveal))
	}
	kv(c, i18n.T("开始"), f.Start.Format("2006-01-02 15:04:05.000"))
	proc := env.Dash(f.Process)
	switch f.Attribution {
	case "ambiguous":
		proc += i18n.T("（归属不确定）")
	case "unknown":
		proc += i18n.T("（归属未知）")
	}
	kv(c, i18n.T("程序"), proc)
	if f.ProcessPath != "" {
		kv(c, i18n.T("路径"), f.ProcessPath)
	}
	if f.Selector != "" {
		kv(c, i18n.T("选择项"), f.Selector)
	}
	if flags := flagTexts(f); len(flags) > 0 {
		kv(c, i18n.T("标记"), strings.Join(flags, " · "))
	}
	if f.Error != "" {
		kv(c, i18n.T("说明"), i18n.Message(f.Error))
	}
	if d.TLS.Version != "" {
		kv(c, "TLS", d.TLS.Version+" · "+d.TLS.Cipher)
		kv(c, "ALPN", i18n.Tf("%s（客户端提供 %s）", env.Dash(d.TLS.ALPN), strings.Join(d.TLS.ClientALPN, ", ")))
		kv(c, "SNI", d.TLS.SNI)
		if d.TLS.ECH {
			kv(c, "ECH", i18n.T("ClientHello 带 ECH 扩展（GREASE）"))
		}
		for i, fp := range d.TLS.UpstreamCert {
			label := ""
			if i == 0 {
				label = i18n.T("上游证书")
			}
			kv(c, label, fp[:min(len(fp), 32)]+"…")
		}
	}
	tm := d.Timing
	if tm.EndMs > 0 || tm.TTFBMs > 0 {
		kv(c, i18n.T("时间线"), i18n.Tf("上游连接 %d ms · 上游 TLS %d ms · 客户端 TLS %d ms · 首字节 %d ms · 完成 %d ms",
			tm.UpstreamDialMs, tm.UpstreamTLSMs, tm.ClientTLSMs, tm.TTFBMs, tm.EndMs))
	}
	kv(c, i18n.T("大小"), i18n.Tf("请求 %s · 响应 %s", env.FmtBytes(f.ReqSize), env.FmtBytes(f.RespSize)))
}

func (p *Page) headers(c *ui.Context, h []model.KV) {
	if len(h) == 0 {
		note(c, i18n.T("无"))
		return
	}
	if !p.reveal {
		h = redact.Headers(h)
	}
	for _, x := range h {
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			mono(c, x.Key).Width(130 * env.TextScale(c)).Shrink(0).TextColor(env.Tokens(c).Muted)
			mono(c, x.Value).Grow(1).Basis(0).MinWidth(0)
		})
	}
}

func header(h []model.KV, name string) string {
	for _, x := range h {
		if strings.EqualFold(x.Key, name) {
			return x.Value
		}
	}
	return ""
}

func headerJoined(h []model.KV, name string) string {
	var vals []string
	for _, x := range h {
		if strings.EqualFold(x.Key, name) {
			if v := strings.TrimSpace(x.Value); v != "" {
				vals = append(vals, v)
			}
		}
	}
	return strings.Join(vals, ", ")
}

func (p *Page) frames(c *ui.Context, fs []model.CaptureWSFrame) {
	for _, f := range fs {
		dir := "↑"
		if f.FromPeer {
			dir = "↓"
		}
		text := f.Text
		if text == "" {
			text = i18n.Tf("操作码 %d · %s", f.Opcode, env.FmtBytes(f.Size))
		}
		ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
			mono(c, f.Time.Format("15:04:05")+" "+dir).TextColor(env.Tokens(c).Muted).Shrink(0)
			mono(c, text).Grow(1).Basis(0).MinWidth(0)
		})
	}
}

func hexdump(b []byte, max int) string {
	if len(b) > max {
		b = b[:max]
	}
	var sb strings.Builder
	for i := 0; i < len(b); i += 16 {
		end := min(i+16, len(b))
		fmt.Fprintf(&sb, "%04x  % x\n", i, b[i:end])
	}
	return sb.String()
}

// fmtDur fits the 耗时 column: "850 ms", "2.0 s", "75 s".
func fmtDur(ms int64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%d ms", ms)
	case ms < 10000:
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	return fmt.Sprintf("%d s", ms/1000)
}

// panel is the detail's card beside the list: its start edge resizes it,
// and with wide it takes the whole page.
func (p *Page) panel(c *ui.Context, fn func()) {
	card := env.Card(c.Key("detail"))
	if p.wide {
		p.panelW = 0
		card.Grow(1).Basis(0).MinWidth(0)
	} else {
		p.panelW = p.detailWidth(c)
		card.Shrink(0).Width(p.panelW)
	}
	card.Children(func() {
		if !p.wide {
			env.DetailEdge(c, &p.detailW, defaultDetailWidth(c))
		}
		fn()
	})
}

// defaultDetailWidth is the detail panel's width until the user drags it:
// about 40% of the room beside the sidebar, so that the list keeps its
// requests at the minimum window size and the panel grows on a large one.
func defaultDetailWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	return min(max((w-200)*0.4, 360), 640)
}

// detailWidth is the panel's width in this window, which leaves the list
// env.MinListWidth between the page's margins.
func (p *Page) detailWidth(c *ui.Context) float32 {
	w := p.detailW
	if w <= 0 {
		w = defaultDetailWidth(c)
	}
	return max(min(w, p.contentWidth(c)-env.Sizes(c).CardGap-env.MinListWidth), env.MinDetailWidth)
}
