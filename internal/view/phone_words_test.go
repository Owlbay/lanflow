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
	"lanflow/internal/view/env"
)

// TestPhoneRulesSegments: a phone in English calls 订阅 Subs among the segments
// of 规则, which are whole without scrolling from 360 on; a narrower one may
// scroll to the last. Screen readers say Subscriptions, and so does the page
// everywhere else.
func TestPhoneRulesSegments(t *testing.T) {
	inEnglish(t)
	const short, long = "Subs", "Subscriptions"
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		for _, w := range []int{320, 360, 390} {
			t.Run(fmt.Sprint(look, w), func(t *testing.T) {
				mobile.SetLook(look)
				api, s, tt := newPhoneTest(t)
				speak(t, api, i18n.EN)
				tt.SetSize(w, 780)
				s.navigate(env.Rules, "")
				settlePhone(tt)
				scrolls := false
				items := map[string]ui.Rect{}
				for _, e := range layoutOf(tt) {
					if e.control != nil && e.control.role == ui.RoleRadio && e.text != "" {
						items[e.text] = e.box
						scrolls = scrolls || e.scrolls
						if e.cut || !e.scrolls && (e.box.X < e.from || e.box.X+e.box.W > e.to) {
							t.Errorf("%v is cut, or out of %v to %v", e, e.from, e.to)
						}
					}
				}
				for _, text := range []string{"All", "Custom", short, "Rule Sets"} {
					if _, ok := items[text]; !ok {
						t.Errorf("no segment %q in %v", text, items)
					}
				}
				if _, ok := items[long]; ok {
					t.Errorf("%s is among %v", long, items)
				}
				if scrolls && w >= 360 {
					t.Error("the segments scroll")
				}
				clickSegment("订阅")(t, api, s, tt) // by the name read out
				settlePhone(tt)
				if a, ok := tt.AccessByRole(ui.RoleRadio, long); !ok || !a.Checked {
					t.Errorf("read as %+v, %v", a, ok)
				}
			})
		}
	}
	mobile.SetLook(mobile.Automatic)
	for name, open := range map[string]func() (*fake.Fake, *Shell, *ui.Tester){
		"desktop": func() (*fake.Fake, *Shell, *ui.Tester) { return newTest(t) },
		"tablet":  func() (*fake.Fake, *Shell, *ui.Tester) { return newTabletTest(t, 744, 1133) },
	} {
		api, s, tt := open()
		speak(t, api, i18n.EN)
		s.navigate(env.Rules, "")
		settleFrames(tt)
		found := false
		for _, e := range layoutOf(tt) {
			found = found || e.text == long && !e.cut && e.control != nil && e.control.role == ui.RoleRadio
		}
		if !found || hasExact(tt, short) {
			t.Errorf("%s: no whole %s among the segments: %q", name, long, tt.Texts())
		}
	}
}

// TestPhoneCacheRow: a phone's 缓存 says the total, on one line; a tablet's what
// it is made of too.
func TestPhoneCacheRow(t *testing.T) {
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		inLang(t, lang)
		total := i18n.Tf("共 %s", "6.3 MB")
		for _, phone := range []bool{true, false} {
			api, s, tt := newPhoneTest(t)
			if phone {
				tt.SetSize(360, 2400)
			} else {
				api, s, tt = newTabletTest(t, 820, 2400)
			}
			speak(t, api, lang)
			s.navigate(env.Settings, "general")
			settleFrames(tt)
			var said []string
			for _, text := range tt.Texts() {
				if strings.HasSuffix(text, total) {
					said = append(said, text)
				}
			}
			if len(said) != 1 || (said[0] == total) != phone || strings.Contains(said[0], " · ") == phone {
				t.Errorf("%s, phone %v: %q", lang, phone, said)
			}
		}
	}
}

// TestLongNameElsewhere: the texts that are cut before they are drawn, 检测's
// button and the tray's panel, keep the number of a long node too, and the
// panel the count of the nodes after it.
func TestLongNameElsewhere(t *testing.T) {
	for way := range longWays {
		api := longNodes{fake.NewInstant(), way}
		long := api.name("东京 03")
		s := New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		tt := newSketchTester(t, s.View, MinWidth, MinHeight)
		s.navigate(env.Probe, "")
		tt.Frame()
		b := exitButton(tt)
		if !strings.Contains(b, "…") || !strings.HasSuffix(b, "03") || !strings.HasPrefix(long, strings.TrimPrefix(strings.Split(b, "…")[0], "出口：")) {
			t.Errorf("%s: the button is %q", way, b)
		}

		_, _, panel := newTrayPanelTester(t, api, true)
		pass(panel, time.Second)
		panel.Frame()
		cut := 0
		for _, e := range layoutOf(panel) {
			switch {
			case strings.HasPrefix(e.text, "当前："):
				if e.text != "当前："+long || !e.cut || !e.middle {
					t.Errorf("%s: the node in use is %v, cut %v", way, e, e.cut)
				}
			case strings.HasSuffix(e.text, " 个节点"):
				if e.cut {
					t.Errorf("%s: %v is cut", way, e)
				}
			case strings.Contains(e.text, strings.Fields(longWays[way])[2]) && e.cut:
				cut++
				if !e.middle {
					t.Errorf("%s: %v loses its end", way, e)
				}
			}
		}
		if cut == 0 {
			t.Errorf("%s: no name is cut in the panel: %q", way, panel.Texts())
		}

		all, ok := panel.AccessByRole(ui.RoleButton, "全部代理组")
		if !ok {
			t.Fatalf("no list of the groups: %q", panel.Texts())
		}
		panel.ClickAt(all.Bounds.X+all.Bounds.W/2, all.Bounds.Y+all.Bounds.H/2)
		pass(panel, time.Second)
		panel.Frame()
		cut = 0
		for _, e := range layoutOf(panel) {
			if e.text == long && e.cut {
				cut++
				if !e.middle {
					t.Errorf("%s: %v loses its end among the groups", way, e)
				}
			}
		}
		if cut == 0 {
			t.Errorf("%s: no name is cut among the groups: %q", way, panel.Texts())
		}
	}
}

// TestLongNodeTips: a node cut in 统计, before or after its group, is whole in
// what the pointer finds on it; the rest of the row still says its share.
func TestLongNodeTips(t *testing.T) {
	api := longNodes{fake.NewInstant(), "zh"}
	s := New(api, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, 744, 1133)
	s.navigate(env.Stats, "")
	tt.Frame()
	clickSegment("出口")(t, api.Fake, s, tt)
	settleFrames(tt)
	for _, number := range []string{"东京 05", "东京 03"} {
		long := api.name(number)
		shown := func() (n int, at ui.Rect) {
			for _, e := range layoutOf(tt) {
				if e.text == long && e.cut {
					at = e.box
				}
				if e.text == long {
					n++
				}
			}
			return n, at
		}
		was, at := shown()
		if at.W == 0 {
			t.Fatalf("%s is not cut: %q", number, tt.Texts())
		}
		tt.Move(at.X+at.W/2, at.Y+at.H/2)
		settleFrames(tt)
		if now, _ := shown(); now != was+1 {
			t.Errorf("no tip says %s: %q", number, tt.Texts())
		}
		tt.Move(at.X+at.W/2, at.Y+at.H+14) // over the bar
		settleFrames(tt)
		if now, _ := shown(); now != was || !strings.Contains(strings.Join(tt.Texts(), "|"), "总占比") {
			t.Errorf("the row of %s does not say its share: %q", number, tt.Texts())
		}
	}
}

// TestPhoneWordsWholeNarrow: no word of the app is cut short on 概览 and in the
// form of an aggregate at a width of 340. That leaves the texts some 6% less
// than 360 does, the least an Android phone has, whose kana are as much wider
// than a Mac's.
func TestPhoneWordsWholeNarrow(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	mobile.SetLook(mobile.Material)
	for _, lang := range i18n.Languages {
		for _, sh := range phoneSnapshots {
			if sh.name != "home" && sh.name != "aggregate-new" && sh.name != "aggregate-edit" {
				continue
			}
			t.Run(lang+"/"+sh.name, func(t *testing.T) {
				i18n.SetLang(lang)
				api, s, tt := newPhoneSketch(t)
				speak(t, api, lang)
				tt.SetSize(340, 780)
				s.navigate(sh.page, sh.arg)
				tt.Frame()
				if sh.prep != nil {
					sh.prep(t, api, s, tt)
				}
				tt.Frame()
				wordsWhole(t, tt)
			})
		}
	}
}
