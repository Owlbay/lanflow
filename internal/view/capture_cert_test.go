package view

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// certAPI answers for the system when it asks about the root: nil agrees.
type certAPI struct {
	*fake.Fake
	say error
	ops []app.PermissionOp
}

func (a *certAPI) RunPermissionOp(op app.PermissionOp) error {
	a.ops = append(a.ops, op)
	if a.say != nil {
		return a.say
	}
	return a.Fake.RunPermissionOp(op)
}

// certShell is the window of the computer opts names, on 抓包.
func certShell(t *testing.T, opts Options) (*certAPI, *Shell, *ui.Tester) {
	t.Helper()
	opts.Sync = true
	api := &certAPI{Fake: fake.NewInstant()}
	s := New(api, opts)
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.navigate(env.Capture, "")
	settle(tt)
	return api, s, tt
}

func retire(api *fake.Fake, tt *ui.Tester) {
	api.SetCaptureCA(model.CARetired, time.Now().Add(80*24*time.Hour), time.Now().Add(-8*24*time.Hour))
	settle(tt)
}

const retiredBanner = "抓包根证书 7 天没用，私钥已删除。系统里还留着对它的信任。"

// TestCertRetired: the page says that the trust stayed and has it removed once
// the user has said yes twice, to us and to the system. Until then the banner
// stays, and nothing says that it was removed.
func TestCertRetired(t *testing.T) {
	for _, opts := range []Options{{Mac: true}, {Windows: true}} {
		api, _, tt := certShell(t, opts)
		retire(api.Fake, tt)
		if !tt.HasText(retiredBanner) || tt.HasText("安装根证书") {
			t.Fatalf("%q", tt.Texts())
		}
		for _, say := range []error{app.ErrAuthCanceled, errors.New("没有移除，系统仍信任这张根证书。"), nil} {
			api.say = say
			click(t, tt, "移除…")
			settle(tt)
			if panel, _ := panelOf(tt); panel == nil || panel.label != "移除抓包根证书" || !tt.HasText("从系统信任中移除这张根证书。系统会要求确认。") {
				t.Fatalf("no question: %q", tt.Texts())
			}
			click(t, tt, "移除")
			settle(tt)
			pass(tt, time.Second)
			if got := tt.HasText(retiredBanner); got != (say != nil) {
				t.Fatalf("%v: the banner shows %v: %q", say, got, tt.Texts())
			}
			said := strings.Join(tt.Texts(), "\n")
			failed := say != nil && say != app.ErrAuthCanceled
			if say != nil && strings.Contains(said, "没有移除") != failed || strings.Contains(said, "已移除") {
				t.Fatalf("%v: %q", say, tt.Texts())
			}
		}
		if len(api.ops) != 3 || api.ops[2] != perm.RemoveCertificate {
			t.Fatalf("ran %v", api.ops)
		}
	}
}

// Why there is no key, as far as that is so.
func TestCertRetiredWhy(t *testing.T) {
	now := time.Now()
	for want, x := range map[string]struct{ expires, used time.Time }{
		retiredBanner: {now.Add(time.Hour), now.Add(-8 * 24 * time.Hour)},
		"抓包根证书已过期，私钥已删除。系统里还留着对它的信任。": {now.Add(-time.Hour), now.Add(-8 * 24 * time.Hour)},
		"抓包根证书的私钥已删除。系统里还留着对它的信任。":    {now.Add(time.Hour), now.Add(-time.Hour)},
	} {
		api, _, tt := certShell(t, Options{Mac: true})
		api.SetCaptureCA(model.CARetired, x.expires, x.used)
		settle(tt)
		if !tt.HasText(want) {
			t.Errorf("no %s: %q", want, tt.Texts())
		}
	}
}

// TestCertNotice: 移除… of the notification asks the same, and where Lanflow
// cannot remove it leads to the page that says how.
func TestCertNotice(t *testing.T) {
	for _, opts := range []Options{{Mac: true}, {Windows: true}, {Linux: true}} {
		api, s, tt := certShell(t, opts)
		retire(api.Fake, tt)
		s.navigate(env.Overview, "")
		settle(tt)
		s.noticeAction(app.NewNotice(app.EvCertExpired, "x", ""), app.ActRemoveCert)()
		settle(tt)
		if opts.Linux {
			if panel, _ := panelOf(tt); panel != nil || s.Page() != env.Capture {
				t.Fatalf("on %s: %q", s.Page(), tt.Texts())
			}
			continue
		}
		click(t, tt, "移除")
		settle(tt)
		if st := api.CaptureStatus(); st.CA != model.CANone {
			t.Fatalf("%+v: %s", opts, st.CA)
		}
	}
}

// TestCertRetiredWhileOff: with 抓包 turned off the page still says that the
// trust stayed, for the notification leads here, and nothing else of the root.
func TestCertRetiredWhileOff(t *testing.T) {
	for name, x := range map[string]struct {
		opts Options
		do   string
	}{
		"Mac":   {Options{Mac: true}, "移除…"},
		"Linux": {Options{Linux: true}, "删除当时放进去的证书文件"},
		"iPad":  {Options{Mobile: true}, "VPN 与设备管理"},
	} {
		api, s, tt := certShell(t, x.opts)
		if err := app.EditSettings(api, func(set *model.Settings) { set.CaptureEnabled = false }); err != nil {
			t.Fatal(err)
		}
		for _, ca := range []model.CAState{model.CANone, model.CAUntrusted, model.CAExpiring, model.CATrusted} {
			api.SetCaptureCA(ca, time.Time{}, time.Time{})
			settle(tt)
			if said := strings.Join(tt.Texts(), "\n"); strings.Contains(said, "根证书") || !strings.Contains(said, "抓包未启用") {
				t.Fatalf("%s, %s: %q", name, ca, said)
			}
		}
		retire(api.Fake, tt)
		s.noticeAction(app.NewNotice(app.EvCertExpired, "x", ""), app.ActRemoveCert)()
		settle(tt)
		if said := strings.Join(tt.Texts(), "\n"); !strings.Contains(said, retiredBanner) || !strings.Contains(said, x.do) || !strings.Contains(said, "抓包未启用") {
			t.Fatalf("%s: %q", name, said)
		}
	}
}

// TestCertMenuSaysWhatWentThrough: 已移除 and 已重新生成 come once all of it is
// done, and a prompt that was closed says nothing.
func TestCertMenuSaysWhatWentThrough(t *testing.T) {
	const partly = "系统已不再信任根证书，但证书还留在钥匙串里：locked"
	for _, x := range []struct {
		item, ok, done string
		op             app.PermissionOp
		told           bool // the page does not show that it went through
	}{
		{"移除根证书并删除私钥…", "移除", "已移除根证书", perm.RemoveCertificate, false},
		{"重新生成根证书…", "重新生成", "已重新生成根证书", perm.RegenerateCertificate, true},
	} {
		for _, say := range []error{nil, app.ErrAuthCanceled, errors.New(partly)} {
			api, s, tt := certShell(t, Options{Mac: true})
			api.say = say
			headerMenu(x.item)(t, nil, s, tt)
			settle(tt)
			click(t, tt, x.ok)
			settle(tt)
			if len(api.ops) != 1 || api.ops[0] != x.op {
				t.Fatalf("%s ran %v", x.item, api.ops)
			}
			if tt.HasText(x.done) != (say == nil && x.told) || tt.HasText(partly) != (say != nil && say != app.ErrAuthCanceled) {
				t.Errorf("%s, %v: %q", x.item, say, tt.Texts())
			}
		}
	}
}

// TestCertByHand: where the user has the system trust the root, the page has
// the certificate exported and says what to do with it, there and back.
func TestCertByHand(t *testing.T) {
	for name, x := range map[string]struct {
		opts    Options
		in, out string
	}{
		"Linux": {Options{Linux: true}, "sudo update-ca-certificates", "删除当时放进去的证书文件"},
		"iPad":  {Options{Mobile: true}, "证书信任设置", "VPN 与设备管理"},
	} {
		api, s, tt := certShell(t, x.opts)
		api.SetCaptureCA(model.CANone, time.Time{}, time.Time{})
		settle(tt)
		if !tt.HasText("导出证书…") || !strings.Contains(strings.Join(tt.Texts(), "\n"), x.in) {
			t.Fatalf("%s, none: %q", name, tt.Texts())
		}
		retire(api.Fake, tt)
		if !tt.HasText(retiredBanner) || tt.HasText("移除…") || !strings.Contains(strings.Join(tt.Texts(), "\n"), x.out) {
			t.Fatalf("%s, retired: %q", name, tt.Texts())
		}
		click(t, tt, "更多")
		if err := tt.ChooseMenuItem("导出根证书…"); err == nil {
			t.Fatalf("%s: a certificate without a key can be exported", name)
		}
		tt.CloseMenu()
		api.SetCaptureCA(model.CATrusted, time.Time{}, time.Time{})
		settle(tt)
		headerMenu("删除根证书私钥…")(t, nil, s, tt)
		tt.Frame()
		if tt.HasText("移除根证书？") || !tt.HasText("删除根证书私钥？") {
			t.Fatalf("%s: %q", name, tt.Texts())
		}
	}
}
