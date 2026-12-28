package probe

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// verdictOf is the verdict of the page after show.
func verdictOf(t *testing.T, show func(api *fake.Fake, p *Page)) verdict {
	t.Helper()
	api, p, _, _ := open(t, 980, 780)
	show(api.Fake, p)
	return p.read().verdict()
}

func sample(state fake.ProbeSample) func(*fake.Fake, *Page) {
	return func(api *fake.Fake, _ *Page) { api.ShowProbe(node, state) }
}

func (v verdict) tagTexts() (out []string) {
	for _, g := range v.tags {
		out = append(out, g.kind+" "+g.text)
	}
	return out
}

// noFigures fails unless the figures named have none and need no attention.
func noFigures(t *testing.T, v verdict, names ...string) {
	t.Helper()
	for _, l := range v.cells {
		if slices.Contains(names, l.name) && (l.value != "—" || l.kind != "" || l.busy || l.note == "") {
			t.Errorf("%s: %+v", l.name, l)
		}
	}
}

func (v verdict) cell(name string) cell {
	return v.cells[slices.IndexFunc(v.cells, func(l cell) bool { return l.name == name })]
}

func TestVerdictNotRun(t *testing.T) {
	v := verdictOf(t, sample(fake.ProbeNotRun))
	if v.address || v.busy || v.title != "还没有检测 东京 03" || v.sub != "包括本机泄漏、出口 IP 和 10 项服务。" || len(v.tags) != 0 {
		t.Errorf("%+v", v)
	}
	noFigures(t, v, "本机泄漏", "IP 风险", "服务解锁", "连接耗时")
	for _, l := range v.cells {
		if l.note != "未检测" {
			t.Errorf("%+v", l)
		}
	}
	// The services of 更多服务 count when they are on, and the services
	// may have been checked by themselves.
	v = verdictOf(t, func(api *fake.Fake, _ *Page) {
		checks := online
		checks.MoreServices = true
		setChecks(t, api, checks)
		if err := api.ProbeUnlock(node); err != nil {
			t.Fatal(err)
		}
	})
	if v.title != "还没有检测 东京 03 的出口 IP" || !strings.Contains(v.sub, "18 项服务") || v.cell("服务解锁").value != "9" {
		t.Errorf("%+v", v)
	}
	noFigures(t, v, "本机泄漏", "IP 风险", "连接耗时")
}

func TestVerdictRunning(t *testing.T) {
	v := verdictOf(t, sample(fake.ProbeInProgress))
	if v.title != "45.76.211.38" || !v.address || v.country != "JP" {
		t.Errorf("%+v", v)
	}
	if l := v.cell("本机泄漏"); !l.busy || l.value != "" {
		t.Errorf("%+v", l)
	}
	if l := v.cell("IP 风险"); l.busy || l.value != "42" || !strings.HasSuffix(l.note, "其余检测中…") {
		t.Errorf("%+v", l)
	}
	if l := v.cell("服务解锁"); !l.busy || l.note != "已完成 4 / 10" || l.value != "" {
		t.Errorf("%+v", l)
	}
	// Nothing is there yet.
	s := state{target: node, label: node, hasIP: true, st: model.Status{Core: model.CoreRunning}, ip: model.IPReport{Running: true, Sources: []model.SourceFact{
		{Source: model.SourceCloudflare, Status: model.SourcePending}, {Source: model.SourceIPPure, Status: model.SourcePending}}}}
	v = s.verdict()
	if !v.busy || v.address || v.title != "正在检测 东京 03" || !v.cell("IP 风险").busy || !v.cell("连接耗时").busy {
		t.Errorf("%+v", v)
	}
	noFigures(t, v, "本机泄漏", "服务解锁") // not part of this run
}

func TestVerdictOneAddress(t *testing.T) {
	v := verdictOf(t, sample(fake.ProbeOneAddress))
	if v.title != "45.76.211.38" || v.sub != "日本 东京 · Vultr AS20473" || strings.Join(v.tagTexts(), "|") != "orange 机房|orange 地区不一致" {
		t.Errorf("%+v", v)
	}
	for _, want := range []cell{
		{name: "本机泄漏", value: "2", unit: "项需注意", kind: "orange", note: "2 项正常"},
		{name: "IP 风险", value: "42", unit: "/ 100", kind: "orange", note: "IPPure · IPQuery\u00a00"},
		{name: "服务解锁", value: "9", unit: "/ 10", note: "1\u00a0项部分可用"},
		{name: "连接耗时", value: "148", unit: "ms", note: "首字节 64 ms"},
	} {
		if got := v.cell(want.name); got != want {
			t.Errorf("%+v, want %+v", got, want)
		}
	}
}

func TestVerdictTwoAddresses(t *testing.T) {
	v := verdictOf(t, sample(fake.ProbeTwoAddresses))
	if tags := v.tagTexts(); v.title != "45.76.211.38" || !slices.Contains(tags, "red 在 Tor 名单中") || !slices.Contains(tags, "red 在 Spamhaus DROP 中") || slices.ContainsFunc(tags, func(s string) bool { return strings.Contains(s, "个出口地址") }) {
		t.Errorf("%+v", v) // one address of each family is no remark
	}
	// The score is of the address that is not the main one, and is not
	// given out for it.
	if l := v.cell("IP 风险"); l.value != "42" || l.kind != "red" || l.note != "命中 Tor 名单 · IPPure（其他地址） · IPQuery\u00a00" {
		t.Errorf("%+v", l)
	}

	// Two of one family; what is said of the second says so.
	s := state{hasIP: true, st: model.Status{Core: model.CoreRunning}, ip: model.IPReport{Addresses: []model.ExitAddress{
		{IP: "203.0.113.10", Kind: model.IPKindResidential},
		{IP: "203.0.113.12", Kind: model.IPKindDatacenter, Lists: []model.ListHit{{List: "drop"}}},
	}}}
	if got := strings.Join(s.verdict().tagTexts(), "|"); got != "orange 2 个出口地址|gray 住宅|red 其他地址：在 Spamhaus DROP 中|orange 其他地址：机房" {
		t.Errorf("%s", got)
	}
}

// Without an address nothing is concluded, not even from the last one.
func TestVerdictFailed(t *testing.T) {
	v := verdictOf(t, sample(fake.ProbeSourcesFailed))
	if v.address || v.country != "" || v.title != "本轮没有取得出口地址" || !strings.HasPrefix(v.sub, "上次测到 45.76.211.38（") || !strings.HasSuffix(v.sub, "），本轮未确认") || len(v.tags) != 0 {
		t.Errorf("%+v", v)
	}
	noFigures(t, v, "IP 风险", "服务解锁", "连接耗时")
	if l := v.cell("服务解锁"); l.note != "未测到" {
		t.Errorf("%+v", l)
	}
	s := state{hasIP: true, ip: model.IPReport{Error: i18n.Tf("没有取得出口地址：%s", "Cloudflare: 超时")}}
	if v := s.verdict(); v.sub != "Cloudflare: 超时" {
		t.Errorf("%+v", v)
	}
}

func TestVerdictCoreStopped(t *testing.T) {
	stop := func(api *fake.Fake) {
		if err := api.StopCore(); err != nil {
			t.Fatal(err)
		}
	}
	// The leak check's results are from before: they are no conclusion.
	v := verdictOf(t, func(api *fake.Fake, p *Page) {
		api.ShowProbe(node, fake.ProbeOneAddress)
		p.choose(node)
		stop(api)
	})
	noFigures(t, v, "本机泄漏")
	if l := v.cell("本机泄漏"); l.note != "需要内核运行" {
		t.Errorf("%+v", l)
	}
	v = verdictOf(t, func(api *fake.Fake, p *Page) { p.choose(node); stop(api) })
	if v.title != "还没有检测 东京 03" || v.sub != "" {
		t.Errorf("%+v", v)
	}
}

func TestVerdictDirect(t *testing.T) {
	v := verdictOf(t, func(api *fake.Fake, _ *Page) {
		if err := api.StopCore(); err != nil {
			t.Fatal(err)
		}
	})
	if v.title != "还没有检测 直连（本机）" || v.sub != "包括出口 IP 和 10 项服务。" {
		t.Errorf("%+v", v)
	}
	v = verdictOf(t, func(api *fake.Fake, p *Page) {
		p.choose(model.ProbeDirect)
		api.ShowProbe(model.ProbeDirect, fake.ProbeOneAddress)
	})
	if v.title != "116.227.38.12" || v.cell("连接耗时").value != "30" || v.cell("IP 风险").value != "8" || v.cell("IP 风险").kind != "" {
		t.Errorf("%+v", v)
	}
	// No service can be used: that is a finding, unlike none measured.
	if l := v.cell("服务解锁"); l.value != "1" || !strings.Contains(l.note, "9\u00a0项不可用") {
		t.Errorf("%+v", l)
	}
}

func TestVerdictMissing(t *testing.T) {
	v := verdictOf(t, func(_ *fake.Fake, p *Page) { p.choose("HK 99") })
	if v.title != "还没有检测 HK 99" || v.sub != "" {
		t.Errorf("%+v", v)
	}
	noFigures(t, v, "本机泄漏", "IP 风险", "服务解锁", "连接耗时")
}

// While lists are being downloaded for the first time the verdict says that
// it is not all, and the line does not say that the address is on none.
func TestVerdictListsLoading(t *testing.T) {
	a := model.ExitAddress{IP: "203.0.113.10"}
	s := state{hasIP: true, ip: model.IPReport{Addresses: []model.ExitAddress{a}, ListsPending: []string{"tor"}}, lists: []model.ProbeList{
		{ID: "tor", Group: "network", Enabled: true, Updating: true}, {ID: "drop", Group: "drop", Enabled: true, Error: model.SourceTimeout}}}
	x := exit{rep: s.ip, lists: s.lists}
	if r := x.listed(a); r.dot != "" || r.text != "正在下载，完成后自动比对 · 更新失败：Spamhaus DROP" {
		t.Errorf("%+v", r)
	}
	if v := s.verdict(); v.partial != "初步结论，名单下载后自动补全" {
		t.Errorf("%+v", v)
	}
	// The download failed, or updates a list nothing waits for: nothing is
	// said to come.
	s.ip.ListsPending = nil
	s.lists[0].Updating, s.lists[0].Error = false, model.SourceTimeout
	if v := s.verdict(); v.partial != "" {
		t.Errorf("%+v", v)
	}
	if r := (exit{rep: s.ip, lists: s.lists}).listed(a); r.dot != "gray" || r.text != "更新失败：Tor、Spamhaus DROP" || len(r.notes) > 0 {
		t.Errorf("%+v", r)
	}
	v := verdictOf(t, func(api *fake.Fake, _ *Page) {
		setChecks(t, api, model.ProbeSettings{NetworkLists: true})
		api.ShowProbe(node, fake.ProbeListsPending)
	})
	if v.partial == "" || len(v.tags) == 0 {
		t.Errorf("%+v", v)
	}
}

// Results that are out of date can be read, and are no verdict.
func TestStale(t *testing.T) {
	const why = "网络已变化，请重新检测"
	api, p, _, tt := open(t, 980, 780)
	setChecks(t, api.Fake, model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true})
	api.ShowStability(node, fake.StabilitySteady)
	api.ShowProbe(node, fake.ProbeOneAddress)
	was := p.read()
	api.ShowProbe(node, fake.ProbeStale)
	settle(tt)
	s := p.read()

	v := s.verdict()
	if v.title != "45.76.211.38" || v.stale != "已过期："+why || len(v.tags) > 0 || v.partial != "" {
		t.Errorf("%+v", v)
	}
	for _, name := range []string{"IP 风险", "服务解锁", "连接耗时"} {
		if l := v.cell(name); l.value != "—" || l.note != "已过期" || l.kind != "" {
			t.Errorf("%+v", l)
		}
	}
	if l := v.cell("本机泄漏"); l.value != "2" { // that one is not
		t.Errorf("%+v", l)
	}
	before := was.groups()
	for i, g := range s.groups() {
		switch g.id {
		case groupLeak:
			if g.warn || g.stale != "" {
				t.Errorf("%s: %q", g.id, g.stale)
			}
			continue
		case groupMore:
			if r := g.rows[0]; g.aside() != why || !r.old || r.dot != "gray" || r.act == nil || r.text != before[i].rows[0].text || g.rows[1].old {
				t.Errorf("%+v", g)
			}
			continue
		}
		if g.aside() != why || !g.warn {
			t.Errorf("%s: %q", g.id, g.aside())
		}
		for j, r := range g.rows {
			if r.dot != "gray" || !r.old || r.text != before[i].rows[j].text || !strings.Contains(r.label(), "已过期") {
				t.Errorf("%+v", r)
			}
		}
	}
	want(t, tt, why, "已过期："+why, "部分可用 · 日本")

	rep := s.report(true)
	if n := strings.Count(rep, "已过期："+why); n != 4 { // 出口 IP, both of services, 三轮复测
		t.Errorf("said %d times:\n%s", n, rep)
	}
	if strings.Contains(was.report(true), "已过期") {
		t.Error("said of results that are not")
	}

	// The next run is under way: nothing is said of the last.
	s.ip.Running, s.unlock.Running, s.reach.Running, s.stable.Running = true, true, true, true
	for _, g := range s.groups() {
		if g.warn || g.stale != "" {
			t.Errorf("%s: %q", g.id, g.stale)
		}
	}
	if v := s.verdict(); v.stale != "" || v.cell("服务解锁").note == why {
		t.Errorf("%+v", v)
	}
}

func TestLeakStale(t *testing.T) {
	const why = "网络或设置已变化，请重新检测"
	api, p, _, tt := open(t, 980, 780)
	api.ShowProbe(node, fake.ProbeLeakStale)
	settle(tt)
	s := p.read()
	if l := s.leakCell(); l.value != "—" || l.note != "已过期" || l.kind != "" {
		t.Errorf("%+v", l)
	}
	g := s.leakGroup()
	if g.aside() != why {
		t.Errorf("%q", g.aside())
	}
	for _, r := range g.rows {
		if r.dot != "gray" || r.fix != nil || !strings.HasPrefix(r.word, "上次：") || r.text == "" {
			t.Errorf("%+v", r)
		}
	}
	want(t, tt, why)
	if tt.HasText("TUN 设置") {
		t.Error("offers to fix what may be fine by now")
	}
	if rep := s.report(true); !strings.Contains(rep, "- 已过期："+why) {
		t.Error(rep)
	}
	s.leak.Checking = true
	if g := s.leakGroup(); g.warn || g.stale != "" || !s.leakCell().busy {
		t.Errorf("%+v", g)
	}
	// Without the core that it must run comes first; the report says both.
	s.leak.Checking, s.st.Core = false, model.CoreStopped
	if g := s.leakGroup(); g.warn || !strings.HasPrefix(g.aside(), "需要内核运行") || g.stale != why {
		t.Errorf("%+v", g)
	}
}

func TestLeakNotice(t *testing.T) {
	const notice = "另一个 TUN（utun4）正在接管本机流量。请先关闭那个软件的 TUN 再检测。"
	api, p, _, tt := open(t, 980, 780)
	api.ShowProbe(node, fake.ProbeLeakNotice)
	settle(tt)
	s := p.read()
	if l := s.leakCell(); l.value != "2" || l.unit != "项未确认" || l.note != "另一个 TUN（utun4）正在接管本机流量 · 2 项正常" {
		t.Errorf("%+v", l)
	}
	want(t, tt, notice)
	at, _ := tt.Find(notice)
	title, _ := tt.Find("与所选出口无关 · 2 项未确认 · " + clock(s.leak.CheckedAt))
	first, _ := tt.Find("由另一个 TUN 接管，未判断")
	if first.Y == 0 {
		first, _ = tt.Find("未确认 · 由另一个 TUN 接管，未判断")
	}
	if !(title.Y < at.Y && at.Y < first.Y) {
		t.Errorf("title %v, notice %v, first line %v", title, at, first)
	}
	if rep := s.report(true); !strings.Contains(rep, "> "+notice) {
		t.Error(rep)
	}
	// With something to look at that is the figure, and the notice under it.
	s.leak.Items[0].Status = model.LeakWarn
	if l := s.leakCell(); l.value != "1" || l.kind != "orange" || !strings.HasPrefix(l.note, "另一个 TUN（utun4）正在接管本机流量 · ") {
		t.Errorf("%+v", l)
	}
	s.leak.Checking = true
	if g := s.leakGroup(); g.notice != "" {
		t.Errorf("%q", g.notice)
	}
	defer i18n.SetLang(i18n.ZH)
	i18n.SetLang(i18n.EN)
	if got := firstSentence("Another TUN (utun4) is on. Turn it off."); got != "Another TUN (utun4) is on" {
		t.Errorf("%q", got)
	}
	if got := firstSentence("Version 1.2 is on."); got != "Version 1.2 is on" {
		t.Errorf("%q", got)
	}
}

// The columns end together when that costs a line at most, else each where
// its lines do.
func TestColumns(t *testing.T) {
	const lineHigh = 56 // a line of two texts on the desktop
	seen := map[bool]bool{}
	for _, w := range []int{1000, 1180} {
		api, p, _, tt := open(t, w, 780)
		end := func(name string) float32 {
			t.Helper()
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleGroup && strings.HasPrefix(a.Name, name) {
					return a.Bounds.Y + a.Bounds.H
				}
			}
			t.Fatalf("no card %q", name)
			return 0
		}
		tt.SetSize(w, 4000) // all in view: the bounds are not clipped
		for _, state := range []fake.ProbeSample{fake.ProbeOneAddress, fake.ProbeTwoAddresses, fake.ProbeSourcesFailed, fake.ProbeLeakNotice} {
			api.ShowProbe(node, state)
			settle(tt)
			// Where the lines end by themselves: the font decides it.
			p.uneven = true
			tt.Frame()
			left, right := end("出口 IP"), end("稳定性与历史")
			uneven := max(left-right, right-left) > lineHigh
			seen[uneven] = true
			settle(tt)
			l, r := end("出口 IP"), end("稳定性与历史")
			if p.uneven != uneven || uneven && (l != left || r != right) || !uneven && (l != r || l != max(left, right)) {
				t.Errorf("%d, state %d: the columns end at %v and %v, their lines at %v and %v", w, state, l, r, left, right)
			}
		}
		// Long details open on the right: the left is as before.
		api.ShowProbe(node, fake.ProbeOneAddress)
		settle(tt)
		before := end("出口 IP")
		*p.opened("leak:" + model.LeakItemDNSCmp) = true
		settle(tt)
		if left, right := end("出口 IP"), end("稳定性与历史"); !p.uneven || right-left <= lineHigh || left > before {
			t.Errorf("%d, open: %v and %v, was %v", w, left, right, before)
		}
	}
	if !seen[true] || !seen[false] {
		t.Errorf("the samples have only one kind of columns, uneven: %v", seen)
	}
}

// What is said of a service that is fine stands under the tiles too, after
// the reasons of the others, unless its tile holds it.
func TestServiceNotes(t *testing.T) {
	s := state{hasUnlock: true, unlock: model.UnlockReport{Results: []model.UnlockResult{
		{Service: "Claude", Status: model.UnlockYes, Note: "网页对检测程序要求人机验证，未确认能否打开"},
		{Service: "Netflix", Status: model.UnlockPartial, Note: "只能看到自制剧"},
		{Service: "Google 搜索", Status: model.UnlockReachable, Note: "搜索页能打开，没有当场要求验证"},
		{Service: "Bing", Status: model.UnlockYes, Note: "国际版"},
		{Service: "TikTok", Status: model.UnlockYes},
	}}}
	why := reasons(s.unlockGroup().rows)
	var got []string
	for _, w := range why {
		got = append(got, w.who(5))
	}
	if !slices.Equal(got, []string{"Netflix", "Claude", "Google 搜索"}) || why[0].aside || !why[1].aside || !why[2].aside {
		t.Errorf("%+v", why)
	}
	api, _, _, tt := open(t, 980, 780)
	api.ShowProbe(node, fake.ProbeMixed)
	settle(tt)
	for _, r := range reasons(state{hasUnlock: true, unlock: api.Probe().Unlock[node]}.unlockGroup().rows) {
		want(t, tt, r.who(10)+"："+r.why)
	}
}

// What came to no conclusion is counted in the titles.
func TestUnconfirmedShown(t *testing.T) {
	s := state{st: model.Status{Core: model.CoreRunning}, leak: model.LeakResult{CheckedAt: time.Now(), Items: []model.LeakItem{
		{Name: "DNS", Status: model.LeakOK}, {Name: "IPv6", Status: model.LeakUnknown}, {Name: model.LeakItemWebRTC, Status: model.LeakUnknown}}}}
	if g := s.leakGroup(); !strings.HasPrefix(g.summary, "2 项未确认 · ") {
		t.Errorf("本机泄漏: %q", g.summary)
	}
	api, p, _, _ := open(t, 980, 780)
	api.ShowProbe(node, fake.ProbeSourcesFailed)
	if g := p.read().exitGroup(); !strings.Contains(g.summary, " 项未确认 · ") {
		t.Errorf("出口 IP: %q", g.summary)
	}
	api.ShowProbe(node, fake.ProbeOneAddress)
	if g := p.read().exitGroup(); strings.Contains(g.summary, "未确认") {
		t.Errorf("出口 IP: %q", g.summary)
	}
}

func TestVerdictLeak(t *testing.T) {
	leak := func(status ...string) cell {
		s := state{st: model.Status{Core: model.CoreRunning}}
		for i, st := range status {
			s.leak.Items = append(s.leak.Items, model.LeakItem{Name: leakLines()[i].id, Status: st})
		}
		// Not a line of the page: not counted either.
		s.leak.Items = append(s.leak.Items, model.LeakItem{Name: model.LeakItemIPType, Status: model.LeakWarn})
		return s.leakCell()
	}
	const ok, warn, fail, skip = model.LeakOK, model.LeakWarn, model.LeakFail, model.LeakSkipped
	for _, c := range []struct {
		got  cell
		want cell
	}{
		{leak(ok, ok, ok, ok), cell{value: "正常"}},
		{leak(ok, ok, ok, skip), cell{value: "1", unit: "项未确认", note: "3 项正常"}},
		{leak(skip, skip, skip, skip), cell{value: "—", note: "4 项未确认"}},
		{leak(warn, ok, ok, skip), cell{value: "1", unit: "项需注意", kind: "orange", note: "2 项正常 · 1 项未确认"}},
		{leak(warn, fail, ok, ok), cell{value: "2", unit: "项需注意", kind: "red", note: "2 项正常"}},
		{state{st: model.Status{Core: model.CoreRunning}, leak: model.LeakResult{Error: "x"}}.leakCell(), cell{value: "—", note: "x"}},
	} {
		c.want.name = "本机泄漏"
		if c.got != c.want {
			t.Errorf("%+v, want %+v", c.got, c.want)
		}
	}
}

func TestVerdictRisk(t *testing.T) {
	const ip = "203.0.113.10"
	risk := func(facts ...model.SourceFact) cell {
		return state{hasIP: true, ip: model.IPReport{Addresses: []model.ExitAddress{{IP: ip}}, Sources: facts}}.riskCell()
	}
	said := func(source string, score int) model.SourceFact {
		f := model.SourceFact{Source: source, Status: model.SourceOK, IP: ip}
		if score >= 0 {
			f.Score = &score
		}
		return f
	}
	flagged := said(model.SourceIPQuery, 0)
	flagged.VPN, flagged.Proxy = new(true), new(false)
	state := func(source, status string) model.SourceFact { return model.SourceFact{Source: source, Status: status} }
	for _, c := range []struct {
		got  cell
		want cell
	}{
		// The highest score, not their mean or sum.
		{risk(said(model.SourceIPQuery, 71), said(model.SourceIPPure, 20)), cell{value: "71", unit: "/ 100", kind: "red", note: "IPQuery · IPPure\u00a020"}},
		{risk(said(model.SourceIPQuery, 35), said(model.SourceIPPure, 34)), cell{value: "35", unit: "/ 100", kind: "orange", note: "IPQuery · IPPure\u00a034"}},
		{risk(said(model.SourceIPPure, 34)), cell{value: "34", unit: "/ 100", note: "IPPure"}},
		// A mark comes before the scores.
		{risk(flagged, said(model.SourceIPPure, 10)), cell{value: "10", unit: "/ 100", kind: "orange", note: "IPQuery 标记为 VPN · IPPure · IPQuery\u00a00"}},
		// What is not known is no 0.
		{risk(said(model.SourceIPPure, -1)), cell{value: "—", note: "IPPure 未评分"}},
		{risk(state(model.SourceIPQuery, model.SourceOff), state(model.SourceIPPure, model.SourceOff)), cell{value: "—", note: "未启用"}},
		{risk(state(model.SourceIPQuery, model.SourceTimeout), state(model.SourceIPPure, model.SourceOff)), cell{value: "—", note: "IPQuery 超时"}},
		{risk(), cell{value: "—", note: "没有给出评分"}},
	} {
		c.want.name = "IP 风险"
		if c.got != c.want {
			t.Errorf("%+v, want %+v", c.got, c.want)
		}
	}
}

func TestVerdictUnlock(t *testing.T) {
	unlock := func(status ...string) cell {
		rep := model.UnlockReport{Done: len(status), CheckedAt: time.Now()}
		for _, s := range status {
			rep.Results = append(rep.Results, model.UnlockResult{Service: "Netflix", Status: s})
		}
		return state{hasUnlock: true, unlock: rep}.unlockCell()
	}
	const yes, no, part = model.UnlockYes, model.UnlockNo, model.UnlockPartial
	open := []string{model.UnlockError, model.UnlockChallenge, model.UnlockLimited, model.UnlockUnknown, "a status of a later version"}
	for _, c := range []struct {
		got  cell
		want cell
	}{
		{unlock(yes, yes), cell{value: "2", unit: "/ 2"}},
		{unlock(yes, model.UnlockReachable), cell{value: "2", unit: "/ 2"}},
		{unlock(yes, no, part, part), cell{value: "1", unit: "/ 4", note: "1 项不可用 · 2 项部分可用"}},
		{unlock(no, no), cell{value: "0", unit: "/ 2", kind: "red", note: "2 项不可用"}},
		// Not measured is neither 可用 nor 不可用.
		{unlock(append(open, yes)...), cell{value: "1", unit: "/ 6", note: "5 项未确认"}},
		{unlock(open...), cell{value: "—", note: "未测到"}},
		{state{hasUnlock: true, unlock: model.UnlockReport{Error: "x"}}.unlockCell(), cell{value: "—", note: "x"}},
	} {
		c.want.name = "服务解锁"
		c.got.note = strings.ReplaceAll(c.got.note, "\u00a0", " ")
		if c.got != c.want {
			t.Errorf("%+v, want %+v", c.got, c.want)
		}
	}
}

// Why a service is not 可用 stands on the page, not in a tooltip only: for
// every verdict but 可用 and 可达, also when the service gave no reason.
func TestServiceReasonsShown(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api := fake.NewInstant()
		checks := online
		checks.MoreServices = true
		setChecks(t, api, checks)
		e, _ := testEnv(api)
		e.Phone, e.Mobile, e.Touch = phone, phone, phone
		w := 980
		if phone {
			w = 360
		}
		tt := newTester(New(e), w, 4000)
		api.ShowProbe(node, fake.ProbeMixed)
		settle(tt)
		want(t, tt,
			"限流", "失败", "不可用 · 日本", "无法判断", "需要验证", "部分可用 · 日本",
			"Claude：访问过于频繁，被服务暂时限制", "Netflix：只能看到自制剧", "Disney+：超时", "TikTok：所在地区不支持",
			"Spotify：回应里没有能下结论的内容", "Google 搜索：要先通过人机验证",
			"GitHub Copilot：拒绝访问，原因不明", "Docker Hub：访问过于频繁，被服务暂时限制", "npm：因法律原因不可用", "Google 接口：超时",
		)
		// A tile's name for screen readers has the verdict and the reason.
		for _, name := range []string{"Netflix · 部分可用 · 日本 · 只能看到自制剧", "Claude · 限流 · 访问过于频繁，被服务暂时限制", "npm · 不可用 · 因法律原因不可用"} {
			if _, ok := tt.AccessByRole(ui.RoleDisclosure, name); !ok {
				t.Errorf("phone %v: no tile named %q", phone, name)
			}
		}
		// One reason for all of them is said once.
		api.ShowProbe(node, fake.ProbeSourcesFailed)
		settle(tt)
		want(t, tt, "全部 10 项服务：连接失败", "全部 8 项服务：连接失败")
	}
}

// The ⋯ has the three things to do with it, and nothing to do without one.
func TestReportMenu(t *testing.T) {
	api, _, _, tt := open(t, 980, 780)
	click(t, tt, "更多")
	if err := tt.ChooseMenuItem("复制报告"); err == nil {
		t.Error("copied without a report")
	}
	tt.CloseMenu()
	tt.Frame()
	api.ShowProbe(node, fake.ProbeOneAddress)
	tt.Frame()
	click(t, tt, "更多")
	if got := strings.Join(slices.DeleteFunc(tt.Menu(), func(s string) bool { return s == "" || s == "-" }), "|"); got != "复制报告|导出报告…|导出完整报告…" {
		t.Errorf("menu %q", got)
	}
}
