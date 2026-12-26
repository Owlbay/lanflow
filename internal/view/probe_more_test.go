package view

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// oddLists has the lists that are on in the states a download can leave
// them in, which the sample data does not: odd changes them.
type oddLists struct {
	*fake.Fake
	odd func(l *model.ProbeList)
}

func (o oddLists) ProbeLists() []model.ProbeList {
	out := o.Fake.ProbeLists()
	for i := range out {
		if out[i].Enabled {
			o.odd(&out[i])
		}
	}
	return out
}

// Probe leaves the lists too old to count out of what was compared, and names
// those on their way, as the service does.
func (o oddLists) Probe() model.ProbeState {
	out := o.Fake.Probe()
	old := map[string]bool{}
	var coming []string
	for _, l := range o.ProbeLists() {
		old[l.ID] = l.Expired || l.Entries == 0 || l.Partial && l.ID == "drop" // its ASNs are missing
		if old[l.ID] && l.Updating {
			coming = append(coming, l.ID)
		}
	}
	for target, rep := range out.IP {
		if len(rep.Addresses) > 0 {
			rep.ListsPending = coming
			out.IP[target] = rep
		}
		for i, a := range rep.Addresses {
			rep.Addresses[i].ListsChecked = slices.DeleteFunc(slices.Clone(a.ListsChecked), func(id string) bool { return old[id] })
		}
	}
	return out
}

// listsNever: nothing was downloaded yet; Tor and AWS are on their way, the
// others failed.
func listsNever(l *model.ProbeList) {
	*l = model.ProbeList{ID: l.ID, Group: l.Group, Enabled: true}
	if l.Updating = l.ID == "tor" || l.ID == "aws"; !l.Updating {
		l.Error = model.SourceTimeout
	}
}

// listsOld: the last update of all failed, and Google's and Oracle's copies
// are too old to count.
func listsOld(l *model.ProbeList) {
	l.Error = model.SourceTimeout
	l.UpdatedAt = time.Now().Add(-20 * 24 * time.Hour)
	l.Expired = l.ID == "google" || l.ID == "oracle"
}

// listsPartial: of Cloudflare's and Spamhaus's files some were never
// obtained. After a restart that is all there is to see of it.
func listsPartial(l *model.ProbeList) {
	switch l.ID {
	case "cloudflare":
		l.Partial, l.IPv6, l.Entries = true, 0, l.IPv4
	case "drop":
		l.Partial, l.Entries = true, l.IPv4+l.IPv6
	}
}

// onlineChecks has the online sources of 检测设置 on and nothing else.
var onlineChecks = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true}

// moreSample is a state of what 检测 has beside its sources.
type moreSample struct {
	on        bool // everything of 检测设置, else only the online sources
	probe     fake.ProbeSample
	reach     fake.ReachSample
	stability fake.StabilityState
	history   fake.HistorySample
	lists     func(l *model.ProbeList) // nil = all downloaded
}

func (m moreSample) show(t *testing.T, api *fake.Fake, s *Shell) {
	t.Helper()
	checks := onlineChecks
	if m.on {
		checks = allChecks
	}
	setChecks(t, api, checks)
	if m.lists != nil {
		s.env.API = oddLists{api, m.lists}
	}
	api.ShowProbe(probeNode, m.probe)
	if m.on {
		api.ShowReach(probeNode, m.reach)
	}
	api.ShowStability(probeNode, m.stability)
	api.ShowHistory(probeNode, m.history)
}

// showMore is showProbe for a moreSample.
func showMore(m moreSample, lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		m.show(t, api, s)
		tt.Frame()
		openLines(t, tt, lines...)
	}
}

// showCheckSettings opens 检测设置 with m, on a phone from the ⋯ menu.
func showCheckSettings(m moreSample, scrolls int) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		m.show(t, api, s)
		tt.Frame()
		openCheckSettings(t, s, tt)
		w, _ := windowSize(tt)
		for range scrolls {
			tt.Scroll(w/2, 400, 0, 400)
			settlePhone(tt)
		}
	}
}

// showDirect shows what is recorded of the direct connection.
func showDirect(state fake.HistorySample) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		moreSample{on: true}.show(t, api, s)
		api.ShowHistory(model.ProbeDirect, state)
		if err := api.StopCore(); err != nil { // leaves only this exit
			t.Fatal(err)
		}
		tt.Frame()
		openLines(t, tt, "", "", "", "", "历史", "")
	}
}

func openCheckSettings(t *testing.T, s *Shell, tt *ui.Tester) {
	t.Helper()
	if !s.env.Phone {
		click(t, tt, i18n.T("检测设置"))
		settlePhone(tt)
		return
	}
	a, ok := tt.Access(i18n.T("更多"))
	if !ok {
		t.Fatalf("no ⋯: %q", tt.Texts())
	}
	tapAt(tt, a.Bounds)
	if err := tt.ChooseMenuItem(i18n.T("检测设置")); err != nil {
		t.Fatal(err)
	}
	tt.CloseMenu()
	settlePhone(tt)
	if s.phoneTitle() != i18n.T("检测设置") {
		t.Fatalf("title %q", s.phoneTitle())
	}
}

// moreSnapshots are the states of 更多服务, 稳定性与历史, 网段名单 and
// 检测设置, for the desktop and for phones; the "" scroll to the end.
var moreSnapshots = []snapshot{
	{name: "probe-off", page: env.Probe, prep: showMore(moreSample{})},
	{name: "probe-off-end", page: env.Probe, prep: showMore(moreSample{}, "", "", "", "")},
	{name: "probe-on", page: env.Probe, prep: showMore(allOn(fake.StabilitySteady, fake.HistorySteady))},
	{name: "probe-on-mid", page: env.Probe, prep: showMore(allOn(fake.StabilitySteady, fake.HistorySteady), "", "")},
	{name: "probe-on-end", page: env.Probe, prep: showMore(allOn(fake.StabilitySteady, fake.HistorySteady), "", "", "", "")},
	{name: "probe-changed-end", page: env.Probe, prep: showMore(allOn(fake.StabilityChanged, fake.HistoryChanged), "", "", "", "")},
	{name: "probe-changed-open", page: env.Probe, prep: showMore(allOn(fake.StabilityChanged, fake.HistoryChanged), "", "", "", "", "历史", "三轮复测", "")},
	{name: "probe-once-end", page: env.Probe, prep: showMore(allOn(fake.StabilityStopped, fake.HistoryOnce), "", "", "", "")},
	{name: "probe-turned-on", page: env.Probe, prep: showTurnedOn},
	{name: "probe-stability-running", page: env.Probe, prep: showMore(allOn(fake.StabilityInProgress, fake.HistoryEmpty), "", "", "", "")},
	{name: "probe-two-lists", page: env.Probe, prep: showMore(moreSample{on: true, probe: fake.ProbeTwoAddresses, reach: fake.ReachNoExit, stability: fake.StabilityFamilies, history: fake.HistoryFamilies}, "")},
	{name: "probe-lists-first", page: env.Probe, prep: showMore(moreSample{on: true, probe: fake.ProbeOneAddress, lists: listsNever})},
	{name: "probe-lists-loading", page: env.Probe, prep: showMore(moreSample{on: true, lists: listsNever}, "网段名单")},
	{name: "probe-lists-old", page: env.Probe, prep: showMore(moreSample{on: true, probe: fake.ProbeOneAddress, reach: fake.ReachInProgress, lists: listsOld}, "网段名单")},
	{name: "probe-lists-partial", page: env.Probe, prep: showMore(moreSample{on: true, probe: fake.ProbeOneAddress, lists: listsPartial}, "网段名单")},
	{name: "dialog-probe-settings-off", page: env.Probe, prep: showCheckSettings(moreSample{}, 0)},
	{name: "dialog-probe-settings", page: env.Probe, prep: showCheckSettings(moreSample{on: true}, 0)},
	{name: "dialog-probe-settings-end", page: env.Probe, prep: showCheckSettings(moreSample{on: true}, 3)},
	{name: "dialog-probe-settings-partial", page: env.Probe, prep: showCheckSettings(moreSample{on: true, lists: listsPartial}, 1)},
	{name: "probe-direct-apart", page: env.Probe, prep: showDirect(fake.HistoryApart)},
	{name: "probe-direct-families", page: env.Probe, prep: showDirect(fake.HistoryApartFamilies)},
	{name: "probe-direct-unknown", page: env.Probe, prep: showDirect(fake.HistoryUnknownNetwork)},
	{name: "dialog-probe-settings-failed", page: env.Probe, prep: showCheckSettings(moreSample{on: true, lists: listsNever}, 1)},
}

// showTurnedOn has 登记与路由 and 双栈 turned on after the check.
func showTurnedOn(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	setChecks(t, api, model.ProbeSettings{IPQuery: true, IPPure: true})
	api.ShowProbe(probeNode, fake.ProbeOneAddress)
	setChecks(t, api, onlineChecks)
	tt.Frame()
	openLines(t, tt, "", "登记与路由", "")
}

func allOn(stability fake.StabilityState, history fake.HistorySample) moreSample {
	return moreSample{on: true, probe: fake.ProbeOneAddress, reach: fake.ReachMixed, stability: stability, history: history}
}

// TestCheckSettingsClear clears the history from 检测设置: the question
// shows over it, and only a yes deletes; 检测设置 is there again after.
func TestCheckSettingsClear(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api := fake.NewInstant()
		s := New(api, Options{Mac: !phone, Mobile: phone, Sync: true})
		t.Cleanup(s.Close)
		width := DefaultWidth
		if phone {
			width = 390 // wider is a tablet's
		}
		tt := newSketchTester(t, s.View, width, 2000)
		s.navigate(env.Probe, "")
		tt.Frame()
		api.ShowHistory(probeNode, fake.HistorySteady)
		openCheckSettings(t, s, tt)
		for _, answer := range []string{"取消", "清除"} {
			click(t, tt, "清除历史…")
			settlePhone(tt)
			if !tt.HasText("清除检测历史？") {
				t.Fatalf("phone %v: not asked: %q", phone, tt.Texts())
			}
			click(t, tt, answer)
			settlePhone(tt)
			if left := api.ProbeHistory(probeNode).Samples; (left == 0) != (answer == "清除") {
				t.Errorf("phone %v, %s: %d records", phone, answer, left)
			}
			if tt.HasText("清除检测历史？") || !tt.HasText("在线来源") {
				t.Fatalf("phone %v, after %s: %q", phone, answer, tt.Texts())
			}
		}
		if phone { // back, and leaving the page, close it
			for range 4 { // the toast, over the top bar on iOS, leaves
				pass(tt, 5*time.Second)
				tt.Frame()
			}
			click(t, tt, "返回")
			settlePhone(tt)
			if s.phoneTitle() != "检测" {
				t.Fatalf("title %q", s.phoneTitle())
			}
			openCheckSettings(t, s, tt)
			s.navigate(env.Overview, "")
			settlePhone(tt)
			s.navigate(env.Probe, "")
			settlePhone(tt)
			if s.phoneTitle() != "检测" {
				t.Fatalf("back on %q", s.phoneTitle())
			}
		}
	}
}

// TestPhoneCheckSettingsScroll: opening 检测设置 from the end of 检测 and
// going back shows the same place.
func TestPhoneCheckSettingsScroll(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		_, s, tt := newPhoneProbe(t)
		tt.Scroll(180, 500, 0, 5000)
		settlePhone(tt)
		was, ok := tt.Find(i18n.T("三轮复测"))
		if !ok || was.Y <= 0 || was.Y > 780 {
			t.Fatalf("not at the end: %v %+v", ok, was)
		}
		openCheckSettings(t, s, tt)
		click(t, tt, i18n.T("返回"))
		settlePhone(tt)
		if now, _ := tt.Find(i18n.T("三轮复测")); now != was {
			t.Errorf("the page is at %+v, was at %+v", now, was)
		}
	})
}

// lineWidth is the width s takes uncut in a line of 检测. style is what it has
// but a size, a weight and figures of one width.
func lineWidth(t *testing.T, s string, size float32, weight int, style ...func(ui.Element)) float32 {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() {
			el := ui.Text(c, s).FontSize(size).FontWeight(weight).FontFeatures("tnum").SingleLine()
			for _, f := range style {
				f(el)
			}
		})
	}, 3000, 100)
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("cannot measure %q", s)
	}
	return r.W
}

// leastSize is the least size, lo to hi, at which s is as high as h in lines of
// width: where lines are of whole pixels there are several.
func leastSize(t *testing.T, s string, h, lo, hi, width float32) float32 {
	t.Helper()
	if linesHeight(t, s, lo, width) >= h-0.01 {
		return lo
	}
	for range 12 {
		if mid := (lo + hi) / 2; linesHeight(t, s, mid, width) < h-0.01 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}

// linesHeight is the height s takes uncut in lines of width.
func linesHeight(t *testing.T, s string, size, width float32) float32 {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(width).Children(func() { ui.Text(c, s).FontSize(size).FontFeatures("tnum") })
	}, 1000, 300)
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("cannot measure %q", s)
	}
	return r.H
}

// Whatever can be turned on in its line says there, whole, what that means:
// for the lists from where and how much. The names of the lines and of the
// services are whole too, and before a check what each line looks at. In the
// smallest window and in both languages.
func TestProbeLinesWhole(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		api := fake.NewInstant()
		s := New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := ui.NewTester(s.View, MinWidth, 2400)
		s.navigate(env.Probe, "")
		save := func(probe model.ProbeSettings) {
			t.Helper()
			set := api.Settings()
			set.Language, set.Probe = lang, probe
			if err := api.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
		}
		whole := func(what, s string, size float32, weight int) {
			t.Helper()
			r, ok := tt.Find(s)
			if !ok {
				t.Errorf("%s, %s: no %q in %q", lang, what, s, tt.Texts())
			} else if need := lineWidth(t, s, size, weight); r.W < need-0.5 {
				t.Errorf("%s, %s: %q is cut: %v wide, needs %v", lang, what, s, r.W, need)
			}
		}
		// two is whole for a text of 12 that may take two lines.
		two := func(what, s string) {
			t.Helper()
			r, ok := tt.Find(s)
			if !ok {
				t.Errorf("%s, %s: no %q in %q", lang, what, s, tt.Texts())
			} else if need := linesHeight(t, s, 12, r.W); r.H < need-0.5 {
				t.Errorf("%s, %s: %q is cut: %+v, needs %v high", lang, what, s, r, need)
			}
		}
		save(allChecks)
		api.ShowProbe(probeNode, fake.ProbeNotRun)
		tt.Frame()
		for _, text := range []string{"网站看到的出口地址和位置", "地址属于机房、运营商、住宅还是移动网络", "各来源判定的国家是否一致", "第三方评分，以及 VPN、代理、Tor 标记",
			"是否在云厂商、CDN、Tor 等公布的名单中", "登记机构、宣告的网段和 RPKI 授权", "IPv4 与 IPv6 是否都能使用", "建立连接和收到首字节各用多久", "每个来源的状态、耗时和看到的地址",
			"域名查询是否绕过代理", "IPv6 流量是否绕过代理", "浏览器是否会暴露真实 IP", "系统、内核与公共 DNS 的结果是否一致", "每 15 秒一轮，看出口是否变化"} {
			two("before", i18n.T(text))
		}
		save(model.ProbeSettings{})
		for _, state := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeOneAddress, fake.ProbeTwoAddresses} {
			api.ShowProbe(probeNode, state)
			tt.Frame()
			var on []string
			for _, a := range tt.AccessAll() {
				if name, ok := strings.CutPrefix(a.Name, strings.TrimSuffix(i18n.Tf("启用 %s", ""), " ")+" "); ok && a.Role == ui.RoleButton {
					on = append(on, name)
				}
			}
			means := map[string]string{
				"风险": "第三方评分，以及 VPN、代理、Tor 标记", "网段名单": probeListsOff + "|行", "登记与路由": "登记机构、宣告的网段和 RPKI 授权",
				"双栈": "IPv4 与 IPv6 是否都能使用", "更多服务": "只看能否连上 GitHub、npm、Docker Hub 等 8 项服务", "历史": "只记在本机，可随时清除",
			}
			for name, text := range means {
				if !slices.Contains(on, i18n.T(name)) {
					if state == fake.ProbeTwoAddresses && (name == "风险" || name == "网段名单") {
						continue // the sample has results of them
					}
					t.Errorf("%s, state %d: %q cannot be turned on: %q", lang, state, name, on)
				}
				text = i18n.T("未启用") + " · " + i18n.T(text)
				if name == "更多服务" { // beside the title
					text = i18n.T(means[name]) + " · " + i18n.T("未启用")
				}
				two("off", text)
			}
		}
		save(model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, MoreServices: true, History: true})
		api.ShowProbe(probeNode, fake.ProbeOneAddress)
		api.ShowReach(probeNode, fake.ReachMixed)
		tt.Frame()
		for _, name := range []string{"地址", "网络类型", "地区", "风险", "网段名单", "登记与路由", "双栈", "连接耗时", "数据来源"} {
			whole("name", i18n.T(name), 12, 400)
		}
		for _, name := range []string{"DNS", "IPv6", "WebRTC", "DNS 对比", "三轮复测", "历史"} {
			whole("name", i18n.T(name), 13, 500)
		}
		for _, res := range slices.Concat(api.Probe().Unlock[probeNode].Results, api.Probe().Reach[probeNode].Results) {
			whole("service", i18n.T(res.Service), 13, 500)
		}
		// Nothing to compare yet: after the first check, and 三轮复测 stopped
		// after the first round.
		line := func(name, part string) {
			t.Helper()
			i := slices.IndexFunc(tt.Texts(), func(s string) bool { // not the name of the whole line
				return strings.Contains(s, part) && !strings.HasPrefix(s, i18n.T(name))
			})
			if i < 0 {
				t.Fatalf("%s, %s: no %q in %q", lang, name, part, tt.Texts())
			}
			// A third of the window is too narrow for it: the line's name and
			// its details have it whole.
			if _, ok := tt.Access(i18n.T(name) + " · " + tt.Texts()[i]); !ok && !slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool {
				return a.Role == ui.RoleDisclosure && strings.Contains(a.Name, part)
			}) {
				t.Errorf("%s, %s: no line says %q", lang, name, part)
			}
		}
		few := i18n.T("同一地址族的有效观测不足两次，无法比较")
		api.ShowHistory(probeNode, fake.HistoryOnce)
		tt.Frame()
		line("历史", few)
		api.ShowHistory(probeNode, fake.HistoryEmpty)
		api.ShowStability(probeNode, fake.StabilityStopped)
		tt.Frame()
		line("三轮复测", few)
		// Why the history of the direct connection comes to no conclusion.
		if err := api.StopCore(); err != nil { // leaves only this exit
			t.Fatal(err)
		}
		apart := i18n.T("同一网络、同一地址族的有效观测不足两次，无法比较")
		for state, part := range map[fake.HistorySample]string{
			fake.HistoryApart:          apart,
			fake.HistoryApartFamilies:  apart,
			fake.HistoryApartUnknown:   apart,
			fake.HistoryUnknownNetwork: i18n.Tf("其中 %d 次网络环境未知，无法判断是否变化", 3),
		} {
			api.ShowHistory(model.ProbeDirect, state)
			tt.Frame()
			line("历史", part)
		}
	}
}

// Beside the title of 本机泄漏 it says that it is not about the exit chosen;
// whom it contacts is in the title's tooltip and, whole, at the page's foot
// with the sources, before a check and after.
func TestProbeAsks(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	asked := []string{"Cloudflare", "Google", "STUN", "223.5.5.5", "ipify", "RIPEstat"} // app.leakPublicDNS, netx.STUNServers, locate.TraceURL
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{MinWidth, DefaultWidth} {
			i18n.SetLang(lang)
			api := fake.NewInstant()
			setChecks(t, api, allChecks)
			s := New(api, Options{Mac: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, w, MinHeight)
			s.navigate(env.Probe, "")
			for _, state := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeOneAddress} {
				api.ShowProbe(probeNode, state)
				tt.Scroll(600, 400, 0, -5000)
				settlePhone(tt)
				if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, i18n.T("与所选出口无关")+" · ") }) {
					t.Errorf("%s at %d: 本机泄漏 does not say what it is about: %q", lang, w, tt.Texts())
				}
				told := false
				for _, a := range tt.AccessAll() {
					if a.Role == ui.RoleText && a.Name == i18n.T("本机泄漏") {
						told = told || strings.Contains(a.Description, "223.5.5.5") && strings.Contains(a.Description, "STUN")
					}
				}
				if !told {
					t.Errorf("%s at %d: the title's tooltip does not say whom 本机泄漏 contacts", lang, w)
				}
				tt.Scroll(600, 400, 0, 5000)
				settlePhone(tt)
				i := slices.IndexFunc(tt.Texts(), func(s string) bool {
					return !slices.ContainsFunc(asked, func(h string) bool { return !strings.Contains(s, h) })
				})
				if i < 0 {
					t.Fatalf("%s at %d: the foot does not say whom a check contacts: %q", lang, w, tt.Texts())
				}
				foot := tt.Texts()[i]
				if r, _ := tt.Find(foot); r.H == 0 || r.Y+r.H > MinHeight || r.X+r.W > float32(w)-24 || r.H < linesHeight(t, foot, 11, r.W)-0.5 {
					t.Errorf("%s at %d: the foot is not whole in view: %+v", lang, w, r)
				}
			}
		}
	}
}

const probeListsOff = "启用后下载约 3.3 MB 官方网段：Tor、AWS、Google、Oracle、Cloudflare"

// A switch of 检测设置 is one control on a phone: what is written in it is
// read out as its name and its description.
func TestPhoneCheckSettingsRead(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		_, s, tt := newPhoneProbe(t)
		openCheckSettings(t, s, tt)
		about := map[string]string{
			"IPQuery":       "访问 api.ipquery.io，取风险分和 VPN、代理、机房等标记。它会看到出口 IP。",
			"IPPure":        "访问 my.ippure.com，取风险分和住宅、广播标记。它会看到出口 IP。",
			"登记与路由":         "向地址所属的登记机构、RIPEstat 和 Cloudflare 查询登记、路由与反向域名。它们会看到出口 IP 和所查的地址。",
			"双栈":            "分别用 IPv4 和 IPv6 访问 Cloudflare。它会看到出口的两种地址。",
			"官方网段与 Tor":     "从 Tor Project、AWS、Google、Oracle 和 Cloudflare 下载，约 3.3 MB。它们会看到下载所用的 IP。",
			"Spamhaus DROP": "从 spamhaus.org 下载被劫持或专供恶意活动的网段，约 160 KB。它会看到下载所用的 IP。",
			"iCloud 专用代理":   "从 mask-api.icloud.com 下载 Apple 公布的网段，约 12 MB。Apple 会看到下载所用的 IP。",
			"检测更多服务":        "访问 GitHub、GitHub Copilot、Docker Hub、npm、PyPI、Google 和 Apple，只看能否连上，不登录账号。它们会看到出口 IP。",
			"记录检测历史":        "只存在本机，保留 30 天；不存 IP 地址和节点名，不进入同步、备份和诊断包。关闭后已有记录保留。",
		}
		read := map[string]string{}
		for range 12 {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleSwitch {
					read[a.Name] = a.Description
				}
			}
			tt.Scroll(180, 500, 0, 300)
			settlePhone(tt)
		}
		if len(read) != len(about) {
			t.Errorf("%d switches: %q", len(read), read)
		}
		for name, desc := range about {
			if got := read[i18n.T(name)]; got != i18n.T(desc) {
				t.Errorf("%s reads %q, want %q", name, got, i18n.T(desc))
			}
		}
	})
}

// asking counts what the page asks the service to check.
type asking struct {
	*fake.Fake
	made []string
}

func (a *asking) ProbeAll(target, domain string) error {
	a.made = append(a.made, "all")
	return a.Fake.ProbeAll(target, domain)
}

func (a *asking) ProbeIP(target string, online bool) error {
	a.made = append(a.made, "ip")
	return a.Fake.ProbeIP(target, online)
}

func (a *asking) ProbeUnlock(target string) error {
	a.made = append(a.made, "unlock")
	return a.Fake.ProbeUnlock(target)
}

func (a *asking) ProbeReach(target string) error {
	a.made = append(a.made, "reach")
	return a.Fake.ProbeReach(target)
}

func (a *asking) ProbeStability(target string) error {
	a.made = append(a.made, "stability")
	return a.Fake.ProbeStability(target)
}

func (a *asking) UpdateProbeLists(ids []string) error {
	a.made = append(a.made, "lists")
	return a.Fake.UpdateProbeLists(ids)
}

func (a *asking) RunLeakCheckWith(domain string) error {
	a.made = append(a.made, "leak")
	return a.Fake.RunLeakCheckWith(domain)
}

// The button that turned something on is gone after it: the keyboard stays
// at its line, or at the title of its group. Enter clicks again and again
// while it is held down, so what has the focus then asks for nothing.
func TestProbeTurnOnKeepsFocus(t *testing.T) {
	for _, state := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeOneAddress} {
		for _, c := range []struct {
			press, at string
			line      bool // that opens
			made      string
		}{
			{"启用 网段名单", "网段名单 · ", true, ""},
			{"启用 历史", "历史 · ", true, ""},
			{"启用 风险", "风险 · ", true, ""},
			{"启用 登记与路由", "登记与路由 · ", true, ""},
			{"启用 双栈", "双栈 · ", true, ""},
			{"启用 更多服务", "更多服务 · " + probeNode, false, ""},
			{"开始 三轮复测", "三轮复测 · ", true, "stability"},
		} {
			for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
				api := &asking{Fake: fake.NewInstant()}
				s := New(api, Options{Mac: true, Sync: true})
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, MinWidth, MinHeight)
				set := api.Settings()
				set.Probe = model.ProbeSettings{}
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				api.ShowProbe(probeNode, state)
				s.navigate(env.Probe, "")
				tt.Frame()
				focus := func() (out ui.AccessInfo) {
					for _, a := range tt.AccessAll() {
						if a.Focused {
							out = a
						}
					}
					return out
				}
				tab := func(to string) bool {
					// The short way round: backwards to what is in the
					// second half.
					var stops []string
					for _, a := range tt.AccessAll() {
						if a.Focusable {
							stops = append(stops, a.Name)
						}
					}
					var mods ui.Modifiers
					if slices.Index(stops, to) > len(stops)/2 {
						mods = ui.Shift
					}
					for range 120 {
						if focus().Name == to {
							return true
						}
						tt.Key(mods, ui.KeyTab) // draws the frame itself
					}
					return false
				}
				if !tab(c.press) {
					t.Fatalf("state %d: cannot tab to %q, at %q", state, c.press, focus().Name)
				}
				if c.made != "" { // it stays running
					api.Delay = time.Hour
				}
				tt.Key(0, key)
				tt.Frame()
				if _, ok := tt.Access(c.press); ok {
					t.Fatalf("%q is still there", c.press)
				}
				check := func(when string, open bool) {
					t.Helper()
					a := focus()
					if !strings.HasPrefix(a.Name, c.at) || (a.Role == ui.RoleDisclosure) != c.line || a.Expanded != open {
						t.Errorf("state %d, %s %q the focus is on %v %q, open %v, want %q", state, when, c.press, a.Role, a.Name, a.Expanded, c.at)
					}
					if got := strings.Join(api.made, " "); got != c.made {
						t.Errorf("state %d, %s %q: asked %q", state, when, c.press, got)
					}
				}
				check("after", false)
				tt.Key(0, key)
				tt.Frame()
				check("after two keys on", c.line)
				if !c.line { // on from there
					again := "只重新检测 " + c.at
					tt.Key(0, ui.KeyTab)
					tt.Frame()
					if a := focus(); a.Name != again {
						t.Errorf("after the title Tab leads to %q, want %q", a.Name, again)
					}
				}
			}
		}
	}
}
