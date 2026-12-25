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
	draft   chainDraft
	bad     fieldError
	err     string
	shown   string     // the error drawn last (env.DialogError)
	orig    chainDraft // draft as the editor opened
	saving  bool
}

// chainDraft is the chain being edited.
type chainDraft struct {
	id      string // "" = new
	name    string
	enabled bool
	hops    []string // entry, middle…, exit; "" = not chosen yet
}

// openChains opens the dialog on the chain list.
func (p *Page) openChains() {
	d := &p.chains
	d.open, d.editing, d.err, d.bad, d.saving = true, false, "", fieldError{}, false
	d.session++
}

// newChain opens the editor on a new chain with the given entry and
// exit ("" = to choose).
func (p *Page) newChain(entry, exit string) {
	d := &p.chains
	d.open, d.editing, d.err, d.bad, d.saving = true, true, "", fieldError{}, false
	d.session++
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
	d.open, d.editing, d.err, d.bad, d.saving = true, true, "", fieldError{}, false
	d.session++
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

// chainPath is how a chain reads: 你 → A → B → 目标网站.
func chainPath(hops []string) string {
	var parts []string
	for _, h := range hops {
		if h == "" {
			h = "…"
		}
		parts = append(parts, h)
	}
	return i18n.T("你") + " → " + strings.Join(parts, " → ") + " → " + i18n.T("目标网站")
}

// chainsDialogView draws the dialog when it is open.
func (p *Page) chainsDialogView(c *ui.Context, px model.ProxySnapshot) {
	d := &p.chains
	if !d.open {
		return
	}
	chains := p.e.API.ProxyChains()
	if d.editing {
		p.chainEditor(c, d, chains, px)
		return
	}
	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.T("链式代理|对话框"), Width: 520}, func() {
		env.DialogFields(c, 8, func() {
			k := env.Tokens(c)
			env.Text(c, env.TextCaption, i18n.Tf("流量依次经过多个节点。每条链路是「%s」组里的一个同名代理组，也可作为规则的目标。", profile.ChainGroupName)).
				TextColor(k.Muted)
			shown := 0
			ui.Column(c.Key(fmt.Sprint("chains", d.session))).Gap(6).Children(func() {
				for _, ch := range chains {
					if p.e.Undoing(chainUndoKey(ch.ID)) {
						continue
					}
					shown++
					p.chainRow(c, ch, px)
				}
			})
			if shown == 0 {
				env.Text(c, env.TextBody, i18n.T("还没有链路。")).Padding(16, 0).TextColor(k.Muted)
			}
			env.DialogError(c, d.err, &d.shown)
		})
	}, func() {
		if env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Icon: "plus", Label: i18n.T("新建链路"), Disabled: d.saving}).KeepFocus().Clicked() {
			p.newChain("", "")
		}
		ui.Spacer(c)
		if env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("完成")}).KeepFocus().Clicked() {
			d.open = false
		}
	})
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

// chainRow is one chain of the list.
func (p *Page) chainRow(c *ui.Context, ch model.ProxyChain, px model.ProxySnapshot) {
	k := env.Tokens(c)
	d := &p.chains
	menu := func(m *ui.Menu) {
		if env.Item(m, i18n.T("测试延迟")).Disabled(!slices.ContainsFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == ch.Name })).Chosen() {
			name := ch.Name
			p.e.Run(func() error { return p.e.API.TestGroupDelay(name) }, "")
		}
		if env.DeleteItem(m, i18n.T("删除")).Disabled(d.saving).Chosen() {
			p.deleteChain(ch)
		}
	}
	row := ui.Row(c.Key("chain:"+ch.ID)).Padding(8, 8, 8, 12).Gap(8).AlignItems(ui.Center).
		Radius(env.Sizes(c).FieldRadius).Background(env.Groove(c))
	env.ContextMenu(c, row, menu)
	row.Children(func() {
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				env.NodeName(c, env.Text(c, env.TextBodyStrong, ch.Name)).Shrink(1).Tooltip(ch.Name)
				if chainBroken(ch, px) {
					env.Tag(c, i18n.T("未生效"), "accent").Tooltip(i18n.T("当前配置里缺少某一跳，或链路无效；打开编辑查看原因。"))
				}
			})
			path := strings.Join(ch.Hops, " → ")
			env.NodeName(c, env.Text(c, env.TextCaption, path)).TextColor(k.Muted).Tooltip(path)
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
		if env.Button(c, env.Btn{Kind: env.Plain, Label: i18n.T("编辑"), Disabled: d.saving}).Clicked() {
			p.editChain(ch)
		}
		env.Menu(c, env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", ch.Name)}), menu, env.MenuOptions{End: true})
	})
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
	d.saving, d.err = true, ""
	p.e.FlushUndo()
	p.e.Then(func() error {
		_, err := p.e.API.SetProxyChains(change(model.CloneProxyChains(p.e.API.ProxyChains())))
		return err
	}, func(err error) {
		d.saving = false
		if err != nil {
			d.err = err.Error()
			if !d.open {
				p.e.Toast(err.Error(), true)
			}
			return
		}
		if back {
			d.editing = false
		}
	})
}

// chainEditor draws the editor of d.draft.
func (p *Page) chainEditor(c *ui.Context, d *chainsDialog, chains []model.ProxyChain, px model.ProxySnapshot) {
	dr := &d.draft
	entries, nodes := chainCandidates(px, chains)
	groups := groupNames(px)
	title := i18n.T("新建链路")
	if dr.id != "" {
		title = i18n.T("编辑链路")
	}
	// a hop chosen before but no longer offered (gone with a subscription
	// update) stays selectable so the user sees it
	withCur := func(opts []string, cur string) []string {
		if cur != "" && !slices.Contains(opts, cur) {
			return append([]string{cur}, opts...)
		}
		return opts
	}
	env.Dialog(c, &d.open, env.DialogOptions{
		Title: title, Width: 520,
		OK:      &env.Btn{Label: i18n.T("保存"), Busy: d.saving, OnClick: p.saveChain},
		Unsaved: !dr.equal(d.orig),
	}, func() {
		k := env.Tokens(c)
		ui.Column(c.Key(fmt.Sprint("chain-edit", d.session))).Gap(12).Children(func() {
			manualField(c, i18n.T("名称"), func() {
				in := d.bad.input(c, "name", &dr.name).Label(i18n.T("链路名称")).ReadOnly(d.saving)
				if dr.id == "" {
					in.AutoFocus()
				}
				if in.Changed() {
					d.err = ""
				}
			})
			last := len(dr.hops) - 1
			for i := range dr.hops {
				label := i18n.Tf("中间 %d", i)
				opts := nodes
				switch i {
				case 0:
					label, opts = i18n.T("入口"), entries
				case last:
					label = i18n.T("落地")
				}
				opts = withCur(opts, dr.hops[i])
				ui.Row(c.Key(fmt.Sprint("hop", i))).Gap(4).AlignItems(ui.End).FillWidth().Children(func() {
					manualCell(c, 0, func() {
						manualField(c, label, func() {
							picked := dr.hops[i]
							if picked == "" {
								picked = i18n.T("选择节点…")
							}
							sel := env.Select(c.Key("sel"), label, &picked, opts).Disabled(d.saving || len(opts) == 0).MinWidth(0)
							if sel.Changed() {
								dr.hops[i], d.err = picked, ""
								c.Invalidate()
							}
						})
					})
					tool := func(icon, name string, off bool) bool {
						return env.Button(c, env.Btn{Kind: env.Plain, Icon: icon, IconOnly: true, Label: name, Disabled: d.saving || off}).KeepFocus().Clicked()
					}
					if tool("up", i18n.Tf("上移 %s", label), i == 0) {
						dr.hops[i-1], dr.hops[i] = dr.hops[i], dr.hops[i-1]
					}
					if tool("down", i18n.Tf("下移 %s", label), i == last) {
						dr.hops[i], dr.hops[i+1] = dr.hops[i+1], dr.hops[i]
					}
					if tool("close", i18n.Tf("移除 %s", label), len(dr.hops) <= model.ProxyChainMinHops) {
						dr.hops = slices.Delete(dr.hops, i, i+1)
					}
				})
				if len(dr.hops) != last+1 {
					break // one was removed
				}
			}
			if len(dr.hops) < model.ProxyChainMaxHops {
				add := env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Icon: "plus", Label: i18n.T("添加一跳"), Disabled: d.saving})
				if add.AlignSelf(ui.Start).Clicked() {
					// before the exit: the new hop is a middle one
					dr.hops = slices.Insert(dr.hops, len(dr.hops)-1, "")
				}
			}
			env.Text(c, env.TextCaption, chainPath(dr.hops)).TextColor(k.AccentText).Tooltip(chainPath(dr.hops))
			env.Text(c, env.TextCaption, i18n.T("代理集合里的节点不能直接选；先放进一个代理组，再把该组选为入口。")).TextColor(k.Muted)
			for _, h := range chainHints(dr.hops, px, groups) {
				ui.Row(c).Gap(6).AlignItems(ui.Start).TextColor(k.WarnText).Children(func() {
					ui.Icon(c, env.Icon("warn")).Size(env.Sizes(c).IconInline, env.Sizes(c).IconInline).Shrink(0)
					env.Text(c, env.TextCaption, h).Shrink(1)
				})
			}
			manualOption(c, &dr.enabled, i18n.T("启用这条链路"), d.saving)
			env.DialogError(c, d.err, &d.shown)
		})
	}, func() {
		if env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("返回"), Disabled: d.saving}).KeepFocus().Clicked() {
			d.editing, d.err, d.bad = false, "", fieldError{}
		}
		p.chainTest(c, d, chains, px)
	})
}

// chainTest is the editor's latency test, of the chain as it is stored and
// in force, and what it measured.
func (p *Page) chainTest(c *ui.Context, d *chainsDialog, chains []model.ProxyChain, px model.ProxySnapshot) {
	dr := &d.draft
	saved := dr.id != "" && slices.ContainsFunc(chains, func(x model.ProxyChain) bool {
		return x.ID == dr.id && x.Name == strings.TrimSpace(dr.name) && slices.Equal(x.Hops, dr.hops) && x.Enabled == dr.enabled
	})
	inForce := saved && slices.ContainsFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == dr.name })
	test := env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("测试延迟"), Disabled: d.saving || !inForce}).KeepFocus()
	if !inForce {
		test.Tooltip(i18n.T("保存并生效后才能测试延迟"))
	}
	if test.Clicked() {
		name := dr.name
		p.e.Run(func() error { return p.e.API.TestGroupDelay(name) }, "")
	}
	if inForce {
		for _, g := range px.Groups {
			if g.Name == dr.name && len(g.All) == 1 {
				pr := px.Proxies[g.All[0]]
				p.e.Kit.Delay(c, pr.Delay, pr.Testing)
			}
		}
	}
}

// saveChain checks the draft and stores the list with it.
func (p *Page) saveChain() {
	d := &p.chains
	if d.saving {
		return
	}
	dr := d.draft
	ch := model.ProxyChain{ID: dr.id, Name: strings.TrimSpace(dr.name), Hops: append([]string(nil), dr.hops...), Enabled: dr.enabled}
	d.err, d.bad = "", fieldError{}
	if msg := p.chainNameError(ch); msg != "" {
		d.bad = fieldError{field: "name", msg: msg, focus: true}
		return
	}
	if _, err := profile.NormalizeProxyChain(ch); err != nil {
		d.err = chainDraftError(ch)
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
// hops of a draft profile.NormalizeProxyChain refuses.
func chainDraftError(ch model.ProxyChain) string {
	seen := map[string]bool{}
	for i, h := range ch.Hops {
		h = strings.TrimSpace(h)
		switch {
		case h == "":
			return i18n.Tf("第 %d 跳还没有选择。", i+1)
		case seen[h]:
			return i18n.Tf("「%s」在链路里出现了两次。", h)
		case h == ch.Name:
			return i18n.T("链路不能把自己作为一跳。")
		}
		seen[h] = true
	}
	return i18n.Tf("链路需要 %d–%d 跳。", model.ProxyChainMinHops, model.ProxyChainMaxHops)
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
			names, _ := c.MeasureText(0, ui.Span{Text: strings.Join(ch.Hops, ""), Size: body, Weight: weight})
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
					env.NodeName(c, env.Text(c, env.TextBody, h)).Tooltip(role + " · " + h)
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
					p.e.Run(func() error { return p.e.API.TestGroupDelay(name) }, "")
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
