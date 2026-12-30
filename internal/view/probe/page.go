// Package probe is the 检测 page (docs/design.md §5.9): one list of groups,
// whether this machine's traffic bypasses the proxy (本机泄漏), what the
// chosen exit looks like from the outside (出口 IP), which services it
// unlocks (服务解锁) or reaches (更多服务), and whether it stays the same
// (稳定性与历史). Every line says its conclusion first and opens its details.
// What is turned off keeps its line, which turns it on.
//
// Nothing is asked before the user presses a button: opening the page or
// 检测设置, choosing another exit and opening details only read what is there.
//
// leak.go, exit.go, lists.go, unlock.go and more.go turn the service's
// results into lines (rows.go); draw.go draws them, phone.go what a phone has
// of its own, and report.go writes them down. settings.go is 检测设置.
package probe

import (
	"sort"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	target string // the exit chosen: node name or model.ProbeDirect; "" = none was
	// kept is the exit of the last run started here, nil once the page was
	// left: the page stays with it while the main group goes on to another
	// node. Atomic because Hidden clears it from other goroutines.
	kept atomic.Pointer[string]

	leakDomain string           // optional domain for DNS 对比
	open       map[string]*bool // the lines whose details are open, by row.id

	async func(fn func()) // runs report export off the UI thread; tests make it synchronous

	// acting is the line or group (row.id, group.id) whose button has the
	// keyboard's focus in this frame, acted the one that had it in the
	// last: see passFocus.
	acting, acted string

	uneven bool // the two columns end at different heights: see drawCards

	settings atomic.Int32 // whether 检测设置 is open, and how: settingsShut…
	saving   bool         // a change of 检测设置 is being saved

	// choosing: a phone's list of exits is pushed. Atomic, as settings is,
	// because Hidden clears it from other goroutines.
	choosing atomic.Bool
	exitList ui.ListState // the place in the list of exits
	exitFind bool         // it has a search: more were there than a menu is for
	query    string       // what is searched for
	// The choice of the header's list of exits, and the exit it was built with.
	picked, shownExit string
}

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{
		e:     e,
		open:  map[string]*bool{},
		async: func(fn func()) { go fn() },
	}
}

// nodes is what the core lists: the proxies, those that only its proxy
// providers have included. gone reports of a name that it is not there; it
// does not while that cannot be told, as with the core not running or a list
// not read yet.
func (p *Page) nodes(st model.Status) (snap model.ProxySnapshot, gone func(name string) bool) {
	proxies, provs := p.e.API.Proxies(), p.e.API.ProxyProviders()
	complete := st.Core == model.CoreRunning && len(proxies.Proxies) > 0 && proxies.ProvidersRead
	snap = proxies.WithProviderNodes(provs)
	return snap, func(name string) bool {
		_, listed := snap.Proxies[name]
		return complete && !listed && name != model.ProbeDirect
	}
}

// exits lists the exits the user can choose.
func (p *Page) exits() []string {
	snap, _ := p.nodes(p.e.API.Status())
	return targets(snap)
}

// targets lists the direct connection and every node (not groups) of snap. Of
// the nodes made for a chain it has the last, which goes through all of it: the
// chain's group holds that one alone.
func targets(snap model.ProxySnapshot) []string {
	groups, whole := map[string]bool{}, map[string]bool{}
	for _, g := range snap.Groups {
		groups[g.Name] = true
		if len(g.All) == 1 {
			whole[g.All[0]] = true
		}
	}
	var names []string
	for name, px := range snap.Proxies {
		if groups[name] || model.BuiltinProxy(name) || name == "GLOBAL" || name == "LANFLOW-PROBE" || px.Type == "Selector" || px.Type == "URLTest" || px.Type == "Fallback" || px.Type == "LoadBalance" || px.Type == "Relay" ||
			profile.IsChainClone(name) && !whole[name] {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return append([]string{model.ProbeDirect}, names...)
}

// mainNode resolves the main group's current node, "" when none: the group
// is not known, or on one of the core's own outbounds.
func mainNode(snap model.ProxySnapshot, st model.Status) string {
	name := snap.MainGroup
	if st.Mode == model.ModeGlobal {
		name = "GLOBAL"
	}
	for i := 0; i < 8; i++ {
		found := false
		for _, g := range snap.Groups {
			if g.Name == name {
				name, found = g.Now, true
				break
			}
		}
		if !found && i == 0 {
			return "" // the groups are not read yet: name is a group's
		}
		if !found {
			break
		}
	}
	if model.BuiltinProxy(name) {
		return ""
	}
	return name
}

// choose makes target the user's choice.
func (p *Page) choose(target string) {
	p.target = target
	p.kept.Store(nil)
}

// current is the exit the page probes: the user's choice, else that of the
// last run started here, else the main group's node, else the direct
// connection. The last run's exit is passed over once it is gone. The other
// two are not (state.missing): the page would check this machine's
// connection in place of the node.
func (p *Page) current(snap model.ProxySnapshot, gone func(string) bool, st model.Status) string {
	if p.target != "" {
		return p.target
	}
	if kept := p.kept.Load(); kept != nil && !gone(*kept) {
		return *kept
	}
	if st.Core == model.CoreRunning && st.Mode != model.ModeDirect {
		if n := mainNode(snap, st); n != "" {
			return n
		}
	}
	return model.ProbeDirect
}

// label is what the exit t is called: a chain goes by its own name, not by that
// of the node made for it.
func (p *Page) label(t string) string {
	switch {
	case t == model.ProbeDirect:
		return i18n.T("直连（本机）")
	case profile.IsChainClone(t):
		if ch, _, _, ok := profile.ChainHopOf(t, p.e.API.ProxyChains()); ok {
			return ch.Name
		}
		return i18n.T("链式代理") // the chain is gone, the core not reloaded yet
	}
	return t
}

// state is what one frame (or one report) is drawn from.
type state struct {
	st      model.Status
	target  string
	label   string // what target is called (Page.label)
	missing bool   // the core has no such node
	mobile  bool   // Env.Mobile
	run     model.ProbeRun
	set     model.ProbeSettings

	leak      model.LeakResult
	ip        model.IPReport
	hasIP     bool
	unlock    model.UnlockReport
	hasUnlock bool
	reach     model.UnlockReport // 更多服务
	hasReach  bool
	stable    model.StabilityReport
	history   model.ProbeHistory
	lists     []model.ProbeList
}

// read takes the state of the exit chosen.
func (p *Page) read() state {
	st := p.e.API.Status()
	snap, gone := p.nodes(st)
	s := p.readFor(p.current(snap, gone, st), st)
	s.missing = gone(s.target)
	return s
}

func (p *Page) readFor(target string, st model.Status) state {
	probe := p.e.API.Probe()
	s := state{st: st, target: target, label: p.label(target), mobile: p.e.Mobile, run: probe.Run, set: p.e.API.Settings().Probe, leak: p.e.API.LeakCheck(),
		stable: probe.Stability[target], history: p.e.API.ProbeHistory(target), lists: p.e.API.ProbeLists()}
	s.ip, s.hasIP = probe.IP[target]
	if len(s.ip.SameExit) > 0 {
		same := make([]string, len(s.ip.SameExit))
		for i, n := range s.ip.SameExit {
			same[i] = p.label(n)
		}
		s.ip.SameExit = same
	}
	s.unlock, s.hasUnlock = probe.Unlock[target]
	s.reach, s.hasReach = probe.Reach[target]
	return s
}

func (s state) coreRunning() bool { return s.st.Core == model.CoreRunning }

// reachable: a node needs the core to run and to have it, the direct
// connection does not.
func (s state) reachable() bool {
	return s.coreRunning() && !s.missing || s.target == model.ProbeDirect
}

// unreachable says why the exit is not reachable.
func (s state) unreachable() string {
	if s.missing {
		return i18n.Tf("找不到节点「%s」，它可能已从订阅或代理集合中移除。请选择其他出口。", s.label)
	}
	return i18n.T("内核未启动：启动后再检测，或选择直连。")
}

// busy: something of this exit, or a run of another, is going on.
func (s state) busy() bool {
	return s.run.Running || s.ip.Running || s.unlock.Running || s.reach.Running
}

// groups are the page's groups, in order.
func (s state) groups() []group {
	return []group{s.leakGroup(), s.exitGroup(), s.unlockGroup(), s.reachGroup(), s.moreGroup()}
}

// ---- actions ----

// probeAll runs the groups, 更多服务 when it is on.
func (p *Page) probeAll(target string) {
	p.kept.Store(&target)
	domain := strings.TrimSpace(p.leakDomain)
	p.e.Try(notStarted(), func() error { return p.e.API.ProbeAll(target, domain) }, nil)
}

// probeStability runs 三轮复测. Its results are about target, as a run's.
func (p *Page) probeStability(target string) {
	p.kept.Store(&target)
	p.e.Try(i18n.T("复测没有开始"), func() error { return p.e.API.ProbeStability(target) }, nil)
}

func (p *Page) stop() { p.e.Try(i18n.T("检测没有停止"), p.e.API.StopProbe, nil) }

// notStarted is the title of a run of checks that did not begin.
func notStarted() string { return i18n.T("检测没有开始") }

// runGroup runs one group again. 本机泄漏 is about no exit, so it leaves
// the page's as it is.
func (p *Page) runGroup(id, target string) {
	if id != groupLeak {
		p.kept.Store(&target)
	}
	switch id {
	case groupLeak:
		domain := strings.TrimSpace(p.leakDomain)
		p.e.Try(notStarted(), func() error { return p.e.API.RunLeakCheckWith(domain) }, nil)
	case groupExit:
		p.e.Try(notStarted(), func() error { return p.e.API.ProbeIP(target, true) }, nil)
	case groupUnlock:
		p.e.Try(notStarted(), func() error { return p.e.API.ProbeUnlock(target) }, nil)
	case groupReach:
		p.e.Try(notStarted(), func() error { return p.e.API.ProbeReach(target) }, nil)
	}
}

// primary is the page's one main button: its label, whether it is
// disabled and what it does.
func (p *Page) primary(s state) (label string, disabled bool, run func()) {
	if s.run.Running {
		return i18n.T("停止"), false, p.stop
	}
	label = i18n.T("开始检测")
	if s.hasIP || s.hasUnlock || s.hasReach || len(s.leak.Items) > 0 {
		label = i18n.T("重新检测")
	}
	// A group of this exit running by itself: the service would refuse.
	busy := s.ip.Running || s.unlock.Running || s.reach.Running && s.set.MoreServices
	return label, busy || !s.reachable(), func() { p.probeAll(s.target) }
}

// consumeArg handles the navigation arguments:
//   - "leak" runs the 本机泄漏 group alone (the global search);
//   - "ip:<node>" chooses the node and runs everything (代理's 探测该节点).
func (p *Page) consumeArg() {
	if p.e.Arg == nil {
		return
	}
	arg := strings.TrimSpace(p.e.Arg(env.Probe))
	if arg == "" {
		return
	}
	p.choosing.Store(false)
	kind, node, _ := strings.Cut(arg, ":")
	node = strings.TrimSpace(node)
	switch {
	case kind == "leak":
		if s := p.read(); s.coreRunning() && !s.leak.Checking {
			p.runGroup(groupLeak, "")
		}
	case kind == "ip" && node != "":
		p.choose(node)
		s := p.read()
		if s.reachable() && !(s.run.Running && s.run.Target == node) {
			p.probeAll(node)
		}
	}
}

// ---- the page ----

// View draws the whole content area including the header. All below the
// header scrolls, whatever there is room for (docs/design.md §4).
func (p *Page) View(c *ui.Context) {
	p.consumeArg()
	s, l := p.read(), p.layoutOf(c)
	p.acted, p.acting = p.acting, ""
	if l.phone {
		p.phoneView(c, l, s)
		p.settingsDialog(c) // a tablet's, open as its window was narrowed
		return
	}
	p.settings.CompareAndSwap(settingsPushed, settingsOpen)
	z := env.Sizes(c)
	ui.Column(c).Fill().Children(func() {
		p.e.Kit.Header(c, i18n.T("检测"), "", func() {
			label, disabled, run := p.primary(s)
			primary := env.Btn{Icon: "refresh", Label: label, Disabled: disabled, OnClick: run}
			if s.run.Running {
				primary.Icon, primary.Busy = "", true
			}
			env.HeaderTools(c, env.Tools{
				Buttons: []env.Btn{
					p.exitButton(c, l, s.target),
					{Icon: "settings", IconOnly: true, Label: i18n.T("检测设置"), OnClick: p.openSettings},
				},
				More:    func(m *ui.Menu) { p.reportMenu(c, m, s, i18n.T("导出报告…")) },
				Primary: &primary,
			})
		})
		ui.Scroll(c.Key("results")).Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Column(c).Shrink(0).Padding(0, z.PagePad, 24, z.PagePad).Gap(z.CardGap).Role(ui.RoleGroup).Label(i18n.T("检测结果")).Children(func() {
				if !s.reachable() {
					p.e.Kit.Banner(c, "warn", s.unreachable(), nil)
				}
				p.drawVerdict(c, l, s.verdict())
				p.drawCards(c, l, s)
				ui.Row(c).Gap(8).AlignItems(ui.End).PaddingX(4).Children(func() {
					env.Text(c, env.TextCaption, s.footnote()).TextColor(env.Tokens(c).Muted).Shrink(1).MinWidth(0)
					link := env.LinkText(c, i18n.T("检测设置"), "").Shrink(0)
					if p.e.Touch {
						link.Padding(16, 8).Margin(-16, -8)
					}
					if link.Clicked() {
						p.openSettings()
					}
				})
			})
		})
	})
	p.settingsDialog(c)
}

// exitCountry resolves the ISO country code for a probe target: measured probe
// report first, then ProxySnapshot.ExitCountry, then node-name guess.
func (p *Page) exitCountry(target string, snap model.ProxySnapshot, probe model.ProbeState) string {
	if target == "" || target == model.ProbeDirect {
		return ""
	}
	if ip, ok := probe.IP[target]; ok && len(ip.Addresses) > 0 && ip.Addresses[0].Place != nil && ip.Addresses[0].Place.Country != "" {
		return ip.Addresses[0].Place.Country
	}
	if cc := snap.Proxies[target].ExitCountry; cc != "" {
		return cc
	}
	if at, ok := geo.FromName(target); ok {
		return at.Country
	}
	return ""
}

// exitButton is the header's list of exits, the one chosen on it.
func (p *Page) exitButton(c *ui.Context, l layout, target string) env.Btn {
	name := env.Shown(p.label(target))
	most := float32(220)
	if l.narrow {
		most = 180
	}
	lead := i18n.T("出口") + i18n.T("：")
	label := lead + name
	size, weight := env.TextStyle(c, env.TextControl)
	// A header's button does not shrink.
	short := lead + env.CutMiddle(name, func(s string) bool {
		w, _ := c.MeasureText(0, ui.Span{Text: lead + s, Size: size, Weight: weight})
		return w <= most*env.TextScale(c)
	})
	// The list writes p.picked, whenever it does: chosen, it is not what was
	// shown.
	if p.picked != p.shownExit && p.picked != "" {
		p.choose(p.picked)
		c.Invalidate()
	} else {
		p.picked = target
	}
	p.shownExit = p.picked
	snap, _ := p.nodes(p.e.API.Status())
	probe := p.e.API.Probe()
	exits := targets(snap)
	items := make([]env.PickItem, len(exits))
	for i, o := range exits {
		items[i] = env.PickItem{Value: o, Label: p.label(o), Code: p.exitCountry(o, snap, probe)}
	}
	b := env.Btn{Label: short, Chevron: true, Pick: &env.PickOptions{Title: i18n.T("出口"), Items: items, Value: &p.picked}}
	if short != label {
		b.Tip = name
	}
	return b
}

// footnote says whom a run contacts, without the sources turned off.
func (s state) footnote() string {
	names := []string{i18n.Tf("%s（无回应时改问 %s）", model.SourceCloudflare, model.SourceIpify)}
	if s.set.IPQuery {
		names = append(names, model.SourceIPQuery)
	}
	if s.set.IPPure {
		names = append(names, model.SourceIPPure)
	}
	if s.set.Registry {
		names = append(names, i18n.T("登记机构|来源"), model.SourceRIPEstat)
	}
	out := i18n.Tf("检测会经所选出口访问 %s 和上列服务，不登录账号。", list(names))
	if mb := firstDownload(s.lists); mb >= 1 {
		out += i18n.Tf("首次检测会下载约 %.0f MB 名单。", mb)
	}
	if s.set.NetworkLists || s.set.AppleRelay || s.set.SpamhausDROP {
		out += i18n.T("已启用的名单到期时会从发布方更新。")
	}
	return out + i18n.T("结果只反映当前出口，不代表账号一定可用。") + leakAsks()
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own). TopicNet carries the
// 本机泄漏 results (API.LeakCheck), TopicSettings what is on; the lists and
// the history come with TopicProbe.
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicProbe, app.TopicProxies, app.TopicNet, app.TopicSettings}
}
