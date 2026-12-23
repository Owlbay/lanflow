package view

import (
	"strings"
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneConns checks the 连接 page on a phone: a list in place of the
// table without the topology, the detail in place of the list, and its
// back button.
func TestPhoneConns(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Conns, "")
	tt.Frame()
	if tt.HasText(i18n.T("拓扑")) || tt.HasText(i18n.T("规则载荷")) {
		t.Fatalf("topology toggle or detail on the phone's list: %q", tt.Texts())
	}
	// The fake's connections come in no fixed order: the first row shown.
	host := ""
	for _, txt := range tt.Texts() {
		if strings.HasSuffix(txt, ":443") {
			host = txt
			break
		}
	}
	r, ok := tt.Find(host)
	if !ok {
		t.Fatalf("no connection rows: %q", tt.Texts())
	}
	tapAt(tt, r)
	if !tt.HasText(i18n.T("规则载荷")) || s.phoneTitle() != host {
		t.Fatalf("no detail after a tap (title %q): %q", s.phoneTitle(), tt.Texts())
	}
	if tt.HasText(i18n.T("搜索连接")) {
		t.Fatalf("the list's search shows over the detail: %q", tt.Texts())
	}
	// The top bar's back closes it; the list's actions are in the top bar.
	click(t, tt, i18n.T("返回"))
	tt.Frame()
	if tt.HasText(i18n.T("规则载荷")) || !tt.HasText(i18n.T("搜索连接")) {
		t.Fatalf("back does not return to the list: %q", tt.Texts())
	}
	for _, a := range []string{"筛选连接", "暂停", "更多"} {
		if _, ok := tt.Access(i18n.T(a)); !ok {
			t.Errorf("no %s in the top bar", a)
		}
	}
	if tt.HasText(i18n.T("已关闭")) {
		t.Fatalf("a segmented control 活动 / 已关闭 shows: %q", tt.Texts())
	}
}
