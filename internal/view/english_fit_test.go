package view

import (
	"fmt"
	"image"
	"regexp"
	"slices"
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

// inEnglish has the rest of the test, and the windows it opens, in English.
func inEnglish(t *testing.T) { inLang(t, i18n.EN) }

func inLang(t *testing.T, lang string) {
	i18n.SetLang(lang)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
}

// fits fails where text is not shown, or is cut, on one line or on several.
// style is what it has but a size and a weight.
func fits(t *testing.T, tt *ui.Tester, text string, size float32, weight int, style ...func(ui.Element)) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Errorf("no %q in %q", text, tt.Texts())
		return
	}
	uncut(t, text, r, size, weight, style...)
}

// uncut is fits for a text drawn in r.
func uncut(t *testing.T, text string, r ui.Rect, size float32, weight int, style ...func(ui.Element)) {
	t.Helper()
	alone := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(r.W + 0.01).Children(func() { // less than a hundredth is rounding
			el := ui.Text(c, text).FontSize(size).FontWeight(weight)
			for _, f := range style {
				f(el)
			}
		})
	}, 1000, 300)
	if need, _ := alone.Find(text); r.H < need.H-0.5 {
		t.Errorf("%q is cut: %+v, needs %v high", text, r, need.H)
	}
}

// onPhones runs fn in English on each phone.
func onPhones(t *testing.T, fn func(t *testing.T, w float32, api *fake.Fake, s *Shell, tt *ui.Tester)) {
	onPhonesIn(t, i18n.EN, fn)
}

func onPhonesIn(t *testing.T, lang string, fn func(t *testing.T, w float32, api *fake.Fake, s *Shell, tt *ui.Tester)) {
	inLang(t, lang)
	for _, sz := range phoneSizes {
		t.Run(sz.name, func(t *testing.T) {
			mobile.SetLook(sz.look)
			api, s, tt := newPhoneTest(t)
			speak(t, api, lang)
			tt.SetSize(sz.w, sz.h)
			tt.SetInsets(sz.insetTop, 0, sz.insetDown, 0)
			fn(t, float32(sz.w), api, s, tt)
		})
	}
}

// translated runs fn in each language but Chinese.
func translated(t *testing.T, fn func(t *testing.T, lang string)) {
	for _, lang := range translations {
		t.Run(lang, func(t *testing.T) { fn(t, lang) })
	}
}

// TestAggregateFooterWhole: the buttons at the bottom of a phone's aggregate
// editor, and the one that adds a source, say the whole of what they do, for a
// new one and for a stored one.
func TestAggregateFooterWhole(t *testing.T) {
	translated(t, func(t *testing.T, lang string) {
		onPhonesIn(t, lang, func(t *testing.T, _ float32, api *fake.Fake, s *Shell, tt *ui.Tester) {
			s.navigate(env.Aggregate, "new")
			tt.Frame()
			fits(t, tt, i18n.T("生成配置"), 17, 500)
			fits(t, tt, i18n.T("导入 Lanflow"), 17, 500)
			scrollTo(t, tt, i18n.T("添加订阅/节点源"))
			fits(t, tt, i18n.T("添加订阅/节点源"), 17, 500)
			aggregatePrep()(t, api, s, tt)
			fits(t, tt, i18n.T("保存到 Lanflow"), 17, 500)
		})
	})
}

// TestChainWholeOnPhone: a new chain says whole that a hop is to be chosen,
// and a chain in force the names of its nodes, with the delay and 编辑 beside
// them where there is room and under them where there is none.
func TestChainWholeOnPhone(t *testing.T) {
	translated(t, func(t *testing.T, lang string) {
		onPhonesIn(t, lang, func(t *testing.T, _ float32, api *fake.Fake, s *Shell, tt *ui.Tester) {
			s.navigate(env.Proxies, "")
			tt.Frame()
			chainError(t, api, s, tt)
			fits(t, tt, i18n.T("选择节点…"), 17, 500)
		})
	})
	for _, lang := range i18n.Languages {
		for _, hops := range [][]string{{"香港 01", "东京 03"}, {"香港 01", "东京 03", "新加坡 02"}, {"🇭🇰 香港 IEPL 专线 01", "🇯🇵 东京 IEPL 专线 03"}} {
			t.Run(lang+" "+strings.Join(hops, " "), func(t *testing.T) {
				onPhonesIn(t, lang, func(t *testing.T, w float32, api *fake.Fake, s *Shell, tt *ui.Tester) {
					if _, err := api.SetProxyChains([]model.ProxyChain{{Name: "中转", Hops: hops, Enabled: true}}); err != nil {
						t.Fatal(err)
					}
					s.navigate(env.Proxies, "中转")
					tt.Frame()
					delay, ok := tt.AccessByRole(ui.RoleButton, i18n.Tf("重新测速 %s", "中转"))
					edit, ok2 := tt.AccessByRole(ui.RoleButton, i18n.T("编辑"))
					if !ok || !ok2 {
						t.Fatalf("no delay or no 编辑: %q", tt.Texts())
					}
					d, e, first, last := delay.Bounds, edit.Bounds, ui.Rect{}, ui.Rect{}
					for i, h := range hops {
						last = ui.Rect{}
						for _, a := range tt.AccessAll() { // the groups' cards above say them too
							if r := a.Bounds; a.Name == h && r.Y+r.H > d.Y-90 {
								last = r
							}
						}
						uncut(t, h, last, 17, 400)
						if i == 0 {
							first = last
						}
					}
					if e.X+e.W > w || d.Y+d.H/2 != e.Y+e.H/2 {
						t.Errorf("the delay at %+v, 编辑 at %+v", d, e)
					}
					// Beside each other only where the names, 8 around each,
					// and the arrows, 6 around each, have a line to themselves
					// before the two buttons and a gap of 6.
					names := lineWidth(t, strings.Join(hops, ""), 17, 400) + float32(len(hops))*16 +
						float32(len(hops)-1)*(lineWidth(t, "→", 13, 400)+12)
					room := d.X - 6 - (first.X - 8)
					beside := d.Y < last.Y+last.H
					if want := names <= room; lang != i18n.ZH && beside != want {
						t.Errorf("the delay at %+v, the last node at %+v, %v wide in %v", d, last, names, room)
					}
				})
			})
		}
	}
}

// TestAggregateFlowWhole: a tablet held upright says whole what an aggregate
// does to its nodes.
func TestAggregateFlowWhole(t *testing.T) {
	translated(t, func(t *testing.T, lang string) {
		inLang(t, lang)
		for _, sz := range []snapWindow{{"820", 820, 1180}, {"744", 744, 1133}} {
			t.Run(sz.name, func(t *testing.T) {
				api, s, tt := newTabletTest(t, sz.w, sz.h)
				speak(t, api, lang)
				s.navigate(env.Aggregate, "")
				aggregateSaved(t, api, s, tt)
				fits(t, tt, i18n.T("去掉流量和到期信息"), 13, 400)
			})
		}
	})
}

// TestCaptureWhole: while HTTPS is decrypted the sidebar draws the name
// of 抓包 as before, whether it is the page shown or not. 解密中 is beside it
// where there is room, and a dot where there is none. The tablets are iPads:
// Android has no 抓包.
func TestCaptureWhole(t *testing.T) {
	inEnglish(t)
	mobile.SetLook(mobile.Cupertino) // which inEnglish takes back
	for _, c := range []struct {
		name string
		lang string
		size float32 // of the names, env.TextBody's
		tag  bool
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"desktop", i18n.EN, 13, true, newTest},
		{"tablet", i18n.EN, 15, false, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 1180, 820) }},
		{"tablet in Chinese", i18n.ZH, 15, true, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 1180, 820) }},
		{"desktop in Japanese", i18n.JA, 13, false, newTest},
		{"tablet in Japanese", i18n.JA, 15, false, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 1180, 820) }},
		{"desktop in Korean", i18n.KO, 13, true, newTest},
		{"tablet in Korean", i18n.KO, 15, true, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 1180, 820) }},
	} {
		for _, page := range []env.Page{env.Logs, env.Capture} {
			t.Run(fmt.Sprintf("%s on %s", c.name, page), func(t *testing.T) {
				i18n.SetLang(c.lang)
				api, s, tt := c.open(t)
				speak(t, api, c.lang)
				s.navigate(page, "")
				settlePhone(tt)
				before := tt.Image()
				item, ok := tt.AccessByRole(ui.RoleLink, i18n.T("抓包"))
				if !ok {
					t.Fatalf("no 抓包: %q", tt.Texts())
				}
				decrypting(t, api, s, tt)
				settlePhone(tt)
				r := item.Bounds
				name := lineWidth(t, i18n.T("抓包"), c.size, 500)
				if !sameInk(before, tt.Image(), ui.Rect{X: r.X + 4, Y: r.Y + 4, W: 40 + name, H: r.H - 8}) {
					t.Errorf("抓包 is cut in %+v", r)
				}
				if item, _ := tt.AccessByRole(ui.RoleLink, i18n.T("抓包")); item.Description != i18n.T("解密中") {
					t.Errorf("read as %+v", item)
				}
				tag := c.tag
				if !tag { // in a narrower font than a tablet's it fits
					const icon = 20
					tag = name+navTagGap+lineWidth(t, i18n.T("解密中"), 11, 500)+2*8 <= r.W-3*s.navInset()-icon
				}
				if got := hasExact(tt, i18n.T("解密中")); got != tag {
					t.Errorf("解密中 beside the name: %v", got)
				}
				if !tag && !dotIn(tt.Image(), ui.Rect{X: r.X + r.W/2, Y: r.Y, W: r.W / 2, H: r.H}, env.TokensFor(false, false).Warn) {
					t.Errorf("no dot in %+v", r)
				}
			})
		}
	}
}

// dotIn reports whether a pixel of img in r is all of color col.
func dotIn(img *image.RGBA, r ui.Rect, col ui.Color) bool {
	_, ok := lastOf(img, r, col)
	return ok
}

// lastOf is the last column of img in r with a pixel all of color col.
func lastOf(img *image.RGBA, r ui.Rect, col ui.Color) (int, bool) {
	for x := int(r.X+r.W) - 1; x >= int(r.X); x-- {
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			if p := img.RGBAAt(x, y); p.R == col.R && p.G == col.G && p.B == col.B {
				return x, true
			}
		}
	}
	return 0, false
}

// TestProbeNotesWhole: in the smallest window the figures of 检测 say whole
// what is about them.
func TestProbeNotesWhole(t *testing.T) {
	translated(t, probeNotesWhole)
}

func probeNotesWhole(t *testing.T, lang string) {
	inLang(t, lang)
	for _, c := range []struct {
		state fake.ProbeSample
		part  string // of the note
	}{{fake.ProbeTwoAddresses, i18n.Tf("%s（其他地址）", "IPPure")}, {fake.ProbeLeakNotice, " · " + i18n.Tf("%d 项正常", 2)}} {
		t.Run(c.part, func(t *testing.T) {
			api, s, tt := newTest(t)
			speak(t, api, lang)
			tt.SetSize(MinWidth, MinHeight)
			s.navigate(env.Probe, "")
			tt.Frame()
			showProbe(c.state)(t, api, s, tt)
			texts := tt.Texts()
			// Not what a figure is read as, which is all of its texts.
			i := slices.IndexFunc(texts, func(x string) bool {
				return strings.Contains(strings.ReplaceAll(x, "\u00a0", " "), c.part) && !strings.HasPrefix(x, i18n.T("本机泄漏")) && !strings.HasPrefix(x, i18n.T("IP 风险"))
			})
			if i < 0 {
				t.Fatalf("no note with %q: %q", c.part, texts)
			}
			fits(t, tt, texts[i], 12, 400, func(el ui.Element) { el.FontFeatures("tnum") })
		})
	}
}

// TestAggregateRowsWhole: in the smallest window the rows of 规则管理 and of
// the proxy groups have a second line that is whole, over more lines than one
// where it is long.
func TestAggregateRowsWhole(t *testing.T) {
	for _, lang := range i18n.Languages {
		t.Run(lang, func(t *testing.T) { aggregateRowsWhole(t, lang) })
	}
}

func aggregateRowsWhole(t *testing.T, lang string) {
	inLang(t, lang)
	api, s, tt := newSketch(t)
	speak(t, api, lang)
	tt.SetSize(MinWidth, MinHeight)
	aggregateScrolled("常用服务", "规则管理")(t, api, s, tt)
	pass(tt, time.Second)
	tt.Scroll(400, 300, 0, 3000)
	settleFrames(tt)
	seen := map[string]bool{}
	sets := regexp.MustCompile(" · " + strings.Replace(i18n.T("%d 规则集"), "%d", `\d+`, 1) + "$")
	rules, groups := 0, 0
	for range 30 { // up, over all of it
		for _, text := range tt.Texts() {
			// What is in sight, no edge across it.
			if r, _ := tt.Find(text); seen[text] || r.W == 0 || r.Y < 130 || r.Y+r.H > 600 {
				continue
			}
			switch {
			case strings.HasPrefix(text, "GEOSITE,"), strings.HasPrefix(text, "GEOIP,"), strings.HasPrefix(text, "IP-CIDR,"):
				rules++
				fits(t, tt, text, 12, 400, func(el ui.Element) { el.Font("monospace") })
			case sets.MatchString(text):
				groups++
				fits(t, tt, text, 12, 400)
			}
			seen[text] = true
		}
		tt.Scroll(400, 300, 0, -150)
		settleFrames(tt)
	}
	if rules < 15 || groups < 8 {
		t.Errorf("%d rules and %d groups seen: %q", rules, groups, tt.Texts())
	}
}

// TestStatusDotByWords: the dots of 代理状态 are close to the words after them,
// also where these take two lines, as in English on a small tablet.
func TestStatusDotByWords(t *testing.T) {
	inEnglish(t)
	for _, lang := range i18n.Languages {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLang(lang)
			api, s, tt := newTabletTest(t, 744, 1133)
			speak(t, api, lang)
			s.navigate(env.Net, "")
			settlePhone(tt)
			k, img := env.TokensFor(false, false), tt.Image()
			for _, text := range []string{i18n.T("已开启"), i18n.T("已开启") + " · " + i18n.T("跟随订阅"), i18n.T("跟随订阅") + " · Fake-IP"} {
				r, ok := tt.Find(text)
				if !ok {
					t.Errorf("no %q in %q", text, tt.Texts())
					continue
				}
				r.X -= 16 // with the dot, on whichever side of the box it is
				r.W += 16
				dot, ok := lastOf(img, r, k.Ok)
				if !ok {
					t.Errorf("no dot by %q in %+v", text, r)
					continue
				}
				word := int(r.X + r.W)
				for x := dot + 3; x < word; x++ {
					for y := int(r.Y); y < int(r.Y+r.H); y++ {
						if p := img.RGBAAt(x, y); int(p.R)+int(p.G)+int(p.B) < 480 { // 구 has only thin strokes at its start, drawn in grey
							word = x
						}
					}
				}
				if gap := word - dot; gap < 6 || gap > 13 {
					t.Errorf("%q is %d from its dot", text, gap)
				}
			}
			if two := linesHeight(t, "x", 13, 100) * 1.5; lang == i18n.EN {
				if r, _ := tt.Find(i18n.T("跟随订阅") + " · Fake-IP"); r.H < two {
					t.Errorf("one line, at %+v: nothing tested", r)
				}
			}
		})
	}
}
