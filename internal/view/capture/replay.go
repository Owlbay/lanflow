package capture

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/capture/redact"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 重新发送 (docs/capture.md §7.5): a recorded request opens in an editor
// (method, URL, headers, body), is sent again through the core and the
// answer shows below, like an API testing tool.

var replayMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

type replayState struct {
	mu sync.Mutex

	open    bool
	session int // a new editor gets fresh widget state
	loading bool

	method  string
	url     string
	headers string // "Name: value" per line
	body    string
	binary  []byte // a body that is not text: sent unchanged, not editable
	note    string // e.g. the recorded body was cut
	direct  bool
	follow  bool
	tab     int  // 0 headers, 1 body
	big     bool // the dialog enlarged to the window

	busy   bool
	res    *model.ReplayResult
	err    string
	resTab int // 0 body, 1 headers
	// bodies are the previews of res's body (body.go), dropped with it.
	bodies previewCache

	orig replayEdit          // as the editor opened
	seen *model.ReplayResult // the answer scrolled to, and said

	// The address is to take the focus once the record is loaded, if it is
	// still where the editor put it then.
	focus, held bool
}

// replayEdit is what of the editor closing it would lose.
type replayEdit struct {
	method, url, headers, body string
	binary, direct, follow     bool
}

// edit is the editor's content. Call with mu held.
func (r *replayState) edit() replayEdit {
	return replayEdit{r.method, r.url, r.headers, r.body, r.binary != nil, r.direct, r.follow}
}

// openReplay loads record id and opens the editor with it; send sends it
// at once (重新发送 without editing).
func (p *Page) openReplay(id int64, send bool) {
	r := &p.rp
	r.mu.Lock()
	r.open, r.loading, r.res, r.err, r.busy = true, true, nil, "", false
	r.session++
	r.focus, r.held = true, true
	r.orig = r.edit() // what is left of the last one is no change of this one
	r.mu.Unlock()
	api, redraw := p.e.API, p.e.Redraw
	go func() {
		d, err := api.CaptureFlow(id)
		r.mu.Lock()
		r.loading = false
		if err != nil {
			r.err = err.Error()
		} else {
			r.fill(d)
		}
		r.mu.Unlock()
		redraw()
		if send && err == nil {
			p.sendReplay()
		}
	}()
}

// fill takes the editor's content from a record. Call with mu held.
func (r *replayState) fill(d model.CaptureFlowDetail) {
	f := d.Flow
	r.method = strings.ToUpper(f.Method)
	if r.method == "" {
		r.method = "GET"
	}
	r.url = flowURL(f, false)
	r.binary, r.body, r.note, r.tab = nil, "", "", 0
	hdr := d.ReqHeader
	body := d.ReqBody
	if enc := headerJoined(hdr, "content-encoding"); enc != "" {
		// a compressed request body is edited as text and sent plain
		if dec, ok := redact.Decode(body, enc); ok {
			body = dec
			hdr = dropHeader(hdr, "content-encoding")
		}
	}
	var lines []string
	for _, kv := range hdr {
		if strings.HasPrefix(kv.Key, ":") {
			continue // HTTP/2 pseudo headers: the URL and method carry them
		}
		lines = append(lines, kv.Key+": "+kv.Value)
	}
	r.headers = strings.Join(lines, "\n")
	switch {
	case len(body) == 0:
	case utf8.Valid(body):
		r.body = string(body)
	default:
		r.binary = body
	}
	if d.ReqBodySize > int64(len(d.ReqBody)) {
		r.note = i18n.Tf("记录的请求体被截断（%s / %s），发送的是截断后的内容。", env.FmtBytes(int64(len(d.ReqBody))), env.FmtBytes(d.ReqBodySize))
	}
	if len(body) > 0 {
		r.tab = 1
	}
	r.orig = r.edit()
}

func dropHeader(h []model.KV, name string) []model.KV {
	var out []model.KV
	for _, kv := range h {
		if !strings.EqualFold(kv.Key, name) {
			out = append(out, kv)
		}
	}
	return out
}

// request is what the editor holds. Call with mu held.
func (r *replayState) request() model.ReplayRequest {
	req := model.ReplayRequest{Method: strings.TrimSpace(r.method), URL: strings.TrimSpace(r.url), Direct: r.direct, FollowRedirects: r.follow}
	req.Header = parseHeaderLines(r.headers)
	if r.binary != nil {
		req.Body = r.binary
	} else if r.body != "" {
		req.Body = []byte(r.body)
	}
	return req
}

func parseHeaderLines(s string) []model.KV {
	var out []model.KV
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		k, v, _ := strings.Cut(l, ":")
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, model.KV{Key: k, Value: strings.TrimSpace(v)})
		}
	}
	return out
}

func (p *Page) sendReplay() {
	r := &p.rp
	r.mu.Lock()
	if r.busy {
		r.mu.Unlock()
		return
	}
	req := r.request()
	r.busy, r.err = true, ""
	r.mu.Unlock()
	api, redraw := p.e.API, p.e.Redraw
	redraw()
	go func() {
		res, err := api.ReplayRequest(req)
		// The masked preview of the answer, shown first, is made here
		// rather than by the view (body.go).
		var made map[bodyKey]*bodyPreview
		if err == nil && len(res.Body) > 0 {
			made = map[bodyKey]*bodyPreview{{resp: true}: makePreview(res.Body, dropHeader(res.Header, "content-encoding"), false)}
		}
		r.mu.Lock()
		r.busy = false
		if err != nil {
			r.err, r.res = err.Error(), nil
		} else {
			r.res = &res
		}
		r.bodies.reset(made)
		r.mu.Unlock()
		redraw()
	}()
}

// curl renders the editor as a curl command for the current OS shell.
// Call with mu held.
func (r *replayState) curl() string {
	return r.curlFor(runtime.GOOS)
}

func (r *replayState) curlFor(goos string) string {
	bin := "curl"
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	if goos == "windows" {
		bin = "curl.exe"
		q = func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	}
	req := r.request()
	parts := []string{bin}
	if req.Method != "" && req.Method != "GET" {
		parts = append(parts, "-X", q(req.Method))
	}
	parts = append(parts, q(req.URL))
	for _, kv := range req.Header {
		parts = append(parts, "-H", q(kv.Key+": "+kv.Value))
	}
	if len(req.Body) > 0 {
		if r.binary != nil {
			parts = append(parts, "--data-binary", "@body.bin")
		} else {
			parts = append(parts, "--data-raw", q(string(req.Body)))
		}
	}
	if req.FollowRedirects {
		parts = append(parts, "-L")
	}
	return strings.Join(parts, " ")
}

func (p *Page) replayModal(c *ui.Context) {
	r := &p.rp
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.open {
		return
	}
	e, k := p.e, env.Tokens(c)
	// Lines of the header and body editors: more in the enlarged dialog.
	minL, maxL := 6, 12
	if r.big {
		minL, maxL = 12, 40
	}
	env.Dialog(c.Key(fmt.Sprint("replay-", r.session)), &r.open, env.DialogOptions{
		Title: i18n.T("重新发送请求"), Width: env.DialogWideWidth, Expanded: &r.big,
		OK: &env.Btn{Label: i18n.T("发送"), Busy: r.busy, Disabled: r.loading || strings.TrimSpace(r.url) == "",
			OnClick: func() { go p.sendReplay() }},
		Working: i18n.T("发送中…"), Enter: true, Err: r.err, Unsaved: r.edit() != r.orig,
		// The menu is built with the dialog: mu is held.
		Menu: func(c *ui.Context, m *ui.Menu) {
			if env.Item(m, i18n.T("复制为 cURL")).Chosen() {
				c.WriteClipboard(r.curl())
				e.Toast(i18n.T("已复制（包含未打码的凭据）"), false)
			}
			if r.binary != nil && env.Item(m, i18n.T("清空")).Chosen() {
				r.binary = nil
				c.Invalidate()
			}
		},
	}, func() {
		computer := env.FormOf(c) != env.FormPhone // where no keyboard comes up
		if r.loading {
			// It has the focus meanwhile, so that Enter opens no menu.
			wait := ui.Row(c.Key("loading")).Shrink(0).Focusable().FocusRing(false)
			if computer {
				wait.AutoFocus()
				r.held = wait.Focused()
			}
			wait.Children(func() { env.Spinner(c, env.Sizes(c).IconInline, i18n.T("加载中")) })
			return
		}
		env.RowGroup(c.Key("request"), func() {
			env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("方法"), Value: r.method,
				Options: replayMethods, OnPick: func(i int) { r.method = replayMethods[i] }})
			address := env.AddressKeys(env.RowInput(c, &r.url, env.RowInputOptions{Label: i18n.T("网址")}))
			if r.focus {
				r.focus = false
				if computer && r.held {
					address.Focus()
				}
			}
		})
		env.RowGroup(c.Key("options"), func() {
			env.RowSwitch(c, i18n.T("直接连接（不经内核）"), "", &r.direct)
			env.RowSwitch(c, i18n.T("跟随重定向"), "", &r.follow)
		})
		ui.Row(c).Shrink(0).Children(func() {
			env.Segment(c.Key("rp-tab"), []string{i18n.T("请求头"), i18n.T("请求体")}, r.tab, func(i int) { r.tab = i }).Label(i18n.T("请求页签"))
		})
		ui.Column(c).Shrink(0).Gap(10).Children(func() {
			switch r.tab {
			case 0:
				area(c, "rp-headers", i18n.T("请求头"), &r.headers, minL, maxL).Placeholder("Content-Type: application/json")
				note(c, i18n.T("每行一个「名称: 值」；Host 会作为请求的主机名，Content-Length 等由发送时自动计算。"))
			case 1:
				if r.binary != nil {
					note(c, i18n.Tf("二进制请求体（%s），按原样发送，不能编辑。", env.FmtBytes(int64(len(r.binary)))))
				} else {
					area(c, "rp-body", i18n.T("请求体"), &r.body, minL, maxL)
				}
			}
			if r.note != "" {
				env.Text(c, env.TextCaption, r.note).TextColor(k.WarnText)
			}
			p.replayResult(c)
		})
	}, nil)
}

// replayResult shows the answer. Call with mu held.
func (p *Page) replayResult(c *ui.Context) {
	r, k := &p.rp, env.Tokens(c)
	if r.busy || r.res == nil { // the button says it is being sent
		return
	}
	res := r.res
	answer := env.Frame(c, ui.Column(c.Key("answer"))).Shrink(0).Gap(8).Padding(12)
	if r.seen != res { // it may be under the editors, out of sight
		r.seen = res
		answer.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		if res.Error == "" || res.Status != 0 { // else an alert says why
			c.Announce(strconv.Itoa(res.Status) + " " + res.StatusText)
		}
	}
	answer.Children(func() {
		if res.Error != "" && res.Status == 0 {
			env.ErrorText(c, i18n.Tf("请求失败（%d ms）：%s", res.DurationMs, res.Error)).Selectable()
			return
		}
		via := i18n.T("经内核")
		if res.Via == "direct" {
			via = i18n.T("直接连接")
		}
		col := k.Text
		if res.Status >= 400 {
			col = k.BadText
		}
		ui.Row(c).Gap(10).GapY(8).Wrap().AlignItems(ui.Center).Children(func() {
			env.Num(c, env.TextBodyStrong, strconv.Itoa(res.Status)+" "+res.StatusText).TextColor(col)
			env.Num(c, env.TextCaption, fmt.Sprintf("%s · %s · %s · %s", res.Proto, fmtDur(res.DurationMs), env.FmtBytes(res.BodySize), via)).TextColor(k.Muted)
			ui.Spacer(c)
			env.Segment(c.Key("rp-restab"), []string{i18n.T("响应体"), i18n.T("响应头")}, r.resTab, func(i int) { r.resTab = i }).Label(i18n.T("响应页签"))
		})
		if res.Truncated {
			note(c, i18n.Tf("响应体超过 %s，只显示前面部分。", env.FmtBytes(4<<20)))
		}
		// The answer takes the window's height left by the editors (about
		// 420 DIPs), all of it in the enlarged dialog.
		ui.Scroll(c).MaxHeight(env.DialogMaxHeight(c, 420)).Selectable().Children(func() {
			if r.resTab == 1 {
				p.headers(c, res.Header)
				return
			}
			// already decoded by the service
			p.showBody(c, &r.bodies, bodyKey{resp: true, reveal: p.reveal}, res.Body, res.BodySize, dropHeader(res.Header, "content-encoding"))
		})
	})
}
