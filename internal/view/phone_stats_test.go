package view

import (
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneStatsProbeOnScreen: the buttons of 统计 and 检测 stay on a
// phone's screen.
func TestPhoneStatsProbeOnScreen(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	for p, text := range map[env.Page]string{env.Probe: "开始检测", env.Stats: "重置统计"} {
		s.navigate(p, "")
		tt.Frame()
		r, ok := tt.Find(i18n.T(text))
		if !ok {
			t.Fatalf("no %q; texts %q", text, tt.Texts())
		}
		if r.X < 0 || r.X+r.W > 390 {
			t.Errorf("%q runs off the screen: %+v", text, r)
		}
	}
}
