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

// TestPhoneTouchTargetsStats: everything a finger taps on 统计 is at least
// env.TouchSize each way, on a 360 wide screen, in both looks and
// languages.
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
				_, s, tt := newPhoneSketch(t)
				// Tall enough that no scroll container cuts an element.
				tt.SetSize(360, 2400)

				s.navigate(env.Stats, "")
				settleFrames(tt)
				check := func(where string) {
					t.Helper()
					touchable(t, tt, where)
					s.phoneScroll(env.Stats).Y = 0 // the search went to the top
					settleFrames(tt)
				}
				check("stats")
				// The metric and the reset are in the top bar's ⋯.
				click(t, tt, i18n.T("更多"))
				settleFrames(tt)
				click(t, tt, i18n.T("按请求数"))
				settleFrames(tt)
				// The 域名 dimension adds the 完整主机名 check box.
				click(t, tt, i18n.T("域名"))
				settleFrames(tt)
				if _, ok := tt.AccessByRole(ui.RoleCheckBox, i18n.T("完整主机名")); !ok {
					t.Fatalf("no check box: %q", tt.Texts())
				}
				check("stats domain")
				// A chosen bar of the month adds its line, with its buttons.
				click(t, tt, i18n.T("本月|短"))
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

// datedAPI is manyRoutesAPI whose last bar is of the day last, or of its last
// hour, and every bar of the same traffic: how long a reading is does not depend
// on the day the test runs.
type datedAPI struct {
	manyRoutesAPI
	last               time.Time
	down, up, requests int64
}

func (a datedAPI) TrafficStats(rangeKey string) model.TrafficStats {
	st := a.manyRoutesAPI.TrafficStats(rangeKey)
	for i := range st.Series {
		pt := &st.Series[i]
		if back := len(st.Series) - 1 - i; st.Hourly {
			pt.Time = a.last.Add(time.Duration(23-back) * time.Hour)
		} else {
			pt.Time = a.last.AddDate(0, 0, -back)
		}
		pt.Download, pt.Upload, pt.Requests = a.down, a.up, a.requests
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
					tt := newSketchTester(t, s.View, w, 2400)
					s.navigate(env.Stats, "")
					settleFrames(tt)
					click(t, tt, i18n.T("本月|短"))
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
					dim, ok := tt.AccessByRole(ui.RoleRadioGroup, i18n.T("统计维度"))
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

// TestPhoneStatsReadingInTitle: no empty line waits under the chart's title for
// a bar's reading. The reading shows whole in the title's place, clear of the
// legend and of the cross, and nothing moves as it comes and goes. Enlarged, it
// has no room there: it is on a line of its own under the title, as large as the
// system asks for.
func TestPhoneStatsReadingInTitle(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{360, 390} {
			for _, scale := range []float32{1, 1.3, 1.5, 2} {
				for _, tc := range []struct {
					metric, rng string
					at          float32 // the bar, of the plot's width
				}{
					{"流量", "今天", 10.5 / 24}, {"流量", "本月|短", 29.5 / 30}, {"流量", "本月|短", 14.5 / 30},
					{"请求", "本月|短", 29.5 / 30}, {"请求", "本月|短", 14.5 / 30},
				} {
					rng := tc.rng
					today := tc.at == 29.5/30 // the month's last bar
					t.Run(fmt.Sprintf("%s-%d-%v-%s-%s-%.2f", lang, w, scale, tc.metric, rng, tc.at), func(t *testing.T) {
						i18n.SetLang(i18n.ZH) // for the menu: in English a tab is More too
						s := New(datedAPI{manyRoutesAPI{fake.NewInstant()}, time.Date(2026, 12, 28, 0, 0, 0, 0, time.Local), 1288 << 20, 143 << 20, 673}, Options{Mobile: true, Sync: true})
						t.Cleanup(s.Close)
						tt := newSketchTester(t, s.View, w, 3200)
						tt.SetPreferences(ui.Preferences{TextScale: scale})
						s.navigate(env.Stats, "")
						settleFrames(tt)
						if tc.metric == "请求" {
							click(t, tt, i18n.T("更多"))
							settleFrames(tt)
							click(t, tt, i18n.T("按请求数"))
							settleFrames(tt)
						}
						i18n.SetLang(lang)
						tt.Frame()
						click(t, tt, i18n.T(rng))
						settleFrames(tt)
						name := i18n.T(tc.metric)
						if rng != "今天" {
							name = i18n.T("最近 30 天")
						}
						// The chart: its title and a bar's reading, nil where
						// there is none, the top of its legend and its bars.
						look := func() (title, reading *laidOut, legend float32, plot ui.Rect) {
							a, ok := tt.AccessByRole(ui.RoleGroup, name)
							if !ok {
								t.Fatalf("no chart: %q", tt.Texts())
							}
							all := layoutOf(tt)
							for _, e := range all {
								switch {
								case e.box.Y >= a.Bounds.Y:
								case e.text == name:
									title = e
								case strings.Contains(e.text, "↓") && strings.Contains(e.text, "↑"):
									reading = e
								case e.text == i18n.T("直连") || strings.Contains(e.text, "IEPL"):
									if legend == 0 || e.box.Y < legend {
										legend = e.box.Y
									}
								}
							}
							return title, reading, legend, a.Bounds
						}
						title, reading, legend, plot := look()
						if title == nil || reading != nil || legend == 0 {
							t.Fatalf("title %v, reading %v, legend at %v", title, reading, legend)
						}
						if gap := legend - title.box.Y - title.box.H; gap < 0 || scale == 1 && gap > 12 {
							t.Errorf("%v between the title and the legend", gap)
						}
						top := title.box.Y - 14 // the card's padding
						same := func(when string) {
							t.Helper()
							if _, _, l, p := look(); l != legend || p != plot {
								t.Errorf("%s: the legend from %v to %v, the bars from %+v to %+v", when, legend, l, plot, p)
							}
						}
						read := func(when string) {
							t.Helper()
							same(when)
							title, r, _, _ := look()
							if r == nil || (title == nil) != (scale == 1) {
								t.Fatalf("%s: title %v, reading %v", when, title, r)
							}
							cross := plot.X + plot.W - env.TouchSize
							right, above := cross, top
							if title != nil {
								right, above = plot.X+plot.W, title.box.Y+title.box.H
							}
							if r.cut || r.box.X < plot.X || r.box.X+r.box.W > right || r.box.Y+r.box.H > legend || r.box.Y < above {
								t.Errorf("%s: the reading %q at %+v, the legend at %v", when, r.text, r.box, legend)
							}
							want := 13 * scale // env.TextCaption's
							if when == "kept" && today && tc.metric == "请求" && scale == 1 {
								want = 11 // env.TextMini's: the way to today's hours needs the room
							}
							if r.size < want-0.01 {
								t.Errorf("%s: the reading is %v large, want %v", when, r.size, want)
							}
							link, ok := tt.Access(i18n.T("按小时查看今天"))
							if b := link.Bounds; when == "kept" && today && (!ok || b.X+b.W > cross || b.H < env.TouchSize-0.5) {
								t.Errorf("%s: 按小时查看今天 at %+v (%v)", when, b, ok)
							}
						}
						x, y := plot.X+plot.W*tc.at, plot.Y+plot.H/2
						tt.FingerDown(x, y)
						settleFrames(tt)
						read("held")
						tt.FingerUp(x, y)
						settleFrames(tt)
						read("kept")
						click(t, tt, i18n.T("清除选择"))
						settleFrames(tt)
						same("cleared")
						if title, reading, _, _ := look(); title == nil || reading != nil {
							t.Errorf("cleared: title %v, reading %v", title, reading)
						}
					})
				}
			}
		}
	}
}

// TestPhoneStatsReadingTwoLines: on the narrowest phone a bar's reading has two
// lines at most and stays off the legend, whatever the day and the traffic. A
// long one is smaller, but no smaller than env.TextMini.
func TestPhoneStatsReadingTwoLines(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	const mb = 1 << 20
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, last := range []time.Time{
			time.Date(2026, 12, 28, 0, 0, 0, 0, time.Local), // two digits, and wide in English
			time.Date(2026, 6, 9, 0, 0, 0, 0, time.Local),
			time.Date(2026, 2, 28, 0, 0, 0, 0, time.Local),
		} {
			for _, v := range [][3]int64{ // download, upload, requests
				{140 * mb, 15 * mb, 95}, {948*mb + mb/2, 105*mb + mb/2, 673}, {1016 * mb, 113 * mb, 1673},
				{1016*mb + mb/8, 1016*mb + mb/8, 12673}, {1016 << 30, 1016 << 30, 1234567},
				{2222 * mb / 10, 10222 << 10 / 10, 673}, // as wide as the room, but for the outline of a card
			} {
				for _, tc := range []struct{ byReq, contrast bool }{{}, {byReq: true}, {contrast: true}} {
					t.Run(fmt.Sprintf("%s-%s-%d-%+v", lang, last.Format("01-02"), v[0]/mb, tc), func(t *testing.T) {
						i18n.SetLang(i18n.ZH) // for the menu: in English a tab is More too
						s := New(datedAPI{manyRoutesAPI{fake.NewInstant()}, last, v[0], v[1], v[2]}, Options{Mobile: true, Sync: true})
						t.Cleanup(s.Close)
						tt := newSketchTester(t, s.View, 360, 3200)
						tt.SetPreferences(ui.Preferences{TextScale: 1, HighContrast: tc.contrast})
						s.navigate(env.Stats, "")
						settleFrames(tt)
						if tc.byReq {
							click(t, tt, i18n.T("更多"))
							settleFrames(tt)
							click(t, tt, i18n.T("按请求数"))
							settleFrames(tt)
						}
						i18n.SetLang(lang)
						tt.Frame()
						click(t, tt, i18n.T("本月|短"))
						settleFrames(tt)
						a, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("最近 30 天"))
						if !ok {
							t.Fatalf("no chart: %q", tt.Texts())
						}
						plot := a.Bounds
						for _, bar := range []float32{14, 29} { // the last has the way to today's hours too
							x, y := plot.X+plot.W*(bar+0.5)/30, plot.Y+plot.H/2
							tt.FingerDown(x, y)
							settleFrames(tt)
							tt.FingerUp(x, y)
							settleFrames(tt)
							var reading *laidOut
							legend := plot.Y
							for _, e := range layoutOf(tt) {
								switch {
								case e.box.Y >= plot.Y:
								case strings.Contains(e.text, "↓") && strings.Contains(e.text, "↑"):
									reading = e
								case e.text == i18n.T("直连") || strings.Contains(e.text, "IEPL"):
									legend = min(legend, e.box.Y)
								}
							}
							if reading == nil || legend == plot.Y {
								t.Fatalf("bar %v: reading %v, the legend at %v, the bars at %v", bar, reading, legend, plot.Y)
							}
							r := reading.box
							// Its lines are as high as its own words are: Chinese may be higher than figures.
							two := 2 * linesHeight(t, strings.ReplaceAll(reading.text, "\n", " "), reading.size, 3000)
							if reading.cut || r.H > two+0.5 || r.Y+r.H > legend || r.X+r.W > plot.X+plot.W-env.TouchSize || reading.size < 11 {
								t.Errorf("bar %v: %q, %v large, at %+v, two lines are %v high, the legend at %v", bar, reading.text, reading.size, r, two, legend)
							}
						}
					})
				}
			}
		}
	}
}
