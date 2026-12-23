package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneTouchTargetsNet: everything a finger taps on 网络 › DNS is at
// least env.TouchSize each way, on a 360 wide screen, in both looks and
// languages. The segments of a segmented control are the one exception
// (docs/phone-ui.md): 32 to 34 high in a track of 38 or 40.
func TestPhoneTouchTargetsNet(t *testing.T) {
	t.Cleanup(func() {
		mobile.SetLook(mobile.Automatic)
		i18n.SetLang(i18n.ZH)
	})
	for _, look := range []struct {
		name string
		l    mobile.Look
	}{{"cupertino", mobile.Cupertino}, {"material", mobile.Material}} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			t.Run(look.name+"-"+lang, func(t *testing.T) {
				mobile.SetLook(look.l)
				i18n.SetLang(lang)
				_, s, tt := newPhoneTest(t)
				// Tall enough that no scroll container cuts an element.
				tt.SetSize(360, 2400)

				s.navigate(env.Net, "")
				tt.Frame()
				click(t, tt, i18n.T("DNS 查询"))
				tt.Frame()
				click(t, tt, i18n.T("查询"))
				settleFrames(tt)
				touchable(t, tt, "DNS")
				for _, l := range []string{"清除 DNS 缓存", "清除 Fake-IP 缓存"} {
					if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T(l)); !ok {
						t.Errorf("no row %q", l)
					}
				}
			})
		}
	}
}

// longIPv6API is the fake with a full-length public IPv6 address.
type longIPv6API struct{ *fake.Fake }

const longIPv6 = "2408:8207:78a1:3c50:9d4e:b7a2:5f13:c8e6"

func (a longIPv6API) NetInfo() model.NetInfo {
	n := a.Fake.NetInfo()
	n.IPv6 = longIPv6
	return n
}

// TestLocalNetworkOnePairALine: 本机网络 has one pair a line, and the
// smallest English window shows the whole IPv6 address.
func TestLocalNetworkOnePairALine(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	s := New(longIPv6API{fake.NewInstant()}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	// Tall enough that no scroll container cuts an element.
	tt := ui.NewTester(s.View, MinWidth, 2*MinHeight)
	s.navigate(env.Net, "")
	tt.Frame()
	y := map[float32]string{}
	for _, k := range []string{"网络接口", "局域网 IP", "网关", "系统 DNS", "IPv6"} {
		r, ok := tt.Find(i18n.T(k))
		if !ok {
			t.Fatalf("no %q: %q", k, tt.Texts())
		}
		if other, taken := y[r.Y]; taken {
			t.Errorf("%q shares its line with %q", k, other)
		}
		y[r.Y] = k
	}
	// The whole address on one line, or wrapped onto more: never cut.
	info, ok := tt.Access(longIPv6)
	if !ok || info.Bounds.W == 0 || info.Bounds.X+info.Bounds.W > MinWidth {
		t.Fatalf("IPv6 %+v (%v): %q", info.Bounds, ok, tt.Texts())
	}
	t.Logf("IPv6 %+v", info.Bounds)
}

// TestPhoneDNSWithKeyboard: with the keyboard up, the name, the record
// type and 查询 keep their height, and return shows the result above the
// keyboard.
func TestPhoneDNSWithKeyboard(t *testing.T) {
	t.Cleanup(func() {
		mobile.SetLook(mobile.Automatic)
		i18n.SetLang(i18n.ZH)
	})
	for _, sc := range []struct {
		look      mobile.Look
		w, h      int
		top, keys float32
	}{
		{mobile.Cupertino, 390, 844, 47, 336},
		{mobile.Material, 360, 780, 24, 300},
		{mobile.Material, 360, 780, 24, 330},
	} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			t.Run(fmt.Sprintf("%d-%v-%s", sc.w, sc.keys, lang), func(t *testing.T) {
				mobile.SetLook(sc.look)
				i18n.SetLang(lang)
				_, s, tt := newPhoneTest(t)
				tt.SetSize(sc.w, sc.h)
				tt.SetInsets(sc.top, 0, 0, 0)
				s.navigate(env.Net, "")
				tt.Frame()
				click(t, tt, i18n.T("DNS 查询"))
				tt.Frame()
				in, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("域名或 Fake-IP"))
				if !ok {
					t.Fatalf("no input: %q", tt.Texts())
				}
				tapAt(tt, in.Bounds)
				tt.SetInsets(sc.top, 0, sc.keys, 0)
				settleFrames(tt)
				tt.Key(0, ui.KeyEnter)
				settleFrames(tt)
				shown := float32(sc.h) - sc.keys
				inside := func(what string, b ui.Rect, high float32) {
					t.Helper()
					if b.H < high-0.5 || b.Y+b.H > shown+0.5 {
						t.Errorf("%s: %+v, the keyboard starts at %v", what, b, shown)
					}
				}
				for _, e := range []struct {
					role ui.Role
					name string
				}{{ui.RoleTextField, "域名或 Fake-IP"}, {ui.RolePopUpButton, "记录类型"}, {ui.RoleButton, "查询"}} {
					a, ok := tt.AccessByRole(e.role, i18n.T(e.name))
					if !ok {
						a, ok = tt.Access(i18n.T(e.name))
					}
					if !ok {
						t.Fatalf("no %s", e.name)
					}
					inside(e.name, a.Bounds, env.TouchSize)
				}
				head := ""
				for _, txt := range tt.Texts() {
					if strings.Contains(txt, "NOERROR") {
						head = txt
					}
				}
				if head == "" {
					t.Fatalf("no result: %q", tt.Texts())
				}
				a, _ := tt.Access(head)
				inside("result head", a.Bounds, 12)
				a, ok = tt.Access("142.250.196.68")
				if !ok {
					t.Fatalf("no answer: %q", tt.Texts())
				}
				inside("answer", a.Bounds, 12)
			})
		}
	}
}
