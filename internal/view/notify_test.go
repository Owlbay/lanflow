package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

func TestNoteLevels(t *testing.T) {
	for l, want := range map[env.Level]time.Duration{env.Done: 2500 * time.Millisecond, env.News: 6 * time.Second, env.Attention: 10 * time.Second,
		env.Todo: 10 * time.Second, env.Deleted: 8 * time.Second, env.Doing: 0, env.Ask: 0} {
		if got := l.Timeout(); got != want {
			t.Errorf("level %d: Timeout = %v, want %v", l, got, want)
		}
	}
	// A long explanation takes longer to read: a second for each 10 letters
	// over 40, 15 seconds at most.
	for n, want := range map[int]time.Duration{40: 10, 41: 11, 50: 11, 51: 12, 500: 15} {
		if got := (env.Note{Level: env.Attention, Detail: strings.Repeat("字", n)}).Timeout(); got != want*time.Second {
			t.Errorf("%d letters: Timeout = %v, want %v s", n, got, want)
		}
	}
	a, b := env.Note{Title: "已复制"}, env.Note{Level: env.Attention, Title: "已复制"}
	if a.MergeKey() == b.MergeKey() {
		t.Error("notes of different levels must not merge")
	}
	if a.MergeKey() != (env.Note{Title: "已复制", Detail: "x"}).MergeKey() {
		t.Error("notes of one level and title must merge")
	}
	if got := (env.Note{Title: "a", Key: "k"}).MergeKey(); got != "k" {
		t.Errorf("MergeKey with Key = %q, want k", got)
	}
}

// showNote queues n and lets its toast fade in.
func showNote(s *Shell, tt *ui.Tester, n env.Note) {
	s.toast(n)
	settleToast(tt)
}

func TestToastsMergeAndCount(t *testing.T) {
	_, s, tt := newSketch(t)
	tt.Frame()
	copied := i18n.T("已复制")
	showNote(s, tt, env.Note{Title: copied})
	showNote(s, tt, env.Note{Title: copied})
	if !tt.HasText(copied + " ×2") {
		t.Fatalf("the same note twice should read ×2; texts: %q", tt.Texts())
	}
	n := 0
	for _, x := range tt.Texts() {
		if x == copied || x == copied+" ×2" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the same note twice should be one toast, found %d", n)
	}
	// Once it has gone, the count starts again.
	pass(tt, env.Done.Timeout()+time.Second)
	tt.Frame()
	showNote(s, tt, env.Note{Title: copied})
	if tt.HasText(copied+" ×2") || !tt.HasText(copied) {
		t.Fatalf("a note after the toast closed should count from 1; texts: %q", tt.Texts())
	}
}

func TestDesktopToastPlacement(t *testing.T) {
	for _, page := range []env.Page{env.Overview, env.Proxies} {
		_, s, tt := newSketch(t)
		s.navigate(page, "")
		tt.Frame()
		msg := i18n.Tf("已切换到 %s", "东京 03")
		showNote(s, tt, env.Note{Title: msg})
		r, ok := tt.Find(msg)
		if !ok {
			t.Fatalf("%s: toast not found; texts: %q", page, tt.Texts())
		}
		if r.Y < DefaultHeight*2/3 {
			t.Errorf("%s: toast at y=%v: desktop toasts sit at the bottom, clear of the header and the controls under it", page, r.Y)
		}
		if r.X < SidebarWidth || r.X > SidebarWidth+120 {
			t.Errorf("%s: toast at x=%v: desktop toasts sit in the page's bottom left corner, clear of the sidebar and the map's controls", page, r.X)
		}
		if page == env.Proxies {
			// The header's search field stays reachable while it shows.
			click(t, tt, i18n.T("搜索节点"))
		}
	}
}

// phoneToast shows a note on a phone shell of the given look and returns
// where its line is, with the screen's size.
func phoneToast(t *testing.T, look mobile.Look, n env.Note) (*Shell, *ui.Tester, ui.Rect, float32, float32) {
	t.Helper()
	mobile.SetLook(look)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	_, s, tt := newPhoneTest(t)
	w, h := float32(390), float32(844)
	if look == mobile.Material {
		w, h = 360, 780
		tt.SetSize(int(w), int(h))
		tt.SetInsets(24, 0, 0, 0)
	}
	tt.Frame()
	showNote(s, tt, n)
	r, ok := tt.Find(n.Title)
	if !ok {
		t.Fatalf("toast not found; texts: %q", tt.Texts())
	}
	return s, tt, r, w, h
}

func TestPhoneToastPlacement(t *testing.T) {
	long := i18n.T("订阅更新失败：连接超时。仍在使用上次的配置。")
	for _, tc := range []struct {
		name string
		look mobile.Look
		bar  float32 // the bar of tabs with the system's
	}{{"ios", mobile.Cupertino, 49 + 34}, {"android", mobile.Material, 80}} {
		t.Run(tc.name, func(t *testing.T) {
			_, tt, r, w, h := phoneToast(t, tc.look, env.Note{Level: env.Attention, Title: long})
			if bottom := r.Y + r.H; bottom > h-tc.bar || bottom < h-tc.bar-60 {
				t.Errorf("toast line %v is not right above the bar of tabs (screen height %v)", r, h)
			}
			if r.X < 12 || r.X+r.W > w-12 || r.W < w/2 {
				t.Errorf("toast line %v should span the screen (width %v)", r, w)
			}
			// Above the keyboard, which covers the bar.
			tt.SetInsets(40, 0, 300, 0)
			pass(tt, time.Second)
			if r, _ := tt.Find(long); r.Y+r.H > h-300 || r.Y+r.H < h-360 {
				t.Errorf("toast line %v is not right above the keyboard (screen height %v)", r, h)
			}
		})
	}
}

func TestPhoneToastSwipeAway(t *testing.T) {
	msg := i18n.T("已复制")
	swiped := func(t *testing.T, look mobile.Look, dx, dy float32) bool {
		_, tt, r, _, _ := phoneToast(t, look, env.Note{Title: msg})
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.FingerDown(x, y)
		for i := float32(1); i <= 6; i++ {
			tt.FingerMove(x+dx*i/6, y+dy*i/6)
			tt.Frame()
		}
		tt.FingerUp(x+dx, y+dy)
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
		if now, ok := tt.Find(msg); ok && (now.X != r.X || now.Y != r.Y) {
			t.Errorf("swiped by %v, %v it stays at %v, was at %v", dx, dy, now, r)
		}
		return !tt.HasText(msg)
	}
	for _, x := range []struct {
		dx, dy float32
		gone   bool
	}{{-72, 0, true}, {72, 0, true}, {0, 72, true}, {0, -72, false}, {30, 0, false}, {0, 30, false}} {
		for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
			if got := swiped(t, look, x.dx, x.dy); got != x.gone {
				t.Errorf("look %v, swiped by %v, %v: gone %v, want %v", look, x.dx, x.dy, got, x.gone)
			}
		}
	}
}
