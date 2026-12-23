package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneTouchTargetsNetStats: everything a finger taps on 网络 › DNS and
// 统计 is at least env.TouchSize each way, on a 360 wide screen, in both
// looks and languages. The segments of a segmented control are the one
// exception (docs/phone-ui.md): 32 to 34 high in a track of 38 or 40.
func TestPhoneTouchTargetsNetStats(t *testing.T) {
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
				click(t, tt, "DNS")
				tt.Frame()
				click(t, tt, i18n.T("查询"))
				settleFrames(tt)
				touchable(t, tt, "DNS")
				for _, l := range []string{"清除 DNS 缓存", "清除 Fake-IP 缓存"} {
					if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T(l)); !ok {
						t.Errorf("no row %q", l)
					}
				}

				s.navigate(env.Stats, "")
				settleFrames(tt)
				touchable(t, tt, "stats")
				// The metric is under the chart's title.
				title, ok1 := tt.Find(i18n.T("今天（按小时）"))
				metric, ok2 := tt.Access(i18n.T("统计指标"))
				if !ok1 || !ok2 || metric.Bounds.Y < title.Y+title.H {
					t.Errorf("metric not under the title: %+v %+v", title, metric.Bounds)
				}
				click(t, tt, i18n.T("按请求数"))
				settleFrames(tt)
				// The 域名 dimension adds the 完整主机名 check box.
				click(t, tt, i18n.T("域名"))
				settleFrames(tt)
				if _, ok := tt.AccessByRole(ui.RoleCheckBox, i18n.T("完整主机名")); !ok {
					t.Fatalf("no check box: %q", tt.Texts())
				}
				touchable(t, tt, "stats domain")
				// A chosen bar of the month adds its line, with its buttons.
				click(t, tt, i18n.T("本月"))
				settleFrames(tt)
				plot, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("最近 30 天"))
				if !ok {
					t.Fatalf("no chart: %q", tt.Texts())
				}
				tapAt(tt, ui.Rect{X: plot.Bounds.X + plot.Bounds.W - 4, Y: plot.Bounds.Y, W: 2, H: plot.Bounds.H})
				settleFrames(tt)
				if _, ok := tt.Access(i18n.T("清除选择")); !ok {
					t.Fatalf("no chosen bar: %q", tt.Texts())
				}
				touchable(t, tt, "stats bar")
				for _, txt := range tt.Texts() {
					if r, ok := tt.Find(txt); ok && r.X+r.W > 360+1 {
						if !inStrip(txt) {
							t.Errorf("%q runs off the screen: %+v", txt, r)
						}
					}
				}
			})
		}
	}
}

// inStrip: the 统计 dimensions scroll sideways.
func inStrip(s string) bool {
	for _, l := range []string{"设备", "域名", "进程", "规则", "代理|统计", "地区", "入站"} {
		if s == i18n.T(l) || strings.HasPrefix(l, s) {
			return true
		}
	}
	return false
}

func settleFrames(tt *ui.Tester) {
	tt.Advance(time.Second)
	for range 4 {
		tt.Frame()
	}
}

// touchable reports the elements a finger taps that are under
// env.TouchSize. A search field's box, not the input inside it, takes the
// tap: it is checked by tapping 21 above and below its middle.
func touchable(t *testing.T, tt *ui.Tester, where string) {
	t.Helper()
	var fields []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		switch a.Role {
		case ui.RoleButton, ui.RoleLink, ui.RoleCheckBox, ui.RoleSwitch, ui.RoleRadio, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleMenuButton, ui.RoleTextField, ui.RoleSearch:
		default:
			continue
		}
		if a.Bounds.W == 0 || a.Bounds.H == 0 {
			continue
		}
		if a.Search {
			fields = append(fields, a)
			continue
		}
		if a.Bounds.H < env.TouchSize-0.5 || a.Bounds.W < env.TouchSize-0.5 {
			t.Errorf("%s: %v %q is %+v", where, a.Role, a.Name, a.Bounds)
		}
	}
	for _, f := range fields {
		for _, dy := range []float32{-21, 21} {
			tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2+dy)
			tt.Frame()
			now, _ := tt.AccessByRole(f.Role, f.Name)
			if !now.Focused {
				t.Errorf("%s: %q does not take a tap %v from its middle", where, f.Name, dy)
			}
			tt.ClickAt(180, f.Bounds.Y-60)
			tt.Frame()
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
	tt := ui.NewTester(s.View, MinWidth, MinHeight)
	s.navigate(env.Net, "")
	tt.Frame()
	y := map[float32]string{}
	for _, k := range []string{"网络接口", "Wi-Fi 名称", "局域网 IP", "网关", "系统 DNS", "IPv6"} {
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
