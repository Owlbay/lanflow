package view

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestTabletWordsWhole: in Japanese and Korean, no page and no section of 设置
// cuts a word of the app short on a tablet, on its side or upright, or on an
// iPad mini. TestSnapshotsTranslated goes through more on a tablet on its side.
func TestTabletWordsWhole(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		for _, lang := range []string{i18n.JA, i18n.KO} {
			mobile.SetLook(look)
			api, s, tt := newTabletSketch(t, 1180, 820)
			speak(t, api, lang)
			check := func(page env.Page, arg string) {
				s.navigate(page, arg)
				for _, size := range formSteps[:3] {
					t.Run(fmt.Sprintf("%v/%s/%s%s/%d", look, lang, page, arg, size.w), func(t *testing.T) {
						resize(tt, size.w, size.h)
						if s.Page() != page {
							t.Fatalf("on page %s", s.Page())
						}
						wordsWhole(t, tt)
					})
				}
			}
			for _, page := range []env.Page{env.Overview, env.Proxies, env.Subs, env.Aggregate, env.Conns, env.Logs, env.Rules, env.Net, env.Stats, env.Probe} {
				check(page, "")
			}
			for _, section := range []string{"general", "theme", "proxy", "dns", "sniffer", "override", "kernel", "advanced", "sync", "permissions"} {
				check(env.Settings, section)
			}
		}
	}
}
