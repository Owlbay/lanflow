package env

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// How a permission stands, where a feature needs it (specs/permission-on-use
// §1.3): PermissionNote is a line of text with at most one button, which a
// row (Env.PermissionRow), a switch (PermissionSwitch) or a banner shows:
//
//	n := e.PermissionNote(env.PermissionUse{ID: perm.VPN})
//	env.BannerSlot(c.Key("vpn"), n.Missing, place, "warn", n.Text, func() { env.PermissionButton(c, n) })

// PermissionTone is the color of a PermissionNote.
type PermissionTone uint8

const (
	PermissionMuted PermissionTone = iota // what it is for, or that it is waited for
	PermissionWarn                        // it is missing: what that means
	PermissionBad                         // something went wrong
)

// PermissionUse is what a feature says of the permission it needs.
type PermissionUse struct {
	ID app.Permission
	// Purpose is what it is for, said while nothing is wrong; "" for none.
	Purpose string
	// Impact is what it means here that the permission is missing; "" is what
	// it means in general (app.PermissionText).
	Impact string
	// Ask is what the button does that has the system prompt; nil is
	// AskPermission. A feature has its click over again (WithPermission).
	Ask func()
}

// PermissionNote is a line about a permission, and its button.
type PermissionNote struct {
	Text string
	Tone PermissionTone
	// Missing: the user has something to do about it.
	Missing bool
	// Restricted: only the administrator of the device could give it, so what
	// needs it is disabled.
	Restricted bool
	// Waiting: the system's prompt is on the screen, or next; OnTap calls it
	// off then, and is nil once the user is known to have agreed. Busy: that,
	// or what follows the answer is under way.
	Waiting, Busy bool
	// Button is the label of the button; "" for none.
	Button string
	OnTap  func()
}

// PermissionNote is how the permission of u stands, for now: read it in each
// build, of a page that has app.TopicPerms among its Topics.
func (e *Env) PermissionNote(u PermissionUse) PermissionNote {
	st, _ := e.permission(u.ID)
	return e.permissionNote(u, st)
}

func (e *Env) permissionNote(u PermissionUse, st app.PermissionStatus) PermissionNote {
	key := permissionKey{id: st.ID}
	n := PermissionNote{Text: u.Purpose, Busy: e.permissions.asking[key] > 0}
	ask := u.Ask
	if ask == nil {
		ask = func() { e.AskPermission(st.ID) }
	}
	switch st.State {
	case perm.Restricted:
		n.Restricted = true
		n.Text = i18n.T("此电脑的管理员不允许")
		if e.Mobile {
			n.Text = i18n.T("此设备的管理员不允许")
		}
	case perm.Blocked:
		n.Missing = true
		if st.ID == perm.Keychain { // it has no page in the system settings, and no prompt for now
			n.Button, n.OnTap = i18n.T("重试"), e.RecheckPermissions
			break
		}
		n.Button, n.OnTap = e.OpenSettingsLabel(), func() { e.OpenPermissionSettings(st.ID) }
	case perm.Denied:
		n.Missing, n.Button, n.OnTap = true, i18n.T("重试"), ask
	case perm.NotAsked, perm.Dismissed, perm.Unknown:
		if st.Pending || st.Needed || st.Waiting || n.Busy {
			n.Missing, n.Button, n.OnTap = st.Pending || st.Needed, e.firstAskLabel(st.ID), ask
		}
	}
	if n.Missing {
		n.Tone, n.Text = PermissionWarn, u.Impact
		if n.Text == "" {
			_, detail := app.PermissionText(st.ID)
			n.Text = noStop(detail)
			if st.ID == perm.Shortcuts && (st.State == perm.Denied || st.State == perm.Blocked) {
				n.Text = i18n.T("没有启用") // detail is what the desktop will ask
			}
			if st.ID == perm.Keychain && !e.API.Unreadable().HoldsUpdates() {
				n.Text = "" // no subscription waits for it
			}
		}
		if st.State == perm.Blocked && st.ID == perm.Keychain && e.Mac {
			n.Text = i18n.T("macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。")
		}
	}
	if st.Problem != "" {
		n.Tone, n.Text = PermissionBad, st.Problem
	} else if st.ID == perm.Helper && !st.State.Given() && st.State != perm.Unknown && e.permissions.failed[key] {
		n.Tone, n.Text = PermissionBad, i18n.T("安装没有完成") // why was notified
	}
	if st.Waiting && !e.awaitsOp(st) {
		if n.Button == "" && !st.Agreed { // of an operation that has no line of its own
			n.Button = i18n.T("取消")
		}
		e.waiting(&n, st)
	}
	return n
}

// PermissionOpNote is the line about op, which was left for the user: its
// title is app.PermissionOpText's.
func (e *Env) PermissionOpNote(op app.PermissionOp) PermissionNote {
	key := keyOfOp(op)
	_, detail := app.PermissionOpText(op)
	if op == perm.RegisterCore {
		detail = e.corePassword()
	}
	n := PermissionNote{Text: noStop(detail), Missing: true, Busy: e.permissions.asking[key] > 0,
		OnTap: func() { e.RunPermissionOp(op) }}
	switch op {
	case perm.RemoveHelper:
		n.Button = i18n.T("卸载…")
	case perm.RegisterCore:
		n.Button = i18n.T("切换…")
	case perm.RemoveCertificate:
		n.Button = i18n.T("移除…")
	default:
		n.Button = i18n.T("继续|授权")
	}
	if st, _ := e.permission(key.id); n.Busy && st.Waiting {
		e.waiting(&n, st)
	}
	return n
}

// awaitsOp reports whether what st waits for is an operation that has a line
// of its own: one the user was left, and this window asks for.
func (e *Env) awaitsOp(st app.PermissionStatus) bool {
	for _, op := range st.Ops {
		if e.permissions.asking[keyOfOp(op)] > 0 {
			return true
		}
	}
	return false
}

func (e *Env) waiting(n *PermissionNote, st app.PermissionStatus) {
	n.Text, n.Tone, n.Waiting, n.Busy = i18n.T("等待系统授权…"), PermissionMuted, true, true
	if st.ID == perm.VPN {
		n.Text = i18n.T("等待你允许 VPN")
	}
	n.OnTap = func() { e.CancelPermission(st.ID) }
	if st.Agreed {
		n.Text, n.OnTap = i18n.T("正在处理"), nil
	}
}

// firstAskLabel is the button for what the system has not asked yet.
func (e *Env) firstAskLabel(id app.Permission) string {
	switch {
	case id == perm.Helper && e.API.Status().HelperReinstall:
		return i18n.T("重新安装…")
	case id == perm.Helper || id == perm.Certificate && !e.Mobile:
		return i18n.T("安装…")
	}
	return i18n.T("继续|授权")
}

// noStop is a sentence as a line under a name has it: without its last stop.
func noStop(s string) string {
	const ideographic = 0x3002
	return strings.TrimRightFunc(s, func(r rune) bool { return r == '.' || r == ideographic })
}

// PermissionButton is n's button, for the end of a row on a card or a banner;
// there is none without a label, and the element is not Valid.
func PermissionButton(c *ui.Context, n PermissionNote) (b ui.Element) {
	if n.Button != "" {
		b = Button(c.Key("permission"), Btn{Kind: Secondary, OnCard: true, Label: n.Button, Busy: n.Busy, OnClick: n.OnTap}).
			Shrink(0).Description(n.Text)
	}
	return b
}

// PermissionSwitch is a Switch of what needs the permission n is about: while
// it is waited for the knob rests in the middle and a click calls it off, and
// where the administrator does not allow it, it is disabled.
func PermissionSwitch(c *ui.Context, size SwitchSize, on bool, label string, n PermissionNote, onTap func()) ui.Element {
	if n.Waiting {
		return Switch(c, size, SwitchTurningOn, label, n.OnTap).Value(n.Text).Busy(true)
	}
	return Switch(c, size, SwitchOf(on), label, onTap).Description(n.Text).Disabled(n.Restricted)
}

// PermissionLine is n's text under the name of what needs the permission.
// Assistive technology says it as it changes, and at once when the user has
// just turned the prompt down.
func PermissionLine(c *ui.Context, n PermissionNote) {
	box := ui.Box(c.Key("permission-line")).MinWidth(0)
	asked := ui.Local(box, "asked", func() bool { return false })
	*asked = *asked || n.Waiting
	if n.Text == "" {
		return
	}
	k := Tokens(c)
	col, role := k.Muted, ui.RoleStatus
	switch n.Tone {
	case PermissionWarn:
		col = k.WarnText
	case PermissionBad:
		col = k.BadText
	}
	if *asked && n.Tone != PermissionMuted {
		role = ui.RoleAlert
	}
	box.Children(func() { Text(c, TextCaption, n.Text).TextColor(col).Role(role) })
}

// permissionLabel is the least a row's name keeps beside its end; with less,
// the end goes under it.
const permissionLabel = 150

// PermissionRow is a row of a card: name, with n's line under it, and n's
// button at the end, or without one what end draws. On a phone the button is
// a row of its own below, in the accent color. It returns that button, as
// PermissionButton does.
func (e *Env) PermissionRow(c *ui.Context, name string, n PermissionNote, end func()) (b ui.Element) {
	k, s := Tokens(c), Sizes(c)
	below := FormOf(c) == FormPhone && n.Button != ""
	row := ui.Row(c.Key("permission:"+name)).MinHeight(s.SettingRow).Padding(8, 16, 8, 20).Gap(12).GapY(8).
		AlignItems(ui.Center).AlignContent(ui.Center)
	if FormOf(c) == FormPhone || TextScale(c) > 1 {
		row.Wrap()
	}
	if Reveal(row, name) {
		row.Background(k.AccentSoft)
	}
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(permissionLabel).MinWidth(0).MaxWidthPercent(100).Children(func() {
			Text(c, TextBodyStrong, name)
			PermissionLine(c, n)
		})
		if n.Button != "" && !below {
			b = PermissionButton(c, n)
		} else if end != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).MaxWidthPercent(100).Children(end)
		}
	})
	if !below {
		return b
	}
	act := tapRow(c.Key("permission-act:"+name), n.Button).Row().MinHeight(s.SettingRow).Padding(8, 20).Gap(8).
		AlignItems(ui.Center).Justify(ui.Start).Busy(n.Busy).Description(n.Text).TextColor(k.AccentText)
	if n.OnTap != nil {
		act.OnClick(n.OnTap)
	}
	act.Children(func() {
		if n.Busy {
			drawBusy(c, s.IconInline, k.AccentText)
		}
		Text(c, TextBodyStrong, n.Button).Shrink(1).MinWidth(0)
	})
	return act
}

// PermissionName is the name of id, as 设置 › 授权 lists it, and what it is
// for, "" where the name says so.
func PermissionName(id app.Permission) (name, purpose string) {
	switch id {
	case perm.Keychain:
		return i18n.T("钥匙串"), ""
	case perm.Helper:
		return i18n.T("权限组件"), i18n.T("用于 TUN 模式")
	case perm.Certificate:
		return i18n.T("抓包根证书"), i18n.T("用于解密 HTTPS")
	case perm.VPN:
		return "VPN", ""
	case perm.Notifications:
		return i18n.T("通知"), ""
	case perm.Location:
		return i18n.T("定位"), i18n.T("用于读取 Wi-Fi 名称")
	case perm.SyncFolder:
		return i18n.T("同步文件夹"), ""
	case perm.ICloud:
		return i18n.T("iCloud 云盘"), ""
	case perm.LocalNetwork:
		return i18n.T("本地网络"), i18n.T("用于连接局域网里的节点")
	case perm.InstallApps:
		return i18n.T("安装应用"), ""
	case perm.Shortcuts:
		return i18n.T("全局快捷键"), ""
	case perm.LoginItem:
		return i18n.T("开机时启动"), ""
	}
	return string(id), ""
}

// PermissionState is how one that needs nothing of the user stands, for the
// end of its row; "" for one that says so itself.
func PermissionState(st app.PermissionStatus) string {
	switch {
	case st.State == perm.Unknown:
		return i18n.T("系统不提供状态")
	case !st.State.Given():
		return ""
	case st.ID == perm.Helper:
		return i18n.T("已安装")
	case st.ID == perm.Certificate:
		return i18n.T("已信任")
	}
	return i18n.T("已允许")
}
