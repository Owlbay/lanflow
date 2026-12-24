package view

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneConns checks the 连接 page on a phone: a list in place of the
// table without the topology, the detail in place of the list, and its
// back button.
func TestPhoneConns(t *testing.T) { mobileLooks(t, testPhoneConns) }

func testPhoneConns(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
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
	if tt.HasText(i18n.Tf("活动 %d", 14)) {
		t.Fatalf("the list's segments show over the detail: %q", tt.Texts())
	}
	// The top bar's back closes it; the list's actions are in the top bar.
	click(t, tt, i18n.T("返回"))
	tt.Frame()
	if tt.HasText(i18n.T("规则载荷")) || !tt.HasText(i18n.Tf("活动 %d", 14)) {
		t.Fatalf("back does not return to the list: %q", tt.Texts())
	}
	for _, a := range []string{"筛选连接", "暂停", "更多"} {
		if _, ok := tt.Access(i18n.T(a)); !ok {
			t.Errorf("no %s in the top bar", a)
		}
	}
	// 筛选 opens a field under the title; 已关闭 is a segment.
	search := func() (ui.AccessInfo, bool) {
		for _, a := range tt.AccessAll() {
			if a.Search {
				return a, true
			}
		}
		return ui.AccessInfo{}, false
	}
	if _, ok := search(); ok {
		t.Fatal("a search field before it is asked for")
	}
	click(t, tt, i18n.T("筛选连接"))
	tt.Frame()
	if f, ok := search(); !ok || !f.Focused {
		t.Fatalf("no focused field: %+v, %v", f, ok)
	}
	tt.Type("telegram")
	tt.Frame()
	if !tt.HasText("telegram.org:443") || tt.HasText("www.google.com:443") {
		t.Fatalf("search did not filter: %q", tt.Texts())
	}
	click(t, tt, i18n.Tf("已关闭 %d", 0))
	tt.Frame()
	if tt.HasText("telegram.org:443") {
		t.Fatalf("已关闭 lists an active connection: %q", tt.Texts())
	}
}

// TestPhoneConnsRowMenu: a row's ⋯ and a long press on it open the same
// menu.
func TestPhoneConnsRowMenu(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	s.navigate(env.Conns, "")
	tt.Frame()
	click(t, tt, i18n.T("更多操作"))
	menu := tt.Menu()
	if len(menu) == 0 || menu[0] != i18n.T("断开") {
		t.Fatalf("⋯ has %q", menu)
	}
	tt.Key(0, ui.KeyEscape)
	pass(tt, time.Second)
	tt.Frame()
	host := ""
	for _, txt := range tt.Texts() {
		if strings.HasSuffix(txt, ":443") {
			host = txt
			break
		}
	}
	r, _ := tt.Find(host)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.FingerDown(x, y)
	pass(tt, time.Second)
	tt.FingerUp(x, y)
	tt.Frame()
	if long := tt.Menu(); !slices.Equal(long, menu) {
		t.Fatalf("a long press has %q, ⋯ %q", long, menu)
	}
	if err := tt.ChooseMenuItem(i18n.T("断开")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n := len(api.Connections()); n != 13 {
		t.Fatalf("%d active", n)
	}
}
