package probe

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/probehist"
	"lanflow/internal/view/env"
)

func save(t *testing.T, api *fake.Fake, fn func(set *model.ProbeSettings)) {
	t.Helper()
	set := api.Settings()
	fn(&set.Probe)
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
}

func everything(set *model.ProbeSettings) {
	*set = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}
}

func toggle(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for range 30 {
		a, ok := tt.AccessByRole(ui.RoleSwitch, name)
		if ok && a.Bounds.H >= 14 {
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			settle(tt)
			return
		}
		tt.Scroll(590, 400, 0, 100)
		settle(tt)
	}
	t.Fatalf("no switch %q", name)
}

// Opening 检测设置 and every line's details asks and downloads nothing, on
// the desktop and on a phone, whatever there is to show.
func TestOpeningAsksNothing(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for _, results := range []bool{false, true} {
			api, p, r, tt := open(t, 1180, 6000)
			p.e.Phone, p.e.Mobile, p.e.Touch = phone, phone, phone
			save(t, api.Fake, everything)
			if results {
				api.ShowProbe(node, fake.ProbeTwoAddresses)
				api.ShowReach(node, fake.ReachMixed)
				api.ShowStability(node, fake.StabilityChanged)
				api.ShowHistory(node, fake.HistoryChanged)
			}
			settle(tt)
			// Each once: a service closes the one open before it.
			opened := map[string]bool{}
			for range 3 {
				for _, a := range tt.AccessAll() {
					if a.Role == ui.RoleDisclosure && !a.Expanded && !opened[a.Name] {
						click(t, tt, a.Name)
						settle(tt)
						opened[a.Name] = true
					}
				}
			}
			if min := 3; len(opened) < min || results && len(opened) < 38 {
				t.Errorf("phone %v, results %v: opened %d lines", phone, results, len(opened))
			}
			p.openSettings()
			settle(tt)
			want(t, tt, "在线来源", "本地名单", "检测更多服务", "记录检测历史", "数据：The Spamhaus Project · "+env.FmtDate(api.ProbeLists()[5].PublishedAt)+" · (c) 2026 The Spamhaus Project SLU")
			if len(api.made) != 0 || len(r.toasts) != 0 {
				t.Errorf("phone %v, results %v: asked without a button: %q %q", phone, results, api.made, r.toasts)
			}
		}
	}
}

// Each switch of 检测设置 is saved at once and changes nothing else, not
// even what was saved elsewhere after the page was drawn.
func TestSettingsSwitches(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for _, c := range []struct {
			name string
			of   func(set *model.ProbeSettings) *bool
		}{
			{"IPQuery", func(s *model.ProbeSettings) *bool { return &s.IPQuery }},
			{"IPPure", func(s *model.ProbeSettings) *bool { return &s.IPPure }},
			{"登记与路由", func(s *model.ProbeSettings) *bool { return &s.Registry }},
			{"双栈", func(s *model.ProbeSettings) *bool { return &s.DualStack }},
			{"官方网段与 Tor", func(s *model.ProbeSettings) *bool { return &s.NetworkLists }},
			{"Spamhaus DROP", func(s *model.ProbeSettings) *bool { return &s.SpamhausDROP }},
			{"iCloud 专用代理", func(s *model.ProbeSettings) *bool { return &s.AppleRelay }},
			{"检测更多服务", func(s *model.ProbeSettings) *bool { return &s.MoreServices }},
			{"记录检测历史", func(s *model.ProbeSettings) *bool { return &s.History }},
		} {
			api, p, r, tt := open(t, 1180, 1600)
			p.e.Phone, p.e.Mobile, p.e.Touch = phone, phone, phone
			p.openSettings()
			settle(tt)
			set := api.Settings() // changed elsewhere, not drawn yet
			set.Appearance = "dark"
			if err := api.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			for range 2 { // there and back
				*c.of(&set.Probe) = !*c.of(&set.Probe)
				toggle(t, tt, c.name)
				if got := api.Settings(); got.Probe != set.Probe || got.Appearance != set.Appearance {
					t.Errorf("phone %v, %s: saved %+v %q, want %+v", phone, c.name, got.Probe, got.Appearance, set.Probe)
				}
			}
			if len(api.made) != 0 || len(r.toasts) != 0 {
				t.Errorf("%s: %q %q", c.name, api.made, r.toasts)
			}
		}
	}
}

// A source turned off is not in the next check, and its line says so and
// turns it on again.
func TestSourceOff(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1400)
	click(t, tt, "检测设置")
	settle(tt)
	toggle(t, tt, "登记与路由")
	click(t, tt, "关闭")
	settle(tt)
	want(t, tt, "检测会经所选出口访问 Cloudflare（无回应时改问 ipify）、IPQuery、IPPure 和上列服务，不登录账号。")
	click(t, tt, "开始检测")
	if r := find(t, p, "ip:registry"); r.word != "未启用" || r.act == nil {
		t.Fatalf("%+v", r)
	}
	click(t, tt, "启用 登记与路由")
	if !api.Settings().Probe.Registry {
		t.Fatal("not turned on")
	}
	// The results are still those of the check without it.
	if r := find(t, p, "ip:registry"); r.word != "未检测" || r.text != "已启用，下次检测时生效" || r.act != nil || !slices.Equal(r.notes, []string{registryAsks()}) {
		t.Errorf("%+v", r)
	}
	// It was not asked, so it is not among what came to no conclusion.
	if g := p.read().exitGroup(); strings.Contains(g.summary, "未确认") {
		t.Error(g.summary)
	}
}

// failing refuses to save.
type failing struct{ *calls }

func (failing) SaveSettings(model.Settings) error { return errors.New("磁盘已满") }
func (failing) UpdateSettings(model.Settings, model.Settings) error {
	return errors.New("磁盘已满")
}

func TestSettingsNotSaved(t *testing.T) {
	api, p, r, tt := open(t, 1180, 1600)
	p.e.API = failing{api}
	var said env.Note
	p.e.Notify = func(n env.Note) { said = n }
	p.openSettings()
	settle(tt)
	toggle(t, tt, "IPQuery")
	if a, _ := tt.AccessByRole(ui.RoleSwitch, "IPQuery"); !a.Checked || a.Disabled {
		t.Errorf("the switch: %+v", a)
	}
	if said.Title != "检测设置没有保存" || said.Raw != "磁盘已满" || len(r.toasts) != 0 {
		t.Errorf("said %+v, toasts %q", said, r.toasts)
	}
}

// 启用 on the page writes the setting, nothing more: the download of the
// lists follows from it.
func TestTurnOnInPlace(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api, p, _, tt := open(t, 1180, 3000)
		p.e.Phone, p.e.Mobile, p.e.Touch = phone, phone, phone
		tt.Frame()
		before := api.Settings().Probe
		if r := find(t, p, "ip:lists"); !strings.Contains(r.text, "3.3 MB 官方网段：Tor、AWS、Google、Oracle、Cloudflare") {
			t.Errorf("启用 does not say what is downloaded: %+v", r)
		}
		click(t, tt, "启用 网段名单")
		click(t, tt, "启用 更多服务")
		click(t, tt, "启用 历史")
		before.NetworkLists, before.MoreServices, before.History = true, true, true
		if got := api.Settings().Probe; got != before {
			t.Errorf("phone %v: %+v, want %+v", phone, got, before)
		}
		tt.Frame()
		want(t, tt, "更多服务 · "+node, "暂无记录")
		if tt.HasText("未启用") || len(api.made) != 0 {
			t.Errorf("phone %v: %q %q", phone, api.made, tt.Texts())
		}
		// ↻ asks 更多服务 alone; the whole check includes it.
		click(t, tt, "只重新检测 更多服务 · "+node)
		if got := strings.Join(api.made, "|"); got != "reach "+node {
			t.Errorf("calls %q", got)
		}
		if g := p.read().reachGroup(); !g.checked || !strings.Contains(g.summary, " / 8 可达") {
			t.Errorf("%+v", g)
		}
	}
}

// What a list that is on could not say, and why, each in its own words.
func TestListStates(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	have := func(id string) model.ProbeList { // whole, and without IPv6
		return model.ProbeList{ID: id, Enabled: true, Entries: 10, IPv4: 10, UpdatedAt: at}
	}
	both := func(id string) model.ProbeList {
		l := have(id)
		l.IPv6 = 5
		return l
	}
	part := have("cloudflare") // its IPv6 file never arrived
	part.Partial = true
	partFailed := part
	partFailed.Error = model.SourceFailed
	noASN := both("drop")
	noASN.Partial = true
	partOld := part
	partOld.Expired = true
	loading := model.ProbeList{ID: "aws", Enabled: true, Updating: true}
	failed := model.ProbeList{ID: "aws", Enabled: true, Error: model.SourceTimeout}
	missing := model.ProbeList{ID: "aws", Enabled: true}
	expired := have("aws")
	expired.Expired, expired.Error = true, model.SourceTimeout
	stale := have("tor")
	stale.Error = model.SourceTimeout
	on := model.ProbeSettings{NetworkLists: true}
	const v4, v6 = "203.0.113.10", "2001:db8::10"
	for _, c := range []struct {
		what      string
		lists     []model.ProbeList
		ip        string
		checked   []string
		hits      []model.ListHit
		dot, word string
		text      string
		detail    string // of the list named last
	}{
		{"clear", []model.ProbeList{have("tor")}, v4, []string{"tor"}, nil, "green", "", "未命中 Tor", ""},
		{"loading", []model.ProbeList{have("tor"), loading}, v4, []string{"tor"}, nil, "", "", "未命中 Tor · 下载中：AWS", "下载中…"},
		{"failed", []model.ProbeList{have("tor"), failed}, v4, []string{"tor"}, nil, "gray", "", "未命中 Tor · 更新失败：AWS", "更新失败（超时） · 没有比对"},
		{"expired", []model.ProbeList{have("tor"), expired}, v4, []string{"tor"}, nil, "gray", "", "未命中 Tor · 已过期：AWS", "已过期 · 更新于 2026-12-01 · 更新失败（超时） · 没有比对"},
		{"missing", []model.ProbeList{have("tor"), missing}, v4, []string{"tor"}, nil, "gray", "", "未命中 Tor · 未下载：AWS", "未下载 · 没有比对"},
		{"family", []model.ProbeList{have("aws"), have("tor")}, v6, []string{"aws"}, nil, "green", "", "未命中 AWS · 不覆盖 IPv6：Tor", "名单里没有 IPv6 地址 · 没有比对"},
		{"only family", []model.ProbeList{have("tor")}, v6, nil, nil, "gray", "没有比对", "不覆盖 IPv6：Tor", "名单里没有 IPv6 地址 · 没有比对"},
		{"incomplete", []model.ProbeList{have("tor"), part}, v6, nil, nil, "gray", "没有比对", "下载不完整：Cloudflare · 不覆盖 IPv6：Tor", "下载不完整 · 没有比对"},
		{"incomplete, just failed", []model.ProbeList{both("aws"), partFailed}, v6, []string{"aws"}, nil, "gray", "", "未命中 AWS · 下载不完整：Cloudflare", "下载不完整 · 更新失败（连接失败） · 没有比对"},
		{"incomplete, other family", []model.ProbeList{have("tor"), part}, v4, []string{"tor", "cloudflare"}, nil, "green", "", "未命中 Tor、Cloudflare", "下载不完整 · 只比对了已下载的部分"},
		{"incomplete, no ASNs", []model.ProbeList{have("tor"), noASN}, v4, []string{"tor"}, nil, "gray", "", "未命中 Tor · 下载不完整：Spamhaus DROP", "下载不完整 · 没有比对"},
		{"incomplete, hit", []model.ProbeList{noASN}, v4, []string{"drop"}, []model.ListHit{{List: "drop", Prefix: "203.0.113.0/24"}}, "red", "", "命中 Spamhaus DROP", ""},
		{"incomplete and expired", []model.ProbeList{both("aws"), partOld}, v4, []string{"aws"}, nil, "gray", "", "未命中 AWS · 已过期：Cloudflare", "已过期 · 更新于 2026-12-01 · 下载不完整 · 没有比对"},
		{"covers it, not compared", []model.ProbeList{have("tor"), both("aws")}, v4, []string{"tor"}, nil, "gray", "", "未命中 Tor · 没有比对：AWS", "没有比对"},
		{"none yet", []model.ProbeList{loading}, v4, nil, nil, "", "", "下载中：AWS", "下载中…"},
		{"old copy", []model.ProbeList{stale}, v4, []string{"tor"}, nil, "green", "", "未命中 Tor", "更新失败（超时） · 仍在使用 2026-12-01 的版本"},
		{"hit while loading", []model.ProbeList{have("tor"), loading}, v4, []string{"tor"}, []model.ListHit{{List: "tor"}}, "red", "", "命中 Tor · 下载中：AWS", "下载中…"},
	} {
		a := model.ExitAddress{IP: c.ip, ListsChecked: c.checked, Lists: c.hits}
		r := exit{rep: model.IPReport{Addresses: []model.ExitAddress{a}}, set: on, lists: c.lists}.listed(a)
		if r.dot != c.dot || r.word != c.word || r.text != c.text || r.act != nil {
			t.Errorf("%s: %q %q %q, want %q %q %q", c.what, r.dot, r.word, r.text, c.dot, c.word, c.text)
		}
		if got := detail(r, listName(c.lists[len(c.lists)-1].ID)); got != c.detail && c.detail != "" {
			t.Errorf("%s: detail %q, want %q", c.what, got, c.detail)
		}
		update := slices.ContainsFunc(c.lists, func(l model.ProbeList) bool {
			return !l.Updating && (l.Partial || l.Expired || l.Error != "" || l.Entries == 0)
		})
		if got := slices.ContainsFunc(r.links, func(l link) bool { return l.text == "立即更新名单" }); got != update {
			t.Errorf("%s: offers the update %v, want %v", c.what, got, update)
		}
	}
	// Before a check a list that failed shows too, one that is fine not.
	x := exit{set: on, lists: []model.ProbeList{have("tor"), failed}}
	if r := x.listsReady(); r.text != "更新失败：AWS" || r.dot != "gray" || detail(r, "Tor") != "已下载" {
		t.Errorf("before: %+v", r)
	}
	x.lists = []model.ProbeList{have("tor"), part}
	if r := x.listsReady(); r.text != "下载不完整：Cloudflare" || detail(r, "Tor") != "已下载" || r.links[0].text != "立即更新名单" {
		t.Errorf("before, incomplete: %+v", r)
	}
	// 检测设置 says it too.
	if got := listState(part); !strings.HasPrefix(got, "10 条 · ") || !strings.HasSuffix(got, " · 下载不完整") {
		t.Errorf("检测设置: %q", got)
	}
	if got := listState(have("tor")); strings.Contains(got, "不完整") {
		t.Errorf("检测设置: %q", got)
	}
}

// Without the ASN of an address only the networks of DROP are compared with
// it: the line says so, and is no "fine".
func TestDropWithoutASN(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	drop := model.ProbeList{ID: "drop", Enabled: true, Entries: 10, IPv4: 8, IPv6: 2, UpdatedAt: at}
	tor := model.ProbeList{ID: "tor", Enabled: true, Entries: 10, IPv4: 10, UpdatedAt: at}
	old, never := drop, model.ProbeList{ID: "drop", Enabled: true, Error: model.SourceTimeout}
	old.Error = model.SourceTimeout
	part := drop
	part.Partial = true
	const why = "本地库没有它的 ASN，只比对了网段"
	for _, c := range []struct {
		what, asn  string
		lists      []model.ProbeList
		checked    []string
		word, text string
		detail     string
	}{
		{"alone", "", []model.ProbeList{drop}, nil, "", "Spamhaus DROP：" + why, "网段不在名单中 · " + why},
		{"with others", "", []model.ProbeList{tor, drop}, []string{"tor"}, "", "未命中 Tor · Spamhaus DROP：" + why, "网段不在名单中 · " + why},
		{"old copy", "", []model.ProbeList{old}, nil, "", "Spamhaus DROP：" + why, "网段不在名单中 · " + why + " · 更新失败（超时） · 仍在使用 2026-12-01 的版本"},
		{"never downloaded", "", []model.ProbeList{never}, nil, "没有比对", "更新失败：Spamhaus DROP", "更新失败（超时） · 没有比对"},
		{"incomplete", "", []model.ProbeList{part}, nil, "没有比对", "下载不完整：Spamhaus DROP", "下载不完整 · 没有比对"},
		{"known", "AS64500", []model.ProbeList{drop}, nil, "没有比对", "没有比对：Spamhaus DROP", "没有比对"},
	} {
		a := model.ExitAddress{IP: "203.0.113.10", Local: model.EndpointInfo{ASN: c.asn}, ListsChecked: c.checked}
		r := exit{set: model.ProbeSettings{SpamhausDROP: true}, lists: c.lists}.listed(a)
		if r.dot != "gray" || r.word != c.word || r.text != c.text || detail(r, "Spamhaus DROP") != c.detail {
			t.Errorf("%s: %q %q %q, %q", c.what, r.dot, r.word, r.text, detail(r, "Spamhaus DROP"))
		}
	}
}

// A hit of DROP credits its publisher, with the copyright as published.
func TestSpamhausCredit(t *testing.T) {
	const credit = "数据：The Spamhaus Project · 2026-12-01 · (c) 2026 The Spamhaus Project SLU"
	drop := model.ProbeList{ID: "drop", Enabled: true, Entries: 10, PublishedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), Copyright: "(c) 2026 The Spamhaus Project SLU"}
	x := exit{set: model.ProbeSettings{SpamhausDROP: true}, lists: []model.ProbeList{drop}}
	a := model.ExitAddress{IP: "203.0.113.10", ListsChecked: []string{"drop"}}
	if r := x.listed(a); slices.Contains(r.notes, credit) || r.dot != "green" {
		t.Errorf("no hit: %+v", r)
	}
	a.Lists = []model.ListHit{{List: "drop", Prefix: "203.0.113.0/24"}}
	if r := x.listed(a); !slices.Contains(r.notes, credit) || r.dot != "red" || detail(r, "Spamhaus DROP") != "在名单中 · 203.0.113.0/24" {
		t.Errorf("hit: %+v", r)
	}
	a.Lists = []model.ListHit{{List: "drop"}}
	if r := x.listed(a); !slices.Contains(r.notes, credit) || detail(r, "Spamhaus DROP") != "所属 ASN 在名单中" {
		t.Errorf("hit of the ASN: %+v", r)
	}
}

// 三轮复测 and 历史 say what was observed, of each family by itself, and
// only that.
func TestSameness(t *testing.T) {
	for _, c := range []struct {
		o         sameness
		dot, text string
	}{
		{sameness{valid: 3, compared: 2, v4: 1}, "green", "地址未变"},
		{sameness{valid: 3, compared: 1, v4: 1, v6: 1}, "green", "地址未变（IPv4 与 IPv6 各一个）"},
		{sameness{valid: 3, compared: 1, v4: 1, v6: 1, networks: 1}, "green", "地址未变（IPv4 与 IPv6 各一个）"},
		{sameness{valid: 1, v4: 1}, "gray", "同一地址族的有效观测不足两次，无法比较"},
		{sameness{valid: 2, v4: 1, v6: 1}, "gray", "同一地址族的有效观测不足两次，无法比较"},
		{sameness{valid: 3, compared: 2, v4: 2, changes: 1}, "orange", "2 个 IPv4 地址 · 变化 1 次"},
		{sameness{valid: 3, compared: 2, v4: 2, v6: 1, changes: 2}, "orange", "2 个 IPv4 地址、1 个 IPv6 地址 · 变化 2 次"},
		{sameness{valid: 9, compared: 7, v4: 2, networks: 2}, "green", "2 个网络环境共 2 个 IPv4 地址 · 同一网络内没有观察到变化"},
		{sameness{valid: 9, compared: 7, v4: 3, networks: 2, changes: 1}, "orange", "2 个网络环境共 3 个 IPv4 地址 · 同一网络内变化 1 次"},
	} {
		if text, dot := c.o.text(); text != c.text || dot != c.dot {
			t.Errorf("%+v: %q %q, want %q %q", c.o, dot, text, c.dot, c.text)
		}
	}
}

// 历史 of the direct connection says "no change" only of what was compared:
// an address seen once in each network, or in an unknown one, was not.
func TestHistoryCompared(t *testing.T) {
	const a, b, c6 = "203.0.113.1", "203.0.113.2", "2001:db8::1"
	type check struct{ network, ip string }
	for _, c := range []struct {
		what      string
		in        []check
		dot, text string
	}{
		{"once by each family, once elsewhere", []check{{"n1", a}, {"n1", c6}, {"n2", b}}, "gray", "2 个网络环境 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{"once by each family, and unknown", []check{{"n1", a}, {"n1", c6}, {"", a}}, "gray", "1 次网络环境未知 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{"once by each family, apart, and unknown", []check{{"n1", a}, {"n2", c6}, {"", a}}, "gray", "1 次网络环境未知 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{"once in each network", []check{{"n1", a}, {"n2", b}}, "gray", "2 个网络环境 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{"others in unknown networks", []check{{"n1", a}, {"", b}, {"", "203.0.113.3"}, {"", b}}, "gray", "3 个 IPv4 地址 · 其中 3 次网络环境未知，无法判断是否变化"},
		{"compared, and others unknown", []check{{"n1", a}, {"n1", a}, {"", b}}, "gray", "2 个 IPv4 地址 · 其中 1 次网络环境未知，无法判断是否变化"},
		{"two compared, and others unknown", []check{{"n1", a}, {"n1", a}, {"n2", b}, {"", b}}, "gray", "至少 2 个网络环境共 2 个 IPv4 地址 · 其中 1 次网络环境未知，无法判断是否变化"},
		{"all unknown, several", []check{{"", a}, {"", b}, {"", a}}, "gray", "2 个 IPv4 地址 · 网络环境未知，无法判断是否变化"},
		{"all unknown, one", []check{{"", a}, {"", a}, {"", a}}, "gray", "1 个 IPv4 地址 · 网络环境未知，无法判断是否变化"},
		{"once, and unknown", []check{{"n1", a}, {"", a}}, "gray", "1 次网络环境未知 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{"one address, some unknown", []check{{"n1", a}, {"n1", a}, {"", a}}, "green", "1 个 IPv4 地址 · 同一网络内没有观察到变化 · 其中 1 次网络环境未知，未参与比较"},
		{"twice in each network", []check{{"n1", a}, {"n1", a}, {"n2", b}, {"n2", b}}, "green", "2 个网络环境共 2 个 IPv4 地址 · 同一网络内没有观察到变化"},
		{"changed, some unknown", []check{{"n1", a}, {"n1", b}, {"", a}}, "orange", "2 个 IPv4 地址 · 同一网络内变化 1 次 · 其中 1 次网络环境未知，未参与比较"},
		{"one network", []check{{"n1", a}, {"n1", a}}, "green", "地址未变"},
		{"once", []check{{"n1", a}}, "gray", "同一地址族的有效观测不足两次，无法比较"},
		{"once of each family", []check{{"n1", a}, {"n1", c6}}, "gray", "同一地址族的有效观测不足两次，无法比较"},
	} {
		store, err := probehist.Open(probehist.Options{Path: filepath.Join(t.TempDir(), "h.json"), Key: make([]byte, 32)})
		if err != nil {
			t.Fatal(err)
		}
		store.SetEnabled(true)
		for _, v := range c.in {
			if err := store.Record(store.Begin(), probehist.Sample{Exit: model.ProbeDirect, Network: v.network, IP: v.ip}); err != nil {
				t.Fatal(err)
			}
		}
		s := state{target: model.ProbeDirect, set: model.ProbeSettings{History: true}, history: store.Summary(model.ProbeDirect)}
		if r, text := s.historyRow(), fmt.Sprintf("1 天内 %d 次有效观测 · %s", len(c.in), c.text); r.dot != c.dot || r.text != text {
			t.Errorf("%s: %q %q, want %q %q", c.what, r.dot, r.text, c.dot, text)
		}
	}
}

func TestStability(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1500)
	for _, c := range []struct {
		state           fake.StabilityState
		dot, word, text string // text: a part
	}{
		{fake.StabilityNotRun, "gray", "未检测", "每 15 秒一轮，看出口是否变化"},
		{fake.StabilityInProgress, "", "检测中…", "已完成 2 / 3 轮，每轮间隔 15 秒"},
		{fake.StabilitySteady, "green", "", "3 轮有效 · 地址未变 · 217–251 ms"},
		{fake.StabilityChanged, "orange", "", "3 轮有效 · 2 个 IPv4 地址 · 变化 1 次"},
		{fake.StabilityOneFailed, "green", "", "3 轮中 2 轮有效 · 地址未变"},
		{fake.StabilityFamilies, "green", "", "地址未变（IPv4 与 IPv6 各一个）"},
		{fake.StabilityFailed, "red", "未取得", "Cloudflare: 超时"},
		{fake.StabilityStopped, "gray", "", "1 轮有效 · 同一地址族的有效观测不足两次，无法比较"},
	} {
		api.ShowStability(node, c.state)
		tt.Frame()
		r := find(t, p, "more:stability")
		if r.dot != c.dot || r.word != c.word || !strings.Contains(r.text, c.text) {
			t.Errorf("state %d: %q %q %q", c.state, r.dot, r.word, r.text)
		}
		running := c.state == fake.StabilityInProgress
		if (r.act == nil) != running {
			t.Errorf("state %d: the button %+v", c.state, r.act)
		}
		if running {
			want(t, tt, "停止") // the page's one button ends it
			for _, g := range p.read().groups() {
				if g.running {
					t.Errorf("%s is shown as running", g.title)
				}
			}
		}
	}
	// 开始 runs it for the exit shown, which stays when the group moves on.
	api, p, _, tt = open(t, 1180, 1500)
	click(t, tt, "开始 三轮复测")
	switchMain(t, api.Fake, other)
	if got := strings.Join(api.made, "|"); got != "stability "+node || p.read().target != node {
		t.Errorf("calls %q, now on %q", got, p.read().target)
	}
	// Not in the middle of a check, nor for a node without the core.
	api.ShowProbe(node, fake.ProbeInProgress)
	if r := find(t, p, "more:stability"); !r.act.disabled {
		t.Error("三轮复测 can be started in a run")
	}
	api.ShowProbe(node, fake.ProbeNotRun)
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	p.target = node
	if r := find(t, p, "more:stability"); !r.act.disabled {
		t.Error("三轮复测 can be started without the core")
	}
}

func TestHistory(t *testing.T) {
	api, p, r, tt := open(t, 1180, 2600)
	for _, c := range []struct {
		on    bool
		state fake.HistorySample
		dot   string
		word  string
		text  string
	}{
		{false, fake.HistoryEmpty, "gray", "未启用", "只记在本机，可随时清除"},
		{true, fake.HistoryEmpty, "gray", "暂无记录", "每次检测和复测后各记一条"},
		{true, fake.HistorySteady, "green", "", "22 天内 36 次有效观测 · 地址未变"},
		{true, fake.HistoryChanged, "orange", "", "22 天内 24 次有效观测 · 3 个 IPv4 地址 · 变化 2 次 · ASN 变化 1 次 · 网络类型变化 1 次"},
		{true, fake.HistoryTwoNetworks, "green", "", "同一网络内没有观察到变化"},
		{true, fake.HistoryApart, "gray", "", "1 天内 2 次有效观测 · 2 个网络环境 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{true, fake.HistoryUnknownNetwork, "gray", "", "3 个 IPv4 地址 · 其中 3 次网络环境未知，无法判断是否变化"},
		{true, fake.HistoryFamilies, "green", "", "地址未变（IPv4 与 IPv6 各一个）"},
		{true, fake.HistoryOnce, "gray", "", "1 天内 1 次有效观测 · 同一地址族的有效观测不足两次，无法比较"},
		{true, fake.HistoryApartFamilies, "gray", "", "1 天内 3 次有效观测 · 2 个网络环境 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{true, fake.HistoryApartUnknown, "gray", "", "1 天内 3 次有效观测 · 1 次网络环境未知 · 同一网络、同一地址族的有效观测不足两次，无法比较"},
		{false, fake.HistorySteady, "gray", "已停止记录", "22 天内 36 次有效观测 · 地址未变"},
	} {
		save(t, api.Fake, func(set *model.ProbeSettings) { set.History = c.on })
		target := node
		switch c.state {
		case fake.HistoryTwoNetworks, fake.HistoryApart, fake.HistoryApartFamilies, fake.HistoryApartUnknown, fake.HistoryUnknownNetwork:
			target = model.ProbeDirect
		}
		p.target = target
		api.ShowHistory(target, c.state)
		row := find(t, p, "more:history")
		if row.dot != c.dot || row.word != c.word || !strings.HasSuffix(row.text, c.text) {
			t.Errorf("%+v: %q %q %q", c, row.dot, row.word, row.text)
		}
		if (row.act != nil) == c.on {
			t.Errorf("%+v: 启用 %+v", c, row.act)
		}
	}
	// Turned off, the records can still be read and, once agreed, cleared.
	p.target = node
	tt.Frame()
	a, ok := tt.AccessByRole(ui.RoleDisclosure, find(t, p, "more:history").label())
	if !ok {
		t.Fatalf("历史 does not open: %q", tt.Texts())
	}
	click(t, tt, a.Name)
	settle(tt)
	var agree func()
	p.e.Confirm = func(title, body, ok string, danger bool, onOK func()) {
		if !danger || !strings.Contains(body, "全部出口") {
			t.Errorf("asked %q %q, danger %v", title, body, danger)
		}
		agree = onOK
	}
	click(t, tt, "清除历史…")
	if agree == nil || len(api.made) != 0 {
		t.Fatalf("cleared before the user agreed: %q", api.made)
	}
	agree()
	if got := strings.Join(api.made, "|"); got != "clear" || len(r.toasts) != 0 { // the line shows it
		t.Errorf("calls %q, toasts %q", got, r.toasts)
	}
	if row := find(t, p, "more:history"); row.word != "未启用" {
		t.Errorf("%+v", row)
	}
}

// Both reports have the two groups; the default one masks the rounds'
// addresses, and what is off says so.
func TestReportMore(t *testing.T) {
	api, p, _, _ := open(t, 1180, 1100)
	api.ShowProbe(node, fake.ProbeOneAddress)
	if rep := p.reportOf(node, false); !strings.Contains(rep, "## 更多服务\n\n未启用\n") {
		t.Errorf("更多服务 off:\n%s", rep)
	}
	save(t, api.Fake, everything)
	api.ShowReach(node, fake.ReachMixed)
	api.ShowStability(node, fake.StabilityChanged)
	api.ShowHistory(node, fake.HistoryChanged)
	masked, full := p.reportOf(node, false), p.reportOf(node, true)
	for _, rep := range []string{masked, full} {
		for _, s := range []string{"## 更多服务 · ", "GitHub Copilot", "需要验证", "## 稳定性与历史 · ", "3 轮有效 · 2 个 IPv4 地址 · 变化 1 次", "22 天内 24 次有效观测"} {
			if !strings.Contains(rep, s) {
				t.Errorf("no %q in:\n%s", s, rep)
			}
		}
	}
	for _, m := range api.Fake.Probe().Stability[node].Samples {
		for _, ip := range m.IPs {
			if !strings.Contains(full, ip) || strings.Contains(masked, ip) {
				t.Errorf("%s: in the complete report %v, in the default one %v", ip, strings.Contains(full, ip), strings.Contains(masked, ip))
			}
		}
	}
	if strings.Contains(masked, node) {
		t.Error("the default report names the node")
	}
	// 三轮复测 alone is something to report.
	api, p, _, _ = open(t, 1180, 1100)
	if p.read().hasReport() {
		t.Error("a report of nothing")
	}
	api.ShowStability(node, fake.StabilitySteady)
	if !p.read().hasReport() {
		t.Error("no report of 三轮复测")
	}
}

// Where the keyboard's focus goes when the button that had it is gone.
func TestPassFocus(t *testing.T) {
	button := &link{text: "启用"}
	opens := func(id string) row { return row{id: id, notes: []string{"n"}} }
	shut := func(id string) row { return row{id: id} }
	for _, c := range []struct {
		what  string
		acted string
		g     group
		want  string
	}{
		{"nothing had it", "", group{id: "g", rows: []row{opens("a")}}, ""},
		{"the button is there", "a", group{id: "g", rows: []row{{id: "a", act: button, notes: []string{"n"}}}}, ""},
		{"that of the group is there", "g", group{id: "g", act: button}, ""},
		{"another group's", "x", group{id: "g", rows: []row{opens("a")}}, ""},
		{"the line opens", "b", group{id: "g", rows: []row{opens("a"), opens("b")}}, "b"},
		{"it does not", "b", group{id: "g", rows: []row{opens("a"), shut("b")}}, "g"},
		{"the group's", "g", group{id: "g", rows: []row{shut("a")}}, "g"},
	} {
		if got := (&Page{acted: c.acted}).passFocus(c.g); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
}

// Counted things in English, of which there may be one.
func TestCountsEnglish(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	day := 24 * time.Hour
	for _, c := range []struct {
		days, samples, valid int
		want                 string
	}{
		{1, 1, 1, "1 valid observation in 1 day · "},
		{1, 2, 2, "2 valid observations in 1 day · "},
		{3, 5, 1, "1 valid observation in 3 days · "},
		{22, 37, 36, "36 valid observations in 22 days · "},
		{1, 1, 0, "1 check in 1 day, no exit address obtained"},
		{1, 4, 0, "4 checks in 1 day, no exit address obtained"},
		{2, 1, 0, "1 check in 2 days, no exit address obtained"},
	} {
		h := model.ProbeHistory{Samples: c.samples, Valid: c.valid, First: time.Now().Add(-time.Duration(c.days) * day)}
		if r := (state{history: h}).historyRow(); !strings.HasPrefix(r.text, c.want) {
			t.Errorf("%+v: %q", c, r.text)
		}
	}
	ok := model.StabilitySample{OK: true, IPs: []string{"203.0.113.1"}, Millis: 200}
	for _, c := range []struct {
		samples []model.StabilitySample
		want    string
	}{
		{[]model.StabilitySample{ok}, "Stopped · 1 round valid · "},
		{[]model.StabilitySample{ok, ok}, "Stopped · 2 rounds valid · "},
		{[]model.StabilitySample{ok, {}}, "Stopped · 1 of 2 rounds valid · "},
	} {
		rep := model.StabilityReport{Samples: c.samples, Error: i18n.T("已停止")}
		if r := (state{stable: rep}).stabilityRow(); !strings.HasPrefix(r.text, c.want) {
			t.Errorf("%d rounds: %q", len(c.samples), r.text)
		}
	}
}
