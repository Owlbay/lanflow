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

// dnsSection is the DNS 查询 tab in a window that is not a phone's: the DNS
// in effect, the query and its result, and the cache flushes.
func (p *Page) dnsSection(c *ui.Context, running bool) {
	z := env.Sizes(c)
	res, errText := p.dnsOutcome()
	// A long answer (many records, long TXT strings) scrolls inside the
	// card instead of running past the bottom of the window.
	ui.Column(c).Gap(z.CardGap).Grow(1).MinHeight(0).Children(func() {
		p.currentDNS(c)
		env.Card(c).Shrink(1).MinHeight(0).Clip().Children(func() {
			ui.Row(c).Gap(8).Padding(z.CardPad).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Children(func() { p.dnsNameInput(c) })
				p.dnsTypeSelect(c)
				p.dnsButton(c, running)
			})
			if errText != "" || res != nil {
				ui.Scroll(c.Key("dnsres")).Shrink(1).MinHeight(0).Children(func() { p.dnsAnswer(c, res, errText) })
			}
		})
		ui.Row(c).Gap(8).Wrap().Shrink(0).Children(func() {
			for _, f := range p.flushes() {
				if env.Button(c.Key(f.label), env.Btn{Kind: env.Secondary, Label: f.label, Disabled: !running}).Clicked() {
					p.e.Try(f.failed, f.job, func() { p.e.Toast(f.done, false) })
				}
			}
		})
	})
}

// currentDNS is the line on the DNS in effect, linking to Settings › DNS.
func (p *Page) currentDNS(c *ui.Context) {
	p.effective()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 4).Shrink(0).Wrap().Children(func() {
		env.Text(c, env.TextCaption, i18n.T("当前 DNS")).TextColor(env.Tokens(c).Muted).SingleLine().Shrink(0)
		env.Text(c, env.TextCaption, dnsStatusText(p.effDNS)).Shrink(1)
		if l := p.e.GoLink(c, i18n.T("更改"), i18n.Tf("更改%s", "DNS"), env.Settings, "dns"); p.e.Touch {
			l.Padding(16, 12).Margin(0, 0, 0, -12) // its words start the line they wrap to
		}
	})
}

type flush struct {
	label, done, failed string
	job                 func() error
}

func (p *Page) flushes() []flush {
	return []flush{
		{i18n.T("清除 DNS 缓存"), i18n.T("已清除 DNS 缓存"), i18n.T("DNS 缓存没有清除"), p.e.API.FlushDNSCache},
		{i18n.T("清除 Fake-IP 缓存"), i18n.T("已清除 Fake-IP 缓存"), i18n.T("Fake-IP 缓存没有清除"), p.e.API.FlushFakeIPCache},
	}
}

func (p *Page) dnsOutcome() (*model.DNSResult, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dnsRes, p.dnsErr
}

func (p *Page) dnsNameInput(c *ui.Context) ui.Element {
	in := env.Input(c.Key("dns"), &p.dnsName, "").Placeholder(i18n.T("域名或 Fake-IP")).Font("monospace").Label(i18n.T("域名或 Fake-IP"))
	if in.Submitted() {
		p.query()
	}
	return in
}

func (p *Page) dnsTypeSelect(c *ui.Context) ui.Element {
	return env.Select(c.Key("dnstype"), i18n.T("记录类型"), &p.dnsType, dnsTypes)
}

func (p *Page) dnsButton(c *ui.Context, running bool) ui.Element {
	querying := p.querying.Load()
	return env.Button(c.Key("query"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("查询"), Busy: querying,
		Disabled: !running || strings.TrimSpace(p.dnsName) == "", OnClick: p.query})
}

// dnsAnswer is the last query's error or result.
func (p *Page) dnsAnswer(c *ui.Context, res *model.DNSResult, errText string) {
	z := env.Sizes(c)
	switch {
	case errText != "":
		env.ErrorText(c, errText).Padding(6, z.CardPad, 12, z.CardPad)
	case res != nil:
		p.dnsResult(c, *res)
	}
}

func (p *Page) dnsResult(c *ui.Context, r model.DNSResult) {
	k, z := env.Tokens(c), env.Sizes(c)
	ui.Column(c).Gap(4).Padding(4, z.CardPad, 12, z.CardPad).Selectable().Children(func() {
		head := fmt.Sprintf("%s  %s", r.Name, r.Type)
		if r.Status != "" {
			head += "  " + r.Status
		}
		if r.Millis > 0 {
			head += fmt.Sprintf("  %d ms", r.Millis)
		}
		muted := func(s string) ui.Element { return env.Text(c, env.TextCaption, s).TextColor(k.Muted) }
		plain := func(s string) { env.Text(c, env.TextCaption, s) }
		muted(head).Font("monospace")
		list := func(answers []string) {
			for _, a := range answers {
				env.Num(c, env.TextCaption, a).Font("monospace")
			}
		}
		switch {
		case r.Type == "FAKE-IP":
			muted(i18n.T("Fake-IP 反查对应域名"))
			if len(r.ReverseHosts) == 0 {
				plain(i18n.T("当前活动与已关闭连接中未找到该 Fake-IP 对应的域名。"))
			} else {
				list(r.ReverseHosts)
			}
		case r.Status == "NXDOMAIN":
			plain(i18n.T("域名不存在（NXDOMAIN）"))
		case len(r.AppAnswers) > 0 && r.FakeIP:
			// Fake-IP mode: what the app sees next to what it really is
			// (docs/design.md §5.7 DNS 查询).
			fk := ui.Row(c).Gap(24).AlignItems(ui.Start)
			if p.e.Phone {
				fk.Wrap().GapY(8)
			}
			fk.Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					muted(i18n.T("应用拿到的 Fake-IP"))
					list(r.AppAnswers)
				})
				ui.Column(c).Gap(2).Children(func() {
					muted(i18n.T("真实解析结果"))
					if len(r.Answers) == 0 {
						plain(i18n.T("没有记录"))
					}
					list(r.Answers)
				})
			})
			muted(i18n.T("Fake-IP 是内核分配的虚拟地址，连接时再按规则分流。"))
		case len(r.Answers) == 0:
			plain(i18n.T("没有记录"))
		default:
			list(r.Answers)
			if r.FakeIP {
				muted(i18n.T("Fake-IP 是内核分配的虚拟地址，连接时再按规则分流。"))
			} else if len(r.AppAnswers) > 0 && !sameAnswers(r.AppAnswers, r.Answers) {
				muted(i18n.Tf("应用通过%s拿到的结果：", p.appSourceName(r.AppSource)))
				list(r.AppAnswers)
			}
		}
	})
}

func (p *Page) appSourceName(src string) string {
	switch {
	case src == "listener":
		return i18n.T("内核 DNS 服务")
	case p.e.Mobile: // no TUN to speak of
		return i18n.T("系统 DNS")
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
