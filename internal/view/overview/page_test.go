package overview

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

type rec struct {
	toasts, nav []string
}

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(p env.Page, a string) { r.nav = append(r.nav, string(p)+":"+a) },
		Arg:      func(env.Page) string { return "" },
		Toast:    func(m string, bad bool) { r.toasts = append(r.toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				r.toasts = append(r.toasts, err.Error())
			} else if ok != "" {
				r.toasts = append(r.toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) { onOK() },
		Redraw:  func() {},
	}
	return e, r
}

// TestMapDrawsRoutesAndDestinations renders the overview over the fake API
// and checks the map produced clickable arcs and destination countries,
// and that clicking an arc opens the connections page filtered to its route.
func TestMapDrawsRoutesAndDestinations(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if len(p.hits) == 0 {
		t.Fatalf("no arcs drawn; texts: %q", tt.Texts())
	}
	groups := map[string]bool{}
	for _, h := range p.hits {
		groups[h.group] = true
	}
	if !groups["节点选择"] {
		t.Errorf("main route not drawn: %v", groups)
	}
	ds := p.dests.lists["节点选择"]
	if len(ds) == 0 {
		t.Fatalf("no destination countries for 节点选择: %+v", p.dests.lists)
	}
	countries := map[string]int{}
	for _, d := range ds {
		countries[d.place.Country] = d.conns
	}
	if countries["US"] == 0 || countries["NL"] == 0 {
		t.Errorf("expected US and NL destinations, got %v", countries)
	}
	you, _ := p.youPlace()
	if got := mapDescription(you, p.routes(time.Time{}), p.dests.lists); got != "出口地图：从你所在的上海到东京、香港；目标国家：美国、荷兰" {
		t.Errorf("map description: %q", got)
	}

	// Click the middle of the main route's arc.
	var main hitArc
	for _, h := range p.hits {
		if h.group == "节点选择" {
			main = h
		}
	}
	mid := main.pts[len(main.pts)/2]
	tt.ClickAt(mid[0], mid[1])
	tt.Frame()
	if len(r.nav) != 1 || r.nav[0] != "conns:节点选择" {
		t.Errorf("clicking the arc should open the connections page filtered to the route, got %v", r.nav)
	}
}

// noTotal is the fake API with the subscriptions' total traffic unknown.
type noTotal struct{ app.API }

func (n noTotal) Subscriptions() []model.Subscription {
	subs := n.API.Subscriptions()
	for i := range subs {
		subs[i].Total = 0
	}
	return subs
}

// TestSubscriptionExpiryWithoutTotal: the expiry shows even when the
// total traffic is unknown (docs/design.md §5.1 当前订阅).
func TestSubscriptionExpiryWithoutTotal(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = noTotal{f}
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if !tt.HasText("到期 2027-03-01") {
		t.Errorf("expiry missing without a total: %q", tt.Texts())
	}
	if tt.HasText("已用流量") {
		t.Errorf("progress bar should not show without a total")
	}
}

// TestSideDividerResizes: dragging the gap between the map and the side
// column moves room between them, within bounds, and a double click puts
// the default back.
func TestSideDividerResizes(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 720)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("调整出口地图与右侧栏宽度")
	if !ok {
		t.Fatalf("no divider; texts: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Frame()
	tt.Move(x-200, y)
	tt.Frame()
	tt.Release(x-200, y)
	tt.Frame()
	if p.sideShare() <= sideDefault {
		t.Fatalf("side share %v after dragging left, want > %v", p.sideShare(), sideDefault)
	}
	p.setSide(1000)
	if p.sideShare() != sideMax {
		t.Fatalf("side share %v, want clamped to %v", p.sideShare(), sideMax)
	}
}

type coreErrorAPI struct{ app.API }

func (c coreErrorAPI) Status() model.Status {
	st := c.API.Status()
	st.Core = model.CoreError
	st.CoreError = "unexpected exit"
	return st
}

func TestTerminalRowVisibleOnResize(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h float32
		side float32
		mac  bool
		err  bool
	}{
		{"default", 980, 780, 0, false, false},
		{"min-680", 800, 680, 0, false, false},
		{"min-640", 800, 640, 0, false, false},
		{"min-600", 800, 600, 0, false, false},
		{"short-540", 800, 540, 0, false, false},
		{"min-600-narrow-side", 800, 600, sideMin, false, false},
		{"min-600-wide-side", 800, 600, sideMax, false, false},
		{"min-600-mac", 800, 600, 0, true, false},
		{"min-680-core-error-banner", 800, 680, 0, false, true},
		{"min-600-core-error-banner", 800, 600, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.NewInstant()
			e, r := testEnv(f)
			if tc.err {
				e.API = coreErrorAPI{f}
			}
			e.Mac = tc.mac
			p := New(e)
			if tc.side > 0 {
				p.setSide(tc.side)
			}
			tt := ui.NewTester(p.View, int(tc.w), int(tc.h))
			tt.Frame()
			tt.Frame()
			lbl, okLbl := tt.Find("终端代理")
			btn, okBtn := tt.Find("复制终端代理命令")
			goos := runtime.GOOS
			if tc.mac {
				goos = "darwin"
			}
			cmd := ProxyCommand(f.Status().MixedPort, goos)
			cmdR, okCmd := tt.Find(cmd)
			if !okLbl || !okBtn || !okCmd {
				t.Fatalf("missing element: lbl=%v cmd=%v btn=%v", okLbl, okCmd, okBtn)
			}
			for _, item := range []struct {
				name string
				r    ui.Rect
			}{
				{"label", lbl},
				{"cmd", cmdR},
				{"copy", btn},
			} {
				if item.r.W <= 0 || item.r.H <= 0 {
					t.Errorf("%s clipped to empty rect: %+v", item.name, item.r)
				}
				if item.r.Y < 0 || item.r.Y+item.r.H > tc.h {
					t.Errorf("%s overflows vertically (h=%.0f): %+v", item.name, tc.h, item.r)
				}
				if item.r.X < 0 || item.r.X+item.r.W > tc.w {
					t.Errorf("%s overflows horizontally (w=%.0f): %+v", item.name, tc.w, item.r)
				}
			}
			// Verify the copy button is actually clickable at this size.
			if err := tt.Click("复制终端代理命令"); err != nil {
				t.Fatalf("click copy button: %v", err)
			}
			if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "已复制" {
				t.Errorf("expected copy toast, got %v", r.toasts)
			}
		})
	}
}

type quickActionAPI struct {
	*fake.Fake
	testedAll   int
	updatedIDs  []string
	updatedAll  int
	restarted   int
	subUpdating bool
}

func (a *quickActionAPI) TestAllDelays() error { a.testedAll++; return nil }
func (a *quickActionAPI) UpdateSubscription(id string) error {
	a.updatedIDs = append(a.updatedIDs, id)
	return nil
}
func (a *quickActionAPI) UpdateAllSubscriptions() error { a.updatedAll++; return nil }
func (a *quickActionAPI) RestartCore() error            { a.restarted++; return nil }
func (a *quickActionAPI) Subscriptions() []model.Subscription {
	subs := a.Fake.Subscriptions()
	if a.subUpdating {
		for i := range subs {
			if subs[i].Current {
				subs[i].Updating = true
			}
		}
	}
	return subs
}

func TestHeaderQuickActionsAndSubInlineRefresh(t *testing.T) {
	api := &quickActionAPI{Fake: fake.NewInstant()}
	e, r := testEnv(api.Fake)
	e.API = api
	p := New(e)
	tt := ui.NewTester(p.View, 1100, 760)
	tt.Frame()

	// Header quick actions: 全部测速, 更新订阅, 重启内核.
	if err := tt.Click("全部测速"); err != nil {
		t.Fatalf("click 全部测速: %v", err)
	}
	if api.testedAll != 1 {
		t.Fatalf("TestAllDelays calls = %d, want 1", api.testedAll)
	}
	if err := tt.Click("更新订阅"); err != nil {
		t.Fatalf("click 更新订阅: %v", err)
	}
	if len(api.updatedIDs) != 1 || api.updatedIDs[0] != "s1" {
		t.Fatalf("updatedIDs = %v, want [s1]", api.updatedIDs)
	}
	if err := tt.Click("重启内核"); err != nil {
		t.Fatalf("click 重启内核: %v", err)
	}
	if api.restarted != 1 {
		t.Fatalf("RestartCore calls = %d, want 1", api.restarted)
	}

	// Inline refresh button on subscription card triggers UpdateSubscription
	// without navigating to Subs.
	if err := tt.Click("更新当前订阅"); err != nil {
		t.Fatalf("click 更新当前订阅: %v", err)
	}
	if len(api.updatedIDs) != 2 || api.updatedIDs[1] != "s1" {
		t.Fatalf("inline refresh updatedIDs = %v, want [s1 s1]", api.updatedIDs)
	}
	if len(r.nav) != 0 {
		t.Fatalf("inline refresh must not navigate, got %v", r.nav)
	}

	// Clicking the sibling card body navigates to Subs.
	if err := tt.Click("当前订阅，打开订阅页"); err != nil {
		t.Fatalf("click subscription card body: %v", err)
	}
	if len(r.nav) != 1 || r.nav[0] != "subs:" {
		t.Fatalf("nav = %v, want [subs:]", r.nav)
	}

	// While cur.Updating is true, inline refresh shows spinner and ignores clicks.
	api.subUpdating = true
	tt.Frame()
	if !tt.HasText("更新中") {
		t.Fatalf("expected updating spinner label while cur.Updating=true; texts: %q", tt.Texts())
	}
	_ = tt.Click("更新当前订阅")
	if len(api.updatedIDs) != 2 {
		t.Fatalf("disabled refresh button should not trigger update, got %v", api.updatedIDs)
	}
}

func TestSpeedChartHoverAndPeakScale(t *testing.T) {
	// Peak scale formatting.
	if got := peakSpeedScale([]int64{0, 0, 0}); got != 0 {
		t.Fatalf("zero traffic peakSpeedScale = %d, want 0", got)
	}
	if got := formatPeakScale([]int64{0, 0}); got != "0 B/s" {
		t.Fatalf("zero traffic formatPeakScale = %q, want 0 B/s", got)
	}
	down := []int64{100 << 10, 2 << 20, 4 << 20, 1 << 20}
	up := []int64{50 << 10, 120 << 10, 200 << 10, 80 << 10}
	if got := formatPeakScale(down); got != "4.6 MB/s" {
		t.Fatalf("formatPeakScale = %q, want 4.6 MB/s", got)
	}

	// Hover sample calculation at edges, middle, and out-of-bounds.
	if _, ok := speedHoverSample(-1, 200, up, down); ok {
		t.Fatal("negative px should not match")
	}
	if _, ok := speedHoverSample(201, 200, up, down); ok {
		t.Fatal("px > width should not match")
	}
	if _, ok := speedHoverSample(50, 200, up, []int64{100}); ok {
		t.Fatal("single sample should not match")
	}

	s0, ok := speedHoverSample(0, 300, up, down)
	if !ok || s0.Index != 0 || s0.AgoSec != 3 || s0.Down != down[0] || s0.Up != up[0] {
		t.Fatalf("left edge sample = %+v, ok=%v", s0, ok)
	}
	if got := formatHoverReadout(s0); got != "3 秒前 · ↓ 100.0 KB/s · ↑ 50.0 KB/s" {
		t.Fatalf("left edge readout = %q", got)
	}

	sLast, ok := speedHoverSample(300, 300, up, down)
	if !ok || sLast.Index != 3 || sLast.AgoSec != 0 || sLast.Down != down[3] || sLast.Up != up[3] {
		t.Fatalf("right edge sample = %+v, ok=%v", sLast, ok)
	}
	if got := formatHoverReadout(sLast); got != "现在 · ↓ 1.0 MB/s · ↑ 80.0 KB/s" {
		t.Fatalf("right edge readout = %q", got)
	}

	sMid, ok := speedHoverSample(200, 300, up, down)
	if !ok || sMid.Index != 2 || sMid.AgoSec != 1 || sMid.Down != down[2] || sMid.Up != up[2] {
		t.Fatalf("mid sample = %+v, ok=%v", sMid, ok)
	}

	// UI hover integration: moving pointer over speed-chart renders inline readout
	// and moving away restores the axis labels.
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1100, 760)
	tt.Frame()
	tt.Frame()
	axisRect, ok := tt.Find("60 秒前")
	if !ok {
		t.Fatalf("speed chart axis label not found in %q", tt.Texts())
	}
	// The 48pt chart canvas sits directly above the axis row.
	tt.Move(axisRect.X+60, axisRect.Y-24)
	tt.Frame()
	if tt.HasText("60 秒前") {
		t.Fatalf("expected hover readout to replace 60 秒前; texts: %q", tt.Texts())
	}
	foundReadout := false
	for _, txt := range tt.Texts() {
		if len(txt) > 0 && (txt[0] >= '0' && txt[0] <= '9') {
			// Check for our "N 秒前 · ↓ ... · ↑ ..." format.
			if idx := len(txt); idx > 0 {
				if containsAll(txt, "秒前", "↓", "↑") {
					foundReadout = true
					break
				}
			}
		}
	}
	if !foundReadout {
		t.Fatalf("expected inline hover readout while hovering speed chart; texts: %q", tt.Texts())
	}
	tt.Move(0, 0)
	tt.Frame()
	if !tt.HasText("60 秒前") || !tt.HasText("现在") {
		t.Fatalf("expected axis labels restored after hover leave; texts: %q", tt.Texts())
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		found := false
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// TestSyncPendingBanner: a sync change waiting for confirmation shows a
// line on the overview, and 查看 goes to 设置 › 同步.
func TestSyncPendingBanner(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStatePending,
		Pending: &model.SyncPending{Hash: "h", Reason: model.SyncUnverifiedLocked}}
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if !tt.HasText("同步文件有待确认的改动；输入同步口令后可验证并加载，也可以查看后手动确认。") {
		t.Fatalf("pending line missing: %q", tt.Texts())
	}
	if err := tt.Click("查看"); err != nil {
		t.Fatal(err)
	}
	if len(r.nav) == 0 || r.nav[len(r.nav)-1] != string(env.Settings)+":sync" {
		t.Fatalf("nav %q", r.nav)
	}
}
