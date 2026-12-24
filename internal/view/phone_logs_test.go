package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneLogs checks that the 日志 page on a phone wraps its lines
// rather than scrolling sideways.
func TestPhoneLogs(t *testing.T) { mobileLooks(t, testPhoneLogs) }

func testPhoneLogs(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Logs, "")
	settlePhone(tt)
	field := func() bool {
		_, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("搜索日志"))
		return ok
	}
	if !tt.HasText(i18n.T("内核")) || !tt.HasText(i18n.T("全部")) || field() {
		t.Fatalf("switches, and the search field only once asked for: %q", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if r, ok := tt.Find(txt); ok && r.X+r.W > 390+1 {
			t.Fatalf("%q runs off the screen: %+v", txt, r)
		}
	}
	// The top bar's search opens the field under the title, and closes it.
	click(t, tt, i18n.T("搜索"))
	settlePhone(tt)
	if !field() {
		t.Fatalf("no search field: %q", tt.Texts())
	}
	tt.Type("no such line")
	settlePhone(tt)
	if !tt.HasText(i18n.Tf("没有匹配“%s”的日志", "no such line")) {
		t.Fatalf("search: %q", tt.Texts())
	}
}
