package capture_test

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view"
	"lanflow/internal/view/capture"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// clearsAPI counts how often the records were really dropped.
type clearsAPI struct {
	*fake.Fake
	cleared atomic.Int32
	through atomic.Int64 // the last one's

	later atomic.Pointer[model.CaptureFlow] // a record that came since
}

func (a *clearsAPI) CaptureFlows() []model.CaptureFlow {
	fs := a.Fake.CaptureFlows()
	if f := a.later.Load(); f != nil {
		fs = append(fs, *f)
	}
	return fs
}

func (a *clearsAPI) ClearCaptureFlows(through int64) error {
	a.cleared.Add(1)
	a.through.Store(through)
	return a.Fake.ClearCaptureFlows(through)
}

// newShell is the app's window on 抓包.
func newShell(t *testing.T, w, h int) (*clearsAPI, *ui.Tester) {
	t.Helper()
	api := &clearsAPI{Fake: fake.NewInstant()}
	s := view.New(api, view.Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, w, h)
	s.Env().Navigate(env.Capture, "")
	tt.Frame()
	return api, tt
}

func click(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	if err := tt.Click(text); err != nil {
		t.Fatalf("click %q: %v\n%q", text, err, tt.Texts())
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
}

// TestClearUndo: 清空记录 hides the records and 撤销 brings them back; left
// alone, they are dropped once the notification goes.
func TestClearUndo(t *testing.T) {
	const record = "login.example.com"
	api, tt := newShell(t, 1180, 780)
	clearAll := func() {
		t.Helper()
		if !tt.HasText(record) {
			t.Fatalf("no records: %q", tt.Texts())
		}
		click(t, tt, "更多")
		click(t, tt, "清空记录")
		if tt.HasText(record) || !tt.HasText("抓包记录已清空") || api.cleared.Load() != 0 {
			t.Fatalf("after 清空记录 (dropped %d times): %q", api.cleared.Load(), tt.Texts())
		}
	}
	clearAll()
	click(t, tt, "撤销")
	if !tt.HasText(record) || len(api.CaptureFlows()) == 0 {
		t.Fatalf("撤销 did not bring the records back: %q", tt.Texts())
	}
	tt.Advance(10 * time.Second)
	tt.Frame()
	if api.cleared.Load() != 0 {
		t.Fatal("the records were dropped after 撤销")
	}

	clearAll()
	for range 20 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	if n := api.cleared.Load(); n != 1 || len(api.CaptureFlows()) != 0 || tt.HasText(record) {
		t.Fatalf("dropped %d times, %d left: %q", n, len(api.CaptureFlows()), tt.Texts())
	}
}

// TestClearKeepsLaterRecords: 清空记录 is about the records there were at the
// click; one that comes while it can be taken back shows, and is not dropped
// with them.
func TestClearKeepsLaterRecords(t *testing.T) {
	const record, later = "login.example.com", "later.example.com"
	api, tt := newShell(t, 1180, 780)
	fs := api.CaptureFlows()
	last := fs[len(fs)-1]
	click(t, tt, "更多")
	click(t, tt, "清空记录")
	api.later.Store(&model.CaptureFlow{ID: last.ID + 1, Start: last.Start, Host: later, Port: 443, Proto: "tls", Done: true})
	if err := api.SetCaptureRecording(true); err != nil { // an event of the records
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(later) || tt.HasText(record) || api.cleared.Load() != 0 {
		t.Fatalf("while it can be taken back: %q", tt.Texts())
	}
	for range 20 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	if n, through := api.cleared.Load(), api.through.Load(); n != 1 || through != last.ID {
		t.Errorf("dropped %d times, up to %d, want once up to %d", n, through, last.ID)
	}
	if !tt.HasText(later) || tt.HasText(record) {
		t.Errorf("after it: %q", tt.Texts())
	}
}

// TestEnglishHeaderFits: in the smallest window in English the search field
// is at least 160 wide or an icon, and what the header holds is inside the
// window and does not overlap, the field's clear button included.
func TestEnglishHeaderFits(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	_, tt := newShell(t, view.MinWidth, view.MinHeight)
	check := func(what string, least int) {
		t.Helper()
		var held []ui.AccessInfo
		field, icon := false, false
		for _, a := range tt.AccessAll() {
			if a.Bounds.X < env.SidebarWidth || a.Bounds.Y > 60 {
				continue
			}
			held = append(held, a)
			if a.Search {
				field = true
				if what == "empty" && a.Bounds.W < env.SearchBoxMin-0.5 { // the clear button takes some of it
					t.Errorf("%s: search field %v wide", what, a.Bounds.W)
				}
			}
			if a.Role == ui.RoleButton && a.Name == i18n.T("搜索") {
				icon = true
			}
		}
		if !field && !icon {
			t.Errorf("%s: no search: %q", what, tt.Texts())
		}
		if len(held) < least {
			t.Errorf("%s: %d in the header, want %d", what, len(held), least)
		}
		slices.SortFunc(held, func(a, b ui.AccessInfo) int { return cmp.Compare(a.Bounds.X, b.Bounds.X) })
		for i, a := range held {
			end, room := a.Bounds.X+a.Bounds.W, float32(view.MinWidth)
			if i+1 < len(held) {
				room = held[i+1].Bounds.X
			}
			if end > room+0.5 {
				t.Errorf("%s: %q ends at %v, what follows starts at %v", what, a.Name, end, room)
			}
		}
	}
	check("empty", 5) // the title, the field, two buttons and ⋯
	box, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("搜索"))
	if !ok {
		return // an icon
	}
	tt.ClickAt(box.Bounds.X+box.Bounds.W/2, box.Bounds.Y+box.Bounds.H/2)
	tt.Type("github")
	tt.Frame()
	check("with a query", 6)
}

// slowAPI turns the decryption on when told to, and fails when err is set.
type slowAPI struct {
	*fake.Fake
	hold chan struct{}
	err  error
}

func (a *slowAPI) SetCapture(on bool) error {
	<-a.hold
	if a.err != nil {
		return a.err
	}
	return a.Fake.SetCapture(on)
}

// pageEnv is the shell for the page by itself, saying yes to what it asks.
func pageEnv(api app.API) *env.Env {
	return &env.Env{API: api, Kit: env.Basic(), Mac: true,
		Navigate: func(env.Page, string) {}, Arg: func(env.Page) string { return "" },
		Toast: func(string, bool) {}, Redraw: func() {},
		Confirm: func(_, _, _ string, _ bool, ok func()) { ok() }}
}

// tapDecrypt taps the HTTPS 解密 switch.
func tapDecrypt(t *testing.T, tt *ui.Tester) {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleSwitch, "HTTPS 解密")
	if !ok {
		t.Fatalf("no switch: %q", tt.Texts())
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	tt.Frame()
}

// TestTurningOn: HTTPS 解密 rests in the middle until the service answers and
// takes no taps meanwhile; a failure puts it back to off and says why.
func TestTurningOn(t *testing.T) {
	api := &slowAPI{Fake: fake.NewInstant(), hold: make(chan struct{}), err: errors.New("端口 9091 被占用")}
	e := pageEnv(api)
	jobs := envtest.NewAsync(e)
	tt := ui.NewTester(jobs.View(envtest.Themed(env.FormDesktop, capture.New(e).View)), 1180, 780)
	tap := func() { t.Helper(); tapDecrypt(t, tt) }
	on := func() bool {
		a, _ := tt.AccessByRole(ui.RoleSwitch, "HTTPS 解密")
		return a.Checked
	}

	tap()
	if !tt.HasText("正在开启…") || api.CaptureStatus().Enabled {
		t.Fatalf("not on its way: %q", tt.Texts())
	}
	tap() // takes none
	api.hold <- struct{}{}
	jobs.Settle(tt.Frame)
	if !tt.HasText("端口 9091 被占用") || tt.HasText("正在开启…") || on() || jobs.Finished() != 1 {
		t.Fatalf("after the failure (on %v, %d jobs): %q", on(), jobs.Finished(), tt.Texts())
	}

	api.err = nil
	tap()
	if tt.HasText("端口 9091 被占用") || !tt.HasText("正在开启…") {
		t.Fatalf("again: %q", tt.Texts())
	}
	api.hold <- struct{}{}
	jobs.Settle(tt.Frame)
	if !on() || !strings.Contains(strings.Join(tt.Texts(), "\n"), "后自动关闭") {
		t.Fatalf("not on: %q", tt.Texts())
	}
}

// lateAPI is a service whose core refuses the configuration once the
// decryption is off already, as internal/app/capture.go's captureOffLocked.
type lateAPI struct {
	*fake.Fake
	err error
}

func (a *lateAPI) SetCapture(on bool) error {
	if err := a.Fake.SetCapture(on); err != nil || on {
		return err
	}
	return a.err
}

// TestTurningOffFails: when the decryption went off but the service has an
// error to tell, the switch is off and the card says why until the next tap.
func TestTurningOffFails(t *testing.T) {
	const why = "重新加载配置失败"
	api := &lateAPI{Fake: fake.NewInstant(), err: errors.New(why)}
	e := pageEnv(api)
	jobs := envtest.NewAsync(e)
	tt := ui.NewTester(jobs.View(envtest.Themed(env.FormDesktop, capture.New(e).View)), 1180, 780)
	tap := func(want bool) {
		t.Helper()
		tapDecrypt(t, tt)
		jobs.Settle(tt.Frame)
		if a, _ := tt.AccessByRole(ui.RoleSwitch, "HTTPS 解密"); a.Checked != want || api.CaptureStatus().Enabled != want {
			t.Fatalf("the switch is on: %v, the decryption: %v, want %v", a.Checked, api.CaptureStatus().Enabled, want)
		}
	}
	tap(true)
	tap(false)
	for range 3 {
		tt.Advance(time.Second)
		tt.Frame()
		if !tt.HasText(why) {
			t.Fatalf("no reason: %q", tt.Texts())
		}
	}
	tap(true)
	if tt.HasText(why) {
		t.Fatalf("the reason outlived the next tap: %q", tt.Texts())
	}
}

// addAPI is slow to add a host and turn the decryption on, and fails when
// err is set.
type addAPI struct {
	*fake.Fake
	hold chan struct{}
	err  error
}

// Connections has discord.com lead the others, right after the records: the
// fake's order is random.
func (a *addAPI) Connections() []model.Connection {
	cs := a.Fake.Connections()
	for i := range cs {
		cs[i].Start = time.Now().Add(-2 * time.Hour)
		if cs[i].Host == "discord.com:443" {
			cs[i].Start = time.Now().Add(-time.Hour)
		}
	}
	return cs
}

func (a *addAPI) AddCaptureDomain(host string, enable bool) error {
	<-a.hold
	if a.err != nil {
		if err := a.Fake.AddCaptureDomain(host, false); err != nil {
			return err
		}
		return a.err
	}
	return a.Fake.AddCaptureDomain(host, enable)
}

// TestPhoneDetailTurningOn: a phone's detail covers the switch, so the detail
// 解密此主机 was tapped in says itself that the decryption is on its way and
// why it failed; another detail does not.
func TestPhoneDetailTurningOn(t *testing.T) {
	const why = "端口 9091 被占用"
	for _, fails := range []bool{true, false} {
		api := &addAPI{Fake: fake.NewInstant(), hold: make(chan struct{})}
		if fails {
			api.err = errors.New(why)
		}
		e := pageEnv(api)
		e.Phone = true
		jobs := envtest.NewAsync(e)
		p := capture.New(e)
		tt := ui.NewTester(jobs.View(envtest.Themed(env.FormPhone, p.View)), 390, 3000)
		click(t, tt, "discord.com")
		if !tt.HasText("解密此主机") || tt.HasText("HTTPS 解密") {
			t.Fatalf("no detail: %q", tt.Texts())
		}
		click(t, tt, "解密此主机")
		if !tt.HasText("正在开启…") {
			t.Fatalf("not on its way: %q", tt.Texts())
		}
		api.hold <- struct{}{}
		jobs.Settle(tt.Frame)
		if _, _, detail := p.PhoneSub(); !detail || tt.HasText("正在开启…") || tt.HasText(why) != fails || api.CaptureStatus().Enabled == fails {
			t.Fatalf("fails %v: in the detail %v, on %v: %q", fails, detail, api.CaptureStatus().Enabled, tt.Texts())
		}
		if !fails {
			continue
		}
		p.PhonePop()
		tt.Frame()
		if !tt.HasText("HTTPS 解密") || !tt.HasText(why) {
			t.Fatalf("the list does not say why: %q", tt.Texts())
		}
		click(t, tt, "login.example.com")
		if tt.HasText(why) {
			t.Fatalf("another detail says why: %q", tt.Texts())
		}
	}
}

// TestPhoneListTurningOn: 解密此主机 from a row's menu, the list scrolled
// past the switch, shows over the list that the decryption is on its way and
// why it failed; a success shows nothing, and in view the switch's card says
// it alone.
func TestPhoneListTurningOn(t *testing.T) {
	const why = "端口 9091 被占用"
	for _, fails := range []bool{true, false} {
		api := &addAPI{Fake: fake.NewInstant(), hold: make(chan struct{})}
		if fails {
			api.err = errors.New(why)
		}
		e := pageEnv(api)
		e.Phone = true
		scroll := &ui.ScrollState{}
		e.PhoneScroll = func(env.Page) *ui.ScrollState { return scroll }
		jobs := envtest.NewAsync(e)
		tt := ui.NewTester(jobs.View(envtest.Themed(env.FormPhone, capture.New(e).View)), 390, 700)
		// shown is how often text is wholly on the screen.
		shown := func(text string) (n int) {
			for _, a := range tt.AccessAll() {
				if a.Name == text && a.Bounds.Y >= 0 && a.Bounds.Y+a.Bounds.H <= 700 {
					n++
				}
			}
			return n
		}
		tt.Scroll(195, 400, 0, 250)
		tt.Frame()
		row, ok := tt.Find("discord.com")
		if !ok || scroll.Y < 150 {
			t.Fatalf("scrolled %v, the row at %v: %q", scroll.Y, row, tt.Texts())
		}
		tt.RightClickAt(row.X+row.W/2, row.Y+row.H/2)
		if err := tt.ChooseMenuItem("解密此主机"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if n := shown("正在开启…"); n != 1 {
			t.Fatalf("says it is on its way %d times: %q", n, tt.Texts())
		}
		api.hold <- struct{}{}
		jobs.Settle(tt.Frame)
		want := 0
		if fails {
			want = 1
		}
		if n := shown(why); n != want || shown("正在开启…") != 0 || api.CaptureStatus().Enabled == fails {
			t.Fatalf("fails %v: says why %d times, on %v: %q", fails, n, api.CaptureStatus().Enabled, tt.Texts())
		}
		scroll.Y = 0
		tt.Frame()
		tt.Frame()
		if n := shown(why); n != want {
			t.Fatalf("fails %v: back at the switch it says why %d times: %q", fails, n, tt.Texts())
		}
	}
}

// prereqAPI refuses to turn the decryption on for what the service does, in
// its words (internal/app/capture.go, captureOnLocked).
type prereqAPI struct {
	*fake.Fake
	installed model.CAState // what an installation or a new root comes to

	mu sync.Mutex // an installation runs off the UI thread, which reads ca
	ca model.CAState
}

func (a *prereqAPI) CaptureStatus() model.CaptureStatus {
	st := a.Fake.CaptureStatus()
	a.mu.Lock()
	defer a.mu.Unlock()
	st.CA = a.ca
	return st
}

func (a *prereqAPI) SetCapture(on bool) error {
	switch st := a.CaptureStatus(); {
	case !on:
	case st.Domains == 0 && st.Apps == 0:
		return errors.New(noSelection)
	case st.CA == model.CAExpiring:
		return errors.New(expiringRoot)
	case st.CA != model.CATrusted:
		return errors.New(noRoot)
	}
	return a.Fake.SetCapture(on)
}

func (a *prereqAPI) InstallCACert() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ca = a.installed
	return nil
}

func (a *prereqAPI) RegenerateCA() error { return a.InstallCACert() }

const (
	noSelection  = "还没有选择要解密的域名或程序。"
	noRoot       = "根证书尚未安装或系统尚未信任，请先在「抓包」页安装根证书。"
	expiringRoot = "根证书即将过期，请先在「抓包」页重新生成根证书。"
)

// TestFailureGoesOnceDealtWith: why HTTPS 解密 could not be turned on goes as
// soon as that is dealt with, without another tap on the switch, and stays
// while it is not.
func TestFailureGoesOnceDealtWith(t *testing.T) {
	chosen := fake.NewInstant().CaptureStatus().Settings
	none := chosen
	none.Domains, none.Apps = nil, nil
	press := func(name string) func(*testing.T, *ui.Tester) {
		return func(t *testing.T, tt *ui.Tester) { click(t, tt, name) }
	}
	for _, x := range []struct {
		name          string
		ca, installed model.CAState
		set           model.CaptureSettings
		why           string
		deal          func(*testing.T, *ui.Tester)
		stays         bool
	}{
		{"install", model.CANone, model.CATrusted, chosen, noRoot, press("安装根证书"), false},
		{"installation called off", model.CANone, model.CAUntrusted, chosen, noRoot, press("安装根证书"), true},
		{"regenerate", model.CAExpiring, model.CATrusted, chosen, expiringRoot, press("重新生成"), false},
		{"pause", model.CANone, model.CATrusted, chosen, noRoot, press("暂停"), true},
		{"select", model.CATrusted, model.CATrusted, none, noSelection, func(t *testing.T, tt *ui.Tester) {
			click(t, tt, "选择范围…")
			box, ok := tt.AccessByRole(ui.RoleTextField, "要解密的域名")
			if !ok {
				t.Fatalf("no domains: %q", tt.Texts())
			}
			tt.ClickAt(box.Bounds.X+box.Bounds.W/2, box.Bounds.Y+box.Bounds.H/2)
			tt.Type("example.org")
			click(t, tt, "完成")
		}, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			api := &prereqAPI{Fake: fake.NewInstant(), ca: x.ca, installed: x.installed}
			if err := api.SaveCaptureSettings(x.set); err != nil {
				t.Fatal(err)
			}
			e := pageEnv(api)
			jobs := envtest.NewAsync(e)
			tt := ui.NewTester(jobs.View(envtest.Themed(env.FormDesktop, capture.New(e).View)), 1180, 780)
			tapDecrypt(t, tt)
			jobs.Settle(tt.Frame)
			if !tt.HasText(x.why) {
				t.Fatalf("no reason: %q", tt.Texts())
			}
			tt.Frame()
			if !tt.HasText(x.why) {
				t.Fatal("the reason went by itself")
			}
			x.deal(t, tt)
			jobs.Settle(tt.Frame)
			if got := tt.HasText(x.why); got != x.stays {
				t.Fatalf("the reason shows %v, want %v: %q", got, x.stays, tt.Texts())
			}
			if !x.stays && !tt.HasText("只记录主机和大小") {
				t.Errorf("nothing in its place: %q", tt.Texts())
			}
		})
	}
}
