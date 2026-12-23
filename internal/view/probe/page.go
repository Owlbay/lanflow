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
// results into lines (rows.go); this file and phone.go draw them, report.go
// writes them down. settings.go is 检测设置.
package probe

import (
	"sort"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	target      string // the exit chosen: node name or model.ProbeDirect; "" = none was
	targetLabel string // the Select's current label
	// kept is the exit of the last run started here, nil once the page was
	// left: the page stays with it while the main group goes on to another
	// node. Atomic because Hidden clears it from other goroutines.
	kept atomic.Pointer[string]

	leakDomain string           // optional domain for DNS 对比
	open       map[string]*bool // the lines whose details are open, by row.id

	exporting bool                                    // the export dialog is open
	async     func(fn func())                         // runs report export off the UI thread; tests make it synchronous
	saveFile  func(defaultName string) (string, bool) // opens save dialog for exporting report; tests replace it

	// acting is the line or group (row.id, group.id) whose button has the
	// keyboard's focus in this frame, acted the one that had it in the
	// last: see passFocus.
	acting, acted string

	nameW float32 // the column of the lines' names in this frame: see nameWidth

	settings bool // the dialog 检测设置 is open
	saving   bool // a change of 检测设置 is being saved

	// Phones (phone.go). choosing: the list of exits is pushed,
	// phoneSettings: 检测设置 is; atomic because Hidden clears them from
	// other goroutines.
	choosing, phoneSettings atomic.Bool
	exitList                ui.ListState   // the place in the list of exits
	scroll                  ui.ScrollState // that of the page under it
}

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{
		e:        e,
		open:     map[string]*bool{},
		async:    func(fn func()) { go fn() },
		saveFile: defaultSaveFile,
	}
}

// nodes is what the core lists: the proxies, those that only its proxy
// providers have included. gone reports of a name that it is not there; it
// does not while that cannot be told, as with the core not running or a list
// not read yet (the core has a provider of its own in any case).
func (p *Page) nodes(st model.Status) (snap model.ProxySnapshot, gone func(name string) bool) {
	proxies, provs := p.e.API.Proxies(), p.e.API.ProxyProviders()
	complete := st.Core == model.CoreRunning && len(proxies.Proxies) > 0 && len(provs) > 0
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

// targets lists the direct connection and every node (not groups) of snap.
func targets(snap model.ProxySnapshot) []string {
	groups := map[string]bool{}
	for _, g := range snap.Groups {
		groups[g.Name] = true
	}
	var names []string
	for name, px := range snap.Proxies {
		if groups[name] || model.BuiltinProxy(name) || name == "GLOBAL" || name == "LANFLOW-PROBE" || px.Type == "Selector" || px.Type == "URLTest" || px.Type == "Fallback" || px.Type == "LoadBalance" || px.Type == "Relay" {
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

func targetLabel(t string) string {
	if t == model.ProbeDirect {
		return i18n.T("直连（本机）")
	}
	return t
}

// state is what one frame (or one report) is drawn from.
type state struct {
	st      model.Status
	target  string
	missing bool // the core has no such node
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
	s := state{st: st, target: target, run: probe.Run, set: p.e.API.Settings().Probe, leak: p.e.API.LeakCheck(),
		stable: probe.Stability[target], history: p.e.API.ProbeHistory(target), lists: p.e.API.ProbeLists()}
	s.ip, s.hasIP = probe.IP[target]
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
		return i18n.Tf("找不到节点「%s」，它可能已从订阅或代理集合中移除。请选择其他出口。", s.target)
	}
	return i18n.T("内核未启动：只能检测直连出口。")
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
	p.e.Run(func() error { return p.e.API.ProbeAll(target, domain) }, "")
}

// probeStability runs 三轮复测. Its results are about target, as a run's.
func (p *Page) probeStability(target string) {
	p.kept.Store(&target)
	p.e.Run(func() error { return p.e.API.ProbeStability(target) }, "")
}

func (p *Page) stop() { p.e.Run(p.e.API.StopProbe, "") }

// runGroup runs one group again. 本机泄漏 is about no exit, so it leaves
// the page's as it is.
func (p *Page) runGroup(id, target string) {
	if id != groupLeak {
		p.kept.Store(&target)
	}
	switch id {
	case groupLeak:
		domain := strings.TrimSpace(p.leakDomain)
		p.e.Run(func() error { return p.e.API.RunLeakCheckWith(domain) }, "")
	case groupExit:
		p.e.Run(func() error { return p.e.API.ProbeIP(target, true) }, "")
	case groupUnlock:
		p.e.Run(func() error { return p.e.API.ProbeUnlock(target) }, "")
	case groupReach:
		p.e.Run(func() error { return p.e.API.ProbeReach(target) }, "")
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

// ---- the desktop page ----

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	p.consumeArg()
	s := p.read()
	if env.PhoneUI && e.Phone {
		p.phoneView(c, t, s)
		return
	}
	p.acted, p.acting = p.acting, ""
	groups := s.groups()
	p.nameW = nameWidth(c, groups)
	ui.Column(c).Fill().Children(func() {
		e.Kit.Header(c, i18n.T("检测"), "", func() {
			ui.Text(c, i18n.T("出口")).FontSize(12).TextColor(t.TextMuted)
			p.exitSelect(c, s.target)
			p.reportTools(c, s)
			name := i18n.T("检测设置")
			tune := ui.Button(c.Key("settings"), "").PaddingX(0).Width(28).Justify(ui.Center).Label(name).Tooltip(name).Shrink(0)
			tune.Children(func() { e.Kit.Icon(c, "settings", 14) })
			if tune.Clicked() {
				p.openSettings()
			}
			label, disabled, run := p.primary(s)
			ui.PrimaryButton(c.Key("run"), label).Disabled(disabled).Shrink(0).OnClick(run)
		})
		// Only the list scrolls (docs/design.md §4).
		ui.Column(c).Grow(1).Basis(0).MinHeight(0).Padding(0, 24, 16, 24).Gap(8).Children(func() {
			if !s.reachable() {
				e.Kit.Banner(c, "warn", s.unreachable(), nil)
			}
			ui.Column(c).Shrink(1).MinHeight(0).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Role(ui.RoleGroup).Label(i18n.T("检测结果")).Children(func() {
				ui.Scroll(c.Key("results")).Shrink(1).MinHeight(0).Children(func() {
					ui.Column(c).Children(func() {
						for i, g := range groups {
							p.drawGroup(c, t, s, g, i == 0)
						}
					})
				})
			})
			ui.Row(c).Gap(6).AlignItems(ui.Baseline).Shrink(0).Children(func() {
				ui.Text(c, s.footnote()).FontSize(11).TextColor(t.TextMuted).Shrink(1).MinWidth(0)
				if env.LinkText(c, i18n.T("检测设置"), "").FontSize(11).Shrink(0).Clicked() {
					p.openSettings()
				}
			})
		})
	})
	p.exportDialog(c, s.target)
	p.settingsDialog(c, t)
}

// exitWidth is the most the list of exits takes of the header, so that a
// long name leaves the buttons their room at the smallest window.
const exitWidth = 220

func (p *Page) exitSelect(c *ui.Context, target string) {
	opts := p.exits()
	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = targetLabel(o)
	}
	p.targetLabel = targetLabel(target)
	sel := ui.Select(c.Key("target"), &p.targetLabel, labels).Label(i18n.T("出口")).Tooltip(p.targetLabel).MaxWidth(exitWidth).Shrink(1)
	if sel.Changed() {
		for i, l := range labels {
			if l == p.targetLabel {
				p.choose(opts[i])
			}
		}
	}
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
	if s.set.NetworkLists || s.set.AppleRelay || s.set.SpamhausDROP {
		out += i18n.T("已启用的名单到期时会从发布方更新。")
	}
	return out
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own). TopicNet carries the
// 本机泄漏 results (API.LeakCheck), TopicSettings what is on; the lists and
// the history come with TopicProbe.
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicProbe, app.TopicProxies, app.TopicNet, app.TopicSettings}
}
