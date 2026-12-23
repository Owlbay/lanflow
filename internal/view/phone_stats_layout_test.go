package view

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneTouchTargetsStats: everything a finger taps on 统计 is at least
// env.TouchSize each way, on a 360 wide screen, in both looks and
// languages. The segments of a segmented control are the one exception
// (docs/phone-ui.md): 32 to 34 high in a track of 38 or 40.
func TestPhoneTouchTargetsStats(t *testing.T) {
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
