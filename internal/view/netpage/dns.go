package netpage

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

var dnsTypes = []string{"A", "AAAA", "CNAME", "HTTPS"}

// ---- DNS query ----

func (p *Page) dnsSection(c *ui.Context, t *ui.Theme, running bool) {
	e := p.e
	p.mu.Lock()
	res, errText := p.dnsRes, p.dnsErr
	p.mu.Unlock()
	if env.PhoneUI && e.Phone {
		p.phoneDNSSection(c, t, running, res, errText)
		return
	}
	// A long answer (many records, long TXT strings) scrolls inside the
	// box instead of running past the bottom of the window.
	ui.Column(c).Gap(6).Shrink(1).MinHeight(0).Children(func() {
		sectionTitle(c, t, i18n.T("DNS 查询"), i18n.T("经内核的解析器"), func() {
			flush := func(label string, job func() error, ok string) {
				b := env.LinkText(c, label, "")
				if !running {
					b.TextColor(t.TextMuted).Cursor(ui.CursorDefault).Disabled(true)
				} else if b.Clicked() {
					e.Run(job, ok)
				}
			}
			flush(i18n.T("清除 DNS 缓存"), e.API.FlushDNSCache, i18n.T("已清除 DNS 缓存"))
			ui.Text(c, "·").FontSize(12).TextColor(t.TextMuted)
			flush(i18n.T("清除 Fake-IP 缓存"), e.API.FlushFakeIPCache, i18n.T("已清除 Fake-IP 缓存"))
		})
		p.dnsGroup(c, t).Children(func() {
			ui.Row(c).Gap(8).PaddingX(12).MinHeight(40).AlignItems(ui.Center).Shrink(0).Children(func() {
				p.dnsNameInput(c)
				p.dnsTypeSelect(c)
				p.dnsButton(c, running)
			})
			p.dnsOutcome(c, t, res, errText)
		})
	})
}

// phoneDNSSection is DNS 查询 on a phone: the name on its own line, the
// record type and 查询 sharing the next one, and the two cache flushes as
// rows under the result. The whole of it scrolls: with the keyboard up,
// the query and its result keep their height and the flush rows leave the
// screen.
func (p *Page) phoneDNSSection(c *ui.Context, t *ui.Theme, running bool, res *model.DNSResult, errText string) {
	e := p.e
	ui.Scroll(c.Key("dnsphone")).Grow(1).Basis(0).MinHeight(0).Gap(6).Children(func() {
		sectionTitle(c, t, i18n.T("DNS 查询"), i18n.T("经内核的解析器"), nil)
		p.dnsGroup(c, t).Shrink(0).Children(func() {
			ui.Column(c).Gap(8).Padding(8, 12).Shrink(0).Children(func() {
				p.dnsNameInput(c).Grow(0).MinHeight(env.TouchSize)
				ui.Row(c).Gap(8).Children(func() {
					p.dnsTypeSelect(c).Grow(1).Basis(0).MinWidth(0).MinHeight(env.TouchSize)
					p.dnsButton(c, running).Grow(1).Basis(0).MinWidth(0).MinHeight(env.TouchSize)
				})
			})
			// No scroll of its own: the section's scrolls.
			switch {
			case errText != "":
				p.dnsError(c, t, errText)
			case res != nil:
				p.dnsResult(c, t, *res)
			}
		})
		p.dnsGroup(c, t).Shrink(0).MarginTop(6).Children(func() {
			flush := func(label string, job func() error, ok string) {
				if env.ActionRow(c, label, false, !running).Clicked() {
					e.Run(job, ok)
				}
			}
			flush(i18n.T("清除 DNS 缓存"), e.API.FlushDNSCache, i18n.T("已清除 DNS 缓存"))
			flush(i18n.T("清除 Fake-IP 缓存"), e.API.FlushFakeIPCache, i18n.T("已清除 Fake-IP 缓存"))
		})
	})
}

// dnsGroup is the bordered box of a DNS 查询 group.
func (p *Page) dnsGroup(c *ui.Context, t *ui.Theme) ui.Element {
	return ui.Column(c).Shrink(1).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Dividers(1, t.Border)
}

func (p *Page) dnsNameInput(c *ui.Context) ui.Element {
	in := ui.TextInput(c.Key("dns"), &p.dnsName).Placeholder(i18n.T("域名或 Fake-IP")).Font("monospace").Grow(1).Label(i18n.T("域名或 Fake-IP"))
	if in.Submitted() {
		p.query()
	}
	return in
}

func (p *Page) dnsTypeSelect(c *ui.Context) ui.Element {
	return ui.Select(c.Key("dnstype"), &p.dnsType, dnsTypes).Label(i18n.T("记录类型"))
}

func (p *Page) dnsButton(c *ui.Context, running bool) ui.Element {
	label := i18n.T("查询")
	querying := p.querying.Load()
	if querying {
		label = i18n.T("查询中…")
	}
	return ui.PrimaryButton(c, label).Disabled(!running || querying || strings.TrimSpace(p.dnsName) == "").OnClick(p.query).
		Tooltip(i18n.T("查询经由内核的解析器；Fake-IP 模式下同时显示应用实际拿到的地址和解析到的真实地址"))
}

// dnsOutcome is the last query's error or result.
func (p *Page) dnsOutcome(c *ui.Context, t *ui.Theme, res *model.DNSResult, errText string) {
	switch {
	case errText != "":
		p.dnsError(c, t, errText)
	case res != nil:
		ui.Scroll(c.Key("dnsres")).Shrink(1).Children(func() { p.dnsResult(c, t, *res) })
	}
}

func (p *Page) dnsError(c *ui.Context, t *ui.Theme, errText string) {
	ui.Text(c, errText).FontSize(12).TextColor(t.Danger).Padding(6, 12)
}

func (p *Page) dnsResult(c *ui.Context, t *ui.Theme, r model.DNSResult) {
	ui.Column(c).Gap(4).Padding(8, 12).Selectable().Children(func() {
		head := fmt.Sprintf("%s  %s", r.Name, r.Type)
		if r.Status != "" {
			head += "  " + r.Status
		}
		if r.Millis > 0 {
			head += fmt.Sprintf("  %d ms", r.Millis)
		}
		ui.Text(c, head).Font("monospace").FontSize(12).TextColor(t.TextMuted)
		list := func(answers []string) {
			for _, a := range answers {
				ui.Text(c, a).Font("monospace").FontSize(12).FontFeatures("tnum")
			}
		}
		switch {
		case r.Type == "FAKE-IP":
			ui.Text(c, i18n.T("Fake-IP 反查对应域名")).FontSize(11).TextColor(t.TextMuted)
			if len(r.ReverseHosts) == 0 {
				ui.Text(c, i18n.T("当前活动与已关闭连接中未找到该 Fake-IP 对应的域名。")).FontSize(12)
			} else {
				list(r.ReverseHosts)
			}
		case r.Status == "NXDOMAIN":
			ui.Text(c, i18n.T("域名不存在（NXDOMAIN）")).FontSize(12)
		case len(r.AppAnswers) > 0 && r.FakeIP:
			// Fake-IP mode: what the app sees next to what it really is
			// (docs/design.md §5.7 DNS 查询).
			fk := ui.Row(c).Gap(24).AlignItems(ui.Start)
			if p.e.Phone {
				fk.Wrap().GapY(8)
			}
			fk.Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, i18n.T("应用拿到的 Fake-IP")).FontSize(11).TextColor(t.TextMuted)
					list(r.AppAnswers)
				})
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, i18n.T("真实解析结果")).FontSize(11).TextColor(t.TextMuted)
					if len(r.Answers) == 0 {
						ui.Text(c, i18n.T("没有记录")).FontSize(12)
					}
					list(r.Answers)
				})
			})
			ui.Text(c, i18n.T("应用拿到的是内核分配的虚拟地址；连接建立时内核按规则分流，需要时再用真实地址连接。")).FontSize(11).TextColor(t.TextMuted)
		case len(r.Answers) == 0:
			ui.Text(c, i18n.T("没有记录")).FontSize(12)
		default:
			list(r.Answers)
			if r.FakeIP {
				ui.Text(c, i18n.T("这是 Fake-IP：应用拿到的是内核分配的虚拟地址，连接建立时内核再按规则解析真实地址并分流。")).FontSize(11).TextColor(t.TextMuted)
			} else if len(r.AppAnswers) > 0 && !sameAnswers(r.AppAnswers, r.Answers) {
				ui.Text(c, i18n.Tf("应用通过%s拿到的结果：", appSourceName(r.AppSource))).FontSize(11).TextColor(t.TextMuted)
				list(r.AppAnswers)
			}
		}
	})
}

func appSourceName(src string) string {
	if src == "listener" {
		return i18n.T("内核 DNS 服务")
	}
	return i18n.T("系统 DNS（TUN 接管）")
}

func sameAnswers(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, x := range b {
		if !seen[x] {
			return false
		}
	}
	return true
}

func (p *Page) query() {
	e := p.e
	name := strings.TrimSpace(p.dnsName)
	qtype := p.dnsType
	if name == "" || !p.querying.CompareAndSwap(false, true) {
		return
	}
	p.mu.Lock()
	p.dnsErr, p.dnsRes = "", nil
	p.mu.Unlock()
	e.Run(func() error {
		res, err := e.API.DNSQuery(name, qtype)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.querying.Store(false)
		if err != nil {
			p.dnsErr = err.Error()
		} else {
			p.dnsRes = &res
		}
		return nil
	}, "")
}
