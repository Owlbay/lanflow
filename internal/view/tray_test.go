package view

import (
	"bytes"
	"image/png"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/trayart"
)

// TestDelayRebuildWait: node delays alone rebuild the tray menu at most
// every trayDelayGap.
func TestDelayRebuildWait(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name  string
		built time.Time
		want  time.Duration
	}{
		{"never built", time.Time{}, 0},
		{"just built", now, trayDelayGap},
		{"half way", now.Add(-trayDelayGap / 2), trayDelayGap / 2},
		{"gap passed", now.Add(-trayDelayGap), 0},
		{"long ago", now.Add(-time.Hour), 0},
		{"clock went back", now.Add(time.Hour), 0},
	} {
		if got := delayRebuildWait(tc.built, now); got != tc.want {
			t.Errorf("%s: wait %v, want %v", tc.name, got, tc.want)
		}
	}
}

type countTrayAPI struct {
	*fake.Fake
	proxies, subs, captureStatus atomic.Int32
}

func (a *countTrayAPI) Proxies() model.ProxySnapshot {
	a.proxies.Add(1)
	return a.Fake.Proxies()
}
func (a *countTrayAPI) Subscriptions() []model.Subscription {
	a.subs.Add(1)
	return a.Fake.Subscriptions()
}
func (a *countTrayAPI) CaptureStatus() model.CaptureStatus {
	a.captureStatus.Add(1)
	return a.Fake.CaptureStatus()
}

type testTrayHost struct{ api app.API }

func (h testTrayHost) hostAPI() app.API                    { return h.api }
func (h testTrayHost) mac() bool                           { return false }
func (h testTrayHost) runJob(string, func() error, string) {}
func (h testTrayHost) beginJob() func(string)              { return func(string) {} }
func (h testTrayHost) note(string)                         {}
func (h testTrayHost) failed(env.Note)                     {}
func (h testTrayHost) showWindow(string)                   {}
func (h testTrayHost) startWindow(string) error            { return nil }
func (h testTrayHost) toggleWindow()                       {}
func (h testTrayHost) setTUN(bool)                         {}
func (h testTrayHost) live() bool                          { return false }
func (h testTrayHost) quit()                               {}
func (h testTrayHost) extraItems() []*mygo.MenuItem        { return nil }

func TestTrayTrafficAndMetricsSkipProxiesClone(t *testing.T) {
	inner := fake.NewInstant()
	api := &countTrayAPI{Fake: inner}
	tr := &tray{h: testTrayHost{api: api}}
	tr.refresh(true)

	api.proxies.Store(0)
	api.subs.Store(0)
	api.captureStatus.Store(0)

	tr.changed(app.TopicTraffic)
	tr.changed(app.TopicMetrics)
	tr.changed(app.TopicCapture) // CaptureStatus().Enabled unchanged -> no refresh
	if api.proxies.Load() != 0 || api.subs.Load() != 0 {
		t.Fatalf("high-frequency topics cloned Proxies=%d Subscriptions=%d", api.proxies.Load(), api.subs.Load())
	}
	if api.captureStatus.Load() != 1 {
		t.Fatalf("expected 1 CaptureStatus check on TopicCapture only, got %d", api.captureStatus.Load())
	}

	// When decryption toggles on, TopicCapture triggers a tray refresh.
	if err := inner.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"example.com"}, Acknowledged: true}); err != nil {
		t.Fatal(err)
	}
	if err := inner.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	tr.changed(app.TopicCapture)
	if api.proxies.Load() != 1 {
		t.Fatalf("CaptureStatus change should refresh tray once, got Proxies=%d", api.proxies.Load())
	}
}

func TestTrayStatusMenuItemAndColoredDots(t *testing.T) {
	for _, tc := range []struct {
		state model.CoreState
		dark  bool
		want  string
	}{
		{model.CoreRunning, false, "green"},
		{model.CoreRunning, true, "green"},
		{model.CoreStarting, false, "orange"},
		{model.CoreError, false, "red"},
		{model.CoreMissing, true, "red"},
		{model.CoreStopped, false, "ring"},
	} {
		raw := trayart.StatusDotPNG(tc.state, env.TokensFor(tc.dark, false))
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("StatusDotPNG(%v, %v): %v", tc.state, tc.dark, err)
		}
		if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
			t.Fatalf("StatusDotPNG(%v, %v) size = %v, want 32x32", tc.state, tc.dark, img.Bounds())
		}
		r, g, b, a := img.At(15, 15).RGBA()
		r8, g8, b8, a8 := r>>8, g>>8, b>>8, a>>8
		switch tc.want {
		case "green":
			if a8 != 255 || !(g8 > r8 && g8 > b8) {
				t.Fatalf("%v/%v center RGBA=(%d,%d,%d,%d), want solid green", tc.state, tc.dark, r8, g8, b8, a8)
			}
		case "orange":
			if a8 != 255 || !(r8 > g8 && g8 > b8) {
				t.Fatalf("%v/%v center RGBA=(%d,%d,%d,%d), want solid orange", tc.state, tc.dark, r8, g8, b8, a8)
			}
		case "red":
			if a8 != 255 || !(r8 > g8 && r8 > b8) {
				t.Fatalf("%v/%v center RGBA=(%d,%d,%d,%d), want solid red", tc.state, tc.dark, r8, g8, b8, a8)
			}
		case "ring":
			if a8 != 0 {
				t.Fatalf("%v/%v center alpha=%d, want hollow ring center (0)", tc.state, tc.dark, a8)
			}
			_, _, _, ra := img.At(15, 10).RGBA()
			if ra>>8 != 255 {
				t.Fatalf("%v/%v ring perimeter alpha=%d, want 255", tc.state, tc.dark, ra>>8)
			}
		}
	}

	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	tr := &tray{h: testTrayHost{api: api}}
	tr.refresh(true)
	tr.mu.Lock()
	menu := tr.menu
	tr.mu.Unlock()
	if menu == nil {
		t.Fatal("expected tray menu to be built")
	}
	it := menu.ItemByID("status")
	if it == nil {
		t.Fatal("missing status menu item")
	}
	if it.Disabled {
		t.Fatal("status menu item must be enabled so the colored dot is not dimmed gray")
	}
	if it.Icon == nil {
		t.Fatal("status menu item must have a colored dot Icon")
	}
	if got := it.Label; got == statusLine(api.Status()) || got != statusMenuLabel(api.Status()) {
		t.Fatalf("status menu label = %q, want %q without monochrome dot prefix", got, statusMenuLabel(api.Status()))
	}
}

func TestTrayRetainsReplacedMenusForOpenPopup(t *testing.T) {
	api := fake.NewInstant()
	tr := &tray{h: testTrayHost{api: api}}
	tr.refresh(true)

	var quitItem *mygo.MenuItem
	tr.mu.Lock()
	for _, it := range tr.menu.Items() {
		if it.Label == "退出 Lanflow" {
			quitItem = it
			break
		}
	}
	tr.pinnedMenu = tr.menu
	tr.mu.Unlock()
	if quitItem == nil {
		t.Fatal("missing 退出 Lanflow item in tray menu")
	}
	quitWeak := weak.Make(quitItem)
	quitItem = nil

	// Replace the tray menu; the previous menu must stay strongly retained
	// so MyGo's weak.Pointer menu table never drops open popup items on GC.
	tr.refresh(true)
	tr.mu.Lock()
	tr.pinnedMenu = nil
	tr.mu.Unlock()

	runtime.GC()
	runtime.GC()
	if quitWeak.Value() == nil {
		t.Fatal("replaced tray menu item was garbage collected while retained window had not expired")
	}

	// Verify retainMenuLocked prunes expired entries and enforces trayMenuRetainCap.
	now := time.Now()
	staleMenu := mygo.NewMenu([]*mygo.MenuItem{{Label: "stale"}})
	staleWeak := weak.Make(staleMenu.Items()[0])
	tr.mu.Lock()
	tr.retained = []retainedMenu{{menu: staleMenu, at: now.Add(-trayMenuRetain - time.Second)}}
	staleMenu = nil
	for i := 0; i < trayMenuRetainCap+5; i++ {
		tr.retainMenuLocked(mygo.NewMenu([]*mygo.MenuItem{{Label: "m"}}), now)
	}
	gotLen := len(tr.retained)
	tr.mu.Unlock()

	if gotLen != trayMenuRetainCap {
		t.Fatalf("retained len = %d, want cap %d", gotLen, trayMenuRetainCap)
	}
	runtime.GC()
	runtime.GC()
	if staleWeak.Value() != nil {
		t.Fatal("expired retained tray menu was not pruned for GC")
	}

	tr.destroy()
	tr.mu.Lock()
	pinnedAfterDestroy := tr.pinnedMenu
	retainedAfterDestroy := tr.retained
	tr.mu.Unlock()
	if pinnedAfterDestroy != nil || retainedAfterDestroy != nil {
		t.Fatalf("destroy() did not clear menu refs: pinned=%v retained=%d", pinnedAfterDestroy != nil, len(retainedAfterDestroy))
	}
}

// TestTrayRefreshRebuildsWhenFixedChangesWithoutNowChange 验证：
// 即使自动组的 Now 节点未变，只要 Fixed 状态变化，原生托盘菜单的签名也会失效并重建；
// 同时验证固定节点不可用回退（Fixed != Now）时的组标题展示。
func TestTrayRefreshRebuildsWhenFixedChangesWithoutNowChange(t *testing.T) {
	api := fake.NewInstant()
	tr := &tray{h: testTrayHost{api: api}}
	tr.refreshMenu(true)

	findAutoSubmenu := func() (*mygo.MenuItem, []*mygo.MenuItem) {
		tr.mu.Lock()
		menu := tr.menu
		tr.mu.Unlock()
		for _, it := range menu.Items() {
			if it.Label == "全部代理组" {
				for _, g := range it.Submenu {
					if strings.HasPrefix(g.Label, "自动选择") {
						return g, g.Submenu
					}
				}
			}
		}
		t.Fatal("自动选择 submenu missing")
		return nil, nil
	}

	// 自动选择初始 Now="香港 01", Fixed=""；固定到同一个节点「香港 01」时 Now 不变。
	if err := api.SelectProxy("自动选择", "香港 01"); err != nil {
		t.Fatal(err)
	}
	tr.refreshMenu(false)
	gItem, sub := findAutoSubmenu()
	if gItem.Label != "自动选择：香港 01（已固定）" {
		t.Fatalf("after fix same node: label = %q, want 自动选择：香港 01（已固定）", gItem.Label)
	}
	if len(sub) == 0 || sub[0].Label != "取消固定（香港 01）" {
		t.Fatalf("after fix same node: first submenu item = %+v, want 取消固定（香港 01）", sub)
	}

	// 取消固定后 Now 仍为「香港 01」，菜单同样必须重建并移除固定标记与取消入口。
	if err := api.UnfixProxy("自动选择"); err != nil {
		t.Fatal(err)
	}
	tr.refreshMenu(false)
	gItem, sub = findAutoSubmenu()
	if gItem.Label != "自动选择：香港 01" {
		t.Fatalf("after unfix same node: label = %q, want 自动选择：香港 01", gItem.Label)
	}
	if len(sub) > 0 && strings.HasPrefix(sub[0].Label, "取消固定") {
		t.Fatalf("after unfix same node: stale unfix item still present: %q", sub[0].Label)
	}

	// 固定节点不可用回退时（Fixed != Now），组标题应明确标注固定目标不可用而非误标当前节点。
	got := trayGroupLabel(model.ProxyGroup{Name: "自动选择", Type: model.GroupURLTest, Now: "东京 03", Fixed: "香港 01"})
	if got != "自动选择：东京 03（固定 香港 01 不可用）" {
		t.Fatalf("fallback trayGroupLabel = %q", got)
	}
}

// decrypt turns HTTPS decryption on.
func decrypt(t *testing.T, f *fake.Fake) {
	t.Helper()
	if err := f.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"example.com"}, Acknowledged: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCapture(true); err != nil {
		t.Fatal(err)
	}
}

// startingAPI reports a core on its way, with the download of it or without.
type startingAPI struct {
	*fake.Fake
	starting, download atomic.Bool
	cancels            chan struct{}
}

func (a *startingAPI) Status() model.Status {
	st := a.Fake.Status()
	if a.starting.Load() {
		st.Core = model.CoreStarting
	}
	return st
}

func (a *startingAPI) CoreDownload() model.CoreDownload {
	return model.CoreDownload{Active: a.download.Load()}
}

func (a *startingAPI) CancelStart() error {
	a.cancels <- struct{}{}
	return nil
}

// TestTrayMenuCancelsStart: 内核 of the menu gives a start up, as the switch of
// the panel does, unless the core is still downloading.
func TestTrayMenuCancelsStart(t *testing.T) {
	api := &startingAPI{Fake: fake.NewInstant(), cancels: make(chan struct{}, 1)}
	api.starting.Store(true)
	var asked []string
	tr := &tray{h: refusingTrayHost{testTrayHost{api: api}, &asked}}
	item := func() *mygo.MenuItem {
		t.Helper()
		tr.refreshMenu(false)
		tr.mu.Lock()
		defer tr.mu.Unlock()
		it := tr.menu.ItemByID("core")
		if it == nil {
			t.Fatal("no 内核 in the menu")
		}
		return it
	}
	api.download.Store(true)
	if !item().Disabled {
		t.Error("内核 can be clicked while the core downloads")
	}
	api.download.Store(false)
	it := item()
	if it.Disabled || !it.IsChecked() {
		t.Fatalf("starting: disabled %v, checked %v", it.Disabled, it.IsChecked())
	}
	it.SetChecked(false) // MyGo does, before Click
	it.Click(it, nil)
	select {
	case <-api.cancels:
	case <-time.After(5 * time.Second):
		t.Fatal("the start was not given up")
	}
	if len(asked) != 0 {
		t.Errorf("asked the host for %q", asked)
	}
}

// TestTrayMenuCapture: 「HTTPS 解密」 is in the menu only while decrypting; else
// 打开抓包… is, which opens the page.
func TestTrayMenuCapture(t *testing.T) {
	f := fake.NewInstant()
	var asked []string
	tr := &tray{h: refusingTrayHost{testTrayHost{api: f}, &asked}}
	items := func() (on, open *mygo.MenuItem) {
		tr.refreshMenu(false)
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return tr.menu.ItemByID("capture"), tr.menu.ItemByID("open-capture")
	}
	enable := func(on bool) {
		t.Helper()
		set := f.Settings()
		set.CaptureEnabled = on
		if err := f.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
	}
	enable(false)
	if on, open := items(); on != nil || open != nil {
		t.Fatal("抓包 is not enabled, yet it is in the menu")
	}
	enable(true)
	on, open := items()
	if on != nil || open == nil || open.Label != "打开抓包…" {
		t.Fatalf("not decrypting: HTTPS 解密 %v, 打开抓包… %v", on != nil, open != nil)
	}
	open.Click(open, nil)
	if len(asked) != 1 || asked[0] != OpenCapture {
		t.Errorf("打开抓包… asked for %q", asked)
	}
	decrypt(t, f)
	if on, open := items(); on == nil || !on.IsChecked() || open != nil {
		t.Errorf("decrypting: HTTPS 解密 %v, 打开抓包… %v", on != nil, open != nil)
	}
}
