package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/capture"
	"lanflow/internal/view/env"
)

// subtitleWidth is the width a page header's status text takes uncut.
func subtitleWidth(t *testing.T, s string) float32 {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() { ui.Text(c, s).FontSize(13).FontFeatures("tnum").SingleLine() })
	}, 2000, 100)
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("cannot measure %q", s)
	}
	return r.W
}

// connsStatus is the 连接 header's status text, by its suffix.
func connsStatus(t *testing.T, tt *ui.Tester, suffix string) string {
	t.Helper()
	for _, x := range tt.Texts() {
		if strings.HasSuffix(x, suffix) {
			return x
		}
	}
	t.Fatalf("no status ending %q: %q", suffix, tt.Texts())
	return ""
}

// searchWidth is the width of the 连接 header's search field, its frame:
// the first control of the toolbar, up to the gap of 2 before 暂停 (the
// tester reads only the input inside the frame).
func searchWidth(t *testing.T, tt *ui.Tester) float32 {
	t.Helper()
	bar, ok := tt.AccessByRole(ui.RoleToolbar, "")
	pause, ok2 := tt.AccessByRole(ui.RoleButton, i18n.T("暂停"))
	if !ok || !ok2 {
		t.Fatalf("toolbar %v, pause %v: %v", ok, ok2, tt.AccessAll())
	}
	return pause.Bounds.X - 2 - bar.Bounds.X
}

// TestHeaderSearchKeepsWidth: where the header has room, as in Chinese at
// the minimum window, 连接's search field stays at its full width.
func TestHeaderSearchKeepsWidth(t *testing.T) {
	_, s, tt := newTest(t)
	tt.SetSize(MinWidth, MinHeight)
	s.navigate(env.Conns, "")
	tt.Frame()
	for _, view := range []string{"列表", "拓扑"} {
		click(t, tt, view)
		tt.Frame()
		status := connsStatus(t, tt, "个活动连接")
		r, _ := tt.Find(status)
		w := searchWidth(t, tt)
		t.Logf("%s: search %v, status %v", view, w, r.W)
		if w < 129.5 {
			t.Errorf("%s: search field %v wide, want 130", view, w)
		}
		if want := subtitleWidth(t, status); r.W < want-0.5 {
			t.Errorf("%s: status %q %v wide of %v", view, status, r.W, want)
		}
	}
}

// TestEnglishHeaderStatus checks that the minimum window's English headers
// of 抓包 and 连接 show their status text whole (docs/design.md §4).
func TestEnglishHeaderStatus(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	check := func(tt *ui.Tester, what, status string) {
		t.Helper()
		r, ok := tt.Find(status)
		if want := subtitleWidth(t, status); !ok || r.W < want-0.5 {
			t.Errorf("%s: status %q found %v, %v wide of %v", what, status, ok, r.W, want)
		}
	}
	api, s, tt := newTest(t)
	tt.SetSize(MinWidth, MinHeight)

	s.navigate(env.Conns, "")
	tt.Frame()
	conns := connsStatus(t, tt, "active connections")
	check(tt, "connections list", conns)
	t.Logf("list: search %v", searchWidth(t, tt))
	s.navigate(env.Conns, "")
	click(t, tt, i18n.T("拓扑"))
	tt.Frame()
	check(tt, "topology", conns)
	t.Logf("topology: search %v", searchWidth(t, tt))

	// With a query the field keeps the room its clear button needs, clear
	// of the control after it, and the status gives way.
	s.navigate(env.Conns, "google")
	tt.Frame()
	clearBtn, ok := tt.AccessByRole(ui.RoleButton, i18n.T("清除"))
	pause, ok2 := tt.AccessByRole(ui.RoleButton, i18n.T("暂停"))
	if !ok || !ok2 {
		t.Fatalf("clear %v, pause %v: %v", ok, ok2, tt.AccessAll())
	}
	if end := clearBtn.Bounds.X + clearBtn.Bounds.W; end > pause.Bounds.X {
		t.Errorf("clear button ends at %v, over 暂停 at %v", end, pause.Bounds.X)
	}

	// 抓包 alone, in the room beside the sidebar: the sidebar shows the
	// same status text, which Find would take for the header's. With the
	// decryption on, the status does not fit beside the header's buttons
	// (specs/ui-polish-2/reports/T05.md).
	page := s.getPage(env.Capture).(*capture.Page)
	alone := ui.NewTester(page.View, MinWidth-SidebarWidth, MinHeight)
	check(alone, "capture off", capture.StatusText(api.CaptureStatus()))
}
