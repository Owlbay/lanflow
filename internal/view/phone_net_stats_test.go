package view

import (
	"fmt"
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
				click(t, tt, "DNS")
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

// manyRoutesAPI is the fake whose traffic went through long-named nodes,
// DIRECT and REJECT.
type manyRoutesAPI struct{ *fake.Fake }

func (a manyRoutesAPI) TrafficStats(rangeKey string) model.TrafficStats {
	st := a.Fake.TrafficStats(rangeKey)
	var routes []model.StatsRouteTraffic
	for i, n := range []string{
		"🇭🇰 香港 IEPL 专线 01 · 流媒体解锁 x2.0", "🇯🇵 Japan Tokyo Premium BGP 03",
		"🇸🇬 新加坡 原生住宅 IP 02（高速）", "🇺🇸 United States Los Angeles GIA 05",
		"🇹🇼 台湾 家宽 动态 04", "DIRECT", "REJECT",
	} {
		v := int64(10-i) << 24
		routes = append(routes, model.StatsRouteTraffic{Route: n, Upload: v / 8, Download: v, Requests: int64(1000 - i)})
	}
	for i := range st.Series {
		st.Series[i].Routes = routes
	}
	return st
}

// TestPhoneStatsChosenBarFits: the chart's card grows with the legend and
// the chosen bar's summary, and the bars stay inside it, above the
// dimensions.
func TestPhoneStatsChosenBarFits(t *testing.T) {
	t.Cleanup(func() {
		mobile.SetLook(mobile.Automatic)
		i18n.SetLang(i18n.ZH)
	})
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			for _, w := range []int{360, 390} {
				t.Run(fmt.Sprintf("%v-%s-%d", look, lang, w), func(t *testing.T) {
					mobile.SetLook(look)
					i18n.SetLang(lang)
					s := New(manyRoutesAPI{fake.NewInstant()}, Options{Mobile: true, Sync: true})
					t.Cleanup(s.Close)
					tt := ui.NewTester(s.View, w, 2400)
					s.navigate(env.Stats, "")
					settleFrames(tt)
					click(t, tt, i18n.T("本月"))
					settleFrames(tt)
					chart := func() ui.Rect {
						a, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("最近 30 天"))
						if !ok {
							t.Fatalf("no chart: %q", tt.Texts())
						}
						return a.Bounds
					}
					p := chart()
					tapAt(tt, ui.Rect{X: p.X + p.W - 4, Y: p.Y, W: 2, H: p.H})
					settleFrames(tt)
					if _, ok := tt.Access(i18n.T("按小时查看今天")); !ok {
						t.Fatalf("today not chosen: %q", tt.Texts())
					}
					p = chart()
					dim, ok := tt.AccessByRole(ui.RoleTabList, i18n.T("统计维度"))
					if !ok {
						t.Fatal("no dimensions")
					}
					// The card's padding and the gap to the dimensions.
					if p.H < 96-0.5 || p.Y+p.H > dim.Bounds.Y-env.PhoneGap/2 {
						t.Errorf("plot %+v, dimensions %+v", p, dim.Bounds)
					}
				})
			}
		}
	}
}
