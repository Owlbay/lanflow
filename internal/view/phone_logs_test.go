package view

import (
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneLogs checks that the 日志 page on a phone wraps its lines
// rather than scrolling sideways.
func TestPhoneLogs(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Logs, "")
	tt.Frame()
	if !tt.HasText(i18n.T("搜索日志")) {
		t.Fatalf("no toolbar: %q", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if r, ok := tt.Find(txt); ok && r.X+r.W > 390+1 {
			t.Fatalf("%q runs off the screen: %+v", txt, r)
		}
	}
}
