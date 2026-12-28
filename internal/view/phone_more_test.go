package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// moreRows are the names of 更多's rows, from the top, in a window tall
// enough for them all, and what each says at its end.
func moreRows(s *Shell, tt *ui.Tester) (names []string, says map[string]string) {
	says = map[string]string{}
	bar, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Bounds.H >= 50 && a.Bounds.Y > 100 && a.Bounds.Y < bar.Bounds.Y {
			names = append(names, a.Name)
			says[a.Name] = a.Description
		}
	}
	return names, says
}

// TestPhoneMoreSearch: 更多's field leaves the pages whose name has what is
// typed; a tap on one opens it.
func TestPhoneMoreSearch(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		tapTab(t, tt, i18n.T("更多"))
		if all, _ := moreRows(s, tt); len(all) < 8 {
			t.Fatalf("更多 has %q", all)
		}
		click(t, tt, i18n.T("搜索页面"))
		tt.Type("日志")
		tt.Frame()
		rows, _ := moreRows(s, tt)
		if len(rows) != 1 || rows[0] != env.Title(env.Logs) {
			t.Fatalf("searching 日志 leaves %q", rows)
		}
		phoneClick(t, tt, rows[0])
		if s.Page() != env.Logs || s.phoneHub || s.phoneTitle() != env.Title(env.Logs) {
			t.Fatalf("日志's row shows %s, hub %v", s.Page(), s.phoneHub)
		}
		// Back on the list, all of it shows, and so it does from another tab.
		s.phoneBack()
		tt.Frame()
		if rows, _ := moreRows(s, tt); len(rows) < 8 {
			t.Fatalf("back on %q", rows)
		}
		click(t, tt, i18n.T("搜索页面"))
		tt.Type("日志")
		tt.Frame()
		tapTab(t, tt, i18n.T("连接"))
		tapTab(t, tt, i18n.T("更多"))
		if rows, _ := moreRows(s, tt); len(rows) < 8 {
			t.Fatalf("from another tab, on %q", rows)
		}
		// Nothing found says so.
		s.more().query = "zzz"
		tt.Frame()
		if rows, _ := moreRows(s, tt); !s.phoneHub || len(rows) != 0 || !tt.HasText(i18n.T("没有匹配的页面")) {
			t.Fatalf("searching zzz leaves %q: %q", rows, tt.Texts())
		}
	})
}

// TestPhoneMoreKeepsPushed: 更多's tab goes back to its list from what a page
// pushed, which that page still shows when it is opened again: an editor's
// draft is not lost.
func TestPhoneMoreKeepsPushed(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		s.navigate(env.Aggregate, "new")
		settlePhone(tt)
		if _, ok := s.phoneSub(); !ok {
			t.Fatalf("no editor opened: %q", tt.Texts())
		}
		editor := s.phoneTitle()
		tapTab(t, tt, i18n.T("更多"))
		if !s.phoneHub || s.phoneTitle() != i18n.T("更多") {
			t.Fatalf("更多 again shows %q", s.phoneTitle())
		}
		phoneClick(t, tt, env.Title(env.Aggregate))
		if _, ok := s.phoneSub(); !ok || s.phoneTitle() != editor {
			t.Fatalf("聚合订阅 opened again shows %q, want %q", s.phoneTitle(), editor)
		}
	})
}

// TestPhoneMoreGroups: 更多 lists every page without a tab in spec §9.1's
// order, with Android's own rows there alone.
func TestPhoneMoreGroups(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		tt.SetSize(390, 1200)
		tapTab(t, tt, i18n.T("更多"))
		want := "消息 聚合订阅 抓包 日志 规则 网络 统计 检测 设置"
		if env.Material() {
			want = "消息 聚合订阅 日志 规则 网络 统计 检测 分应用代理 电池 设置"
		}
		rows, _ := moreRows(s, tt)
		if got := strings.Join(rows, " "); got != want {
			t.Fatalf("更多 has\n%s, want\n%s", got, want)
		}
		if !env.Material() {
			return
		}
		phoneClick(t, tt, i18n.T("分应用代理"))
		if got := s.phoneTitle(); got != i18n.T("分应用代理") {
			t.Fatalf("分应用代理 shows %q", got)
		}
		tapTab(t, tt, i18n.T("更多"))
		phoneClick(t, tt, i18n.T("电池"))
		settlePhone(tt)
		if r, ok := tt.Find(i18n.T("电池策略")); !ok || r.H <= 0 {
			t.Fatalf("电池 shows %q", tt.Texts())
		}
	})
}

// TestPhoneMoreDirect: Android's 分应用代理 and 电池 lie deep in 设置, and
// open from 更多 at once: back returns there, not by way of levels never
// opened. Opened through 设置, they go back level by level.
func TestPhoneMoreDirect(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	_, s, tt := newPhoneSketch(t)
	more, apps := i18n.T("更多"), i18n.T("分应用代理")
	shows := func(want string) {
		t.Helper()
		if got := s.phoneTitle(); got != want {
			t.Fatalf("shows %q, want %q", got, want)
		}
	}
	back := func(want ...string) {
		t.Helper()
		for _, w := range want {
			tt.Key(0, ui.KeyBack)
			tt.Frame()
			shows(w)
		}
	}
	tapTab(t, tt, more)
	phoneClick(t, tt, apps)
	shows(apps)
	back(more)

	phoneClick(t, tt, i18n.T("电池"))
	settlePhone(tt)
	shows(i18n.T("设置"))
	// What the section pushes goes back to it first.
	phoneClick(t, tt, i18n.T("电池策略"))
	shows(i18n.T("电池策略"))
	back(i18n.T("设置"), more, env.Title(env.Overview))

	// The rows leave nothing behind for the way through 设置.
	tapTab(t, tt, more)
	phoneClick(t, tt, apps)
	tapTab(t, tt, more)
	phoneClick(t, tt, i18n.T("设置"))
	phonePickSection(t, tt, "proxy")
	phoneClick(t, tt, i18n.T("分应用代理"))
	shows(apps)
	back(i18n.T("设置"), more)
}

// troubleAPI has something to see to on every page that can.
type troubleAPI struct {
	*fake.Fake
	calm bool
}

func (a *troubleAPI) Logs() []model.LogEntry {
	if a.calm {
		return []model.LogEntry{{Level: "info", Payload: "ok"}, {Level: "warning", Payload: "hm"}}
	}
	return []model.LogEntry{{Level: "error", Payload: "bad"}, {Level: "info", Payload: "ok"}, {Level: "error", Payload: "worse"}}
}

func (a *troubleAPI) Subscriptions() []model.Subscription {
	sub := model.Subscription{ID: "a", Name: "全部节点", Source: model.SourceAggregate}
	if !a.calm {
		sub.LastError = "timeout"
	}
	return []model.Subscription{sub}
}

func (a *troubleAPI) LeakCheck() model.LeakResult {
	it := model.LeakItem{Status: model.LeakOK}
	if !a.calm {
		it.Status = model.LeakFail
	}
	return model.LeakResult{Items: []model.LeakItem{it}}
}

func (a *troubleAPI) AndroidBatteryStatus() model.AndroidBatteryStatus {
	return model.AndroidBatteryStatus{Supported: true, IgnoringOptimizations: a.calm}
}

// TestPhoneMoreAlerts: a row of 更多 says at its end only what needs the user,
// and follows the service's changes while the list shows.
func TestPhoneMoreAlerts(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		api := &troubleAPI{Fake: fake.NewInstant()}
		if err := api.SetCapture(true); err != nil {
			t.Fatal(err)
		}
		s := New(api, Options{Mobile: true, Sync: true})
		t.Cleanup(s.Close)
		tt := ui.NewTester(s.View, 390, 1200)
		tt.SetInsets(47, 0, 34, 0)
		tapTab(t, tt, i18n.T("更多"))
		want := map[string]string{"聚合订阅": "更新失败", "日志": "2 个错误", "检测": "泄漏"}
		if env.Material() {
			want["电池"] = "受限"
		} else {
			want["抓包"] = "解密中"
		}
		names, says := moreRows(s, tt)
		for _, n := range names {
			if says[n] != want[n] {
				t.Errorf("%s says %q, want %q", n, says[n], want[n])
			}
			if says[n] != "" && !tt.HasText(says[n]) {
				t.Errorf("%s's %q does not show", n, says[n])
			}
		}
		api.calm = true
		if err := api.SetCapture(false); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, says := moreRows(s, tt); strings.Join([]string{says["聚合订阅"], says["日志"], says["检测"], says["电池"], says["抓包"]}, "") != "" {
			t.Errorf("nothing is wrong, yet %q", says)
		}
		for _, topic := range []app.Topic{app.TopicLogs, app.TopicSubs, app.TopicNet, app.TopicStatus, app.TopicSettings} {
			if !s.wants(topic) {
				t.Errorf("更多 does not follow %s", topic)
			}
		}
		for _, topic := range []app.Topic{app.TopicTraffic, app.TopicConns} {
			if s.wants(topic) {
				t.Errorf("更多 draws again for every %s", topic)
			}
		}
	})
}

// TestPhoneBarBadge: 更多's tab has the mark of what it leads to, drawn on
// its icon.
func TestPhoneBarBadge(t *testing.T) {
	mobile.SetLook(mobile.Cupertino)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	api, _, tt := newPhoneTest(t)
	if err := api.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tab, ok := tt.AccessByRole(ui.RoleTab, i18n.T("更多"))
	if !ok || tab.Description != i18n.T("解密中") {
		t.Fatalf("更多 %+v", tab)
	}
	// A round dot, not a letter in a badge.
	if r := box(tt, tab.Bounds, orange); !near(r.W, unreadDot) || !near(r.H, unreadDot) {
		t.Errorf("its mark is %+v", r)
	}
}
