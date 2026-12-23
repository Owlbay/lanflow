package capture

import (
	"fmt"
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

func (p *Page) detail(c *ui.Context, t *ui.Theme, f model.CaptureFlow) {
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
	p.panel(c, t, "detail", func() {
		ui.Row(c).Padding(12, 12, 6, 12).Gap(6).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				title := f.Host
				if f.Method != "" {
					title = f.Method + " " + flowURL(f, !p.reveal)
				}
				ui.Text(c, title).FontWeight(600).FontSize(12).Selectable()
				meta := strings.ToUpper(f.Proto)
				if f.Status > 0 {
					meta += " · " + strconv.Itoa(f.Status)
				}
				if f.Error != "" {
					meta += " · " + f.Error
				}
				ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted)
			})
			env.Actions(c, func() {
				if f.Method != "" {
					ui.Button(c, "").Label(i18n.T("重新发送…")).Tooltip(i18n.T("编辑后重新发送这个请求")).Children(func() {
						p.e.Kit.Icon(c, "edit", 14)
					}).OnClick(func() { p.openReplay(f.ID, false) })
				}
				env.ExpandButton(c, &p.wide)
				p.closeButton(c)
			})
		})
		tabs := []string{i18n.T("概要"), i18n.T("请求头"), i18n.T("请求体"), i18n.T("响应头"), i18n.T("响应体")}
		if len(d.WSFrames) > 0 {
			tabs = append(tabs, "WebSocket")
		}
		if p.tab >= len(tabs) {
			p.tab = 0
		}
		ui.Row(c).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			// The tabs as a segmented control while it fits the panel with
			// their titles in the language shown, else as a drop-down.
			need := float32(28)
			for _, s := range tabs {
				need += colwidth.Text(c, "", t.FontSize, 28, s)
			}
			if p.panelW == 0 || p.panelW >= need {
				ui.Segmented(c.Key("dtab"), &p.tab, tabs...).Label(i18n.T("详情页签")).Shrink(1)
				return
			}
			cur := tabs[p.tab]
			if ui.Select(c.Key("dtab-select"), &cur, tabs).Label(i18n.T("详情页签")).Changed() {
				for i, s := range tabs {
					if s == cur {
						p.tab = i
					}
				}
			}
		})
		ui.Row(c).Padding(4, 12).Children(func() {
			ui.Checkbox(c.Key("reveal"), &p.reveal, i18n.T("显示打码的原值"))
		})
		ui.Scroll(c).Grow(1).Padding(6, 12, 12, 12).Gap(8).Selectable().Children(func() {
			switch {
			case errText != "":
				ui.Text(c, errText).FontSize(12).TextColor(t.Danger)
				return
			case loading || d.Flow.ID != f.ID:
				ui.Spinner(c).Size(14, 14).Label(i18n.T("加载中"))
				return
			}
			switch p.tab {
			case 0:
				p.summary(c, t, d)
			case 1:
				p.headers(c, t, d.ReqHeader)
			case 2:
				p.bodyView(c, t, d, false)
			case 3:
				p.headers(c, t, d.RespHeader)
			case 4:
				p.bodyView(c, t, d, true)
			case 5:
				p.frames(c, t, d.WSFrames)
			}
		})
	})
}

func kv(c *ui.Context, t *ui.Theme, k, v string) {
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Text(c, k).Width(84).FontSize(12).TextColor(t.TextMuted).Unselectable()
		ui.Text(c, v).FontSize(12).FontFeatures("tnum").Grow(1)
	})
}

func (p *Page) summary(c *ui.Context, t *ui.Theme, d model.CaptureFlowDetail) {
	f := d.Flow
	if f.Method != "" {
		kv(c, t, "URL", flowURL(f, !p.reveal))
	}
	kv(c, t, i18n.T("开始"), f.Start.Format("2006-01-02 15:04:05.000"))
	proc := env.Dash(f.Process)
	switch f.Attribution {
	case "ambiguous":
		proc += i18n.T("（归属不确定）")
	case "unknown":
		proc += i18n.T("（归属未知）")
	}
	kv(c, t, i18n.T("程序"), proc)
	if f.ProcessPath != "" {
		kv(c, t, i18n.T("路径"), f.ProcessPath)
	}
	kv(c, t, i18n.T("选择项"), env.Dash(f.Selector))
	if f.Error != "" {
		kv(c, t, i18n.T("说明"), f.Error)
	}
	if d.TLS.Version != "" {
		kv(c, t, "TLS", d.TLS.Version+" · "+d.TLS.Cipher)
		kv(c, t, "ALPN", i18n.Tf("%s（客户端提供 %s）", env.Dash(d.TLS.ALPN), strings.Join(d.TLS.ClientALPN, ", ")))
		kv(c, t, "SNI", d.TLS.SNI)
		if d.TLS.ECH {
			kv(c, t, "ECH", i18n.T("ClientHello 带 ECH 扩展（GREASE）"))
		}
		for i, fp := range d.TLS.UpstreamCert {
			label := ""
			if i == 0 {
				label = i18n.T("上游证书")
			}
			kv(c, t, label, fp[:min(len(fp), 32)]+"…")
		}
	}
	tm := d.Timing
	if tm.EndMs > 0 || tm.TTFBMs > 0 {
		kv(c, t, i18n.T("时间线"), i18n.Tf("上游连接 %d ms · 上游 TLS %d ms · 客户端 TLS %d ms · 首字节 %d ms · 完成 %d ms",
			tm.UpstreamDialMs, tm.UpstreamTLSMs, tm.ClientTLSMs, tm.TTFBMs, tm.EndMs))
	}
	kv(c, t, i18n.T("大小"), i18n.Tf("请求 %s · 响应 %s", env.FmtBytes(f.ReqSize), env.FmtBytes(f.RespSize)))
}

func (p *Page) headers(c *ui.Context, t *ui.Theme, h []model.KV) {
	if len(h) == 0 {
		ui.Text(c, i18n.T("无")).FontSize(12).TextColor(t.TextMuted)
		return
	}
	if !p.reveal {
		h = redact.Headers(h)
	}
	for _, x := range h {
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Text(c, x.Key).Width(130).FontSize(12).Font("monospace").TextColor(t.TextMuted)
			ui.Text(c, x.Value).FontSize(12).Font("monospace").Grow(1)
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

func (p *Page) frames(c *ui.Context, t *ui.Theme, fs []model.CaptureWSFrame) {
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
			ui.Text(c, f.Time.Format("15:04:05")+" "+dir).FontSize(11).TextColor(t.TextMuted).Font("monospace")
			ui.Text(c, text).FontSize(12).Font("monospace").Grow(1)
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

// panel is the detail column beside the list: its start edge resizes it
// (split.go), and with wide it takes the whole page.
func (p *Page) panel(c *ui.Context, t *ui.Theme, key string, fn func()) {
	col := ui.Column(c.Key(key)).FillHeight().BorderColor(t.Border)
	if p.wide {
		col.Grow(1)
	} else {
		col.Shrink(0).BorderWidth(0, 0, 0, 1)
	}
	col.Children(func() {
		p.panelW = 0
		if !p.wide {
			p.e.PaneSize(env.SizeCaptureDetail, &p.detailW)
			p.panelW = env.DetailEdge(c, &p.detailW, defaultDetailWidth(c))
			col.Width(p.panelW)
		}
		fn()
	})
}
