package capture

import (
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// The root certificate: how it stands, and what the user does with it. macOS
// and Windows ask them as Lanflow installs and removes it; elsewhere they do
// that by hand, with the certificate exported.

// byHand reports whether the user has the system trust the root themselves.
func (p *Page) byHand() bool { return !p.e.Mac && !p.e.Windows }

// certBanner says what the root needs of the user.
func (p *Page) certBanner(c *ui.Context, st model.CaptureStatus, place env.BannerPlace) {
	e := p.e
	var title, msg, label string
	var do func()
	var n env.PermissionNote // where the system asks
	switch st.CA {
	case model.CANone, model.CAUntrusted:
		msg = i18n.T("还没有安装 Lanflow 根证书：解密需要系统信任它（只装在当前用户下，有效期 90 天，不能为银行、登录等域名和任何 IP 签发证书）。")
		if st.CA == model.CAUntrusted {
			msg = i18n.T("系统尚未信任 Lanflow 根证书（可能取消了授权，或被设备管理策略禁止）。")
		}
		label, do, n = i18n.T("安装根证书"), p.installCert, e.PermissionNote(env.PermissionUse{ID: perm.Certificate})
		if p.asking(perm.RemoveCertificate) || p.asking(perm.RegenerateCertificate) || p.asking(perm.CleanCertificates) {
			n = env.PermissionNote{} // what is waited for is that
		}
		if p.byHand() {
			title, msg = i18n.T("解密需要系统信任 Lanflow 根证书。"), p.installSteps()
			label, do = i18n.T("导出证书…"), p.exportCA
		}
	case model.CAExpiring:
		msg = i18n.T("根证书 7 天内过期，请重新生成。")
		label, do, n = i18n.T("重新生成"), p.regenerateCert, e.PermissionOpNote(perm.RegenerateCertificate)
	case model.CARetired:
		msg = retiredText(st, time.Now())
		label, do, n = i18n.T("移除…"), func() { e.RunPermissionOp(perm.RemoveCertificate) }, e.PermissionOpNote(perm.RemoveCertificate)
		if p.byHand() {
			title, msg, do = msg, p.removeSteps(), nil
		}
	}
	var actions func()
	if do != nil {
		n = askNote(n, msg, label, do)
		msg, actions = n.Text, func() { env.PermissionButton(c, n) }
	}
	env.NoteBannerSlot(c.Key("ca"), msg != "", place, "warn", title, msg, actions)
}

// askNote is a banner's msg and its button, which does do. While the system's
// prompt is waited for n has the words, and another click calls it off; while
// what follows is under way a click does nothing.
func askNote(n env.PermissionNote, msg, label string, do func()) env.PermissionNote {
	n.Button = label
	if n.Waiting {
		return n
	}
	n.Text, n.OnTap = msg, do
	if n.Busy {
		n.OnTap = nil
	}
	return n
}

// asking reports whether op is under way for this window.
func (p *Page) asking(op app.PermissionOp) bool { return p.e.PermissionOpNote(op).Busy }

// leftoverBanner has the roots of before removed.
func (p *Page) leftoverBanner(c *ui.Context, st model.CaptureStatus, place env.BannerPlace) {
	e, count := p.e, len(st.LeftoverRoots)
	n := askNote(e.PermissionOpNote(perm.CleanCertificates), i18n.Tn(count, "系统信任库中还有 %d 个旧版 Lanflow 根证书。", count), i18n.T("清理旧证书"), e.CleanCertificates)
	env.BannerSlot(c.Key("leftover"), count > 0, place, "warn", n.Text, func() { env.PermissionButton(c, n) })
}

// retiredText is why the root has no key.
func retiredText(st model.CaptureStatus, now time.Time) string {
	switch used := st.Settings.LastDisabled; {
	case now.After(st.CAExpires):
		return i18n.T("抓包根证书已过期，私钥已删除。系统里还留着对它的信任。")
	case !used.IsZero() && now.Sub(used) > 7*24*time.Hour:
		return i18n.T("抓包根证书 7 天没用，私钥已删除。系统里还留着对它的信任。")
	}
	return i18n.T("抓包根证书的私钥已删除。系统里还留着对它的信任。")
}

func (p *Page) installSteps() string {
	if p.e.Linux {
		return i18n.T("Debian、Ubuntu：把导出的证书放进 /usr/local/share/ca-certificates，运行 sudo update-ca-certificates。\nFedora：放进 /etc/pki/ca-trust/source/anchors，运行 sudo update-ca-trust。")
	}
	return i18n.T("安装描述文件后，还要在「证书信任设置」里打开。")
}

func (p *Page) removeSteps() string {
	if p.e.Linux {
		return i18n.T("删除当时放进去的证书文件，再运行 sudo update-ca-certificates 或 sudo update-ca-trust。")
	}
	return i18n.T("在系统设置的「VPN 与设备管理」里移除描述文件。")
}

// certMenu has what else can be done with the root.
func (p *Page) certMenu(m *ui.Menu, st model.CaptureStatus) {
	e, hand := p.e, p.byHand()
	none, retired := st.CA == model.CANone, st.CA == model.CARetired
	if env.Item(m, i18n.T("导出根证书…")).Disabled(retired || none && !hand).Chosen() {
		p.exportCA()
	}
	if env.Item(m, i18n.T("重新生成根证书…")).Disabled(none || p.asking(perm.RegenerateCertificate)).Chosen() {
		p.regenerateCert()
	}
	if hand {
		if env.DeleteItem(m, i18n.T("删除根证书私钥…")).Disabled(none || retired).Chosen() {
			e.Confirm(i18n.T("删除根证书私钥？"), i18n.T("解密会关闭。再次开启需要重新生成根证书，并让系统信任。"), i18n.T("删除"), true,
				func() {
					e.Try(i18n.T("根证书私钥没有删除"), e.API.RemoveCACert, e.SayElsewhere(i18n.T("已删除根证书私钥"), env.Capture))
				})
		}
		return
	}
	if env.DeleteItem(m, i18n.T("移除根证书并删除私钥…")).Disabled(none || retired || p.asking(perm.RemoveCertificate)).Chosen() {
		e.Confirm(i18n.T("移除根证书？"), i18n.T("关闭解密，从系统信任中移除根证书，并删除私钥。再次开启需要重新安装。"), i18n.T("移除"), true,
			func() { p.runCertOp(perm.RemoveCertificate, e.SayElsewhere(i18n.T("已移除根证书"), env.Capture)) })
	}
}

func (p *Page) regenerateCert() {
	e := p.e
	body := i18n.T("会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。系统会要求登录密码，可能询问两次。")
	switch {
	case p.byHand():
		body = i18n.T("旧根证书的私钥会删除，解密会关闭。新证书要重新导出，并让系统信任。")
	case e.Windows:
		body = i18n.T("会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。系统会要求确认，可能询问两次。")
	}
	e.Confirm(i18n.T("重新生成根证书？"), body, i18n.T("重新生成"), false,
		func() {
			// The page looks as it did: say it.
			done := func() { e.Toast(i18n.T("已重新生成根证书"), false) }
			if p.byHand() {
				e.Try(i18n.T("根证书没有重新生成"), e.API.RegenerateCA, done)
				return
			}
			p.runCertOp(perm.RegenerateCertificate, done)
		})
}

// installCert has the user trust the root.
func (p *Page) installCert() {
	e := p.e
	e.WithPermission(env.PermissionWork{Name: "capture-certificate", Do: e.API.InstallCACert, Done: func(err error) {
		if _, refused := app.AuthNeeded(err); err != nil && !refused { // else the banner stays, and says it
			e.Failed(i18n.T("根证书没有安装"), err)
		}
	}})
}

// runCertOp does op, for which the page has asked already. done is told once
// all of it went through.
func (p *Page) runCertOp(op app.PermissionOp, done func()) {
	p.e.RunConfirmedOp(op, done)
}
