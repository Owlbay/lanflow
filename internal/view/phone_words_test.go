package view

import (
	"fmt"
	"strings"
	"testing"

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
