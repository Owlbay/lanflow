package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 延迟测试: the URL and timeout every delay test uses (Settings.DelayURL,
// DelayTimeoutMs) and 切换节点时断开该组的连接 (Settings.DisconnectOnSwitch),
// in 设置 › 代理.

const (
	minDelayMs = 1000
	maxDelayMs = 20000
)

// validDelayURL mirrors the service's check: an http(s) URL with a host.
func validDelayURL(u string) bool {
	u = strings.TrimSpace(u)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return false
	}
	rest := u[strings.Index(u, "://")+3:]
	return rest != "" && !strings.HasPrefix(rest, "/")
}

func (p *Page) delaySection(c *ui.Context, s model.Settings) {
	e := p.e
	e.Kit.Section(c, i18n.T("延迟测试"), "", func() {
		if env.PhoneUI && e.Phone {
			p.phoneDelayRows(c, s)
		} else {
			p.delayRows(c, s)
		}
		p.switchRow(c, i18n.T("切换节点时断开该组的连接"), i18n.T("断开走该代理组的连接，让它们改走新节点"), s.DisconnectOnSwitch, func(on bool) {
			s.DisconnectOnSwitch = on
			p.save(s, "", nil)
		})
		if s.DisconnectOnSwitch {
			p.switchRow(c, i18n.T("保留 SSH 与活跃长连接"), i18n.T("切换节点时保留 SSH、RDP、VNC 及高速非网页长连接"), s.Advanced.KeepLongConnsOnSwitch, func(on bool) {
				s.Advanced.KeepLongConnsOnSwitch = on
				p.save(s, "", nil)
			})
		}
	})
}

// delayRows are 测速地址 and 测速超时 with their fields.
func (p *Page) delayRows(c *ui.Context, s model.Settings) {
	stackedRow(c, nil, i18n.T("测速地址"), i18n.T("默认 www.gstatic.com/generate_204"), func() {
		if p.delayURLErr == "" {
			p.delayURL.show(s.DelayURL)
		}
		in := env.AddressKeys(rowInput(c, "delay-url", &p.delayURL.text, 0, p.delayURLErr)).FillWidth().Font("monospace").Label(i18n.T("测速地址"))
		if in.Changed() {
			p.delayURLErr = ""
		}
		if p.delayURL.commit(in) {
			p.commitDelayURL(s)
		}
		if p.delayURLErr != "" {
			errorText(c, p.delayURLErr)
		}
	})
	p.e.Kit.Row(c, i18n.T("测速超时"), i18n.Tf("毫秒，%d–%d", minDelayMs, maxDelayMs), func() {
		fieldColumn(c, &p.delayMsErr, func() {
			if p.delayMsErr == "" {
				p.delayMs.show(strconv.Itoa(s.DelayTimeoutMs))
			}
			in := rowInput(c, "delay-ms", &p.delayMs.text, 84, p.delayMsErr).Keyboard(ui.KeyboardNumber).TextAlign(ui.End).FontFeatures("tnum").Label(i18n.T("测速超时"))
			if in.Changed() {
				p.delayMsErr = ""
			}
			if p.delayMs.commit(in) {
				p.commitDelayMs(s)
			}
		})
	})
}

func (p *Page) commitDelayURL(s model.Settings) {
	u := strings.TrimSpace(p.delayURL.text)
	if !validDelayURL(u) {
		p.delayURLErr = i18n.T("请输入以 http:// 或 https:// 开头的完整地址")
		return
	}
	if u == s.DelayURL {
		p.delayURLErr = ""
		return
	}
	s.DelayURL = u
	p.delayURLErr = ""
	p.save(s, i18n.T("已更新测速地址"), func(err error) { p.delayURLErr = err.Error() })
}

func (p *Page) commitDelayMs(s model.Settings) {
	n, err := strconv.Atoi(strings.TrimSpace(p.delayMs.text))
	if err != nil || n < minDelayMs || n > maxDelayMs {
		p.delayMsErr = i18n.Tf("超时须为 %d–%d 之间的毫秒数", minDelayMs, maxDelayMs)
		return
	}
	if n == s.DelayTimeoutMs {
		p.delayMsErr = ""
		return
	}
	s.DelayTimeoutMs = n
	p.delayMsErr = ""
	p.save(s, i18n.Tf("测速超时已改为 %d 毫秒", n), func(err error) { p.delayMsErr = err.Error() })
}
