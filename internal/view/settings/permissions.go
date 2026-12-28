package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// 授权 (specs/permission-on-use §4): the system's permissions Lanflow has
// used. Those the user has something to do about are a card of their own on
// top; what was installed is removed here too.

// permissionLists are the permissions todo, those the user has something to
// do about, and the rest. One the user was never asked for is in neither, nor
// one this system does without.
func permissionLists(all []app.PermissionStatus) (todo, rest []app.PermissionStatus) {
	for _, st := range all {
		switch st.State {
		case perm.NotNeeded, perm.Unsupported:
			continue
		case perm.Denied, perm.Blocked:
			todo = append(todo, st)
			continue
		case perm.NotAsked, perm.Dismissed:
			held := st.ID == perm.Keychain && st.Needed // the system refused it without asking
			if !st.Pending && !st.Waiting && len(st.Ops) == 0 && st.Problem == "" && !held {
				continue
			}
			todo = append(todo, st)
			continue
		}
		if st.Problem != "" || st.State == perm.Unknown && (st.Pending || st.Waiting) {
			todo = append(todo, st)
		} else {
			rest = append(rest, st)
		}
	}
	return todo, rest
}

// permissionsUI is what the section keeps while it shows.
type permissionsUI struct {
	shown bool // and has asked the system anew
	// controls are those of the last build, in the order of the rows, and
	// handles are theirs, and tell which has the focus, that of one no longer
	// drawn too.
	controls []permissionControl
	handles  map[permissionRow]*ui.Handle
	// left is the row whose control gave the focus to our question, which
	// the user has just said yes to; nil for none.
	left *permissionRow
}

// permissionRow names a row: of a permission, or of an operation of it.
type permissionRow struct {
	id app.Permission
	op app.PermissionOp
}

// permissionControl is what the keyboard reaches of a row: its button, its ⋯,
// or on a phone the row itself.
type permissionControl struct {
	permissionRow
	todo bool // of a row the user has something to do about
	busy bool
}

func (p *Page) permissionsTab(c *ui.Context) {
	e, z := p.e, env.Sizes(c)
	all := e.Permissions()
	todo, rest := permissionLists(all)
	ui.Column(c.Key("permissions")).Gap(z.CardGap).OnUnmount(func() { p.perms = permissionsUI{} }).Children(func() {
		u := &p.perms
		if !u.shown { // each time it comes up: nothing tells of a change in the system settings
			u.shown = true
			e.RecheckPermissions()
		}
		focused, had := u.focused(c)
		before := u.controls
		u.controls = nil
		defer func() {
			if had {
				u.moveFocus(c, focused, before, e.Mobile)
			}
		}()
		ops := 0
		for _, st := range all {
			ops += len(st.Ops)
		}
		if len(todo)+len(rest)+ops == 0 {
			env.Card(c.Key("none")).Padding(12, 0).Children(func() { e.Kit.Empty(c, "key", i18n.T("还没有用到系统授权"), "", nil) })
			return
		}
		if len(todo)+ops > 0 {
			phoneGroupBox(c.Key("todo")).Children(func() {
				for _, st := range todo {
					p.permissionRow(c, st, true)
				}
				for _, st := range all {
					for _, op := range st.Ops {
						row := permissionRow{st.ID, op}
						title, _ := app.PermissionOpText(op)
						n := e.PermissionOpNote(op)
						if !n.Waiting {
							n.OnTap = func() { e.RunPermissionOp(op, p.permissionAsker(c, row)) }
						}
						u.add(e.PermissionRow(c, title, n, nil), permissionControl{row, true, n.Busy})
					}
				}
			})
		}
		if len(rest) > 0 {
			phoneGroupBox(c.Key("rest")).Children(func() {
				for _, st := range rest {
					p.permissionRow(c, st, false)
				}
			})
		}
	})
}

// add notes el, the control of a row that has one.
func (u *permissionsUI) add(el ui.Element, ctl permissionControl) {
	if !el.Valid() {
		return
	}
	h := u.handles[ctl.permissionRow]
	if h == nil {
		h = &ui.Handle{}
		if u.handles == nil {
			u.handles = map[permissionRow]*ui.Handle{}
		}
		u.handles[ctl.permissionRow] = h
	}
	el.Bind(h)
	u.controls = append(u.controls, ctl)
}

// focused is the row whose control had the focus until now, whether or not
// this build draws it again; also while another window is in front, as the
// system's prompt may be.
func (u *permissionsUI) focused(c *ui.Context) (row permissionRow, ok bool) {
	left := u.left
	u.left = nil
	for _, ctl := range u.controls {
		if u.handles[ctl.permissionRow].FocusWithin(c) {
			return ctl.permissionRow, true
		}
	}
	if left != nil {
		return *left, true
	}
	return row, false
}

// permissionAsker is the control of row, which our question takes the focus
// from: it has it back as the question goes, unless a yes has replaced it by
// then. A Problem is in the row, for as long as the section shows.
func (p *Page) permissionAsker(c *ui.Context, row permissionRow) env.PermissionAsker {
	u := &p.perms
	by := env.PermissionAsker{ShowsProblem: func() bool {
		todo, _ := permissionLists(p.e.Permissions())
		return u.shown && slices.ContainsFunc(todo, func(st app.PermissionStatus) bool { return st.ID == row.id })
	}}
	if h := u.handles[row]; h != nil && h.FocusWithin(c) {
		by.Agreed = func() { u.left = &row }
	}
	return by
}

// moveFocus gives the focus of the control of row, one of before, to what the
// row has in its place. When nothing is left to do about the row, or it has
// nothing, the next thing to do has it, else what the permission has in the
// other card, else the control that is nearest.
func (u *permissionsUI) moveFocus(c *ui.Context, row permissionRow, before []permissionControl, still bool) {
	at := func(l []permissionControl, row permissionRow) int {
		return slices.IndexFunc(l, func(ctl permissionControl) bool { return ctl.permissionRow == row })
	}
	now, was := at(u.controls, row), at(before, row)
	to := now
	if now < 0 || was >= 0 && before[was].todo && !u.controls[now].todo {
		next := func(ok func(permissionControl) bool) int { // after row, else the first
			first := -1
			for i, ctl := range u.controls {
				if !ok(ctl) {
					continue
				}
				if at(before, ctl.permissionRow) > was {
					return i
				}
				if first < 0 {
					first = i
				}
			}
			return first
		}
		to = next(func(ctl permissionControl) bool { return ctl.todo && !ctl.busy })
		if to < 0 {
			to = now
		}
		if to < 0 {
			to = at(u.controls, permissionRow{id: row.id})
		}
		if to < 0 {
			to = next(func(ctl permissionControl) bool { return !ctl.todo })
		}
	}
	if to < 0 {
		return
	}
	if el := c.Resolve(*u.handles[u.controls[to].permissionRow]); !el.FocusWithin() {
		el.Focus(ui.FocusOptions{PreventScroll: still})
	}
}

// permissionRow is the row of one: how it stands and, where the user can, the
// way to take it back.
func (p *Page) permissionRow(c *ui.Context, st app.PermissionStatus, todo bool) {
	e, u := p.e, &p.perms
	row := permissionRow{id: st.ID}
	name, purpose := env.PermissionName(st.ID)
	n := e.PermissionNote(env.PermissionUse{ID: st.ID, Purpose: purpose, Ask: func() { e.AskPermission(st.ID, p.permissionAsker(c, row)) }})
	if st.ID == perm.Certificate && st.Problem != "" && n.Button == "" {
		p.finishRemoval(&n, p.permissionAsker(c, row))
	}
	if st.ID == perm.SyncFolder && n.Missing && !n.Waiting {
		// No page of the system settings is the folder's: picking it again,
		// where the choice that may follow is asked.
		n.Button, n.OnTap = i18n.T("重新选择…"), func() { p.requestTabThen(tabSync, p.pickAgain) }
	}
	state := env.PermissionState(st)
	own := !e.Mobile && (st.ID == perm.Helper || st.ID == perm.Certificate) // Lanflow installed it, not the system's switch
	// One that does not fit is there all the same, to be removed.
	stale := st.ID == perm.Helper && e.API.Status().HelperReinstall && !n.Waiting && !slices.Contains(st.Ops, perm.RemoveHelper)
	if stale && n.Button != "" {
		again := n
		n.Button = ""
		e.PermissionRow(c, name, n, func() {
			u.add(env.PermissionButton(c, again), permissionControl{row, todo, again.Busy})
			p.permissionMenu(c, permissionRow{st.ID, perm.RemoveHelper}, name, todo)
		})
		return
	}
	if n.Button != "" || state == "" {
		u.add(e.PermissionRow(c, name, n, nil), permissionControl{row, todo, n.Busy})
		return
	}
	if e.Phone && !own && st.Problem == "" { // the whole row leads to the system settings
		nav := env.NavRow(c, e.Kit, name, n.Text, state)
		u.add(nav, permissionControl{row, todo, false})
		if nav.Clicked() {
			e.OpenPermissionSettings(st.ID)
		}
		return
	}
	e.PermissionRow(c, name, n, func() {
		env.RowValue(c, state)
		if st.ID == perm.Keychain || st.ID == perm.Shortcuts || own && !st.State.Given() {
			return // it has no page in the system settings, and nothing to remove
		}
		p.permissionMenu(c, row, name, todo)
	})
}

// finishRemoval gives n, which says what a removal of the root certificate
// left behind, the button for the rest.
func (p *Page) finishRemoval(n *env.PermissionNote, by env.PermissionAsker) {
	e, st := p.e, p.e.API.CaptureStatus()
	switch {
	case st.CA != model.CANone: // its key is still there
		n.Button, n.Busy = i18n.T("移除…"), e.PermissionOpNote(perm.RemoveCertificate).Busy
		n.OnTap = func() { e.RunPermissionOp(perm.RemoveCertificate, by) }
	case len(st.LeftoverRoots) > 0:
		n.Button, n.Busy, n.OnTap = i18n.T("清理旧证书"), e.PermissionOpNote(perm.CleanCertificates).Busy, e.CleanCertificates
	}
}

// permissionMenu is the ⋯ of row, which is about name.
func (p *Page) permissionMenu(c *ui.Context, row permissionRow, name string, todo bool) {
	e, u := p.e, &p.perms
	more := env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多")}).Description(name)
	u.add(more, permissionControl{row, todo, false})
	remove := func(op app.PermissionOp) {
		more.Focus() // which has it back after the question, not the menu that is closing
		e.RunPermissionOp(op, p.permissionAsker(c, row))
	}
	env.Menu(c, more, func(m *ui.Menu) {
		switch {
		case row.id == perm.Helper:
			if env.Item(m, i18n.T("卸载…")).Chosen() {
				remove(perm.RemoveHelper)
			}
		case row.id == perm.Certificate && !e.Mobile:
			if env.Item(m, i18n.T("移除…")).Chosen() {
				remove(perm.RemoveCertificate)
			}
		default:
			if env.Item(m, e.OpenSettingsLabel()).Chosen() {
				e.OpenPermissionSettings(row.id)
			}
		}
	}, env.MenuOptions{End: true})
}

// permissionWords are the names of the permissions this device may ask for
// (env.PermissionName) and what they are for, which the search finds the
// section by: which rows it has depends on what was used.
func permissionWords(mobile bool) string {
	words := []string{"permission", i18n.Both("通知")}
	add := func(on platforms, more ...string) {
		if on.here(mobile) {
			words = append(words, more...)
		}
	}
	add(desktopOnly, i18n.Both("钥匙串"), i18n.Both("权限组件"), i18n.Both("用于 TUN 模式"), i18n.Both("定位"), i18n.Both("用于读取 Wi-Fi 名称"),
		i18n.Both("同步文件夹"), i18n.Both("全局快捷键"), i18n.Both("开机时启动"))
	add(mobileOnly, "VPN")
	add(notAndroid, i18n.Both("抓包根证书"), i18n.Both("用于解密 HTTPS"), i18n.Both("iCloud 云盘"), i18n.Both("本地网络"), i18n.Both("用于连接局域网里的节点"))
	if mobile {
		add(notIOS, i18n.Both("安装应用"))
	}
	return strings.Join(words, " ")
}
