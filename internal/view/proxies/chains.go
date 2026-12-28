package proxies

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// 链式代理 (docs/chain-proxy.md §3.4): one dialog with the list of chains
// and the editor of one chain. The chains themselves live in the service
// (API.ProxyChains); a chain that is in force shows on the page as a
// select group named after it whose only member is a generated node
// (profile.ChainClonePrefix), drawn here as the path of its hops.

// chainsDialog is the dialog's state.
type chainsDialog struct {
	open    bool
	session int // a new key per opening: fields start afresh
	editing bool
	direct  bool // the editor was not opened from the list
	draft   chainDraft
	bad     fieldError
	err     string
	shown   string     // the list's error drawn last (env.DialogError)
	orig    chainDraft // draft as the editor opened
	saving  bool
	codes   map[string]string // the countries that the names of the nodes to choose from say
}

// chainDraft is the chain being edited.
type chainDraft struct {
	id      string // "" = new
	name    string
	enabled bool
	hops    []string // entry, middle…, exit; "" = not chosen yet
}

// chain is what d says, to be stored.
func (d chainDraft) chain() model.ProxyChain {
	return model.ProxyChain{ID: d.id, Name: strings.TrimSpace(d.name), Hops: slices.Clone(d.hops), Enabled: d.enabled}
}

// openChains opens the dialog on the chain list.
func (p *Page) openChains() {
	d := &p.chains
	d.open, d.editing, d.err, d.bad, d.saving = true, false, "", fieldError{}, false
	d.codes = nil
	d.session++
}

// edit opens the editor, on the draft its caller sets.
func (d *chainsDialog) edit() {
	if d.direct = !d.open; d.direct {
		d.codes = nil
	}
	d.open, d.editing, d.err, d.bad, d.saving = true, true, "", fieldError{}, false
	d.session++
}

// newChain opens the editor on a new chain with the given entry and
// exit ("" = to choose).
func (p *Page) newChain(entry, exit string) {
	d := &p.chains
	d.edit()
	d.draft = chainDraft{enabled: true, hops: []string{entry, exit}}
	d.orig = d.draft.clone()
}

// editChain opens the editor on ch.
func (p *Page) editChain(ch model.ProxyChain) {
	// a chain on its way out stays out: saving it would bring it back
	if p.e.Undoing(chainUndoKey(ch.ID)) {
		return
	}
	d := &p.chains
	d.edit()
	d.draft = chainDraft{id: ch.ID, name: ch.Name, enabled: ch.Enabled, hops: append([]string(nil), ch.Hops...)}
	d.orig = d.draft.clone()
}

func (dr chainDraft) clone() chainDraft {
	dr.hops = slices.Clone(dr.hops)
	return dr
}

func (dr chainDraft) equal(o chainDraft) bool {
	return dr.id == o.id && dr.name == o.name && dr.enabled == o.enabled && slices.Equal(dr.hops, o.hops)
}

// chainUndoKey names a chain whose deletion can be taken back.
func chainUndoKey(id string) string { return "chain:" + id }

// chainCandidates lists what a hop may be: nodes are the configuration's
// own nodes (not those of a proxy provider, which dialer-proxy cannot
// name), entries are those and the proxy groups that cannot lead back
// into a chain. Both in the configuration's order.
func chainCandidates(px model.ProxySnapshot, chains []model.ProxyChain) (entries, nodes []string) {
	groups := map[string]model.ProxyGroup{}
	for _, g := range px.Groups {
		groups[g.Name] = g
	}
	chainNames := map[string]bool{profile.ChainGroupName: true, profile.ChainGroupAltName: true}
	for _, ch := range chains {
		chainNames[ch.Name] = true
	}
	// the configuration's order: GLOBAL lists DIRECT, REJECT, the nodes,
	// then the groups; the rest sorted
	var order []string
	seen := map[string]bool{}
	if g, ok := groups["GLOBAL"]; ok {
		for _, n := range g.All {
			if !seen[n] {
				seen[n] = true
				order = append(order, n)
			}
		}
	}
	var rest []string
	for n := range px.Proxies {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	order = append(order, rest...)

	// the group the chain container goes into (as composition picks it),
	// and every group that may reach it or a chain: not an entry
	first := ""
	for _, g := range px.Groups {
		if g.Type == model.GroupSelect && !g.Hidden && g.Name != "GLOBAL" && !chainNames[g.Name] {
			first = g.Name
			break
		}
	}
	loops := map[string]bool{}
	var reaches func(name string, seen map[string]bool) bool
	reaches = func(name string, seen map[string]bool) bool {
		if chainNames[name] || name == first {
			return true
		}
		g, ok := groups[name]
		if !ok || seen[name] {
			return false
		}
		seen[name] = true
		for _, m := range g.All {
			if reaches(m, seen) {
				return true
			}
		}
		return false
	}
	for name := range groups {
		if reaches(name, map[string]bool{}) {
			loops[name] = true
		}
	}

	for _, n := range order {
		switch n {
		case "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL":
			continue
		}
		if profile.IsReservedName(n) || chainNames[n] {
			continue
		}
		if g, isGroup := groups[n]; isGroup {
			if !g.Hidden && !loops[n] {
				entries = append(entries, n)
			}
			continue
		}
		if pr, ok := px.Proxies[n]; ok && pr.Provider == "" {
			entries = append(entries, n)
			nodes = append(nodes, n)
		}
	}
	return entries, nodes
}

// udpTransport reports whether a node of Mihomo type typ carries its own
// traffic over UDP, so the hop before it must pass UDP.
func udpTransport(typ string) bool {
	switch strings.ToLower(typ) {
	case "hysteria", "hysteria2", "tuic", "wireguard":
		return true
	}
	return false
}

// chainHints are the notes on a draft's hops: UDP the previous hop must
// carry, a WireGuard node shared with its original.
func chainHints(hops []string, px model.ProxySnapshot, groups map[string]bool) []string {
	var out []string
	for i := 1; i < len(hops); i++ {
		h, prev := hops[i], hops[i-1]
		if h == "" || prev == "" {
			continue
		}
		typ := px.Proxies[h].Type
		if udpTransport(typ) {
			switch {
			case groups[prev]:
				out = append(out, i18n.Tf("「%s」经 UDP 传输，链路是否可用取决于「%s」当前选择的节点是否支持 UDP。", h, prev))
			case !px.Proxies[prev].UDP:
				out = append(out, i18n.Tf("「%s」经 UDP 传输，但前一跳「%s」不支持 UDP，链路将无法连通。", h, prev))
			}
		}
		if strings.EqualFold(typ, "wireguard") {
			out = append(out, i18n.Tf("「%s」是 WireGuard 节点：链路与原节点共用私钥，同时使用会互相顶掉会话。", h))
		}
	}
	return out
}

// chainsDialogView draws the dialog when it is open: the list of the chains,
// or, as its next layer, the chain that is edited.
func (p *Page) chainsDialogView(c *ui.Context, px model.ProxySnapshot) {
	d := &p.chains
	if !d.open {
		return
	}
	chains := p.e.API.ProxyChains()
	o := env.DialogOptions{Title: i18n.T("链式代理|对话框")}
	body := func() { p.chainRows(c, d, chains, px) }
	if d.editing {
		o = p.chainEditorOptions(d)
		body = func() { p.chainEditor(c, d, chains, px) }
	}
	env.Dialog(c.Key("chains"), &d.open, o, body, nil)
}

// chainBroken reports whether an enabled chain is not in force in the
// running configuration.
func chainBroken(ch model.ProxyChain, px model.ProxySnapshot) bool {
	for _, g := range px.Groups {
		if g.Name == ch.Name && len(g.All) == 1 && profile.IsChainClone(g.All[0]) {
			return false
		}
	}
	return ch.Enabled
}

// chainRows is the list: a row for each chain, and the one that adds another.
func (p *Page) chainRows(c *ui.Context, d *chainsDialog, chains []model.ProxyChain, px model.ProxySnapshot) {
	env.DialogFields(c, 12, func() {
		about := env.RowGroupOptions{Note: i18n.Tf("流量依次经过多个节点。每条链路是「%s」组里的一个同名代理组，也可作为规则的目标。", profile.ChainGroupName)}
		env.RowGroup(c.Key(fmt.Sprint("chains", d.session)), func() {
			for _, ch := range chains {
				if !p.e.Undoing(chainUndoKey(ch.ID)) {
					p.chainRow(c, ch, px)
				}
			}
			env.RowAction(c, env.Btn{Icon: "plus", Label: i18n.T("新建链路"), Disabled: d.saving, OnClick: func() { p.newChain("", "") }})
		}, about)
		env.DialogError(c, d.err, &d.shown)
	})
}

// testChain measures the chain name. What it measured shows in its row.
func (p *Page) testChain(name string) {
	p.e.Try(testFailed(name), func() error { return p.e.API.TestGroupDelay(name) }, nil)
}

// chainRow is one chain of the list, which a press on it opens to be edited.
func (p *Page) chainRow(c *ui.Context, ch model.ProxyChain, px model.ProxySnapshot) {
	k, d := env.Tokens(c), &p.chains
	menu := func(m *ui.Menu) {
		if env.Item(m, i18n.T("测试延迟")).Disabled(!slices.ContainsFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == ch.Name })).Chosen() {
			name := ch.Name
			p.testChain(name)
		}
		if env.DeleteItem(m, i18n.T("删除")).Disabled(d.saving).Chosen() {
			p.deleteChain(ch)
		}
	}
	row := env.RowOf(c, "chain:"+ch.ID)
	env.ContextMenu(c, row, menu)
	row.Children(func() {
		path := strings.Join(ch.Hops, " → ")
		// It lies under all of the row: the switch and the menu are beside it, not in it.
		edit := ui.ButtonBase(c.Key("edit")).Absolute().Top(0).Right(0).Bottom(0).Left(0).ZIndex(-1).
			Label(ch.Name).Description(path).Cursor(ui.CursorPointer).Disabled(d.saving)
		pressedRow(c, row, edit)
		if edit.Clicked() {
			p.editChain(ch)
			c.Invalidate()
		}
		ui.Column(c.Key("chain")).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).PassThrough().Children(func() {
			var cut []string // what is not there in full
			ui.Row(c).Gap(6).AlignItems(ui.Center).PassThrough().Children(func() {
				if env.NodeName(c, env.Text(c, env.TextBody, ch.Name)).Shrink(1).MinWidth(0).IgnoreInput(true).Truncated() {
					cut = append(cut, ch.Name)
				}
				if chainBroken(ch, px) {
					env.Tag(c, i18n.T("未生效"), "accent").Tooltip(i18n.T("当前配置里缺少某一跳，或链路无效；打开编辑查看原因。"))
				}
			})
			if env.NodeName(c, env.Text(c, env.TextCaption, path)).TextColor(k.Muted).IgnoreInput(true).Truncated() {
				cut = append(cut, path)
			}
			if len(cut) > 0 {
				edit.Tooltip(env.Shown(strings.Join(cut, "\n")))
			}
		})
		env.Switch(c.Key("on"), env.SwitchRow, env.SwitchOf(ch.Enabled), i18n.Tf("启用 %s", ch.Name), func() {
			id, on := ch.ID, !ch.Enabled
			p.applyChains(func(next []model.ProxyChain) []model.ProxyChain {
				for i := range next {
					if next[i].ID == id {
						next[i].Enabled = on
					}
				}
				return next
			}, false)
		}).Disabled(d.saving).Shrink(0)
		moreButton(c, ch.Name, menu).Margin(0, -moreOut, 0, 0)
	})
}

// moreOut is how far the ⋯ of a row reaches into the room at the row's end.
const moreOut = 8

// moreButton is the ⋯ at the end of the row called name.
func moreButton(c *ui.Context, name string, menu func(m *ui.Menu)) ui.Element {
	b := env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", name)})
	return env.Menu(c, b, menu, env.MenuOptions{End: true}).Shrink(0)
}

// deleteChain deletes a chain once its notification is gone.
func (p *Page) deleteChain(ch model.ProxyChain) {
	id := ch.ID
	p.e.Undoable(env.Undo{
		Key:   chainUndoKey(id),
		Title: i18n.Tf("已删除「%s」", ch.Name),
		Commit: func() error {
			next := slices.DeleteFunc(model.CloneProxyChains(p.e.API.ProxyChains()), func(x model.ProxyChain) bool { return x.ID == id })
			_, err := p.e.API.SetProxyChains(next)
			return err
		},
	})
}

// applyChains changes the stored list off the UI thread, after the
// deletions that wait; back leaves the editor (for the list) when it
// succeeds.
func (p *Page) applyChains(change func([]model.ProxyChain) []model.ProxyChain, back bool) {
	d := &p.chains
	d.err = ""
	p.e.FlushUndo()
	p.e.WithKey(env.KeyWork{Name: "chains", Do: func() error {
		_, err := p.e.API.SetProxyChains(change(model.CloneProxyChains(p.e.API.ProxyChains())))
		return err
	}, Busy: func(on bool) { d.saving = on }, Done: func(err error) {
		if err != nil {
			d.err = err.Error()
			if !d.open {
				p.e.Failed(i18n.T("链路没有保存"), err)
			}
			return
		}
		if back {
			d.editing = false
		}
	}})
}

// chainEditorOptions are the dialog's while d.draft is edited. The arrow leads
// to the list, and asks before it loses anything; 取消 goes back to where the
// editor was opened from.
func (p *Page) chainEditorOptions(d *chainsDialog) env.DialogOptions {
	o := env.DialogOptions{
		Title:     i18n.T("新建链路"),
		OK:        &env.Btn{Label: i18n.T("保存"), Busy: d.saving, Disabled: d.draft.name == "", OnClick: p.saveChain},
		Enter:     true,
		Err:       d.err,
		Unsaved:   !d.draft.equal(d.orig),
		Layer:     1,
		Back:      func() { d.editing, d.err, d.bad = false, "", fieldError{} },
		BackLoses: true,
	}
	if d.draft.id != "" {
		o.Title = i18n.T("编辑链路")
	}
	if d.direct {
		o.OnCancel = func() { d.open = false }
	}
	return o
}

// hopKey names the row of hop i in fieldError.
func hopKey(i int) string { return fmt.Sprint("hop", i) }

// mendHops takes away what is said to be wrong with a hop once a change to
// another row has mended it, as of two that were the same.
func (d *chainsDialog) mendHops() {
	if d.bad.field == "name" {
		return
	}
	if i, msg := chainDraftError(d.draft.chain()); d.bad != (fieldError{field: hopKey(i), msg: msg}) {
		d.bad = fieldError{}
	}
}

// chainEditor draws the editor of d.draft.
func (p *Page) chainEditor(c *ui.Context, d *chainsDialog, chains []model.ProxyChain, px model.ProxySnapshot) {
	dr := &d.draft
	entries, nodes := chainCandidates(px, chains)
	groups := groupNames(px)
	entryItems, nodeItems := d.hopItems(entries, px, groups), d.hopItems(nodes, px, groups)
	ui.Column(c.Key(fmt.Sprint("chain-edit", d.session))).Gap(12).Children(func() {
		env.RowGroup(c.Key("name"), func() {
			if env.RowInput(c, &dr.name, env.RowInputOptions{Label: i18n.T("名称"), Err: d.bad.of("name")}).Changed() {
				d.err = ""
				d.mendHops()
				c.Invalidate() // it is drawn already
			}
		})
		var about env.RowGroupOptions
		if len(p.e.API.ProxyProviders()) > 0 {
			about.Note = i18n.T("代理集合里的节点不能直接选；先放进一个代理组，再把该组选为入口。")
		}
		env.RowGroup(c.Key("hops"), func() {
			last := len(dr.hops) - 1
			var change func() // of the hops, once all their rows are built
			for i := range dr.hops {
				label, items := i18n.Tf("中间 %d", i), nodeItems
				switch i {
				case 0:
					label, items = i18n.T("入口"), entryItems
				case last:
					label = i18n.T("落地")
				}
				if done := p.hopRow(c, d, i, label, items); done != nil {
					change = done
				}
			}
			if change != nil {
				change()
				d.err, d.bad = "", fieldError{}
				c.Invalidate()
			}
			if last+1 < model.ProxyChainMaxHops {
				env.RowAction(c, env.Btn{Icon: "plus", Label: i18n.T("添加一跳"), OnClick: func() {
					// before the exit: the new hop is a middle one
					dr.hops = slices.Insert(dr.hops, len(dr.hops)-1, "")
					d.err, d.bad = "", fieldError{}
				}})
			}
		}, about)
		k := env.Tokens(c)
		if hints := chainHints(dr.hops, px, groups); len(hints) > 0 {
			ui.Column(c.Key("hints")).Gap(6).PaddingX(16).Children(func() {
				for _, h := range hints {
					ui.Row(c).Gap(6).AlignItems(ui.Start).TextColor(k.WarnText).Children(func() {
						ui.Icon(c, env.Icon("warn")).Size(env.Sizes(c).IconInline, env.Sizes(c).IconInline).Shrink(0)
						env.Text(c, env.TextCaption, h).Shrink(1)
					})
				}
			})
		}
		env.RowGroup(c.Key("use"), func() {
			env.RowSwitch(c, i18n.T("启用这条链路"), "", &dr.enabled)
			p.chainTest(c, d, chains, px)
		})
	})
}

// hopItems are the choices called names for a hop.
func (d *chainsDialog) hopItems(names []string, px model.ProxySnapshot, groups map[string]bool) []env.PickItem {
	items := make([]env.PickItem, len(names))
	for i, n := range names {
		it := env.PickItem{Label: n, Code: "–"}
		if groups[n] {
			it.Note = i18n.T("代理组|类型")
		} else {
			code := px.Proxies[n].ExitCountry
			if code == "" { // what its name says stays, a measured one may come
				known := false
				if code, known = d.codes[n]; !known {
					code = nodeCountry(n, px)
					if d.codes == nil {
						d.codes = map[string]string{}
					}
					d.codes[n] = code
				}
			}
			if code != "" {
				it.Code = code
			}
			if pr := px.Proxies[n]; pr.Delay != 0 || pr.Testing {
				it.Note, it.Tone = env.FmtDelay(pr.Delay, pr.Testing), env.DelayKind(pr.Delay)
			}
		}
		items[i] = it
	}
	return items
}

// hopRow is the row of hop i: its node, which a press on it chooses, and a ⋯
// that moves and removes it. It returns what the ⋯ was told to do, nil for
// nothing.
func (p *Page) hopRow(c *ui.Context, d *chainsDialog, i int, label string, items []env.PickItem) (change func()) {
	dr := &d.draft
	picked := dr.hops[i]
	// a hop chosen before but no longer offered (gone with a subscription
	// update) stays selectable so the user sees it
	if picked != "" && !slices.ContainsFunc(items, func(it env.PickItem) bool { return it.Label == picked }) {
		items = append([]env.PickItem{{Label: picked, Code: "–"}}, items...)
	}
	ui.Column(c.Key("hop:" + label)).Children(func() {
		more := env.Sizes(c).Control
		row := env.RowChoice(c, env.RowChoiceOptions{
			Label: label, Value: picked, Empty: i18n.T("选择节点…"), Err: d.bad.of(hopKey(i)), Disabled: len(items) == 0,
			Pick: &env.PickOptions{Title: i18n.T("选择节点"), Search: i18n.T("搜索节点"), Items: items, Value: &picked},
		})
		row.PaddingRight(more + moreOut)
		if row.Changed() {
			dr.hops[i], d.err = picked, ""
			d.mendHops()
			c.Invalidate()
		}
		ui.Row(c.Key("end")).Absolute().Top(0).Right(moreOut).Bottom(0).AlignItems(ui.Center).PassThrough().Children(func() {
			moreButton(c, label, func(m *ui.Menu) {
				if env.Item(m, i18n.T("上移")).Disabled(i == 0).Chosen() {
					change = func() { dr.hops[i-1], dr.hops[i] = dr.hops[i], dr.hops[i-1] }
				}
				if env.Item(m, i18n.T("下移")).Disabled(i == len(dr.hops)-1).Chosen() {
					change = func() { dr.hops[i], dr.hops[i+1] = dr.hops[i+1], dr.hops[i] }
				}
				if env.DeleteItem(m, i18n.T("移除")).Disabled(len(dr.hops) <= model.ProxyChainMinHops).Chosen() {
					change = func() { dr.hops = slices.Delete(dr.hops, i, i+1) }
				}
			})
		})
	})
	return change
}

// chainTest is the row of the editor's latency test, of the chain as it is
// stored and in force, and what it measured.
func (p *Page) chainTest(c *ui.Context, d *chainsDialog, chains []model.ProxyChain, px model.ProxySnapshot) {
	dr := &d.draft
	saved := dr.id != "" && slices.ContainsFunc(chains, func(x model.ProxyChain) bool {
		return x.ID == dr.id && x.Name == strings.TrimSpace(dr.name) && slices.Equal(x.Hops, dr.hops) && x.Enabled == dr.enabled
	})
	inForce := saved && slices.ContainsFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == dr.name })
	name := dr.name
	b := env.Btn{Icon: "bolt", Label: i18n.T("测试延迟"), Disabled: !inForce, OnClick: func() {
		p.testChain(name)
	}}
	var r env.RowResult
	if inForce {
		for _, g := range px.Groups {
			if g.Name == name && len(g.All) == 1 {
				if pr := px.Proxies[g.All[0]]; pr.Testing {
					b.Busy = true
				} else if pr.Delay != 0 {
					r = env.RowResult{Text: env.FmtDelay(pr.Delay, false), Failed: pr.Delay < 0}
				}
			}
		}
	}
	if row := env.RowAction(c, b, r); !inForce {
		row.Tooltip(i18n.T("保存并生效后才能测试延迟"))
	}
}

// saveChain checks the draft and stores the list with it.
func (p *Page) saveChain() {
	d := &p.chains
	if d.saving {
		return
	}
	dr := d.draft
	ch := dr.chain()
	d.err, d.bad = "", fieldError{}
	if msg := p.chainNameError(ch); msg != "" {
		d.bad = fieldError{field: "name", msg: msg}
		return
	}
	if _, err := profile.NormalizeProxyChain(ch); err != nil {
		if i, msg := chainDraftError(ch); i < 0 {
			d.err = msg
		} else {
			d.bad = fieldError{field: hopKey(i), msg: msg}
		}
		return
	}
	p.applyChains(func(next []model.ProxyChain) []model.ProxyChain {
		if i := slices.IndexFunc(next, func(x model.ProxyChain) bool { return x.ID == ch.ID && ch.ID != "" }); i >= 0 {
			next[i] = ch
			return next
		}
		return append(next, ch)
	}, true)
}

// chainNameError says why ch cannot have its name, "" when it can: what
// profile.NormalizeProxyChain and the service would refuse it for.
func (p *Page) chainNameError(ch model.ProxyChain) string {
	switch {
	case ch.Name == "":
		return i18n.T("请填写链路名称。")
	case profile.IsReservedName(ch.Name):
		return i18n.T("链路名称不能以 LANFLOW- 开头。")
	case ch.Name == profile.ChainGroupName || ch.Name == profile.ChainGroupAltName:
		return i18n.Tf("「%s」是链路总组的名字，请换一个名称。", ch.Name)
	}
	// a chain's own group is in the configuration under its name: this one's,
	// and that of one on its way out, which is gone before the list is saved
	own := false
	for _, x := range p.e.API.ProxyChains() {
		if x.Name != ch.Name {
			continue
		}
		if x.ID != ch.ID && !p.e.Undoing(chainUndoKey(x.ID)) {
			return i18n.Tf("已有名为「%s」的链路，请换一个名称。", ch.Name)
		}
		own = true
	}
	if _, taken := p.e.API.Proxies().Proxies[ch.Name]; taken && !own {
		return i18n.Tf("「%s」与当前配置中的节点或代理组重名，请换一个名称。", ch.Name)
	}
	return ""
}

// chainDraftError says in the interface's language what is wrong with the
// hops of a draft profile.NormalizeProxyChain refuses, and with which: -1 for
// how many there are.
func chainDraftError(ch model.ProxyChain) (hop int, msg string) {
	seen := map[string]bool{}
	for i, h := range ch.Hops {
		h = strings.TrimSpace(h)
		switch {
		case h == "":
			return i, i18n.T("还没有选择。")
		case seen[h]:
			return i, i18n.Tf("「%s」在链路里出现了两次。", h)
		case h == ch.Name:
			return i, i18n.T("链路不能把自己作为一跳。")
		}
		seen[h] = true
	}
	return -1, i18n.Tf("链路需要 %d–%d 跳。", model.ProxyChainMinHops, model.ProxyChainMaxHops)
}

// hopPad is the room beside the name of a chain's hop, hopGap that beside the
// arrow from one to the next.
const hopPad, hopGap = 8, 6

// chainGroupPanel draws an in-force chain's group: the path of its hops
// and the delay of the whole chain instead of the generated node.
func (p *Page) chainGroupPanel(c *ui.Context, g model.ProxyGroup, ch model.ProxyChain, px model.ProxySnapshot) {
	k := env.Tokens(c)
	row := ui.Row(c.Key("chain-path")).MinHeight(nodeRowH+4).Padding(2, 8, 2, 12).Gap(10).AlignItems(ui.Center)
	large := env.TextScale(c) > 1
	if large {
		row.Wrap().Justify(ui.End) // the delay goes under the path
	}
	// On a phone the whole names come first: the delay goes under them where
	// there is no room beside them.
	fold := !large && env.FormOf(c) == env.FormPhone
	if fold {
		row.Wrap().Gap(6).Justify(ui.End)
	}
	row.Children(func() {
		path := ui.Row(c).Gap(hopGap).AlignItems(ui.Center).Grow(1).Shrink(1)
		if large {
			path.Wrap().GapY(4).BasisPercent(100)
		}
		if fold {
			body, weight := env.TextStyle(c, env.TextBody)
			caption, _ := env.TextStyle(c, env.TextCaption)
			var all strings.Builder
			for _, h := range ch.Hops {
				all.WriteString(env.Shown(h))
			}
			names, _ := c.MeasureText(0, ui.Span{Text: all.String(), Size: body, Weight: weight})
			arrow, _ := c.MeasureText(0, ui.Span{Text: "→", Size: caption})
			n := float32(len(ch.Hops))
			path.Wrap().GapY(4).Basis(names + n*2*hopPad + (n-1)*(arrow+2*hopGap) + 1)
		}
		path.Children(func() {
			for i, h := range ch.Hops {
				if i > 0 {
					env.Text(c, env.TextCaption, "→").TextColor(k.Muted)
				}
				role := i18n.T("中间")
				switch i {
				case 0:
					role = i18n.T("入口")
				case len(ch.Hops) - 1:
					role = i18n.T("落地")
				}
				ui.Box(c).Padding(2, hopPad).Radius(env.RadiusFull).Background(k.Track).Shrink(1).Children(func() {
					env.NodeName(c, env.Text(c, env.TextBody, h)).Tooltip(env.Shown(role + " · " + h))
				})
			}
		})
		tail := func() {
			if len(g.All) == 1 {
				clone := g.All[0]
				pr := px.Proxies[clone]
				dl := ui.ButtonBase(c.Key("delay")).Label(i18n.Tf("重新测速 %s", g.Name)).Tooltip(i18n.T("测试整条链路的延迟")).
					Padding(2, 8).Radius(env.RadiusFull).MinWidth(48).AlignItems(ui.Center).Justify(ui.End).Cursor(ui.CursorPointer)
				if env.FormOf(c) != env.FormDesktop {
					dl.MinHeight(env.TouchSize)
				}
				if dl.Hovered() {
					dl.Background(k.AccentSoft)
				}
				dl.Children(func() { p.e.Kit.Delay(c, pr.Delay, pr.Testing) })
				if dl.Clicked() {
					name := g.Name
					p.testChain(name)
				}
			}
			if env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("编辑")}).Clicked() {
				p.editChain(ch)
			}
		}
		if fold { // the two stay together
			ui.Row(c.Key("tail")).Gap(6).AlignItems(ui.Center).Shrink(0).Children(tail)
		} else {
			tail()
		}
	})
}

// nodeChainMenu adds the 链式代理 items to a member's context menu.
func (p *Page) nodeChainMenu(m *ui.Menu, g model.ProxyGroup, n string, px model.ProxySnapshot, names map[string]bool) {
	if profile.IsChainClone(n) || n == "DIRECT" || n == "REJECT" || profile.IsReservedName(n) {
		return
	}
	chainNames := map[string]bool{profile.ChainGroupName: true, profile.ChainGroupAltName: true}
	for _, ch := range p.chainList {
		chainNames[ch.Name] = true
	}
	if chainNames[n] {
		return
	}
	m.Separator()
	switch pr := px.Proxies[n]; {
	case names[n]:
		if env.Item(m, i18n.T("以此为入口新建链路…")).Chosen() {
			p.newChain(n, "")
		}
	case pr.Provider != "":
		// dialer-proxy cannot name a provider's node: through its group
		ok := g.Name != "GLOBAL" && !chainNames[g.Name]
		if env.Item(m, i18n.T("以所在代理组为入口新建链路…")).Disabled(!ok).Chosen() {
			p.newChain(g.Name, "")
			p.e.Note(env.Note{Level: env.News, Title: i18n.Tf("订阅提供方的节点不能直接做入口，已改用它所在的代理组「%s」", g.Name)})
		}
	default:
		if env.Item(m, i18n.T("以此为落地新建链路…")).Chosen() {
			p.newChain("", n)
		}
		if env.Item(m, i18n.T("以此为入口新建链路…")).Chosen() {
			p.newChain(n, "")
		}
	}
}
