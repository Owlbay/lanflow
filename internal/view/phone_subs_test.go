package view

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneSubsCards: on a phone the 订阅 page shows borderless cards
// without the desktop's buttons: a tap on one uses it, a swipe left shows
// 编辑 and 删除, and the top bar's + opens the import menu.
func TestPhoneSubsCards(t *testing.T) { mobileLooks(t, testPhoneSubsCards) }

func testPhoneSubsCards(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	s.navigate(env.Subs, "")
	tt.Frame()
	// ⟳ and ⋯ are icons, a finger's size.
	for _, icon := range []string{i18n.T("全部更新"), i18n.Tf("更多 %s", "备用机场")} {
		b, ok := tt.AccessByRole(ui.RoleButton, icon)
		if !ok {
			b, ok = tt.AccessByRole(ui.RoleMenuButton, icon)
		}
		if !ok || b.Bounds.W < env.TouchSize || b.Bounds.H < env.TouchSize {
			t.Fatalf("%q: %v %+v", icon, ok, b.Bounds)
		}
	}
	// (备用机场's config fails the fake's check: 本地测试's does not.)
	click(t, tt, "本地测试")
	tt.Frame()
	for _, sub := range api.Subscriptions() {
		if sub.Current && sub.Name != "本地测试" {
			t.Fatalf("tapping a card did not use it: %s is current", sub.Name)
		}
	}
	wait := func(d time.Duration) {
		for range int(d / (16 * time.Millisecond)) {
			pass(tt, 16*time.Millisecond)
		}
	}
	// A swipe left on 备用机场 shows 删除 at the card's end; a tap on it
	// deletes, until 撤销.
	r, ok := tt.Find("备用机场")
	if !ok {
		t.Fatalf("no 备用机场: %q", tt.Texts())
	}
	y := r.Y + r.H/2
	tt.FingerDown(350, y)
	wait(50 * time.Millisecond)
	for x := float32(330); x >= 150; x -= 20 {
		tt.FingerMove(x, y)
		tt.Frame()
		pass(tt, 16*time.Millisecond)
	}
	wait(200 * time.Millisecond)
	tt.FingerUp(150, y)
	wait(2 * time.Second)
	tt.FingerDown(350, y)
	tt.FingerUp(350, y)
	tt.Frame()
	tt.Frame()
	settleToast(tt)
	if !tt.HasText(i18n.Tf("已删除「%s」", "备用机场")) || tt.HasText(i18n.Tf("更多 %s", "备用机场")) {
		t.Fatalf("swiped 备用机场, then tapped 删除: %q", tt.Texts())
	}
	click(t, tt, i18n.T("撤销|删除"))
	tt.Frame()
	if !tt.HasText(i18n.Tf("更多 %s", "备用机场")) || len(api.Subscriptions()) != 3 {
		t.Fatalf("taken back, but not there: %q", tt.Texts())
	}
	// (The pull to refresh: subs.TestPhonePullRefresh; a desktop system's
	// scroll views have no overscroll for a finger to pull.)
	// The top bar's + is a finger's size and opens the imports.
	plus, ok := tt.Find(i18n.T("导入"))
	if !ok || plus.W < env.TouchSize || plus.H < env.TouchSize || plus.Y > 120 || plus.X+plus.W > 390 {
		t.Fatalf("+ of the top bar: %v %v", plus, ok)
	}
	click(t, tt, i18n.T("导入"))
	if menu := strings.Join(tt.Menu(), "|"); !strings.Contains(menu, i18n.T("从链接导入…")) || !strings.Contains(menu, i18n.T("新建聚合订阅…")) {
		t.Fatalf("+ menu: %q", menu)
	}
}

// deleteCounter counts the deletions that reach the service.
type deleteCounter struct {
	*fake.Fake
	deleted []string
}

func (a *deleteCounter) DeleteSubscription(id string) error {
	a.deleted = append(a.deleted, id)
	return a.Fake.DeleteSubscription(id)
}

// TestUndoDeleteSubscription: ⋯ → 删除 takes the row away at once, and the
// subscription goes when its 6 seconds are over, or as the app quits, once;
// not at all when 撤销 brings it back.
func TestUndoDeleteSubscription(t *testing.T) {
	const name = "本地测试"
	more := i18n.Tf("更多 %s", name) // the row's ⋯
	for _, phone := range []bool{false, true} {
		for what, tc := range map[string]struct {
			end     func(t *testing.T, s *Shell, tt *ui.Tester)
			deleted int
			back    bool
		}{
			"taken back": {func(t *testing.T, _ *Shell, tt *ui.Tester) {
				click(t, tt, i18n.T("撤销|删除"))
				pass(tt, 10*time.Second)
			}, 0, true},
			"its time over": {func(t *testing.T, _ *Shell, tt *ui.Tester) { pass(tt, 6*time.Second) }, 1, false},
			"the app quits": {func(t *testing.T, s *Shell, _ *ui.Tester) { s.Close() }, 1, false},
		} {
			t.Run(fmt.Sprintf("%s, phone %v", what, phone), func(t *testing.T) {
				api := &deleteCounter{Fake: fake.NewInstant()}
				s := New(api, Options{Sync: true, Mobile: phone})
				w, h := 1000, 700
				if phone {
					w, h = 390, 844
				}
				tt := newSketchTester(t, s.View, w, h)
				defer s.Close()
				s.navigate(env.Subs, "")
				tt.Frame()
				click(t, tt, more)
				if err := tt.ChooseMenuItem(i18n.T("删除")); err != nil {
					t.Fatal(err)
				}
				settleToast(tt)
				if tt.HasText(more) || !tt.HasText(i18n.Tf("已删除「%s」", name)) || len(api.deleted) != 0 {
					t.Fatalf("deleted: %q on the page, %q in the service", tt.Texts(), api.deleted)
				}
				tc.end(t, s, tt)
				if len(api.deleted) != tc.deleted {
					t.Errorf("%d deletions, want %d", len(api.deleted), tc.deleted)
				}
				if what == "the app quits" {
					return // and draws no more
				}
				tt.Frame()
				if tt.HasText(more) != tc.back {
					t.Errorf("the row is back: %v, want %v: %q", !tc.back, tc.back, tt.Texts())
				}
			})
		}
	}
}
