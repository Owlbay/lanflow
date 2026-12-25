package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 内置 Tailscale (model.TailscaleBuiltin): the row in 设置 › TUN, with the
// switch, 登录… while the node waits for a login, and 配置…: the device
// name, the coordination server, subnet routes, the exit node, the auth
// key (keychain) and 退出登录.

// tsBuiltinDialog is the sheet's state.
type tsBuiltinDialog struct {
	open    bool
	session int
	form    tsBuiltinForm
	key     string // the auth key being typed; never filled from the keychain
	keyN    int    // bumps the key field's own key, so that it clears
}

type tsBuiltinForm struct {
	hostname, controlURL, exitNode string
	acceptRoutes                   bool
}

func tsBuiltinFormFrom(b model.TailscaleBuiltin) tsBuiltinForm {
	return tsBuiltinForm{hostname: b.Hostname, controlURL: b.ControlURL, exitNode: b.ExitNode, acceptRoutes: b.AcceptRoutes}
}

// apply puts the form into b and reports the problems, one per field.
func (f tsBuiltinForm) apply(b model.TailscaleBuiltin) (model.TailscaleBuiltin, map[string]string) {
	b.Hostname, b.ControlURL, b.ExitNode, b.AcceptRoutes = f.hostname, f.controlURL, f.exitNode, f.acceptRoutes
	out, bad := app.CheckTailscaleBuiltin(b)
	errs := map[string]string{}
	for _, m := range bad {
		switch {
		case strings.HasPrefix(m, "TailscaleBuiltin.Hostname"):
			errs["host"] = i18n.T("设备名只能含字母、数字和连字符")
		case strings.HasPrefix(m, "TailscaleBuiltin.ControlURL"):
			errs["control"] = i18n.T("请填写 http(s):// 开头的完整地址")
		case strings.HasPrefix(m, "TailscaleBuiltin.ExitNode"):
			errs["exit"] = i18n.T("请填写出口节点的 tailnet IP、设备名，或 auto:any")
		}
	}
	return out, errs
}

// tsBuiltinStateText words the node's state.
func tsBuiltinStateText(st model.TailscaleBuiltinState) string {
	switch st.State {
	case model.TSStatePausedForApp:
		return i18n.T("检测到 Tailscale App 正在运行，内置节点已暂停（二者只能用一个）")
	case model.TSStateNeedsLogin:
		return i18n.T("未登录")
	case model.TSStateMachineAuth:
		return i18n.T("已登录，等待 tailnet 管理员批准这台设备")
	case model.TSStateRunning:
		s := i18n.T("已连上 tailnet")
		if len(st.Addresses) > 0 {
			s += " · " + strings.Join(st.Addresses, ", ")
		}
		if st.LoginName != "" {
			s += " · " + st.LoginName
		}
		return s
	case model.TSStateStopped:
		return i18n.T("已停止")
	case model.TSStateStarting:
		return i18n.T("正在连接 tailnet…")
	}
	return ""
}

// tsBuiltinRowDesc words the row.
func tsBuiltinRowDesc(b model.TailscaleBuiltin, st model.TailscaleState, coreRunning bool) string {
	if !b.Enabled {
		return i18n.T("无需运行 Tailscale App；只有经过 Lanflow 的流量能访问 tailnet")
	}
	parts := []string{}
	if h := st.Builtin.Hostname; h != "" {
		parts = append(parts, h)
	}
	switch {
	case st.Builtin.State == model.TSStatePausedForApp:
		parts = append(parts, tsBuiltinStateText(st.Builtin))
	case !coreRunning:
		parts = append(parts, i18n.T("内核未运行"))
	default:
		if s := tsBuiltinStateText(st.Builtin); s != "" {
			parts = append(parts, s)
		}
	}
	if st.Builtin.Error != "" {
		parts = append(parts, st.Builtin.Error)
	}
	return strings.Join(parts, " · ")
}

// tailscaleBuiltinRow is the 「内置 Tailscale」 setting.
func (p *Page) tailscaleBuiltinRow(c *ui.Context, s model.Settings, st model.Status) {
	label := i18n.T("内置 Tailscale")
	running := st.Core == model.CoreRunning
	b := st.Tailscale.Builtin
	p.e.Kit.Row(c, label, tsBuiltinRowDesc(s.TailscaleBuiltin, st.Tailscale, running), func() {
		if u := b.LoginURL; s.TailscaleBuiltin.Enabled && b.State == model.TSStateNeedsLogin && u != "" {
			env.Button(c.Key("tsb-login"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("登录…"), OnClick: func() { _ = mygo.Shell.OpenExternal(u) }}).Tooltip(u)
		}
		configButton(c, label, func() {
			p.tsBuiltin.form = tsBuiltinFormFrom(s.TailscaleBuiltin)
			p.tsBuiltin.key = ""
			p.tsBuiltin.session++
			p.tsBuiltin.open = true
		})
		if flip(c, label, label, &s.TailscaleBuiltin.Enabled, p.saving) {
			p.save(s, "", nil)
		}
	})
}

// tsAuthKeyHint says of the Auth key where it is kept: a phone's store has
// another name on each system, so there it goes without one.
func tsAuthKeyHint(e *env.Env, set bool) string {
	switch {
	case e.Mobile && set:
		return i18n.T("已设置；保存在本机的安全存储中。已登录时不生效")
	case e.Mobile:
		return i18n.T("可选，代替浏览器登录；在 Tailscale 管理后台生成，保存在本机的安全存储中。已登录时不生效")
	case e.Mac && set:
		return i18n.T("已设置；保存在系统钥匙串中。已登录时不生效")
	case e.Mac:
		return i18n.T("可选，代替浏览器登录；在 Tailscale 管理后台生成，保存在系统钥匙串中。已登录时不生效")
	case set:
		return i18n.T("已设置；保存在系统凭据管理器中。已登录时不生效")
	}
	return i18n.T("可选，代替浏览器登录；在 Tailscale 管理后台生成，保存在系统凭据管理器中。已登录时不生效")
}

func (p *Page) tailscaleBuiltinDialog(c *ui.Context, s model.Settings, st model.Status) {
	d := &p.tsBuiltin
	if !d.open {
		return
	}
	e, k := p.e, env.Tokens(c)
	next, errs := d.form.apply(s.TailscaleBuiltin)
	b := st.Tailscale.Builtin
	keySet := e.API.TailscaleAuthKeySet()
	typed := strings.TrimSpace(d.key)
	saveKey := func() {
		if typed == "" {
			return
		}
		d.key = ""
		d.keyN++
		e.Run(func() error { return e.API.SetTailscaleAuthKey(typed) }, i18n.T("Auth key 已保存"))
	}
	save := func() {
		saveKey() // typed, and its own 保存 not pressed
		d.open = false
		if d.form != tsBuiltinFormFrom(s.TailscaleBuiltin) {
			s.TailscaleBuiltin = next
			p.save(s, i18n.T("内置 Tailscale 配置已保存"), nil)
		}
	}
	field := func(key string, text *string, label, hint, ph, errMsg string) (in ui.Element) {
		labeled(c, label, hint, func() { in = env.Input(c.Key(key), text, errMsg).Placeholder(ph).Label(label) })
		return in
	}
	env.Dialog(c.Key("tailscale-builtin"), &d.open, env.DialogOptions{Title: i18n.T("内置 Tailscale"), Width: 640,
		Unsaved: typed != "" || d.form != tsBuiltinFormFrom(s.TailscaleBuiltin),
		OK:      &env.Btn{Label: i18n.T("保存"), Disabled: len(errs) > 0 || p.saving, OnClick: save}}, func() {
		ui.Column(c.Key(d.session)).Gap(16).Children(func() {
			dialogNote(c, i18n.T("只有经过 Lanflow 的流量能访问 tailnet；别的设备无法经 tailnet 访问本机，Taildrop 和 Tailscale SSH 不可用。退出 Lanflow 即断开；Tailscale App 运行时内置节点会暂停。"))
			if s.TailscaleBuiltin.Enabled {
				if txt := tsBuiltinStateText(b); txt != "" {
					env.Text(c, env.TextBody, txt)
				}
				if u := b.LoginURL; b.State == model.TSStateNeedsLogin && u != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						env.Text(c, env.TextCaption, u).Font("monospace").TextColor(k.Muted).Shrink(1).MinWidth(0)
						env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("在浏览器中登录"), OnClick: func() { _ = mygo.Shell.OpenExternal(u) }})
					})
				}
				if b.Error != "" {
					errorText(c, b.Error)
				}
			}
			fieldColumns(c, func() {
				field("tsb-host", &d.form.hostname, i18n.T("设备名"), i18n.T("在 tailnet 中显示的名字；留空为「本机名-lanflow」"), b.Hostname, errs["host"])
				field("tsb-exit", &d.form.exitNode, i18n.T("出口节点"), i18n.T("可选：tailnet IP、设备名或 auto:any；只用于自定义规则中指向 LANFLOW-TAILSCALE 的流量"), "", errs["exit"])
			}, func() {
				env.AddressKeys(field("tsb-control", &d.form.controlURL, i18n.T("控制服务器"), i18n.T("可选：Headscale 等自建控制服务器的地址；留空使用 Tailscale 官方"), "https://controlplane.tailscale.com", errs["control"]))
				dialogSwitch(c, "tsb-routes", i18n.T("接受子网路由"), i18n.T("网段和拆分 DNS 域名在「Tailscale 兼容 › 配置…」中填写"), &d.form.acceptRoutes)
			})
			labeled(c, i18n.T("Auth key"), tsAuthKeyHint(e, keySet), func() {
				ui.Row(c.Key("tsb-key-" + strconv.Itoa(d.keyN))).Gap(8).AlignItems(ui.Center).Children(func() {
					ph := "tskey-auth-…"
					if keySet {
						ph = "••••••••"
					}
					ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
						if env.Input(c.Key("tsb-key"), &d.key, "").Password().Placeholder(ph).Label(i18n.T("Auth key")).Submitted() {
							saveKey()
						}
					})
					env.Button(c.Key("tsb-key-save"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("保存"), Disabled: typed == "", OnClick: saveKey}).Description(i18n.T("Auth key"))
					if keySet {
						env.Button(c.Key("tsb-key-clear"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("清除"), OnClick: func() {
							e.Run(func() error { return e.API.SetTailscaleAuthKey("") }, i18n.T("Auth key 已清除"))
						}})
					}
				})
			})
		})
	}, func() {
		if s.TailscaleBuiltin.Enabled || b.LoginName != "" {
			env.Button(c.Key("tsb-logout"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("退出登录…"), OnClick: func() {
				e.Confirm(i18n.T("退出内置 Tailscale 的登录？"), i18n.T("再次使用需要重新登录。原来的设备仍留在 tailnet 管理后台，可在那里删除。"), i18n.T("退出登录"), true, func() {
					e.Run(e.API.LogoutTailscale, i18n.T("已退出内置 Tailscale 的登录"))
				})
			}})
		}
	})
}
