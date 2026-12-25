package probe

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// slow leaves a run in progress until the test ends it with ShowProbe.
type slow struct{ *calls }

func (s slow) ProbeAll(target, domain string) error {
	s.made = append(s.made, "all "+target+" "+domain)
	s.ShowProbe(target, fake.ProbeInProgress)
	return nil
}

// switchMain moves the main group to another node, as url-test does by
// itself in the middle of a run.
func switchMain(t *testing.T, api *fake.Fake, to string) {
	t.Helper()
	if err := api.SelectProxy(api.Proxies().MainGroup, to); err != nil {
		t.Fatal(err)
	}
	if got := mainNode(api.Proxies(), api.Status()); got != to {
		t.Fatalf("the main group is on %q, want %q", got, to)
	}
}

const other = "香港 01"

// Without a choice of an exit the page follows the main group until a run
// starts here; then it stays with the run's exit, whose results it shows
// and copies, until it is left.
func TestKeepsExitOfRun(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for _, press := range []string{"开始检测", "只重新检测 出口 IP · " + node, "只重新检测 服务解锁 · " + node} {
			api := &calls{Fake: fake.NewInstant()}
			e, _ := testEnv(api.Fake)
			e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
			p := New(e)
			tt := newTester(p, 1180, 2400)

			switchMain(t, api.Fake, other)
			tt.Frame()
			want(t, tt, "出口 IP · "+other)
			switchMain(t, api.Fake, node)
			tt.Frame()

			click(t, tt, press)
			switchMain(t, api.Fake, other)
			tt.Frame()
			want(t, tt, "出口 IP · "+node, "服务解锁 · "+node)
			if got := p.read().target; got != node {
				t.Fatalf("phone %v, %s: the page went on to %q", phone, press, got)
			}
			if rep := p.reportOf(p.read().target, true); !strings.HasPrefix(rep, "# 检测报告 · "+node+"\n") {
				t.Errorf("phone %v, %s: the report is about another exit:\n%s", phone, press, rep)
			}
			p.Hidden()
			tt.Frame()
			want(t, tt, "出口 IP · "+other)
		}
	}
}

// The same while the run still goes on, as the page's button and lines
// must be about one exit.
func TestKeepsExitWhileRunning(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	p.e.API = slow{api}
	click(t, tt, "开始检测")
	switchMain(t, api.Fake, other)
	tt.Frame()
	want(t, tt, "停止", "出口 IP · "+node, "45.76.211.38 · 日本 东京")
	api.ShowProbe(node, fake.ProbeOneAddress)
	tt.Frame()
	want(t, tt, "重新检测", "出口 IP · "+node, "Cloudflare、IPQuery、IPPure 均已返回")
	choose(t, tt, "复制报告")
	if !strings.Contains(tt.Clipboard(), "IPPure 42 / 100") {
		t.Errorf("the report copied is not of the exit shown:\n%s", tt.Clipboard())
	}
}

// Choosing an exit after a run shows that one, and leaving the page keeps
// the choice.
func TestChoiceAfterRun(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	click(t, tt, "开始检测")
	sel, ok := tt.Access("出口：" + node)
	if !ok {
		t.Fatalf("no list of exits: %+v", tt.AccessAll())
	}
	tt.ClickAt(sel.Bounds.X+sel.Bounds.W/2, sel.Bounds.Y+sel.Bounds.H/2)
	settle(tt)
	click(t, tt, "香港 02")
	settle(tt)
	want(t, tt, "出口 IP · 香港 02")
	click(t, tt, "重新检测")
	switchMain(t, api.Fake, other)
	p.Hidden()
	tt.Frame()
	want(t, tt, "出口 IP · 香港 02")
}

// The shell may say that the page is left while it is drawn and a run
// starts (go test -race).
func TestHiddenRaceRun(t *testing.T) {
	_, p, _, tt := open(t, 1180, 800)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			p.Hidden()
		}
	})
	for range 20 {
		p.probeAll(node)
		tt.Frame()
	}
	wg.Wait()
}

// What was not measured is not counted as unavailable.
func TestUnlockSummary(t *testing.T) {
	at := time.Date(2025, 12, 23, 15, 9, 41, 0, time.Local) // with the date, for it is not today
	report := func(status ...string) state {
		rep := model.UnlockReport{CheckedAt: at, Done: len(status)}
		for _, s := range status {
			rep.Results = append(rep.Results, model.UnlockResult{Service: "Netflix", Status: s})
		}
		return state{target: node, hasUnlock: true, unlock: rep}
	}
	yes, no, bad := model.UnlockYes, model.UnlockNo, model.UnlockError
	for _, c := range []struct {
		s    state
		want string
	}{
		{report(yes, no, model.UnlockPartial), "1 / 3 可用 · 2025-12-23 15:09"},
		{report(yes, no, bad, bad), "1 / 4 可用 · 2 项未确认 · 2025-12-23 15:09"},
		{report(no, bad), "0 / 2 可用 · 1 项未确认 · 2025-12-23 15:09"},
		{report(bad, bad, bad), "未测到"},
	} {
		if got := c.s.unlockGroup().summary; got != c.want {
			t.Errorf("summary %q, want %q", got, c.want)
		}
	}
	// On the page: every service failed, then a run stopped half way.
	api, _, _, tt := open(t, 1180, 1100)
	api.ShowProbe(node, fake.ProbeSourcesFailed)
	tt.Frame()
	want(t, tt, "未测到")
	api.ShowProbe(node, fake.ProbeInProgress)
	tt.Frame()
	click(t, tt, "停止")
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "3 / 10 可用 · 6 项未确认 · ") }) {
		t.Errorf("%q", tt.Texts())
	}
}

// 登记与路由 is green only when all of it was answered.
func TestRegistryDot(t *testing.T) {
	const ok, late, wait, skip = model.SourceOK, model.SourceTimeout, model.SourcePending, model.SourceSkipped
	origin := func(rpki string) []model.Origin { return []model.Origin{{ASN: "AS64500", RPKI: rpki}} }
	for _, c := range []struct {
		what                string
		rdap, routing, rpki string
		origins             []model.Origin
		prefix, rng         string
		dot, text           string
	}{
		{"all", ok, ok, ok, origin("valid"), "203.0.113.0/24", "", "green", "203.0.113.0/24 · AS64500 · RPKI 有效"},
		{"not announced", ok, ok, skip, nil, "", "203.0.113.0/24", "green", "203.0.113.0/24"},
		{"no routing", ok, late, skip, nil, "", "203.0.113.0/24", "gray", "203.0.113.0/24 · RIPEstat 超时"},
		{"no registration", late, ok, ok, origin("valid"), "203.0.113.0/24", "", "gray", "203.0.113.0/24 · AS64500 · RPKI 有效 · RDAP 超时"},
		{"no RPKI", ok, ok, late, origin(""), "203.0.113.0/24", "", "gray", "203.0.113.0/24 · AS64500 · RPKI 没有查到 · RIPEstat 超时"},
		{"no usable origins", ok, ok, model.SourceInvalid, nil, "203.0.113.0/24", "", "gray", "203.0.113.0/24 · RIPEstat 返回的内容无效"},
		{"routing awaited", ok, wait, wait, nil, "", "203.0.113.0/24", "", "203.0.113.0/24 · 其余检测中…"},
		{"RPKI awaited", ok, ok, wait, origin(""), "203.0.113.0/24", "", "", "203.0.113.0/24 · AS64500 · RPKI 检测中…"},
		{"invalid", late, ok, ok, origin("invalid_asn"), "203.0.113.0/24", "", "orange", "203.0.113.0/24 · AS64500 · RPKI 需复核 · RDAP 超时"},
	} {
		x := exit{rep: model.IPReport{Running: c.dot == ""}}
		r := x.registry(model.ExitAddress{Registry: &model.Registry{RDAPStatus: c.rdap, RoutingStatus: c.routing, RPKIStatus: c.rpki, Origins: c.origins, Prefix: c.prefix, Range: c.rng}})
		if r.dot != c.dot || r.text != c.text {
			t.Errorf("%s: %q %q, want %q %q", c.what, r.dot, r.text, c.dot, c.text)
		}
		origins := "" // said only where the source gave none it should have
		if c.rpki == model.SourceInvalid {
			origins = "返回的内容无效"
		}
		if got := detail(r, "起源 ASN"); got != origins {
			t.Errorf("%s: 起源 ASN %q, want %q", c.what, got, origins)
		}
	}
}

// The second address of a run is not asked about once the source answered
// 429: it is paused then, whatever the reason, until the source's time.
func TestRegistryPaused(t *testing.T) {
	at := time.Date(2026, 12, 23, 19, 29, 0, 0, time.Local)
	x := exit{rep: model.IPReport{Sources: []model.SourceFact{{Source: model.SourceRIPEstat, Status: model.SourceLimited, RetryAt: at}}}}
	for status, want := range map[string]string{model.SourceLimited: "限流（19:29 后再试）", model.SourcePaused: "暂停中（19:29 后再试）"} {
		r := x.registry(model.ExitAddress{Registry: &model.Registry{RDAPStatus: model.SourceOK, RoutingStatus: status, RPKIStatus: model.SourceSkipped, Range: "203.0.113.0/24"}})
		if r.text != "203.0.113.0/24 · RIPEstat "+want || detail(r, "路由查询") != want {
			t.Errorf("%s: %q, %q", status, r.text, detail(r, "路由查询"))
		}
	}
}

// With the core stopped the results of 本机泄漏 are said to be the last
// ones, in no color, with their time.
func TestLeakAfterStop(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	click(t, tt, "开始检测")
	at := api.LeakCheck().CheckedAt
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	g := p.read().leakGroup()
	for _, r := range g.rows {
		if r.dot != "gray" || !strings.HasPrefix(r.word, "上次：") || r.text == "" {
			t.Errorf("%+v", r)
		}
	}
	if !strings.HasPrefix(g.summary, "需要内核运行 · 上次检查于 ") || !strings.Contains(g.summary, at.Format("15:04")) {
		t.Errorf("summary %q", g.summary)
	}
	want(t, tt, g.summary, "上次：正常")
	if rep := p.reportOf(model.ProbeDirect, true); !strings.Contains(rep, "### IPv6 — 上次：正常\n") {
		t.Errorf("the report:\n%s", rep)
	}
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	if r := find(t, p, "leak:IPv6"); r.dot != "green" || r.word != "正常" {
		t.Errorf("running again: %+v", r)
	}
}

// What is turned off says so also while there is no address.
func TestOffWithoutAddress(t *testing.T) {
	facts := func(status string) []model.SourceFact {
		return []model.SourceFact{{Source: model.SourceCloudflare, Status: model.SourceTimeout}, {Source: model.SourceIPQuery, Status: status}, {Source: model.SourceIPPure, Status: model.SourceOff}, {Source: model.SourceRegistry, Status: status}}
	}
	words := func(status string, running bool, set model.ProbeSettings) string {
		s := state{target: node, hasIP: true, set: set, ip: model.IPReport{Running: running, Sources: facts(status)}}
		var out []string
		for _, r := range s.exitGroup().rows {
			switch strings.TrimPrefix(r.id, "ip:") {
			case rowRisk, rowLists, rowRegistry:
				out = append(out, r.word)
				if r.id == "ip:risk" && !running && len(r.links) == 0 {
					t.Error("风险 lost its link")
				}
			}
		}
		return strings.Join(out, " ")
	}
	on := model.ProbeSettings{NetworkLists: true}
	for _, c := range []struct{ got, want string }{
		{words(model.SourceOff, false, model.ProbeSettings{}), "未启用 未启用 未启用"},
		{words(model.SourceOff, true, model.ProbeSettings{}), "未启用 未启用 未启用"},
		{words(model.SourceSkipped, false, on), "未知 未知 未知"},
		{words(model.SourcePending, true, on), "检测中… 检测中… 检测中…"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// A line's name for screen readers has its conclusion, and its details say
// it whole, to be selected: the line itself may be cut short.
func TestConclusionReadable(t *testing.T) {
	const said = "浏览器的 WebRTC 会暴露真实 IP（116.227.38.12）"
	for _, phone := range []bool{false, true} {
		api := fake.NewInstant()
		e, _ := testEnv(api)
		e.Phone, e.Mobile, e.Touch = phone, phone, phone
		tt := newTester(New(e), 600, 1400)
		api.ShowProbe(node, fake.ProbeOneAddress)
		tt.Frame()
		name := "WebRTC · 部分 · " + said
		a, ok := tt.AccessByRole(ui.RoleDisclosure, name)
		if !ok {
			t.Fatalf("phone %v: no line named %q: %+v", phone, name, tt.AccessAll())
		}
		tt.ClickAt(a.Bounds.X+40, a.Bounds.Y+a.Bounds.H/2)
		settle(tt)
		line, _ := tt.AccessByRole(ui.RoleDisclosure, name)
		copied := false
		for _, a := range tt.AccessAll() {
			if a.Name != said || a.Bounds.Y < line.Bounds.Y+line.Bounds.H {
				continue
			}
			for range 3 { // a triple click selects the paragraph
				tt.ClickAt(a.Bounds.X+20, a.Bounds.Y+6)
			}
			tt.Command("copy")
			copied = strings.TrimSpace(tt.Clipboard()) == said
		}
		if !copied {
			t.Errorf("phone %v: the conclusion cannot be selected in the details; clipboard %q", phone, tt.Clipboard())
		}
	}
}

// pruned is the service after an update of a subscription removed nodes:
// they are gone from the snapshot, and so are their reports.
type pruned struct {
	*calls
	gone func(name string) bool
}

func (p pruned) Proxies() model.ProxySnapshot {
	snap := p.calls.Proxies()
	all := snap.Proxies
	snap.Proxies = map[string]model.Proxy{}
	for name, px := range all {
		if !p.gone(name) {
			snap.Proxies[name] = px
		}
	}
	return snap
}

func (p pruned) Probe() model.ProbeState {
	s := p.calls.Probe()
	maps.DeleteFunc(s.IP, func(name string, _ model.IPReport) bool { return p.gone(name) })
	maps.DeleteFunc(s.Unlock, func(name string, _ model.UnlockReport) bool { return p.gone(name) })
	return s
}

// The exit of the last run is left once its node is removed, as a run of it
// would only be refused; one that the user chose stays, said to be missing.
func TestLeavesRemovedExit(t *testing.T) {
	const chosen = "香港 02"
	for _, phone := range []bool{false, true} {
		for _, gone := range []string{node, chosen} {
			api := &calls{Fake: fake.NewInstant()}
			e, _ := testEnv(api.Fake)
			e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
			p := New(e)
			tt := newTester(p, 1180, 2400)
			if gone == chosen {
				p.choose(chosen)
				tt.Frame()
			}
			click(t, tt, "开始检测")
			switchMain(t, api.Fake, other)
			e.API = pruned{api, func(name string) bool { return name == gone }}
			tt.Frame()
			on := other
			if gone == chosen {
				on = chosen
			}
			want(t, tt, "出口 IP · "+on, "服务解锁 · "+on)
			if s := p.read(); s.target != on || s.missing != (gone == chosen) {
				t.Errorf("phone %v, %s removed: the page is on %q, missing %v", phone, gone, s.target, s.missing)
			}
		}
	}
}

// A list of nodes that is empty, or read while the core does not run, says
// nothing about a node: the page stays with the run's exit.
func TestKeepsExitWithoutNodes(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		for _, manual := range []bool{false, true} {
			api, p, _, tt := open(t, 1180, 1100)
			if manual {
				p.choose(node)
			}
			click(t, tt, "开始检测")
			if stopped {
				if err := api.StopCore(); err != nil {
					t.Fatal(err)
				}
			}
			p.e.API = pruned{api, func(string) bool { return true }}
			tt.Frame()
			want(t, tt, "出口 IP · "+node)
			if got := p.read().target; got != node {
				t.Errorf("stopped %v, manual %v: the page is on %q", stopped, manual, got)
			}
		}
	}
}

// The column of the names in 出口 IP is as wide as the widest of them in the
// font at hand, the same for every line; a service's name is in its tooltip,
// too, for it has a fifth of the window.
func TestNamesWhole(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		api := fake.NewInstant()
		set := api.Settings()
		set.Language, set.Probe.MoreServices = lang, true
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(api)
		p := New(e)
		need := map[string]float32{}
		tt := ui.NewTester(func(c *ui.Context) {
			th := *c.Theme()
			th.Font = "monospace" // wider than the system's font everywhere
			c.SetTheme(&th)
			for _, r := range p.read().exitGroup().rows {
				need[r.name], _ = c.MeasureText(0, ui.Span{Text: r.name, Size: 12})
			}
			p.View(c)
		}, 1000-200, 2400)
		api.ShowProbe(node, fake.ProbeOneAddress)
		tt.Frame()
		if len(need) != 9 {
			t.Fatalf("%s: %d names", lang, len(need))
		}
		card, _ := tt.AccessByRole(ui.RoleGroup, i18n.T("出口 IP")+" · "+node)
		var column float32
		for name, w := range need {
			r, ok := tt.Find(name)
			if ok && r.Y < card.Bounds.Y && name == i18n.T("连接耗时") {
				continue // the verdict's
			}
			if !ok || r.W < w-0.5 {
				t.Errorf("%s: %q is cut: %v %v wide, needs %v", lang, name, ok, r.W, w)
			}
			if column == 0 {
				column = r.W
			}
			if r.W != column {
				t.Errorf("%s: %q is %v wide, others %v", lang, name, r.W, column)
			}
		}
		tiles := func() {
			t.Helper()
			for _, g := range []group{p.read().unlockGroup(), p.read().reachGroup()} {
				for _, r := range g.rows {
					a, ok := tile(tt, r)
					if !ok || !strings.HasPrefix(a.Description, r.name) {
						t.Errorf("%s: %s has no tooltip: %v %+v", lang, r.id, ok, a)
					}
					// All of the name is in the tile, whatever is beside it.
					if at, ok := tt.Find(r.name); !ok || at.X < a.Bounds.X || at.X+at.W > a.Bounds.X+a.Bounds.W || at.Y+at.H > a.Bounds.Y+a.Bounds.H {
						t.Errorf("%s: %q at %+v is not in its tile %+v", lang, r.name, at, a.Bounds)
					}
				}
			}
		}
		tiles()
		openTiles(p, "YouTube Premium", "Google AI Studio")
		settle(tt)
		tiles()
	}
}
