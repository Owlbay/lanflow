package overview

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func TestEffectiveOrder(t *testing.T) {
	def := []string{"a", "b", "c", "d"}
	got := effectiveOrder([]string{"c", "unknown", "c", "a"}, def)
	want := []string{"c", "a", "b", "d"}
	if !slices.Equal(got, want) {
		t.Fatalf("effectiveOrder = %v, want %v", got, want)
	}
	got = effectiveOrder(nil, def)
	if !slices.Equal(got, def) {
		t.Fatalf("effectiveOrder(nil) = %v, want %v", got, def)
	}
}

func TestReorderCardAndResetDesktop(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormDesktop, p.View), 1000, 900)
	tt.Frame()
	tt.Frame()

	downBefore := p.cardBoxes[cardDown]
	upBefore := p.cardBoxes[cardUp]
	if downBefore.W == 0 || upBefore.W == 0 || downBefore.X >= upBefore.X {
		t.Fatalf("unexpected initial card boxes: down=%+v up=%+v", downBefore, upBefore)
	}

	// Drag the top-left 6-dot handle of "up" onto "down".
	handle, ok := tt.AccessByRole(ui.RoleSplitter, i18n.Tf("拖动排序：%s", i18n.T("上传")))
	if !ok {
		t.Fatalf("missing drag handle for 上传")
	}
	sx, sy := handle.Bounds.X+handle.Bounds.W/2, handle.Bounds.Y+handle.Bounds.H/2
	tx, ty := downBefore.X+downBefore.W/2, downBefore.Y+downBefore.H/2
	tt.Press(sx, sy)
	tt.Move(sx+10, sy)
	tt.Move(tx, ty)
	tt.Release(tx, ty)
	tt.Frame()
	tt.Frame()

	if !p.hasCustomOrder(false) {
		t.Fatalf("expected custom order after drag, order=%v", p.order)
	}
	saved := f.UIState().OverviewOrder
	if len(saved) == 0 {
		t.Fatalf("expected OverviewOrder persisted in UIState")
	}
	if p.cardBoxes[cardUp].X >= p.cardBoxes[cardDown].X {
		t.Fatalf("expected 上传 left of 下载 after reorder: up=%+v down=%+v", p.cardBoxes[cardUp], p.cardBoxes[cardDown])
	}

	// Fresh Page restores persisted order.
	p2 := New(e)
	tt2 := envtest.NewSketchTester(t, envtest.Themed(env.FormDesktop, p2.View), 1000, 900)
	tt2.Frame()
	tt2.Frame()
	if p2.cardBoxes[cardUp].X >= p2.cardBoxes[cardDown].X {
		t.Fatalf("fresh Page did not restore order: up=%+v down=%+v", p2.cardBoxes[cardUp], p2.cardBoxes[cardDown])
	}

	// Reset restores default positions and clears persisted state.
	p2.resetOrder()
	tt2.Frame()
	tt2.Frame()
	if p2.hasCustomOrder(false) || len(f.UIState().OverviewOrder) != 0 {
		t.Fatalf("resetOrder did not clear state: order=%v saved=%v", p2.order, f.UIState().OverviewOrder)
	}
	if p2.cardBoxes[cardDown].X >= p2.cardBoxes[cardUp].X {
		t.Fatalf("expected 下载 left of 上传 after reset: down=%+v up=%+v", p2.cardBoxes[cardDown], p2.cardBoxes[cardUp])
	}
}

func TestReorderCardPhone(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.Phone, e.Mobile, e.Touch = true, true, true
	e.SetForm(env.FormPhone)
	p := New(e)
	tt := envtest.NewScaledTesterWith(t, envtest.Themed(env.FormPhone, p.View), 390, 2000, ui.TesterOptions{})
	tt.Frame()
	tt.Frame()

	// Mobile must NOT render any 6-dot drag handle (RoleSplitter).
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleSplitter {
			t.Fatalf("mobile unexpectedly rendered drag handle %q (%+v)", a.Name, a.Bounds)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleSplitter, i18n.Tf("拖动排序：%s", i18n.T("模式"))); ok {
		t.Fatalf("phone 模式 card must not render a 6-dot drag handle")
	}

	connBox := p.cardBoxes[cardConnection]
	modeBox := p.cardBoxes[cardMode]
	if modeBox.Y <= connBox.Y {
		t.Fatalf("expected 模式 below 连接状态 initially: conn=%+v mode=%+v", connBox, modeBox)
	}

	// Long-press the 模式 card (no handle needed) to enter drag + jiggle mode.
	sx, sy := modeBox.X+modeBox.W/2, modeBox.Y+modeBox.H/2
	tx, ty := connBox.X+connBox.W/2, connBox.Y+connBox.H/2
	tt.FingerDown(sx, sy)
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	if p.dragging != cardMode {
		t.Fatalf("expected long-press to activate dragging=%q, got %q (holdID=%q)", cardMode, p.dragging, p.holdID)
	}

	// Drag upward past slop onto 连接状态 and release.
	tt.FingerMove(sx, sy-16)
	tt.Frame()
	tt.FingerMove(tx, ty)
	tt.Frame()
	tt.FingerUp(tx, ty)
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	tt.Frame()

	if p.dragging != "" {
		t.Fatalf("expected dragging cleared after release, got %q", p.dragging)
	}
	if p.cardBoxes[cardMode].Y >= p.cardBoxes[cardConnection].Y {
		t.Fatalf("expected 模式 above 连接状态 after phone drag: conn=%+v mode=%+v", p.cardBoxes[cardConnection], p.cardBoxes[cardMode])
	}
	if len(f.UIState().OverviewOrder) == 0 {
		t.Fatalf("phone drag did not persist OverviewOrder")
	}
}

func TestPhoneQuickSwipeScrollsAndQuickTapClicks(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.Phone, e.Mobile, e.Touch = true, true, true
	e.SetForm(env.FormPhone)
	var sc ui.ScrollState
	e.PhoneScroll = func(env.Page) *ui.ScrollState { return &sc }
	p := New(e)
	tt := envtest.NewScaledTesterWith(t, envtest.Themed(env.FormPhone, p.View), 390, 600, ui.TesterOptions{})
	tt.Frame()
	tt.Frame()

	// 1. Quick vertical swipe scrolls the page and does NOT trigger drag mode.
	tt.FingerDown(195, 350)
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(195, 250)
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(195, 180)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if p.dragging != "" {
		t.Fatalf("quick swipe unexpectedly entered drag mode: dragging=%q", p.dragging)
	}
	tt.FingerUp(195, 180)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if sc.Y <= 0 {
		t.Fatalf("expected quick vertical swipe to scroll page, got sc.Y=%v", sc.Y)
	}

	// Scroll back to top and check quick tap on 全局 segment.
	sc.Y = 0
	tt.Frame()
	tt.Frame()
	seg, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("全局"))
	if !ok {
		t.Fatalf("missing 全局 segment button")
	}
	tt.FingerDown(seg.Bounds.X+seg.Bounds.W/2, seg.Bounds.Y+seg.Bounds.H/2)
	tt.Advance(40 * time.Millisecond)
	tt.FingerUp(seg.Bounds.X+seg.Bounds.W/2, seg.Bounds.Y+seg.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if p.dragging != "" {
		t.Fatalf("quick tap entered drag mode: %q", p.dragging)
	}
	if f.Status().Mode != model.ModeGlobal {
		t.Fatalf("expected quick tap to switch mode to global, got %v", f.Status().Mode)
	}

	// 3. Long-pressing a clickable card (订阅) and lifting without moving must
	// cancel drag cleanly without accidentally navigating.
	subBox := p.cardBoxes[cardSub]
	if subBox.W <= 0 || subBox.H <= 0 {
		t.Fatalf("missing 订阅 card box")
	}
	sc.Y = max(0, subBox.Y-150)
	tt.Frame()
	tt.Frame()
	subBox = p.cardBoxes[cardSub]
	r.nav = nil
	sx, sy := subBox.X+subBox.W/2, subBox.Y+subBox.H/2
	tt.FingerDown(sx, sy)
	// Pass MyGo's touch pressDelay (~100ms) on scrollable content, then hold past mobileHoldDelay.
	tt.Advance(120 * time.Millisecond)
	tt.Advance(320 * time.Millisecond)
	tt.Frame()
	if p.dragging != cardSub {
		t.Fatalf("expected long-press on 订阅 to enter drag mode, got %q (holdID=%q)", p.dragging, p.holdID)
	}
	if !tt.FramePending() {
		t.Fatalf("expected active drag/jiggle mode to keep animation frames pending")
	}
	tt.FingerUp(sx, sy)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if p.dragging != "" {
		t.Fatalf("expected dragging cleared after unmoved release, got %q", p.dragging)
	}
	if len(r.nav) != 0 {
		t.Fatalf("unmoved long-press release unexpectedly navigated: %v", r.nav)
	}
}

func TestKeyboardReorderCard(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormDesktop, p.View), 1000, 900)
	tt.Frame()
	tt.Frame()

	// Move cardDown one slot right via keyboard.
	p.moveCard(cardDown, 1, []string{cardConnection, cardDown, cardUp})
	tt.Frame()
	tt.Frame()
	if p.cardBoxes[cardUp].X >= p.cardBoxes[cardDown].X {
		t.Fatalf("keyboard move failed: up=%+v down=%+v", p.cardBoxes[cardUp], p.cardBoxes[cardDown])
	}
}

func TestHeroNodeUsesExitCountryWhenNoRoutes(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	px := f.Proxies()
	node, _ := mainNode(px)
	if node == "" {
		t.Fatalf("no main node in fake snapshot")
	}
	// Fake snapshot sets ExitCountry; clear name clue test by passing rs=nil.
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormPhone, func(c *ui.Context) {
		p.heroNode(c, model.Status{Core: model.CoreStopped, Mode: model.ModeRule}, nil)
	}), 390, 200)
	tt.Frame()
	cc := px.Proxies[node].ExitCountry
	if cc == "" {
		cc = "JP"
	}
	if !tt.HasText(env.CountryText(cc)) {
		t.Fatalf("heroNode with rs=nil missing flag label %q; texts=%q", env.CountryText(cc), tt.Texts())
	}
}

func TestAndroidPhoneMoreMenuResetOrder(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.Phone, e.Mobile, e.Touch = true, true, true
	e.SetForm(env.FormPhone)
	p := New(e)
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormPhone, p.PhoneActions), 390, 400)
	tt.Frame()

	// Default order: ⋯ omits 恢复默认排列 so appearance menu geometry stays unchanged.
	if err := tt.Click(i18n.T("更多")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if tt.HasText(i18n.T("恢复默认排列")) {
		t.Fatalf("Android phone ⋯ should hide 恢复默认排列 when order is default")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()

	// Custom order: ⋯ shows 恢复默认排列 and clicking it resets OverviewOrder.
	p.reorderCard(cardMode, cardConnection, defaultOrderPhone)
	tt.Frame()
	if err := tt.Click(i18n.T("更多")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(i18n.T("恢复默认排列")) {
		t.Fatalf("Android phone ⋯ missing 恢复默认排列 with custom order; texts=%q", tt.Texts())
	}
	if err := tt.Click(i18n.T("恢复默认排列")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if p.hasCustomOrder(true) || len(f.UIState().OverviewOrder) != 0 {
		t.Fatalf("expected reset order from Android ⋯ menu, got order=%v saved=%v", p.order, f.UIState().OverviewOrder)
	}
}
