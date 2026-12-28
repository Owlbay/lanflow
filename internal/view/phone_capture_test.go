package view

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneCapture opens 抓包 on a phone.
func phoneCapture(t *testing.T) (*Shell, *ui.Tester) {
	t.Helper()
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Capture, "")
	settlePhone(tt)
	return s, tt
}

// TestPhoneCaptureDetail: a tap on a row pushes its detail, titled with the
// host, and back returns to the list where it was.
func TestPhoneCaptureDetail(t *testing.T) {
	s, tt := phoneCapture(t)
	if tt.HasText(i18n.T("耗时")) {
		t.Fatalf("the desktop's table: %q", tt.Texts())
	}
	tt.Scroll(195, 400, 0, 120)
	settlePhone(tt)
	y := s.phoneScroll(env.Capture).Y
	if y < 60 {
		t.Fatalf("the list did not scroll: %v", y)
	}
	const row = "login.example.com/oauth/token"
	before, ok := tt.Find(row)
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	tapAt(tt, before)
	time.Sleep(50 * time.Millisecond) // the detail is read on a goroutine
	settlePhone(tt)
	if s.phoneTitle() != "login.example.com" || !tt.HasText(i18n.T("显示打码的原值")) || !tt.HasText("SNI") {
		t.Fatalf("no detail after a tap (title %q): %q", s.phoneTitle(), tt.Texts())
	}
	if _, ok := tt.Access(i18n.T("重新发送…")); !ok {
		t.Errorf("no 重新发送 in the top bar: %q", tt.Texts())
	}
	click(t, tt, i18n.T("返回"))
	settlePhone(tt)
	if _, ok := s.phoneSub(); ok || s.Page() != env.Capture {
		t.Fatalf("back shows %q", s.phoneTitle())
	}
	after, ok := tt.Find(row)
	if now := s.phoneScroll(env.Capture).Y; !ok || after != before || now != y {
		t.Errorf("the list moved: %v from %v, the row %+v from %+v", now, y, after, before)
	}
}

// TestPhoneCaptureConnection: the detail of an undecrypted connection leaves
// its host to the top bar.
func TestPhoneCaptureConnection(t *testing.T) {
	s, tt := phoneCapture(t)
	tt.SetSize(390, 3000)
	settlePhone(tt)
	const host = "discord.com"
	r, ok := tt.Find(host)
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	tapAt(tt, r)
	settlePhone(tt)
	n := 0
	for _, text := range tt.Texts() {
		if text == host {
			n++
		}
	}
	if s.phoneTitle() != host || n != 1 || !tt.HasText(i18n.T("解密此主机")) {
		t.Errorf("titled %q, the host shows %d times: %q", s.phoneTitle(), n, tt.Texts())
	}
}

// noDecryptAPI adds what is chosen for decryption and cannot turn it on.
type noDecryptAPI struct {
	*fake.Fake
	why error
}

// Connections has discord.com lead the others, right after the records: the
// fake's order is random.
func (a *noDecryptAPI) Connections() []model.Connection {
	cs := a.Fake.Connections()
	for i := range cs {
		cs[i].Start = time.Now().Add(-2 * time.Hour)
		if cs[i].Host == "discord.com:443" {
			cs[i].Start = time.Now().Add(-time.Hour)
		}
	}
	return cs
}

func (a *noDecryptAPI) AddCaptureDomain(host string, _ bool) error {
	return errors.Join(a.Fake.AddCaptureDomain(host, false), a.why)
}

func (a *noDecryptAPI) AddCaptureApp(path, name string, _ bool) error {
	return errors.Join(a.Fake.AddCaptureApp(path, name, false), a.why)
}

// TestPhoneCaptureRowDecrypt: 解密此主机 and 解密此程序 in a row's menu, by its
// ⋯ or a long press, say why they failed on the screen, wherever the list is
// scrolled, once, and leave the list where it is.
func TestPhoneCaptureRowDecrypt(t *testing.T) {
	const host, why = "discord.com", "端口 9091 被占用"
	for _, x := range []struct {
		name, item string
		long       bool
	}{
		{"host, ⋯", "解密此主机", false},
		{"host, long press", "解密此主机", true},
		{"program, ⋯", "解密此程序", false},
		{"program, long press", "解密此程序", true},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := New(&noDecryptAPI{Fake: fake.NewInstant(), why: errors.New(why)}, Options{Mobile: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, 390, 700)
			tt.SetInsets(47, 0, 34, 0)
			s.navigate(env.Capture, "")
			settlePhone(tt)
			shown := func() (n int) {
				for _, a := range tt.AccessAll() {
					if a.Name == why && a.Role != ui.RoleStatus && a.Bounds.Y >= 47 && a.Bounds.Y+a.Bounds.H <= 700-34 {
						n++
					}
				}
				return n
			}
			tt.Scroll(195, 400, 0, 250)
			settlePhone(tt)
			y := s.phoneScroll(env.Capture).Y
			row, ok := tt.Find(host)
			if !ok || y < 150 {
				t.Fatalf("scrolled %v, the row at %v: %q", y, row, tt.Texts())
			}
			cx, cy := row.X+row.W/2, row.Y+row.H/2
			if x.long {
				tt.FingerDown(cx, cy)
				pass(tt, time.Second)
				tt.FingerUp(cx, cy)
				tt.Frame()
			} else {
				tapAt(tt, ui.Rect{X: row.X + row.W - 26, Y: cy}) // at the row's end
			}
			if err := tt.ChooseMenuItem(i18n.T(x.item)); err != nil {
				t.Fatalf("%v, the row at %v: %q", err, row, tt.Menu())
			}
			settlePhone(tt)
			click(t, tt, i18n.T("添加并开启解密"))
			settlePhone(tt)
			if n := shown(); n != 1 {
				t.Fatalf("says why %d times: %q", n, tt.Texts())
			}
			if now := s.phoneScroll(env.Capture).Y; now != y {
				t.Errorf("the list moved: %v from %v", now, y)
			}
			tt.Scroll(195, 400, 0, -1000)
			settlePhone(tt)
			if n := shown(); n != 1 {
				t.Errorf("back at the switch it says why %d times: %q", n, tt.Texts())
			}
		})
	}
}

// TestPhoneCaptureBar: search opens a focused field, 选择范围 is a page of its
// own that back saves, and what opens the menu of a row is there.
func TestPhoneCaptureBar(t *testing.T) {
	s, tt := phoneCapture(t)
	click(t, tt, i18n.T("搜索"))
	settlePhone(tt)
	tt.Type("graphql")
	settlePhone(tt)
	if !tt.HasText("api.github.com/graphql") || tt.HasText("login.example.com") {
		t.Fatalf("search did not filter: %q", tt.Texts())
	}
	click(t, tt, i18n.T("搜索"))
	settlePhone(tt)
	if !tt.HasText("login.example.com") {
		t.Fatalf("closing the search keeps its filter: %q", tt.Texts())
	}

	click(t, tt, i18n.T("更多"))
	if err := tt.ChooseMenuItem(i18n.T("选择范围…")); err != nil {
		t.Fatal(err)
	}
	settlePhone(tt)
	if s.phoneTitle() != i18n.T("选择范围") || !tt.HasText(i18n.T("要解密的域名")) {
		t.Fatalf("no selection (title %q): %q", s.phoneTitle(), tt.Texts())
	}
	click(t, tt, i18n.T("完成"))
	settlePhone(tt)
	if _, ok := s.phoneSub(); ok {
		t.Fatalf("完成 stays on %q", s.phoneTitle())
	}

	click(t, tt, i18n.T("暂停"))
	settlePhone(tt)
	if _, ok := tt.Access(i18n.T("继续")); !ok || !tt.HasText(i18n.T("暂停期间的请求不会解密，也不会保存")) {
		t.Fatalf("not paused: %q", tt.Texts())
	}
}

// TestPhoneCaptureTouch: what a finger taps is large enough, in the list, a
// detail and the selection.
func TestPhoneCaptureTouch(t *testing.T) {
	_, tt := phoneCapture(t)
	tt.SetSize(390, 3000)
	settlePhone(tt)
	checkTouchTargets(t, tt, "list")
	r, _ := tt.Find("login.example.com/oauth/token")
	tapAt(tt, r)
	time.Sleep(50 * time.Millisecond)
	settlePhone(tt)
	checkTouchTargets(t, tt, "detail")
	click(t, tt, i18n.T("返回"))
	settlePhone(tt)
	click(t, tt, i18n.T("更多"))
	if err := tt.ChooseMenuItem(i18n.T("选择范围…")); err != nil {
		t.Fatal(err)
	}
	settlePhone(tt)
	checkTouchTargets(t, tt, "selection")
}

// TestPhoneCaptureRowButtons: a row has two buttons side by side, one that
// opens the detail and its ⋯: a screen reader does not look inside a button.
func TestPhoneCaptureRowButtons(t *testing.T) {
	_, tt := phoneCapture(t)
	const row = "login.example.com/oauth/token"
	open, ok := tt.AccessByRole(ui.RoleButton, row)
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	for _, a := range tt.AccessAll() {
		if a.Name != i18n.T("更多操作") || a.Bounds.Y+a.Bounds.H/2 < open.Bounds.Y || a.Bounds.Y+a.Bounds.H/2 > open.Bounds.Y+open.Bounds.H {
			continue
		}
		if a.Bounds.X < open.Bounds.X+open.Bounds.W {
			t.Errorf("⋯ at %+v is inside the row's button %+v", a.Bounds, open.Bounds)
		}
		if a.Bounds.W < env.TouchSize || a.Bounds.H < env.TouchSize || open.Bounds.H < env.TouchSize {
			t.Errorf("too small for a finger: %+v, %+v", a.Bounds, open.Bounds)
		}
		tapAt(tt, a.Bounds)
		if menu := tt.Menu(); len(menu) == 0 || menu[0] != i18n.T("重新发送") {
			t.Errorf("⋯ has %q", menu)
		}
		return
	}
	t.Fatalf("the row's ⋯ is not read: %q", tt.Texts())
}

// TestPhoneCaptureDetailTop: the first line of a request's detail, and of a
// connection's, stands off the edge of its card.
func TestPhoneCaptureDetailTop(t *testing.T) {
	for _, c := range []struct{ row, line string }{{"login.example.com/oauth/token", "POST"}, {"discord.com", "TCP · 443"}} {
		_, tt := phoneCapture(t)
		tt.SetSize(390, 3000)
		settlePhone(tt)
		r, ok := tt.Find(c.row)
		if !ok {
			t.Fatalf("no row: %q", tt.Texts())
		}
		tapAt(tt, r)
		time.Sleep(50 * time.Millisecond) // the detail is read on a goroutine
		settlePhone(tt)
		found := false
		for _, e := range layoutOf(tt) {
			if !strings.HasPrefix(e.text, c.line) {
				continue
			}
			card := e.outer
			for card != nil && card.fill.A == 0 {
				card = card.outer
			}
			if found = true; card == nil || e.box.Y-card.box.Y < 12 {
				t.Errorf("%q at %+v in the card %+v", e.text, e.box, card)
			}
			break
		}
		if !found {
			t.Errorf("no line %q: %q", c.line, tt.Texts())
		}
	}
}
