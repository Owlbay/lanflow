package subs

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The aggregate subscription editor (docs/aggregate.md). It replaces the
// subscription table while open: on the left the 配置生成器 (a quick mode
// with source cards and templates, an advanced mode with every section),
// on the right the 预览 of the generated profile (a visualisation or the
// YAML). aggregate_left.go, aggregate_right.go and aggregate_dialogs.go
// draw the parts; aggregate_phone.go draws the same editor on a phone.

// Source kinds, in the order of a card's kind icons.
var aggKinds = []string{model.AggSourceURL, model.AggSourceYAML, model.AggSourceLinks, model.AggSourceSub}

// aggTwoColumns is the window width from which the generator and the
// preview stand side by side; a narrower window switches between them.
const aggTwoColumns = 1000

// Editor modes and preview views.
const (
	aggModeQuick = iota
	aggModeAdvanced
)

const (
	aggViewYAML = iota
	aggViewGraph
)

// aggSrcForm is one source being edited.
type aggSrcForm struct {
	uid     int // stable widget key
	id      string
	kind    int // index into aggKinds
	name    string
	url     string
	yaml    string
	links   string
	sub     string // the ID of the subscription read from; kept when it is gone
	subAuto bool   // sub is the first choice, not one the user made
	prefix  string
	enabled bool
	height  float32 // of the card's text area, as dragged; 0 = by its lines
}

// aggEditor is the editor's state; open replaces the table with it.
type aggEditor struct {
	open    bool
	loading bool // the stored spec is being read
	session int
	id      string // "" = new

	// The subscription record.
	name     string
	auto     int
	ua       string
	viaProxy bool
	timeout  string
	use      bool // new only: switch to it after saving

	// spec holds everything but the sources, which the cards edit.
	spec    model.AggregateSpec
	sources []aggSrcForm
	nextUID int

	mode     int // aggModeQuick / aggModeAdvanced
	narrow   int // a narrow window: 0 the generator, 1 the preview
	sections map[string]bool
	cats     map[string]bool
	nodeQ    string
	listenOn bool
	listen   string

	// The manual rule form (自定义分流规则 › 方法二).
	ruleType   string
	ruleValue  string
	ruleTarget string
	ruleNoRes  bool
	ruleErr    string // why the rule of ruleErrOf was not added (ruleWrong)
	ruleErrOf  string

	dlg aggDialogs

	templates []model.AggregateTemplate // 我的模板
	// tplGone are the IDs of the templates whose deletion is done, which a
	// list read before still has. It outlives the editor.
	tplGone *sync.Map
	tplErr  string

	saving     bool
	err        string // why the form errOf was not built or saved (wrong)
	errOf      string
	previewing bool
	preview    *model.AggregatePreview
	previewOf  model.AggregateSpec // the spec the preview was built from
	previewErr string
	view       int // aggViewYAML / aggViewGraph
	groupOpen  map[string]bool
	memberQ    map[string]string // the search in an opened group's members, by group

	// opened is what the form held when it was filled (contents), to tell
	// unsaved changes; phone is what only the phone's drawing keeps.
	opened string
	phone  aggPhone
}

// openAggregate opens the editor: a new aggregate subscription when sub
// is nil, else the stored one, once its sources can be read.
func (p *Page) openAggregate(sub *model.Subscription) {
	if sub == nil {
		p.showAggregate(nil)
		return
	}
	s := *sub
	show := func() { p.showAggregate(&s) } // lost, it says what to do instead
	p.e.Reading("aggregate:"+s.ID, func(u model.Unreadable) bool { return isAmong(u.Aggregates, s.ID) }, show, show)
}

// showAggregate opens the editor; a stored spec is read in the background.
func (p *Page) showAggregate(sub *model.Subscription) {
	d := &p.agg
	gone := d.tplGone
	if gone == nil {
		gone = &sync.Map{}
	}
	*d = aggEditor{open: true, tplGone: gone, session: d.session + 1, use: !p.e.API.Status().HasSubscriptions, view: aggViewGraph,
		sections: map[string]bool{"sources": true, "nodes": true, "groups": true}, cats: map[string]bool{profile.AggCatCore: true},
		groupOpen: map[string]bool{}, memberQ: map[string]string{}, ruleType: model.AggRuleDomainSuffix}
	p.loadTemplates()
	if sub == nil {
		d.name = i18n.T("聚合订阅")
		d.auto = autoIndex(12)
		d.fillSpec(profile.SettleAggregateLang(profile.DefaultAggregateSpec(), nil))
		if d.spec.Lang == "" {
			d.spec.Lang = i18n.ZH // said, as the interface's may change from here on
		}
		// One card of each kind to fill in; the empty ones are left out.
		d.addSource(model.AggSourceURL)
		d.addSource(model.AggSourceYAML)
		d.addSource(model.AggSourceLinks)
		d.opened = d.contents()
		return
	}
	s := *sub
	d.id, d.name, d.auto, d.ua, d.viaProxy, d.timeout = s.ID, s.Name, autoIndex(s.AutoUpdateHours), s.UserAgent, s.ViaProxy, timeoutText(s.TimeoutSec)
	d.loading = true
	var spec model.AggregateSpec
	session := d.session
	p.e.Then(func() (err error) {
		spec, err = p.e.API.AggregateSpec(s.ID)
		return err
	}, func(err error) {
		if p.agg.session != session {
			return
		}
		p.agg.loading = false
		if err != nil {
			p.agg.open = false
			p.e.Failed(i18n.Tf("没能打开「%s」", s.Name), err)
			return
		}
		p.agg.fillSpec(spec)
		p.agg.opened = p.agg.contents()
		// A stored subscription opens on the advanced mode when it uses
		// more than a template gives.
		if p.agg.spec.Template == "" || len(p.agg.spec.Rules) > 0 || len(p.agg.spec.Relays) > 0 {
			p.agg.mode = aggModeAdvanced
		}
	})
}

// loadTemplates reads the user's templates in the background.
func (p *Page) loadTemplates() {
	session := p.agg.session
	var list []model.AggregateTemplate
	p.e.Then(func() (err error) {
		list, err = p.e.API.AggregateTemplates()
		return err
	}, func(err error) {
		if p.agg.session != session {
			return
		}
		p.agg.templates, p.agg.tplErr = list, ""
		if err != nil {
			p.agg.tplErr = err.Error()
		}
	})
}

// templateKey names a template whose deletion can be taken back.
func templateKey(id string) string { return "aggtpl:" + id }

// myTemplates are the user's templates without the deleted ones.
func (p *Page) myTemplates() []model.AggregateTemplate {
	d := &p.agg
	out := make([]model.AggregateTemplate, 0, len(d.templates))
	for _, t := range d.templates {
		if _, gone := d.tplGone.Load(t.ID); !gone && !p.e.Undoing(templateKey(t.ID)) {
			out = append(out, t)
		}
	}
	return out
}

// deleteTemplate deletes a template, which 撤销 brings back.
func (p *Page) deleteTemplate(t model.AggregateTemplate) {
	gone := p.agg.tplGone
	p.e.Undoable(env.Undo{
		Key:   templateKey(t.ID),
		Title: i18n.Tf("已删除「%s」", t.Name),
		Commit: func() error {
			err := p.e.API.DeleteAggregateTemplate(t.ID)
			if err == nil {
				gone.Store(t.ID, true)
			}
			return err
		},
	})
}

// leaveEditor closes the editor, asking first when there are unsaved
// changes.
func (p *Page) leaveEditor() {
	d := &p.agg
	switch {
	case d.saving:
	case d.loading || d.contents() == d.opened:
		d.open = false
	default:
		session := d.session
		p.e.ConfirmDiscard("", "", func() {
			if p.agg.session == session {
				p.agg.open = false
			}
		})
	}
}

// fillSpec loads a stored spec into the form.
func (d *aggEditor) fillSpec(spec model.AggregateSpec) {
	spec = profile.UpgradeAggregateSpec(spec).Clone()
	d.sources = nil
	for _, src := range spec.Sources {
		f := aggSrcForm{uid: d.nextUID, id: src.ID, name: src.Name, url: src.URL, yaml: src.YAML, links: src.Links, sub: src.SubID, prefix: src.Prefix, enabled: !src.Disabled}
		d.nextUID++
		for i, k := range aggKinds {
			if k == src.Kind {
				f.kind = i
			}
		}
		d.sources = append(d.sources, f)
	}
	spec.Sources = nil
	d.spec = spec
	d.listenOn = spec.ListenBase > 0
	d.listen = ""
	if spec.ListenBase > 0 {
		d.listen = strconv.Itoa(spec.ListenBase)
	}
}

func (d *aggEditor) addSource(kind string) {
	f := aggSrcForm{uid: d.nextUID, enabled: true}
	d.nextUID++
	for i, k := range aggKinds {
		if k == kind {
			f.kind = i
		}
	}
	d.sources = append(d.sources, f)
}

// moveSource moves the source at i one place up (dir -1) or down (+1).
func (d *aggEditor) moveSource(i, dir int) {
	if j := i + dir; i >= 0 && i < len(d.sources) && j >= 0 && j < len(d.sources) {
		d.sources[i], d.sources[j] = d.sources[j], d.sources[i]
	}
}

func (d *aggEditor) removeSource(i int) {
	d.sources = append(d.sources[:i:i], d.sources[i+1:]...)
}

// openSource opens the source at i in the large editor (展开编辑).
func (d *aggEditor) openSource(i int) {
	d.dlg.src, d.dlg.srcOpen = i, true
}

// subChoice is a subscription a source can read from.
type subChoice struct{ id, label string }

// subChoices are the subscriptions an aggregate can use as a source: not
// itself and not another aggregate. Names that repeat get their ID, so no
// two labels are the same.
func subChoices(subs []model.Subscription, self string) []subChoice {
	count := map[string]int{}
	for _, s := range subs {
		count[s.Name]++
	}
	used := map[string]bool{}
	var out []subChoice
	for _, s := range subs {
		if s.ID == self || s.Source == model.SourceAggregate {
			continue
		}
		label := s.Name
		if count[s.Name] > 1 {
			label = fmt.Sprintf("%s (%s)", s.Name, s.ID)
		}
		for used[label] { // a name that looks like another's label
			label = fmt.Sprintf("%s (%s)", label, s.ID)
		}
		used[label] = true
		out = append(out, subChoice{s.ID, label})
	}
	return out
}

func subLabels(choices []subChoice) []string {
	out := make([]string, len(choices))
	for i, l := range choices {
		out[i] = l.label
	}
	return out
}

// subIndex is the position among choices of the subscription the source
// reads from. A source without one gets the first; one whose subscription
// was deleted keeps its ID and gives -1.
func (f *aggSrcForm) subIndex(choices []subChoice) int {
	if f.sub == "" && len(choices) > 0 {
		f.sub, f.subAuto = choices[0].id, true
	}
	return slices.IndexFunc(choices, func(l subChoice) bool { return l.id == f.sub })
}

// fullSpec builds the spec the form describes. Source cards left empty
// are not part of it.
func (d *aggEditor) fullSpec() model.AggregateSpec {
	spec := d.spec.Clone()
	spec.Version = model.AggregateSpecVersion
	spec.Include, spec.Exclude = strings.TrimSpace(spec.Include), strings.TrimSpace(spec.Exclude)
	spec.Sources = nil
	for _, f := range d.sources {
		src := model.AggregateSource{ID: f.id, Kind: aggKinds[f.kind], Name: strings.TrimSpace(f.name), Prefix: f.prefix, Disabled: !f.enabled}
		switch src.Kind {
		case model.AggSourceURL:
			src.URL = strings.TrimSpace(f.url)
		case model.AggSourceYAML:
			src.YAML = strings.TrimSpace(f.yaml)
		case model.AggSourceLinks:
			src.Links = strings.TrimSpace(f.links)
		case model.AggSourceSub:
			src.SubID = f.sub
		}
		if src.URL == "" && src.YAML == "" && src.Links == "" && src.SubID == "" {
			continue
		}
		spec.Sources = append(spec.Sources, src)
	}
	var renames []model.RenameRule
	for _, r := range spec.Renames {
		if strings.TrimSpace(r.Pattern) != "" || r.Replace != "" {
			renames = append(renames, r)
		}
	}
	spec.Renames = renames
	spec.ListenBase = 0
	if d.listenOn {
		spec.ListenBase, _ = strconv.Atoi(strings.TrimSpace(d.listen))
	}
	return spec
}

// contents is what saving the form would store, as text to compare: the
// sources' IDs, which a preview gives them, are left out, and so is a new
// source nothing was chosen or typed in, as an empty card.
func (d *aggEditor) contents() string {
	form := *d
	form.sources = slices.Clone(d.sources)
	for i := range form.sources {
		if f := &form.sources[i]; f.subAuto && strings.TrimSpace(f.name) == "" && f.prefix == "" {
			f.sub = ""
		}
	}
	return form.filled()
}

// filled is contents with the sources nobody chose, which are saved too.
func (d *aggEditor) filled() string {
	spec := d.fullSpec()
	for i := range spec.Sources {
		spec.Sources[i].ID = ""
	}
	// The texts the record and the spec keep only when they are valid.
	listen := ""
	if d.listenOn {
		listen = d.listen
	}
	b, _ := json.Marshal([]any{d.record(), spec, d.timeout, listen})
	return string(b)
}

// fail keeps why the form as it is now was not built or saved, and wrong is
// that until the form is changed.
func (d *aggEditor) fail(why string) { d.err, d.errOf = why, d.filled() }

func (d *aggEditor) wrong() string {
	if d.err == "" || d.filled() != d.errOf {
		return ""
	}
	return d.err
}

// nameSources gives the cards without one an ID, so a preview's reports
// find their card and the spec stays the same after a preview.
func (d *aggEditor) nameSources() {
	used := map[string]bool{}
	for _, f := range d.sources {
		used[f.id] = true
	}
	for i := range d.sources {
		for d.sources[i].id == "" {
			if id := fmt.Sprintf("n%d", d.nextUID); !used[id] {
				d.sources[i].id, used[id] = id, true
			}
			d.nextUID++
		}
	}
}

// record is the subscription record the form describes (download
// options, name, auto update).
func (d *aggEditor) record() model.Subscription {
	return model.Subscription{
		ID: d.id, Name: strings.TrimSpace(d.name), Source: model.SourceAggregate,
		AutoUpdateHours: autoHours[min(d.auto, len(autoHours)-1)], UserAgent: strings.TrimSpace(d.ua),
		ViaProxy: d.viaProxy, TimeoutSec: timeoutSec(d.timeout),
	}
}

// check reports what keeps the form from being previewed or saved.
func (d *aggEditor) check(spec model.AggregateSpec) string {
	if strings.TrimSpace(d.name) == "" {
		return i18n.T("请填写名称。")
	}
	if !validTimeout(d.timeout) {
		return i18n.Tf("下载超时须为 1–%d 之间的秒数，或留空。", maxTimeoutSec)
	}
	if d.listenOn && spec.ListenBase == 0 {
		return i18n.Tf("监听端口须为 1024–%d 之间的数字", profile.AggMaxListen)
	}
	if len(spec.Sources) == 0 {
		return i18n.T("请至少填写一个来源：订阅链接、YAML 配置、节点链接或已有订阅。")
	}
	if err := profile.ValidateAggregateSpec(spec, i18n.Tf); err != nil {
		return err.Error()
	}
	return ""
}

// ---- groups ----

// groupIndex is the position of group id in the spec, -1 if absent.
func (d *aggEditor) groupIndex(id string) int {
	for i, g := range d.spec.Groups {
		if g.ID == id {
			return i
		}
	}
	return -1
}

// setModule turns a catalog module on (at its catalog position among the
// groups present) or off.
func (d *aggEditor) setModule(id string, on bool) {
	i := d.groupIndex(id)
	if !on {
		if i >= 0 {
			d.spec.Groups = append(d.spec.Groups[:i:i], d.spec.Groups[i+1:]...)
			d.dropTargets(id)
		}
		d.spec.Template = ""
		return
	}
	if i >= 0 {
		return
	}
	rank := map[string]int{}
	for k, m := range profile.AggregateModules {
		rank[m.ID] = k
	}
	at := len(d.spec.Groups)
	for k, g := range d.spec.Groups {
		if r, ok := rank[g.ID]; ok && !g.Custom && r > rank[id] {
			at = k
			break
		}
	}
	gs := append([]model.AggregateGroup(nil), d.spec.Groups[:at]...)
	gs = append(gs, model.AggregateGroup{ID: id})
	d.spec.Groups = append(gs, d.spec.Groups[at:]...)
	d.spec.Template = ""
}

// canEditGroup reports whether the members of a previewed group can be
// changed: it is still a group of the spec, or one every profile has.
func (d *aggEditor) canEditGroup(id string) bool {
	if id == "" {
		return false // a relay group
	}
	return d.groupIndex(id) >= 0 || id == profile.AggModSelect || id == profile.AggModFinal
}

// editMembers changes the spec's group of the preview's group gv, and
// shows the change in the preview without building it again.
func (d *aggEditor) editMembers(gv *model.AggregateGroupView, edit func(g *model.AggregateGroup)) {
	if !d.canEditGroup(gv.ID) {
		return
	}
	d.setModule(gv.ID, true) // a required group the spec leaves out
	d.spec.Groups = append([]model.AggregateGroup(nil), d.spec.Groups...)
	g := &d.spec.Groups[d.groupIndex(gv.ID)]
	edit(g)
	d.spec.Template = ""
	gv.Default, gv.Members = "", 0
	for i := range gv.List {
		m := &gv.List[i]
		m.Off = indexOf(g.Excluded, m.Ref) >= 0
		if m.Off {
			continue
		}
		gv.Members++
		if gv.Default == "" || m.Ref == g.Default {
			gv.Default = m.Name
		}
	}
}

// setDefaultMember makes a member the one the group starts with.
func (d *aggEditor) setDefaultMember(gv *model.AggregateGroupView, ref string) {
	d.editMembers(gv, func(g *model.AggregateGroup) {
		g.Default = ref
		if ref == gv.List[0].Ref {
			g.Default = ""
		}
		g.Excluded = withoutItem(g.Excluded, ref)
	})
}

// toggleMember leaves a member out of the group, or puts it back. The
// last one stays.
func (d *aggEditor) toggleMember(gv *model.AggregateGroupView, ref string) {
	d.editMembers(gv, func(g *model.AggregateGroup) {
		if indexOf(g.Excluded, ref) >= 0 {
			g.Excluded = withoutItem(g.Excluded, ref)
			return
		}
		if gv.Members <= 1 {
			return
		}
		g.Excluded = append(append([]string(nil), g.Excluded...), ref)
		if g.Default == ref {
			g.Default = ""
		}
	})
}

// resetMembers undoes the changes to the group's members (恢复成员).
func (d *aggEditor) resetMembers(gv *model.AggregateGroupView) {
	d.editMembers(gv, func(g *model.AggregateGroup) { g.Default, g.Excluded = "", nil })
}

// withoutItem is list without s, nil when nothing is left.
func withoutItem(list []string, s string) []string {
	var out []string
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

// dropTargets moves the custom rules that targeted a removed group to
// 节点选择.
func (d *aggEditor) dropTargets(id string) {
	for i := range d.spec.Rules {
		if d.spec.Rules[i].Target == id {
			d.spec.Rules[i].Target = profile.AggModSelect
		}
	}
}

// removeGroup removes the custom group at i.
func (d *aggEditor) removeGroup(i int) {
	id := d.spec.Groups[i].ID
	d.spec.Groups = append(d.spec.Groups[:i:i], d.spec.Groups[i+1:]...)
	d.dropTargets(id)
	d.spec.Template = ""
}

func (d *aggEditor) removeRelay(i int) {
	d.spec.Relays = append(d.spec.Relays[:i:i], d.spec.Relays[i+1:]...)
}

// relayMenu fills the menu of 添加中转组.
func (d *aggEditor) relayMenu(m *ui.Menu) {
	for _, preset := range profile.AggRelayPresets(d.spec.Lang) {
		if env.Item(m, preset.Name).Chosen() {
			d.spec.Relays = append(d.spec.Relays, preset)
		}
	}
	m.Separator()
	if env.Item(m, i18n.T("自定义名称")).Chosen() {
		d.spec.Relays = append(d.spec.Relays, model.AggregateRelay{Name: profile.AggRelayName(d.spec.Lang)})
	}
}

// applyTemplate replaces the groups with a built-in template's.
func (d *aggEditor) applyTemplate(id string) {
	tp := profile.AggTemplate(id)
	if tp == nil {
		return
	}
	var custom []model.AggregateGroup
	for _, g := range d.spec.Groups {
		if g.Custom {
			custom = append(custom, g)
		}
	}
	groups := tp.Groups()
	// Keep the renames and type changes of groups that stay.
	for i := range groups {
		if k := d.groupIndex(groups[i].ID); k >= 0 {
			groups[i] = d.spec.Groups[k]
		}
	}
	d.spec.Groups = append(groups, custom...)
	keep := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, g := range d.spec.Groups {
		keep[g.ID] = true
	}
	for i := range d.spec.Rules {
		if !keep[d.spec.Rules[i].Target] {
			d.spec.Rules[i].Target = profile.AggModSelect
		}
	}
	d.spec.Template = id
}

// applyMyTemplate replaces everything but the sources and the language
// with a template of the user's own.
func (d *aggEditor) applyMyTemplate(t model.AggregateTemplate) {
	spec := profile.UpgradeAggregateSpec(t.Spec).Clone()
	spec.Sources = nil
	spec.Lang, spec.Hidden, spec.NodeOrder = d.spec.Lang, d.spec.Hidden, d.spec.NodeOrder
	spec.Template = "my:" + t.ID
	d.spec = spec
	d.listenOn = spec.ListenBase > 0
	if spec.ListenBase > 0 {
		d.listen = strconv.Itoa(spec.ListenBase)
	}
}

// groupLabel is how the editor names group g among the modules, in the
// interface's language; in the profile it is profile.AggGroupName.
func groupLabel(g model.AggregateGroup) string {
	if g.Name != "" {
		return g.Name
	}
	if m := profile.AggModule(g.ID); m != nil {
		return m.Emoji + " " + i18n.T(m.Label)
	}
	return g.ID
}

// moduleMeta is the line under a module's name: what it covers, its group's
// type and the number of rule sets. A description that is empty, or that says
// no more than the name shown (Netflix in English), is left out.
func moduleMeta(m profile.AggregateModule, g model.AggregateGroup) string {
	var parts []string
	name := g.Name
	if name == "" {
		name = i18n.T(m.Label)
	}
	if m.Desc != "" && i18n.T(m.Desc) != name {
		parts = append(parts, i18n.T(m.Desc))
	}
	parts = append(parts, typeLabel(profile.AggGroupType(g)))
	if n := len(profile.AggGroupRules(g)); n > 0 {
		parts = append(parts, i18n.Tf("%d 规则集", n))
	}
	return strings.Join(parts, " · ")
}

// targetChoices are the targets a custom rule can have: the spec's groups,
// by the names the profile has, DIRECT and REJECT, as labels and IDs.
func (d *aggEditor) targetChoices() (labels, ids []string) {
	for _, g := range d.spec.Groups {
		labels, ids = append(labels, profile.AggGroupName(g, d.spec.Lang)), append(ids, g.ID)
	}
	return append(labels, "DIRECT", "REJECT"), append(ids, "DIRECT", "REJECT")
}

// typeLabel names a group type.
func typeLabel(typ string) string {
	switch typ {
	case model.AggTypeURLTest:
		return i18n.T("自动测速")
	case model.AggTypeFallback:
		return i18n.T("故障转移")
	case model.AggTypeLoadBalance:
		return i18n.T("负载均衡")
	case model.AggTypeRejectFirst:
		return i18n.T("拦截")
	case model.AggTypeDirectFirst:
		return i18n.T("直连")
	}
	return i18n.T("手动选择")
}

// ---- nodes ----

// moveNode moves the node name one place up (dir -1) or down (+1) in the
// preview's order and records the whole order.
func (d *aggEditor) moveNode(name string, dir int) {
	if d.preview == nil {
		return
	}
	var names []string
	for _, n := range d.preview.Nodes {
		names = append(names, n.Name)
	}
	i := indexOf(names, name)
	j := i + dir
	if i < 0 || j < 0 || j >= len(names) {
		return
	}
	names[i], names[j] = names[j], names[i]
	d.spec.NodeOrder = names
	nodes := d.preview.Nodes
	nodes[i], nodes[j] = nodes[j], nodes[i]
}

// toggleHidden hides or shows node name.
func (d *aggEditor) toggleHidden(name string) {
	if i := indexOf(d.spec.Hidden, name); i >= 0 {
		d.spec.Hidden = append(d.spec.Hidden[:i:i], d.spec.Hidden[i+1:]...)
	} else {
		d.spec.Hidden = append(d.spec.Hidden, name)
	}
	if d.preview != nil {
		for i := range d.preview.Nodes {
			if d.preview.Nodes[i].Name == name {
				d.preview.Nodes[i].Hidden = !d.preview.Nodes[i].Hidden
			}
		}
	}
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

// ---- rules ----

// ruleViews are the rules in their final order, for 规则管理.
func (d *aggEditor) ruleViews() []model.AggregateRuleView {
	return profile.AggregateRuleViews(d.spec, i18n.Tf)
}

// moveRule moves the rule at i one place (dir -1 up, +1 down); MATCH stays last.
func (d *aggEditor) moveRule(views []model.AggregateRuleView, i, dir int) {
	j := i + dir
	last := len(views) - 1 // MATCH
	if i < 0 || i >= last || j < 0 || j >= last {
		return
	}
	keys := make([]string, 0, last)
	for _, v := range views[:last] {
		keys = append(keys, v.Key)
	}
	keys[i], keys[j] = keys[j], keys[i]
	d.spec.RuleOrder = keys
}

// addRule adds a custom rule; it reports what is wrong instead when the
// rule cannot be added.
func (d *aggEditor) addRule(r model.AggregateRule) string {
	r.Value = strings.TrimSpace(r.Value)
	if r.Value == "" {
		return i18n.T("没有填写规则值")
	}
	if len(d.spec.Rules) >= profile.AggMaxRules {
		return i18n.Tf("自定义规则不能超过 %d 条", profile.AggMaxRules)
	}
	key := profile.AggregateRuleKey(r.Type, r.Value)
	for _, x := range d.spec.Rules {
		if profile.AggregateRuleKey(x.Type, x.Value) == key {
			return i18n.T("这条规则已经添加过了")
		}
	}
	probe := d.spec.Clone()
	probe.Version = model.AggregateSpecVersion
	probe.Sources = []model.AggregateSource{{ID: "x", Kind: model.AggSourceLinks, Links: "ss://x"}}
	probe.Rules = append(probe.Rules, r)
	if err := profile.ValidateAggregateSpec(probe, i18n.Tf); err != nil {
		return err.Error()
	}
	d.spec.Rules = append(d.spec.Rules, r)
	return ""
}

func (d *aggEditor) removeRule(i int) {
	d.spec.Rules = append(d.spec.Rules[:i:i], d.spec.Rules[i+1:]...)
}

// addManualRule adds the rule of the form 方法二, labels and ids being
// targetChoices'.
func (p *Page) addManualRule(labels, ids []string) {
	d := &p.agg
	r := model.AggregateRule{Type: d.ruleType, Value: d.ruleValue, Target: ids[indexOf(labels, d.ruleTarget)], NoResolve: d.ruleNoRes}
	d.ruleErr, d.ruleErrOf = d.addRule(r), d.ruleForm()
	if d.ruleErr == "" {
		d.ruleValue = ""
	}
}

// ruleForm is what the form 方法二 has of a rule, and ruleWrong what is wrong with
// that, until it is changed.
func (d *aggEditor) ruleForm() string { return d.ruleType + "," + d.ruleValue }

func (d *aggEditor) ruleWrong() string {
	if d.ruleForm() != d.ruleErrOf {
		return ""
	}
	return d.ruleErr
}

// ---- preview and save ----

// previewStale reports whether the form changed since the preview.
func (d *aggEditor) previewStale() bool {
	return d.preview != nil && !reflect.DeepEqual(d.previewOf, d.fullSpec())
}

// sourceReport is the preview's report on the source with id, nil if none.
func (d *aggEditor) sourceReport(id string) *model.AggregateSourceReport {
	if d.preview == nil || id == "" {
		return nil
	}
	for i := range d.preview.Sources {
		if d.preview.Sources[i].ID == id {
			return &d.preview.Sources[i]
		}
	}
	return nil
}

// aggSourceDesc names a source: a link's host, the subscription it reads,
// or its kind.
func aggSourceDesc(src model.AggregateSource, subs []model.Subscription) string {
	switch src.Kind {
	case model.AggSourceURL:
		if u, err := url.Parse(src.URL); err == nil && u.Host != "" {
			return u.Hostname()
		}
		return i18n.T("订阅链接")
	case model.AggSourceSub:
		for _, s := range subs {
			if s.ID == src.SubID {
				return s.Name
			}
		}
		return i18n.T("已有订阅")
	case model.AggSourceYAML:
		return i18n.T("YAML 配置")
	}
	return i18n.T("节点链接")
}

// previewAggregate builds the profile in the background.
func (p *Page) previewAggregate() {
	d := &p.agg
	d.nameSources()
	spec := d.fullSpec()
	if msg := d.check(spec); msg != "" {
		d.fail(msg)
		return
	}
	d.err, d.previewing = "", true
	d.narrow = 1
	rec, session := d.record(), d.session
	var pv model.AggregatePreview
	p.e.Then(func() (err error) {
		pv, err = p.e.API.PreviewAggregate(rec, spec)
		return err
	}, func(err error) {
		if p.agg.session != session {
			return
		}
		p.agg.previewing = false
		p.agg.previewOf = spec
		p.agg.preview = &pv
		p.agg.previewErr = ""
		if err != nil {
			p.agg.previewErr = err.Error()
			if len(pv.Sources) == 0 {
				p.agg.preview = nil
			}
		}
	})
}

// saveAggregate builds, checks and stores the subscription; the editor
// closes when it worked. The list then shows that, and the editor why it did
// not: a notification only tells what is out of sight.
func (p *Page) saveAggregate() {
	d := &p.agg
	spec := d.fullSpec()
	if msg := d.check(spec); msg != "" {
		d.fail(msg)
		return
	}
	p.e.FlushUndo()
	d.err = ""
	rec, use, session := d.record(), d.use && d.id == "", d.session
	failed := i18n.Tf("「%s」没有保存", rec.Name)
	if rec.ID != "" { // it may be stored, and the core refuse it
		failed = i18n.Tf("「%s」的修改没有生效", rec.Name)
	}
	var saved model.Subscription
	var startErr error
	p.e.WithKey(env.KeyWork{Name: "save-aggregate:" + strconv.Itoa(session), Do: func() (err error) {
		before := p.e.API.Status()
		if saved, err = p.e.API.SaveAggregate(rec, spec, use); err == nil {
			startErr = coreNotStarted(p.e.API, before, saved.ID)
		}
		return err
	}, Busy: func(on bool) {
		if p.agg.session == session {
			p.agg.saving = on
		}
	}, Done: func(err error) {
		d := &p.agg
		same := d.session == session // else another is being edited by now
		if same {
			if err != nil {
				d.fail(err.Error())
			} else {
				d.open = false
			}
		}
		switch {
		case err != nil:
			if !same || !p.shown || d.dlg.open() || d.phone.picking { // the editor's own is not in sight
				p.e.Failed(failed, err)
			}
		case startErr != nil:
			p.e.Note(importedNotStarted(saved.Name, startErr))
		case !p.shown:
			p.e.Toast(i18n.Tf("已保存「%s」", saved.Name), false)
		}
	}})
}

// aggregateView draws the editor in place of the table.
func (p *Page) aggregateView(c *ui.Context) {
	if env.PhoneUI && p.e.Phone {
		p.phoneAggregateView(c)
		return
	}
	k := p.e.Kit
	d := &p.agg
	subs := p.e.API.Subscriptions()
	title := i18n.T("新建聚合订阅")
	if d.id != "" {
		title = i18n.T("编辑聚合订阅")
	}
	w, _ := c.Size()
	two := w <= 0 || w >= aggTwoColumns
	k.Header(c, title, d.name, func() {
		tools := env.Tools{Buttons: []env.Btn{{Label: i18n.T("取消"), Disabled: d.saving, OnClick: p.leaveEditor}}}
		if !two {
			tools.Left = func() {
				env.Segment(c.Key("agg-narrow"), []string{i18n.T("配置"), i18n.T("预览")}, d.narrow, func(i int) {
					d.narrow = i
					c.Invalidate()
				}).Label(i18n.T("显示"))
			}
		}
		env.HeaderTools(c, tools)
	})
	if d.loading {
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			env.Spinner(c, env.Sizes(c).Icon, i18n.T("正在读取…"))
		})
		return
	}
	pad := env.Sizes(c).PagePad
	ui.Row(c.Key(d.session)).Grow(1).Shrink(1).Basis(0).Padding(0, pad, 16, pad).Gap(16).AlignItems(ui.Stretch).Children(func() {
		if two || d.narrow == 0 {
			p.aggLeft(c, subs)
		}
		if two || d.narrow == 1 {
			p.aggRight(c, subs, two)
		}
	})
	p.aggDialogs(c, subs)
}

// aggPanel draws one of the two rounded columns: a header row, a
// scrolling body and a footer of buttons.
func aggPanel(c *ui.Context, key string, grow float32, header, body, footer func()) {
	k := env.Tokens(c)
	env.Card(c.Key(key)).Grow(grow).Basis(0).Shrink(1).MinWidth(0).Clip().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(12).MinHeight(52).Shrink(0).Children(header)
		ui.Scroll(c.Key(key + "-scroll")).Grow(1).Shrink(1).Basis(0).Children(func() {
			ui.Column(c).Gap(8).Padding(0, 12, 12, 12).Children(body)
		})
		if footer != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Wrap().Padding(10, 12).MinHeight(52).Shrink(0).
				BorderWidth(1, 0, 0, 0).BorderColor(k.Hair).Children(footer)
		}
	})
}
